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

func isFLAC(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".flac")
}

func supported(name string) bool {
	ext := filepath.Ext(name)
	return strings.EqualFold(ext, ".m4a") || strings.EqualFold(ext, ".flac")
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
	flac := isFLAC(path)
	var tags map[string][]string
	if flac {
		tags, err = readFLACTags(path)
	} else {
		tags, err = taglib.ReadTags(path)
	}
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
	year, _, _ := strings.Cut(cmp.Or(first("DATE"), first("YEAR")), "-")
	track, tracks, _ := strings.Cut(first("TRACKNUMBER"), "/")
	track, tracks = strings.TrimSpace(track), strings.TrimSpace(tracks)
	if tracks == "" {
		tracks = cmp.Or(first("TRACKTOTAL"), first("TOTALTRACKS"))
	}
	disc, discs, _ := strings.Cut(first("DISCNUMBER"), "/")
	disc, discs = strings.TrimSpace(disc), strings.TrimSpace(discs)
	if discs == "" {
		discs = cmp.Or(first("DISCTOTAL"), first("TOTALDISCS"))
	}
	var upc string
	if flac {
		upc = cmp.Or(first("BARCODE"), first("UPC"))
	} else {
		upc = cmp.Or(first("UPC"), first("BARCODE"))
	}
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
		config.ColumnFormat:       strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), ".")),
		config.FieldUPC:           upc,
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
	File       File
	Track      *applemusic.Track
	TrackIndex int
}

func Match(files []File, a *applemusic.Album, byTrack bool) []Slot {
	slots := make([]Slot, len(files))
	for i, f := range files {
		slots[i].File = f
	}
	if a == nil {
		return slots
	}
	if byTrack {
		return matchByTrack(slots, a)
	}
	j := 0
	for i := range slots {
		for j < len(a.Tracks) && a.Tracks[j].Video {
			j++
		}
		if j >= len(a.Tracks) {
			break
		}
		slots[i].Track = &a.Tracks[j]
		slots[i].TrackIndex = i + 1
		j++
	}
	return slots
}

type trackKey struct{ disc, number int }

type indexedTrack struct {
	track *applemusic.Track
	index int
}

func matchByTrack(slots []Slot, a *applemusic.Album) []Slot {
	byKey := make(map[trackKey]indexedTrack, len(a.Tracks))
	multiDisc := false
	pos := 0
	for i := range a.Tracks {
		t := &a.Tracks[i]
		if t.Video {
			continue
		}
		pos++
		disc := max(1, t.Disc)
		if disc > 1 || t.Discs > 1 {
			multiDisc = true
		}
		if t.Number > 0 {
			key := trackKey{disc: disc, number: t.Number}
			if _, exists := byKey[key]; !exists {
				byKey[key] = indexedTrack{track: t, index: pos}
			}
		}
	}
	for i := range slots {
		key, ok := localTrackKey(slots[i].File.Values, multiDisc)
		if !ok {
			continue
		}
		matched, ok := byKey[key]
		if !ok {
			continue
		}
		slots[i].Track = matched.track
		slots[i].TrackIndex = matched.index
		delete(byKey, key)
	}
	return slots
}

func localTrackKey(values map[string]string, multiDisc bool) (trackKey, bool) {
	trackNum, err := strconv.Atoi(strings.TrimSpace(values[config.FieldTrack]))
	if err != nil || trackNum <= 0 {
		return trackKey{}, false
	}
	rawDisc := strings.TrimSpace(values[config.FieldDisc])
	var discNum int
	if rawDisc == "" {
		if multiDisc {
			return trackKey{}, false
		}
		discNum = 1
	} else {
		discNum, err = strconv.Atoi(rawDisc)
		if err != nil || discNum <= 0 {
			return trackKey{}, false
		}
	}
	return trackKey{disc: discNum, number: trackNum}, true
}
