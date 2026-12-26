package media

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

var (
	Presets      = []string{"{track:02d} - {title}", "{disc}-{track:02d} {title}", "{artist} - {title}", "{title}"}
	Placeholders = []string{"{title}", "{artist}", "{album}", "{album_artist}", "{track}", "{track:02d}", "{track_total}", "{disc}", "{disc_total}"}
	placeholder  = regexp.MustCompile(`\{([a-z_]+)(?::0([1-9])d)?\}`)
	reserved     = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|(?:COM|LPT)[1-9¹²³]) *(?:\.|$)`)
	ErrTemplate  = errors.New("invalid filename template")
)

func Filename(template string, a *applemusic.Album, s Slot) (string, error) {
	t := s.Track
	strs := map[string]string{
		config.FieldTitle:       t.Title,
		config.FieldArtist:      t.Artist,
		config.FieldAlbum:       a.Name,
		config.FieldAlbumArtist: a.Artist,
	}
	nums := map[string]int{
		config.FieldTrack:       t.Number,
		config.FieldDisc:        t.Disc,
		config.ColumnTrackTotal: t.Total,
		config.ColumnDiscTotal:  t.Discs,
	}
	old := filepath.Base(s.File.Path)
	ext := filepath.Ext(old)
	if strings.ContainsAny(placeholder.ReplaceAllString(template, ""), "{}") {
		return "", ErrTemplate
	}
	var err error
	name := placeholder.ReplaceAllStringFunc(template, func(v string) string {
		m := placeholder.FindStringSubmatch(v)
		if n, ok := nums[m[1]]; ok {
			width, _ := strconv.Atoi(m[2])
			return fmt.Sprintf("%0*d", width, n)
		}
		if value, ok := strs[m[1]]; ok && m[2] == "" {
			if value == "" {
				return s.File.Values[m[1]]
			}
			return value
		}
		err = ErrTemplate
		return ""
	})
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune("<>:\"/\\|?*", r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if err != nil || strings.TrimSpace(template) == "" {
		return "", ErrTemplate
	}
	if name == "" {
		return old, nil
	}
	if reserved.MatchString(name) {
		name = "_" + name
	}
	if !supported(name + ext) {
		return "", ErrTemplate
	}
	return name + ext, nil
}
