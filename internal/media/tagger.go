package media

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

func advisoryCode(rating string) string {
	switch strings.ToLower(strings.TrimSpace(rating)) {
	case "explicit":
		return "1"
	case "clean":
		return "2"
	default:
		return ""
	}
}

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
		config.FieldAdvisory:    advisoryCode(t.ContentRating),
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

func normalizeCredits(credits map[string][]string) map[string][]string {
	if len(credits) == 0 {
		return nil
	}
	out := map[string][]string{}
	for _, role := range slices.Sorted(maps.Keys(credits)) {
		key := strings.ToUpper(strings.Join(strings.Fields(role), " "))
		if key == "" {
			continue
		}
		switch key {
		case "LYRICS", "LYRICIST":
			key = "LYRICIST"
		// Avoid aliasing standard properties when the role itself is e.g. Artist.
		case "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "COMPOSER", "GENRE", "DATE",
			"TRACKNUMBER", "DISCNUMBER", "TRACKTOTAL", "TOTALTRACKS", "DISCTOTAL", "TOTALDISCS",
			"ISRC", "UPC", "BARCODE", "LABEL", "COPYRIGHT",
			"ITUNESADVISORY", "ITUNESALBUMID", "ITUNESCATALOGID", "ITUNESARTISTID",
			"COVERART", "COVERARTMIME", "METADATA_BLOCK_PICTURE", "PICTURE":
			key = "CREDIT " + key
		}
		for _, v := range credits[role] {
			for _, name := range names(cleanTagValue(v)) {
				if key == "LYRICIST" && slices.Contains(out[key], name) {
					continue
				}
				out[key] = append(out[key], name)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (b Batch) tagUpdate(t *applemusic.Track, cover []byte) TagUpdate {
	u := TagUpdate{
		Cover:          cover,
		Clear:          b.Options.Clear,
		M4ASingleValue: b.Options.M4ASingleValue,
	}
	enabled := func(field string) bool { return b.Options.Fields[field] }
	cleanIf := func(field, value string) string {
		if !enabled(field) || value == "" {
			return ""
		}
		return cleanTagValue(value)
	}
	namesIf := func(field, value string) []string {
		if v := cleanIf(field, value); v != "" {
			return names(v)
		}
		return nil
	}

	u.Title = cleanIf(config.FieldTitle, t.Title)
	u.Artists = namesIf(config.FieldArtist, t.Artist)
	u.Album = cleanIf(config.FieldAlbum, b.Album.Name)
	u.AlbumArtists = namesIf(config.FieldAlbumArtist, b.Album.Artist)
	u.Composers = namesIf(config.FieldComposer, t.Composer)
	u.Genre = cleanIf(config.FieldGenre, t.Genre)
	u.Date = cleanIf(config.FieldDate, cmp.Or(t.Date, b.Album.Date))
	if enabled(config.FieldTrack) && (t.Number > 0 || t.Total > 0) {
		u.HasTrack = true
		u.Track = t.Number
		u.TrackTotal = t.Total
	}
	if enabled(config.FieldDisc) && (t.Disc > 0 || t.Discs > 0) {
		u.HasDisc = true
		u.Disc = t.Disc
		u.DiscTotal = t.Discs
	}
	u.ISRC = cleanIf(config.FieldISRC, t.ISRC)
	u.UPC = cleanIf(config.FieldUPC, b.Album.UPC)
	u.Label = cleanIf(config.FieldLabel, b.Album.Label)
	u.Copyright = cleanIf(config.FieldCopyright, b.Album.Copyright)
	u.Advisory = cleanIf(config.FieldAdvisory, advisoryCode(t.ContentRating))
	u.ITunesAlbumID = cleanIf(config.FieldITunesIDs, b.Album.ID)
	u.ITunesCatalogID = cleanIf(config.FieldITunesIDs, t.ID)
	u.ITunesArtistID = cleanIf(config.FieldITunesIDs, t.ArtistID)
	u.Lyrics = cleanIf(config.FieldLyrics, t.Lyrics.EmbeddedText(b.Lyrics.Replace, b.Lyrics.Locale))
	if enabled(config.FieldCredits) {
		u.Credits = normalizeCredits(t.Credits)
	}
	return u
}
