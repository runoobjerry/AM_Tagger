package ui

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/media"
)

type Toast struct {
	Key, Detail string
	Args        map[string]any
}
type Model struct {
	Checking                              *ui.Signal[bool]
	Storefront                            *ui.Signal[string]
	update                                func(func())
	fetch                                 func(context.Context, applemusic.Request) (*applemusic.Album, error)
	match                                 func(context.Context, applemusic.Request, applemusic.MatchQuery) (*applemusic.Album, error)
	cover                                 func(context.Context, applemusic.Artwork, int) ([]byte, error)
	validate                              func(context.Context, string) (string, error)
	clearCache                            func()
	path                                  string
	Version                               string
	URL, Region, Locale, Format, Template *ui.Signal[string]
	LyricsLocale, LyricsExtra             *ui.Signal[string]
	LyricsSyllable, LyricsReplace         *ui.Signal[bool]
	Rename, Download, Clear, SkipConfirm  *ui.Signal[bool]
	Fields, Columns                       map[string]*ui.Signal[bool]
	Language, Theme, User                 *ui.Signal[string]
	Files                                 *ui.Signal[[]media.File]
	Album                                 *ui.Signal[*applemusic.Album]
	Cover                                 *ui.Signal[*ui.Bitmap]
	Slots                                 *ui.Memo[[]media.Slot]
	Selected, SortKey                     *ui.Signal[string]
	Desc, Preview, Fetching, Importing    *ui.Signal[bool]
	Notice                                *ui.Signal[*Toast]
	Dialog                                *ui.Signal[string]
	Writing                               *ui.Signal[bool]
	Progress                              *ui.Signal[media.Progress]
	Report                                *ui.Signal[*media.Report]
	cancel                                context.CancelFunc
}

func New(s config.Settings, path, version string, c *applemusic.Client, update func(func())) *Model {
	m := &Model{
		Checking:       ui.NewSignal(false),
		Storefront:     ui.NewSignal("-"),
		update:         update,
		fetch:          c.Fetch,
		match:          c.Match,
		cover:          c.DownloadCover,
		validate:       c.Validate,
		clearCache:     c.ClearCache,
		path:           path,
		Version:        version,
		URL:            ui.NewSignal(""),
		Region:         ui.NewSignal(s.AppleMusic.Region),
		Locale:         ui.NewSignal(s.AppleMusic.Locale),
		Format:         ui.NewSignal(s.Lyrics.Format),
		Template:       ui.NewSignal(s.Write.Template),
		LyricsLocale:   ui.NewSignal(s.Lyrics.Locale),
		LyricsExtra:    ui.NewSignal(s.Lyrics.Extra),
		LyricsSyllable: ui.NewSignal(s.Lyrics.Syllable),
		LyricsReplace:  ui.NewSignal(s.Lyrics.Replace),
		Rename:         ui.NewSignal(s.Write.Rename),
		Download:       ui.NewSignal(s.Lyrics.Download),
		Clear:          ui.NewSignal(s.Write.Clear),
		SkipConfirm:    ui.NewSignal(s.UI.SkipConfirm),
		Language:       ui.NewSignal(s.UI.Language),
		Theme:          ui.NewSignal(s.UI.Theme),
		User:           ui.NewSignal(s.AppleMusic.MediaUserToken),
		Fields:         map[string]*ui.Signal[bool]{},
		Columns:        map[string]*ui.Signal[bool]{},
		Files:          ui.NewSignalFunc([]media.File(nil), func(_, _ []media.File) bool { return false }),
		Album:          ui.NewSignal[*applemusic.Album](nil),
		Cover:          ui.NewSignal[*ui.Bitmap](nil),
		Selected:       ui.NewSignal(""),
		SortKey:        ui.NewSignal(""),
		Desc:           ui.NewSignal(false),
		Preview:        ui.NewSignal(true),
		Fetching:       ui.NewSignal(false),
		Importing:      ui.NewSignal(false),
		Notice:         ui.NewSignal[*Toast](nil),
		Dialog:         ui.NewSignal(""),
		Writing:        ui.NewSignal(false),
		Progress:       ui.NewSignal(media.Progress{}),
		Report:         ui.NewSignal[*media.Report](nil),
	}
	for _, k := range config.Fields {
		m.Fields[k] = ui.NewSignal(s.Write.Fields[k])
	}
	for _, k := range config.Columns {
		m.Columns[k] = ui.NewSignal(s.UI.Columns[k])
	}
	m.Slots = ui.NewMemoFunc(func() []media.Slot { return media.Match(m.Files.Get(), m.Album.Get()) }, func(_, _ []media.Slot) bool { return false })
	return m
}

