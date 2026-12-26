package media

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.senan.xyz/taglib"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

func Values(a *applemusic.Album, t *applemusic.Track) map[string]string {
	return map[string]string{
		config.FieldTitle:       t.Title,
		config.FieldArtist:      t.Artist,
		config.FieldAlbum:       a.Name,
		config.FieldAlbumArtist: a.Artist,
		config.FieldGenre:       t.Genre,
		config.FieldComposer:    t.Composer,
		config.FieldDate:        cmp.Or(t.Date, a.Date),
		config.FieldTrack:       fmt.Sprintf("%d/%d", t.Number, t.Total),
		config.FieldDisc:        fmt.Sprintf("%d/%d", t.Disc, t.Discs),
		config.FieldISRC:        t.ISRC,
		config.FieldUPC:         a.UPC,
		config.FieldLabel:       a.Label,
		config.FieldCopyright:   a.Copyright,
	}
}

func names(s string) []string {
	var values []string
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '&' }) {
		if v = strings.TrimSpace(v); v != "" {
			values = append(values, v)
		}
	}
	return values
}

func LyricsRenderOptions(s config.LyricsSettings, formatOverride string) applemusic.LyricsRenderOptions {
	return applemusic.LyricsRenderOptions{
		Format:     cmp.Or(formatOverride, s.Format),
		Syllable:   s.Syllable,
		Extra:      s.Extra,
		Replace:    s.Replace,
		TargetLang: s.Locale,
	}
}

func (b Batch) tagsFor(t *applemusic.Track) map[string][]string {
	tags := map[string][]string{}
	values := Values(b.Album, t)
	values[config.FieldLyrics] = t.Lyrics.EmbeddedText(b.Lyrics.Replace, b.Lyrics.Locale)
	for field, value := range values {
		if !b.Options.Fields[field] || value == "" {
			continue
		}
		k := strings.ToUpper(field)
		switch field {
		case config.FieldTrack, config.FieldDisc:
			k += "NUMBER"
		case config.FieldAlbumArtist:
			k = "ALBUMARTIST"
		}
		switch field {
		case config.FieldArtist, config.FieldAlbumArtist, config.FieldComposer:
			tags[k] = names(value)
		default:
			tags[k] = []string{value}
		}
	}
	if b.Options.Fields[config.FieldCredits] {
		for _, role := range slices.Sorted(maps.Keys(t.Credits)) {
			key := strings.ToUpper(strings.Join(strings.Fields(role), " "))
			if strings.ContainsRune(key, 0) {
				continue
			}
			switch key {
			case "LYRICS", "LYRICIST":
				key = "LYRICIST"
			// Avoid aliasing standard properties when the role itself is e.g. Artist.
			case "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "COMPOSER", "GENRE", "DATE", "TRACKNUMBER", "DISCNUMBER", "ISRC", "UPC", "LABEL", "COPYRIGHT", "COVERART":
				key = "CREDIT " + key
			}
			for _, v := range t.Credits[role] {
				for _, name := range names(v) {
					if key == "LYRICIST" && slices.Contains(tags[key], name) {
						continue
					}
					tags[key] = append(tags[key], name)
				}
			}
		}
	}
	return tags
}

func writeTags(path string, tags map[string][]string, clearExisting bool, cover []byte) error {
	var opt taglib.WriteOption
	if clearExisting {
		opt = taglib.Clear
		props, err := taglib.ReadProperties(path)
		if err != nil {
			return err
		}
		for range props.Images {
			if err = taglib.WriteImage(path, nil); err != nil {
				return err
			}
		}
	}
	if len(tags) > 0 || clearExisting {
		if err := taglib.WriteTags(path, tags, opt); err != nil {
			return err
		}
	}
	if len(cover) > 0 {
		return taglib.WriteImage(path, cover)
	}
	return nil
}
