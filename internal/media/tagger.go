package media

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.senan.xyz/taglib"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

var ErrCover = errors.New("cover unavailable")

func DownloadCover(ctx context.Context, a applemusic.Artwork) ([]byte, error) {
	if a.URL == "" {
		return nil, nil
	}
	address := strings.NewReplacer("{w}", strconv.Itoa(a.Width), "{h}", strconv.Itoa(a.Height), "{f}", "jpg").Replace(a.URL)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, ErrCover
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrCover
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, ErrCover
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, ErrCover
	}
	if _, err = jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || !bytes.HasSuffix(b, []byte{0xff, 0xd9}) {
		return nil, ErrCover
	}
	return b, nil
}

func Values(a *applemusic.Album, t *applemusic.Track) map[string]string {
	return map[string]string{
		"title":        t.Title,
		"artist":       t.Artist,
		"album":        a.Name,
		"album_artist": a.Artist,
		"genre":        t.Genre,
		"composer":     t.Composer,
		"date":         cmp.Or(t.Date, a.Date),
		"track":        fmt.Sprintf("%d/%d", t.Number, t.Total),
		"disc":         fmt.Sprintf("%d/%d", t.Disc, t.Discs),
		"isrc":         t.ISRC,
		"upc":          a.UPC,
		"label":        a.Label,
		"copyright":    a.Copyright,
		"lyrics":       t.Lyrics.Text,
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

func tagsFor(a *applemusic.Album, t *applemusic.Track, s config.Settings) map[string][]string {
	tags := map[string][]string{}
	for field, value := range Values(a, t) {
		if !s.Fields[field] || value == "" {
			continue
		}
		k := strings.ToUpper(field)
		switch field {
		case "track", "disc":
			k += "NUMBER"
		case "album_artist":
			k = "ALBUMARTIST"
		}
		switch field {
		case "artist", "album_artist", "composer":
			tags[k] = names(value)
		default:
			tags[k] = []string{value}
		}
	}
	if s.Fields["credits"] {
		if len(t.Lyrics.Writers) > 0 {
			tags["LYRICIST"] = t.Lyrics.Writers
		}
		for role, people := range t.Credits {
			key := strings.ToUpper(strings.Join(strings.Fields(role), " "))
			if strings.ContainsRune(key, 0) {
				continue
			}
			// Avoid aliasing standard properties when the role itself is e.g. Artist.
			switch key {
			case "TITLE", "ARTIST", "ALBUM", "ALBUMARTIST", "COMPOSER", "GENRE", "DATE", "TRACKNUMBER", "DISCNUMBER", "ISRC", "UPC", "LABEL", "COPYRIGHT", "LYRICS", "LYRICIST", "COVERART":
				key = "CREDIT " + key
			}
			for _, v := range people {
				tags[key] = append(tags[key], names(v)...)
			}
		}
	}
	return tags
}

func writeTags(path string, tags map[string][]string, clear bool, cover []byte) error {
	var opt taglib.WriteOption
	if clear {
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
	if len(tags) > 0 || clear {
		if err := taglib.WriteTags(path, tags, opt); err != nil {
			return err
		}
	}
	if len(cover) > 0 {
		return taglib.WriteImage(path, cover)
	}
	return nil
}