func (m *Model) snapshot() config.Settings {
	s := config.Settings{
		UI: config.UISettings{
			Theme:       m.Theme.Peek(),
			Language:    m.Language.Peek(),
			SkipConfirm: m.SkipConfirm.Peek(),
			Columns:     map[string]bool{},
		},
		AppleMusic: config.AppleMusicSettings{
			Region:         m.Region.Peek(),
			Locale:         m.Locale.Peek(),
			MediaUserToken: m.User.Peek(),
		},
		Lyrics: config.LyricsSettings{
			Download: m.Download.Peek(),
			Format:   m.Format.Peek(),
			Syllable: m.LyricsSyllable.Peek(),
			Locale:   m.LyricsLocale.Peek(),
			Extra:    m.LyricsExtra.Peek(),
			Replace:  m.LyricsReplace.Peek(),
		},
		Write: config.WriteSettings{
			Rename:   m.Rename.Peek(),
			Template: m.Template.Peek(),
			Clear:    m.Clear.Peek(),
			Fields:   map[string]bool{},
		},
	}
	for k, v := range m.Fields {
		s.Write.Fields[k] = v.Peek()
	}
	for k, v := range m.Columns {
		s.UI.Columns[k] = v.Peek()
	}
	return s
}

func (m *Model) save() {
	if m.path != "" && config.Save(m.path, m.snapshot()) != nil {
		m.Notice.Set(&Toast{Key: "toast.saveError"})
	}
}

func (m *Model) Import(paths []string) {
	if m.Importing.Peek() || m.Writing.Peek() || m.Dialog.Peek() != "" || len(paths) == 0 {
		return
	}
	m.Importing.Set(true)
	go func() {
		files, err := media.Scan(paths)
		m.update(func() {
			m.Importing.Set(false)
			if err != nil {
				m.Notice.Set(&Toast{Key: "toast.scanError"})
			}
			all := slices.Clone(m.Files.Peek())
			seen := map[string]int{}
			for i, f := range all {
				seen[f.Path] = i
			}
			for _, f := range files {
				if i, ok := seen[f.Path]; ok {
					f.Checked = all[i].Checked
					all[i] = f
				} else {
					all = append(all, f)
				}
			}
			if len(all) > 0 && m.Selected.Peek() == "" {
				m.Selected.Set(all[0].Path)
			}
			m.SortKey.Set("")
			m.Files.Set(all)
		})
	}()
}

func (m *Model) Sort(key string) {
	files := slices.Clone(m.Files.Peek())
	desc := key == m.SortKey.Peek() && !m.Desc.Peek()
	media.Sort(files, key, desc)
	m.SortKey.Set(key)
	m.Desc.Set(desc)
	m.Files.Set(files)
}

func (m *Model) Move(from, to int) {
	files := slices.Clone(m.Files.Peek())
	media.Move(files, from, to)
	m.SortKey.Set("")
	m.Files.Set(files)
}

func (m *Model) Check(index int, checked bool) {
	files := slices.Clone(m.Files.Peek())
	changed := false
	for i := range files {
		if (index < 0 || i == index) && files[i].Checked != checked {
			files[i].Checked = checked
			changed = true
		}
	}
	if !changed {
		return
	}
	m.Files.Set(files)
}

func (m *Model) CheckPath(path string, checked bool) {
	for i, f := range m.Files.Peek() {
		if f.Path == path {
			m.Check(i, checked)
			return
		}
	}
}

func (m *Model) MovePath(from, to string) {
	if from == to {
		return
	}
	files := m.Files.Peek()
	fromIdx, toIdx := -1, -1
	for i, f := range files {
		if f.Path == from {
			fromIdx = i
		}
		if f.Path == to {
			toIdx = i
		}
	}
	if fromIdx >= 0 && toIdx >= 0 {
		m.Move(fromIdx, toIdx)
	}
}

func (m *Model) ClearFiles() {
	if m.Importing.Peek() || m.Writing.Peek() {
		return
	}
	m.Selected.Set("")
	m.SortKey.Set("")
	m.Desc.Set(false)
	m.Files.Set(nil)
}

func (m *Model) Count() int {
	n := 0
	for _, s := range m.Slots.Get() {
		if s.File.Checked && s.Track != nil {
			n++
		}
	}
	return n
}

func (m *Model) Current() media.Slot {
	path := m.Selected.Get()
	for _, s := range m.Slots.Get() {
		if s.File.Path == path {
			return s
		}
	}
	return media.Slot{}
}

func (m *Model) Filename(force bool) string {
	slot := m.Current()
	if slot.File.Path == "" {
		return ""
	}
	if (force || m.Rename.Get()) && slot.Track != nil {
		name, err := media.Filename(m.Template.Get(), m.Album.Get(), slot)
		if err != nil {
			return m.tr("error.invalidTemplate")
		}
		return name
	}
	return filepath.Base(slot.File.Path)
}

func (m *Model) release() {
	m.Cover.Set(nil)
	m.Album.Set(nil)
}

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

