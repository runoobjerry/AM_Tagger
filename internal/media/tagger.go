package media

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.senan.xyz/taglib"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
)

var ErrCover = errors.New("cover unavailable")

func DownloadCover(ctx context.Context, a applemusic.Artwork) ([]byte, error) {
	return DownloadCoverSized(ctx, a, 0)
}

func DownloadCoverSized(ctx context.Context, a applemusic.Artwork, maxSide int) ([]byte, error) {
	if a.URL == "" {
		return nil, nil
	}
	w, h := scaledArtwork(a.Width, a.Height, maxSide)
	address := strings.NewReplacer("{w}", strconv.Itoa(w), "{h}", strconv.Itoa(h), "{f}", "jpg").Replace(a.URL)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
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
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrCover
	}
	b, err := readLimited(resp.Body, resp.ContentLength, 64<<20)
	if err != nil {
		return nil, ErrCover
	}
	if _, err = jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || !bytes.HasSuffix(b, []byte{0xff, 0xd9}) {
		return nil, ErrCover
	}
	return b, nil
}

func scaledArtwork(w, h, maxSide int) (int, int) {
	if maxSide <= 0 || w <= 0 || h <= 0 || (w <= maxSide && h <= maxSide) {
		return w, h
	}
	if w >= h {
		return maxSide, max(1, h*maxSide/w)
	}
	return max(1, w*maxSide/h), maxSide
}

func readLimited(r io.Reader, contentLength, limit int64) ([]byte, error) {
	lr := io.LimitReader(r, limit)
	if contentLength > 0 && contentLength <= limit {
		buf := bytes.NewBuffer(make([]byte, 0, contentLength))
		if _, err := io.Copy(buf, lr); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	return io.ReadAll(lr)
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

func resolvedLyricsLang(s config.Settings) string {
	if s.LyricsLocale != "" {
		return s.LyricsLocale
	}
	return s.Locale
}

func lyricsRenderOptions(s config.Settings) applemusic.LyricsRenderOptions {
	return applemusic.LyricsRenderOptions{
		Format:     s.Format,
		Syllable:   s.LyricsSyllable,
		Extra:      s.LyricsExtra,
		Replace:    s.LyricsReplace,
		TargetLang: resolvedLyricsLang(s),
	}
}

func tagsFor(a *applemusic.Album, t *applemusic.Track, s config.Settings) map[string][]string {
	tags := map[string][]string{}
	values := Values(a, t)
	values["lyrics"] = t.Lyrics.EmbeddedText(s.LyricsReplace, resolvedLyricsLang(s))
	for field, value := range values {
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
