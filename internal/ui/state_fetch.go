package ui

import (
	"cmp"
	"context"
	"errors"
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/ui/kit"
)

func (m *Model) fetchRequest() applemusic.Request {
	return applemusic.Request{
		URL:            m.URL.Peek(),
		Region:         m.Region.Peek(),
		Locale:         m.Locale.Peek(),
		LyricsLocale:   m.LyricsLocale.Peek(),
		User:           m.User.Peek(),
		Lyrics:         m.Download.Peek(),
		LyricsSyllable: m.LyricsSyllable.Peek(),
	}
}

func (m *Model) Fetch() {
	if m.busyPeek() {
		return
	}
	r := m.fetchRequest()
	m.runFetch(r.Lyrics, false, func(ctx context.Context) (*applemusic.Album, error) {
		return m.fetch(ctx, r)
	})
}

func (m *Model) MatchLocal() {
	if m.busyPeek() || m.Importing.Peek() {
		return
	}
	files := m.Files.Peek()
	if len(files) == 0 {
		return
	}
	target := files[0]
	if selected := m.Selected.Peek(); selected != "" {
		for _, f := range files {
			if f.Path == selected {
				target = f
				break
			}
		}
	}
	query := applemusic.MatchQuery{
		AlbumID:    target.Values[config.FieldITunesAlbumID],
		UPC:        target.Values[config.FieldUPC],
		Artist:     cmp.Or(strings.TrimSpace(target.Values[config.FieldAlbumArtist]), strings.TrimSpace(target.Values[config.FieldArtist])),
		Album:      target.Values[config.FieldAlbum],
		TrackCount: len(files),
	}
	r := m.fetchRequest()
	m.runFetch(r.Lyrics, true, func(ctx context.Context) (*applemusic.Album, error) {
		return m.match(ctx, r, query)
	})
}

func (m *Model) runFetch(wantLyrics, fillURL bool, load func(context.Context) (*applemusic.Album, error)) {
	var prevID, prevArt string
	var thumbnail *ui.Bitmap
	if prev, thumb := m.Album.Peek(), m.Cover.Peek(); prev != nil && thumb != nil {
		prevID, prevArt = prev.ID, prev.Artwork.URL
		thumbnail = thumb
	}
	m.Fetching.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		a, err := load(ctx)
		var img *ui.Bitmap
		var coverErr error
		reused := err == nil && thumbnail != nil && a.ID == prevID && a.Artwork.URL == prevArt
		if reused {
			img = thumbnail
		} else if err == nil {
			thumbnail = nil
			data, err := m.cover(ctx, a.Artwork, 632)
			coverErr = err
			if len(data) > 0 {
				img, coverErr = ui.DecodeBitmapScaled(data, 632)
				if coverErr != nil {
					img = nil
				}
			}
		}
		m.update(func() {
			m.Fetching.Set(false)
			if err != nil {
				key := "toast.requestError"
				kind := kit.ToastError
				switch {
				case errors.Is(err, applemusic.ErrLink):
					key = "toast.linkError"
					kind = kit.ToastWarning
				case errors.Is(err, applemusic.ErrAuth):
					key = "toast.authError"
				case errors.Is(err, applemusic.ErrMatchNotFound):
					key = "toast.matchError"
					kind = kit.ToastWarning
				}
				m.Notice.Set(&Toast{Type: kind, Key: key})
				return
			}
			if fillURL && a.ID != "" {
				m.URL.Set(a.ID)
			}
			m.Album.Set(a)
			m.Cover.Set(img)
			key := "toast.fetched"
			kind := kit.ToastSuccess
			if wantLyrics {
				if a.LyricsUnavailable {
					key = "toast.lyricsError"
					kind = kit.ToastWarning
				} else {
					key = "toast.fetchedWithLyrics"
				}
			}
			if a.CreditsUnavailable {
				key = "toast.creditsError"
				kind = kit.ToastWarning
			}
			if coverErr != nil {
				key = "toast.coverError"
				kind = kit.ToastWarning
			}
			m.Notice.Set(&Toast{Type: kind, Key: key, Detail: strings.Join([]string{a.ID, a.Name, a.Artist}, " · ")})
		})
		if err == nil && !reused {
			debug.FreeOSMemory()
		}
	}()
}