func (m *Model) busy() bool {
	return m.Checking.Get() || m.Fetching.Get() || m.Writing.Get()
}

func (m *Model) busyPeek() bool {
	return m.Checking.Peek() || m.Fetching.Peek() || m.Writing.Peek()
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
		AlbumID:    target.Values["itunes_album_id"],
		UPC:        target.Values["upc"],
		Artist:     cmp.Or(strings.TrimSpace(target.Values["album_artist"]), strings.TrimSpace(target.Values["artist"])),
		Album:      target.Values["album"],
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
			data, err := m.cover(ctx, a.Artwork, 640)
			coverErr = err
			if len(data) > 0 {
				img, coverErr = ui.DecodeBitmapScaled(data, 640)
				if coverErr != nil {
					img = nil
				}
			}
		}
		m.update(func() {
			m.Fetching.Set(false)
			if err != nil {
				key := "toast.requestError"
				switch {
				case errors.Is(err, applemusic.ErrLink):
					key = "toast.linkError"
				case errors.Is(err, applemusic.ErrAuth):
					key = "toast.authError"
				case errors.Is(err, applemusic.ErrMatchNotFound):
					key = "toast.matchError"
				}
				m.Notice.Set(&Toast{Key: key})
				return
			}
			if fillURL && a.ID != "" {
				m.URL.Set(a.ID)
			}
			m.Album.Set(a)
			m.Cover.Set(img)
			key := "toast.fetched"
			if wantLyrics {
				if a.LyricsUnavailable {
					key = "toast.lyricsError"
				} else {
					key = "toast.fetchedWithLyrics"
				}
			}
			if a.CreditsUnavailable {
				key = "toast.creditsError"
			}
			if coverErr != nil {
				key = "toast.coverError"
			}
			m.Notice.Set(&Toast{Key: key, Detail: strings.Join([]string{a.ID, a.Name, a.Artist}, " · ")})
		})
		if err == nil && !reused {
			debug.FreeOSMemory()
		}
	}()
}

func (m *Model) batch() media.Batch {
	s := m.snapshot()
	s.Lyrics.Locale = s.EffectiveLyricsLocale()
	return media.Batch{
		Files:   m.Files.Peek(),
		Album:   m.Album.Peek(),
		Options: s.Write,
		Lyrics:  s.Lyrics,
	}
}

func (m *Model) RequestWrite() {
	if m.busyPeek() || m.Importing.Peek() || m.Count() == 0 {
		return
	}
	if m.SkipConfirm.Peek() {
		m.Confirm(false)
	} else {
		m.Dialog.Set("confirm")
	}
}

func (m *Model) Confirm(skip bool) {
	if m.Writing.Peek() || m.Count() == 0 {
		return
	}
	if skip {
		m.SkipConfirm.Set(true)
		m.save()
	}
	b := m.batch()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.Progress.Set(media.Progress{Total: len(b.Files)})
	m.Report.Set(nil)
	m.Writing.Set(true)
	m.Dialog.Set("write")
	go func() {
		defer cancel()
		if b.NeedsCover() {
			cover, err := m.cover(ctx, b.Album.Artwork, 0)
			if err != nil {
				m.update(func() {
					m.cancel = nil
					m.Writing.Set(false)
					m.Dialog.Set("")
					if !errors.Is(err, context.Canceled) {
						m.Notice.Set(&Toast{Key: "toast.writeCoverError"})
					}
				})
				return
			}
			b.Cover = cover
		}
		r := b.Write(ctx, func(p media.Progress) { m.update(func() { m.Progress.Set(p) }) })
		b.Cover = nil
		files := slices.Clone(b.Files)
		for i, item := range r.Items {
			if !item.Published {
				continue
			}
			path := filepath.Join(filepath.Dir(item.Source), item.Target)
			refreshed, err := media.Scan([]string{path})
			if err == nil && len(refreshed) == 1 {
				files[i] = refreshed[0]
			} else {
				files[i].Path = path
				files[i].Checked = false
			}
		}
		m.update(func() {
			for i, f := range b.Files {
				if m.Selected.Peek() == f.Path {
					m.Selected.Set(files[i].Path)
					break
				}
			}
			m.Files.Set(files)
			m.release()
			if m.clearCache != nil {
				m.clearCache()
			}
			m.cancel = nil
			m.Report.Set(&r)
			m.Writing.Set(false)
			if r.Failed == 0 {
				m.Dialog.Set("")
				key := "toast.writeDone"
				if r.Skipped > 0 {
					key = "toast.writeDoneSkipped"
				}
				m.Notice.Set(&Toast{
					Key: key,
					Args: map[string]any{
						"success": r.Success,
						"skipped": r.Skipped,
					},
				})
			}
		})
		debug.FreeOSMemory()
	}()
}

func (m *Model) Cancel() {
	if m.cancel != nil {
		m.cancel()
	}
}
