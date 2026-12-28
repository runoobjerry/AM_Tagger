package media

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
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

func cleanTagValue(s string) string {
	return strings.ReplaceAll(s, "\v", " ")
}

func isValidVorbisKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		c := key[i]
		if c < 0x20 || c > 0x7D || c == '=' {
			return false
		}
	}
	return true
}

func addFLACField(tags map[string][]string, field, value string, t *applemusic.Track) bool {
	switch field {
	case config.FieldTrack:
		if t.Number > 0 {
			tags["TRACKNUMBER"] = []string{strconv.Itoa(t.Number)}
		}
		if t.Total > 0 {
			tags["TRACKTOTAL"] = []string{strconv.Itoa(t.Total)}
			tags["TOTALTRACKS"] = nil
		}
		return true
	case config.FieldDisc:
		if t.Disc > 0 {
			tags["DISCNUMBER"] = []string{strconv.Itoa(t.Disc)}
		}
		if t.Discs > 0 {
			tags["DISCTOTAL"] = []string{strconv.Itoa(t.Discs)}
			tags["TOTALDISCS"] = nil
		}
		return true
	case config.FieldUPC:
		tags["BARCODE"] = []string{cleanTagValue(value)}
		tags["UPC"] = nil
		return true
	}
	return false
}

func addCredits(tags map[string][]string, credits map[string][]string, flac bool) {
	for _, role := range slices.Sorted(maps.Keys(credits)) {
		key := strings.ToUpper(strings.Join(strings.Fields(role), " "))
		if flac {
			if !isValidVorbisKey(key) {
				continue
			}
		} else if key == "" || strings.ContainsRune(key, 0) {
			continue
		}
		switch key {
		case "LYRICS", "LYRICIST":
			key = "LYRICIST"
		// Avoid aliasing standard properties when the role itself is e.g. Artist.
		case "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "COMPOSER", "GENRE", "DATE",
			"TRACKNUMBER", "DISCNUMBER", "TRACKTOTAL", "TOTALTRACKS", "DISCTOTAL", "TOTALDISCS",
			"ISRC", "UPC", "BARCODE", "LABEL", "COPYRIGHT", "COVERART", "COVERARTMIME",
			"METADATA_BLOCK_PICTURE", "PICTURE":
			key = "CREDIT " + key
		}
		for _, v := range credits[role] {
			for _, name := range names(cleanTagValue(v)) {
				if key == "LYRICIST" && slices.Contains(tags[key], name) {
					continue
				}
				tags[key] = append(tags[key], name)
			}
		}
	}
}

func (b Batch) tagsFor(path string, t *applemusic.Track) map[string][]string {
	tags := map[string][]string{}
	flac := isFLAC(path)
	values := Values(b.Album, t)
	values[config.FieldLyrics] = t.Lyrics.EmbeddedText(b.Lyrics.Replace, b.Lyrics.Locale)
	for field, value := range values {
		if !b.Options.Fields[field] || value == "" {
			continue
		}
		if flac && addFLACField(tags, field, value, t) {
			continue
		}
		k := strings.ToUpper(field)
		switch field {
		case config.FieldTrack, config.FieldDisc:
			k += "NUMBER"
		case config.FieldAlbumArtist:
			k = "ALBUMARTIST"
		}
		cleaned := cleanTagValue(value)
		switch field {
		case config.FieldArtist, config.FieldAlbumArtist, config.FieldComposer:
			tags[k] = names(cleaned)
		default:
			tags[k] = []string{cleaned}
		}
	}
	if b.Options.Fields[config.FieldCredits] {
		addCredits(tags, t.Credits, flac)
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
		return taglib.WriteImageOptions(path, cover, 0, "Front Cover", "", "")
	}
	return nil
}
