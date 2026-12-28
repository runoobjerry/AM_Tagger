package media

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

var ErrFormat = errors.New("unsupported lyrics format")

type Batch struct {
	Files   []File
	Album   *applemusic.Album
	Options config.WriteSettings
	Lyrics  config.LyricsSettings
	Cover   []byte
}

func (b Batch) NeedsCover() bool {
	return b.Options.Fields[config.FieldCover] && len(b.Cover) == 0 && b.Album != nil && b.Album.Artwork.URL != ""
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

type lyricFile struct {
	name, format string
}

type job struct {
	Slot
	target string
	lyrics []lyricFile
	err    error
}

func planLyrics(format, target string, l applemusic.Lyrics) ([]lyricFile, error) {
	stem := strings.TrimSuffix(target, filepath.Ext(target))
	switch format {
	case config.LyricsFormatLRC:
		if l.Text != "" {
			return []lyricFile{{name: stem + ".lrc", format: config.LyricsFormatLRC}}, nil
		}
	case config.LyricsFormatTTML:
		if l.ValidTTML() {
			return []lyricFile{{name: stem + ".ttml", format: config.LyricsFormatTTML}}, nil
		}
	case config.LyricsFormatBoth:
		var out []lyricFile
		if l.Text != "" {
			out = append(out, lyricFile{name: stem + ".lrc", format: config.LyricsFormatLRC})
		}
		if l.ValidTTML() {
			out = append(out, lyricFile{name: stem + ".ttml", format: config.LyricsFormatTTML})
		}
		return out, nil
	default:
		if l.Text != "" {
			return nil, ErrFormat
		}
	}
	return nil, nil
}

func (b Batch) plan() []job {
	jobs := make([]job, len(b.Files))
	seen := map[string]int{}
	for i, slot := range Match(b.Files, b.Album, b.Options.MatchByTrack) {
		j := &jobs[i]
		j.Slot = slot
		if !slot.File.Checked || slot.Track == nil {
			continue
		}
		j.target = filepath.Base(slot.File.Path)
		if b.Options.Rename {
			j.target, j.err = Filename(b.Options.Template, b.Album, slot)
			if j.err != nil {
				continue
			}
		}
		if b.Lyrics.Download {
			j.lyrics, j.err = planLyrics(b.Lyrics.Format, j.target, slot.Track.Lyrics)
		}
		names := make([]string, 0, 1+len(j.lyrics))
		names = append(names, j.target)
		for _, lf := range j.lyrics {
			names = append(names, lf.name)
		}
		for _, name := range names {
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
			j.err = j.check((b.Options.Fields[config.FieldCover] && len(b.Cover) > 0) || b.NeedsCover())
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
	names := make([]string, 0, len(j.lyrics)+1)
	for _, lf := range j.lyrics {
		names = append(names, lf.name)
	}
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

// Refresh rescans published audio files and returns the updated file list.
// If rescanning a published file fails, its path is updated while its stale file identity is cleared.
func (b Batch) Refresh(r Report) []File {
	files := slices.Clone(b.Files)
	for i, item := range r.Items {
		if i >= len(files) || !item.Published {
			continue
		}
		path := filepath.Join(filepath.Dir(item.Source), item.Target)
		refreshed, err := Scan([]string{path})
		if err == nil && len(refreshed) == 1 {
			files[i] = refreshed[0]
		} else {
			files[i].Path = path
			files[i].Checked = false
			files[i].info = nil
		}
	}
	return files
}

var errNoChanges = errors.New("no changes")

//nolint:gocyclo // atomic copy, tag write, identity verification, and publish steps stay sequential in one pipeline
func (b Batch) write(j job, covered map[string]bool) (bool, error) {
	dir, old := filepath.Dir(j.File.Path), filepath.Base(j.File.Path)
	var cover []byte
	if b.Options.Fields[config.FieldCover] {
		cover = b.Cover
	}
	needCover := len(cover) > 0 && !covered[dir]
	tags := b.tagsFor(j.File.Path, j.Track)
	edit := len(tags) > 0 || len(cover) > 0 || b.Options.Clear
	if !edit && old == j.target && len(j.lyrics) == 0 {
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
	for _, lf := range j.lyrics {
		data := j.Track.Lyrics.Render(LyricsRenderOptions(b.Lyrics, lf.format))
		name := lf.name
		defer func() { _ = stage.Remove(name) }()
		if err = stage.WriteFile(name, []byte(data), 0o644); err != nil {
			return false, err
		}
		sidecars = append(sidecars, name)
	}

	published := false
	if edit || old != j.target { //nolint:nestif // copy, tag, re-verify, and exclusive publish must stay coupled to the staging cleanup scope
		name := "audio" + filepath.Ext(old)
		defer func() { _ = stage.Remove(name) }()
		rel := filepath.Join(work, name)
		temp := filepath.Join(dir, rel)
		flacEdit := edit && isFLAC(old)
		var id os.FileInfo
		if flacEdit {
			id, err = writeFLACAudio(root, stage, old, name, j.File.info, tags, b.Options.Clear, cover)
		} else {
			id, err = copyAudio(root, stage, old, name, j.File.info)
		}
		if err != nil {
			return false, err
		}
		if err = checkTemp(dir, temp, id); err != nil {
			return false, err
		}
		if edit && !flacEdit {
			if err = writeTags(temp, tags, b.Options.Clear, cover); err != nil {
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
