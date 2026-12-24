package media

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

type Batch struct {
	Files    []File
	Album    *applemusic.Album
	Settings config.Settings
	Cover    []byte
}

type Result struct {
	Source, Target, Status string
	Published              bool
	Err                    error
}

type Report struct {
	Success, Skipped, Failed int
	Items                    []Result
}

type Progress struct {
	Done, Total    int
	Source, Target string
}

type job struct {
	Slot
	target, lyrics string
	err            error
}

func (b Batch) plan() []job {
	jobs := make([]job, len(b.Files))
	seen := map[string]int{}
	for i, slot := range Match(b.Files, b.Album) {
		j := &jobs[i]
		j.Slot = slot
		if !slot.File.Checked || slot.Track == nil {
			continue
		}
		j.target = filepath.Base(slot.File.Path)
		if b.Settings.Rename {
			j.target, j.err = Filename(b.Settings.Template, b.Album, slot)
			if j.err != nil {
				continue
			}
		}
		if b.Settings.Download {
			switch b.Settings.Format {
			case "lrc":
				if slot.Track.Lyrics.Text != "" {
					j.lyrics = strings.TrimSuffix(j.target, filepath.Ext(j.target)) + ".lrc"
				}
			case "ttml":
				if slot.Track.Lyrics.ValidTTML() {
					j.lyrics = strings.TrimSuffix(j.target, filepath.Ext(j.target)) + ".ttml"
				}
			default:
				if slot.Track.Lyrics.Text != "" {
					j.err = ErrPath
				}
			}
		}
		for _, name := range []string{j.target, j.lyrics} {
			if name == "" {
				continue
			}
			key := strings.ToLower(filepath.Join(filepath.Dir(slot.File.Path), name))
			if prev, ok := seen[key]; ok {
				jobs[prev].err = ErrConflict
				j.err = ErrConflict
			}
			seen[key] = i
		}
		if j.err == nil {
			j.err = j.check(b.Settings.Fields["cover"] && (len(b.Cover) > 0 || (b.Album != nil && b.Album.Artwork.URL != "")))
		}
	}
	return jobs
}

// Preflight reports current blockers for the confirmation dialog without writing.
func (b Batch) Preflight() []Result {
	var issues []Result
	for _, j := range b.plan() {
		if j.err != nil {
			issues = append(issues, Result{Source: j.File.Path, Target: j.target, Err: j.err})
		}
	}
	return issues
}

