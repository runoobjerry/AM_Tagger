package media

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"go.senan.xyz/taglib"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

type File struct {
	Root, Path string
	Checked    bool
	Values     map[string]string
	info       os.FileInfo
}

func supported(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return (ext == ".mp4" || ext == ".m4a") && !strings.EqualFold(filepath.Base(name), "cover.mp4")
}

func Scan(paths []string) ([]File, error) {
	var files []File
	var failures []error
	seen := map[string]bool{}
	seenKey := func(p string) string {
		p = filepath.Clean(p)
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			return strings.ToLower(p)
		}
		return p
	}
	for _, path := range paths {
		path, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		root := path
		err = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			key := seenKey(p)
			if !supported(p) || seen[key] {
				return nil
			}
			if p == path {
				root = filepath.Dir(p)
			}
			f, err := read(root, p)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", p, err))
				return nil
			}
			seen[key] = true
			files = append(files, f)
			return nil
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	Sort(files, config.ColumnFilename, false)
	return files, errors.Join(failures...)
}

func read(root, path string) (File, error) {
	info, err := inspect(root, path)
	if err != nil {
		return File{}, err
	}
	tags, err := taglib.ReadTags(path)
	if err != nil {
		return File{}, err
	}
	get := func(key string) string { return strings.Join(tags[key], ", ") }
	first := func(key string) string {
		for _, v := range tags[key] {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
		return ""
	}
	year, _, _ := strings.Cut(get("DATE"), "-")
	track, tracks, _ := strings.Cut(get("TRACKNUMBER"), "/")
	disc, discs, _ := strings.Cut(get("DISCNUMBER"), "/")
	return File{root, path, true, map[string]string{
		config.ColumnFilename:     filepath.Base(path),
		config.FieldTitle:         get("TITLE"),
		config.FieldArtist:        get("ARTIST"),
		config.FieldAlbum:         get("ALBUM"),
		config.FieldAlbumArtist:   get("ALBUMARTIST"),
		config.FieldGenre:         get("GENRE"),
		config.ColumnYear:         year,
		config.FieldTrack:         track,
		config.ColumnTrackTotal:   tracks,
		config.FieldDisc:          disc,
		config.ColumnDiscTotal:    discs,
		config.FieldUPC:           first("UPC"),
		config.FieldITunesAlbumID: first("ITUNESALBUMID"),
	}, info}, nil
}

func natural(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	digits := func(s string) (string, string) {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return strings.TrimLeft(s[:i], "0"), s[i:]
	}
	for a != "" && b != "" {
		if a[0] >= '0' && a[0] <= '9' && b[0] >= '0' && b[0] <= '9' {
			var x, y string
			x, a = digits(a)
			y, b = digits(b)
			if n := cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(x, y)); n != 0 {
				return n
			}
		} else {
			if a[0] != b[0] {
				return cmp.Compare(a[0], b[0])
			}
			a, b = a[1:], b[1:]
		}
	}
	return cmp.Compare(len(a), len(b))
}

func Sort(files []File, key string, desc bool) {
	slices.SortStableFunc(files, func(a, b File) int {
		if desc {
			a, b = b, a
		}
		number := func(k string) int {
			x, _ := strconv.Atoi(a.Values[k])
			y, _ := strconv.Atoi(b.Values[k])
			return cmp.Compare(x, y)
		}
		switch key {
		case config.FieldTrack:
			return cmp.Or(number(config.FieldDisc), number(key))
		case config.FieldDisc, config.ColumnTrackTotal, config.ColumnDiscTotal, config.ColumnYear:
			return number(key)
		default:
			return natural(a.Values[key], b.Values[key])
		}
	})
}

func Move(files []File, from, to int) {
	f := files[from]
	if from < to {
		copy(files[from:to], files[from+1:to+1])
	} else {
		copy(files[to+1:from+1], files[to:from])
	}
	files[to] = f
}

type Slot struct {
	File  File
	Track *applemusic.Track
}

func Match(files []File, a *applemusic.Album) []Slot {
	slots := make([]Slot, len(files))
	j := 0
	for i, f := range files {
		slots[i].File = f
		if a == nil {
			continue
		}
		for j < len(a.Tracks) && a.Tracks[j].Video {
			j++
		}
		if j < len(a.Tracks) {
			slots[i].Track = &a.Tracks[j]
			j++
		}
	}
	return slots
}