func (j job) check(cover bool) error {
	if err := j.File.check(); err != nil {
		return err
	}
	dir := filepath.Dir(j.File.Path)
	if j.target != filepath.Base(j.File.Path) {
		if _, err := os.Lstat(filepath.Join(dir, j.target)); err == nil {
			return ErrConflict
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	names := []string{j.lyrics}
	if cover {
		names = append(names, "Cover.jpg")
	}
	for _, name := range names {
		if name == "" {
			continue
		}
		fi, err := os.Lstat(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() || reparse(fi) {
			return ErrPath
		}
	}
	return nil
}

// Write runs on the caller's worker. Cancellation takes effect between files.
func (b Batch) Write(ctx context.Context, progress func(Progress)) Report {
	var report Report
	jobs := b.plan()
	covered := map[string]bool{}
	for i, j := range jobs {
		r := Result{Source: j.File.Path, Target: j.target}
		if progress != nil {
			progress(Progress{i, len(jobs), r.Source, r.Target})
		}
		switch {
		case ctx.Err() != nil:
			r.Status = "cancelled"
			report.Skipped++
		case !j.File.Checked || j.Track == nil:
			r.Status = "skipped"
			report.Skipped++
		default:
			r.Err = j.err
			if r.Err == nil {
				r.Published, r.Err = b.write(j, covered)
			}
			switch {
			case errors.Is(r.Err, errNoChanges):
				r.Status = "skipped"
				r.Err = nil
				report.Skipped++
			case r.Err != nil:
				r.Status = "failed"
				report.Failed++
			default:
				r.Status = "success"
				report.Success++
			}
		}
		report.Items = append(report.Items, r)
	}
	if progress != nil {
		progress(Progress{Done: len(jobs), Total: len(jobs)})
	}
	return report
}

var errNoChanges = errors.New("no changes")

//nolint:gocyclo // atomic copy, tag write, identity verification, and publish steps stay sequential in one pipeline
func (b Batch) write(j job, covered map[string]bool) (bool, error) {
	dir, old := filepath.Dir(j.File.Path), filepath.Base(j.File.Path)
	var cover []byte
	if b.Settings.Fields["cover"] {
		cover = b.Cover
	}
	needCover := len(cover) > 0 && !covered[dir]
	tags := tagsFor(b.Album, j.Track, b.Settings)
	edit := len(tags) > 0 || len(cover) > 0 || b.Settings.Clear
	if !edit && old == j.target && j.lyrics == "" {
		return false, errNoChanges
	}
	if err := j.check(needCover); err != nil {
		return false, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	// TagLib needs a pathname. Isolate its copy in a private, same-volume directory.
	work := ".am-" + rand.Text()
	if err = root.Mkdir(work, 0o700); err != nil {
		return false, err
	}
	defer func() { _ = root.Remove(work) }()
	stage, err := root.OpenRoot(work)
	if err != nil {
		return false, err
	}
	defer func() { _ = stage.Close() }()
	var sidecars []string
	if needCover {
		defer func() { _ = stage.Remove("Cover.jpg") }()
		if err = stage.WriteFile("Cover.jpg", cover, 0o644); err != nil {
			return false, err
		}
		sidecars = append(sidecars, "Cover.jpg")
	}
	if j.lyrics != "" {
		data := j.Track.Lyrics.Render(lyricsRenderOptions(b.Settings))
		defer func() { _ = stage.Remove(j.lyrics) }()
		if err = stage.WriteFile(j.lyrics, []byte(data), 0o644); err != nil {
			return false, err
		}
		sidecars = append(sidecars, j.lyrics)
	}

	published := false
	if edit || old != j.target { //nolint:nestif // copy, tag, re-verify, and exclusive publish must stay coupled to the staging cleanup scope
		name := "audio" + filepath.Ext(old)
		defer func() { _ = stage.Remove(name) }()
		id, err := copyAudio(root, stage, old, name, j.File.info)
		if err != nil {
			return false, err
		}
		rel := filepath.Join(work, name)
		temp := filepath.Join(dir, rel)
		if err = checkTemp(dir, temp, id); err != nil {
			return false, err
		}
		if edit {
			if err = writeTags(temp, tags, b.Settings.Clear, cover); err != nil {
				return false, err
			}
			if err = checkTemp(dir, temp, id); err != nil {
				return false, err
			}
		}
		if err = j.check(needCover); err != nil {
			return false, err
		}
		if old == j.target {
			if err = root.Rename(rel, old); err != nil {
				return false, err
			}
		} else {
			// Link is exclusive even if a target appeared after preflight.
			if err = root.Link(rel, j.target); err != nil {
				return false, err
			}
			if err = j.File.check(); err != nil {
				return true, err
			}
			if err = root.Remove(old); err != nil {
				return true, err
			}
		}
		published = true
	}
	if !published {
		if err = j.check(needCover); err != nil {
			return false, err
		}
	}
	for _, name := range sidecars {
		if err = root.Rename(filepath.Join(work, name), name); err != nil {
			return published, err
		}
		if name == "Cover.jpg" {
			covered[dir] = true
		}
	}
	return published, nil
}

func copyAudio(root, stage *os.Root, old, name string, want os.FileInfo) (os.FileInfo, error) {
	src, err := root.Open(old)
	if err != nil {
		return nil, err
	}
	defer func() { _ = src.Close() }()
	info, err := src.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, want) {
		return nil, ErrChanged
	}
	f, err := stage.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, want.Mode().Perm())
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(f, src)
	var id os.FileInfo
	if err == nil {
		id, err = f.Stat()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return id, err
}

func checkTemp(root, path string, want os.FileInfo) error {
	info, err := inspect(root, path)
	if err != nil {
		return err
	}
	if !os.SameFile(want, info) {
		return ErrChanged
	}
	return nil
}
