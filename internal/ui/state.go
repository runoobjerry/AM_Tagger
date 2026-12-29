package ui

import (
	"context"
	"path/filepath"
	"slices"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"am-tagger/internal/applemusic"
	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui/kit"
)

const (
	dialogNone     = ""
	dialogSettings = "settings"
	dialogFields   = "fields"
	dialogTemplate = "template"
	dialogLyrics   = "lyrics"
	dialogConfirm  = "confirm"
	dialogWrite    = "write"
	dialogCover    = "cover"

	storefrontIdle     = "-"
	storefrontChecking = "..."
	storefrontErr      = "!"
	storefrontInvalid  = ""
)

type Toast struct {
	Type        kit.ToastType
	Key, Detail string
	Args        map[string]any
}
type Model struct {
	Checking                                                           *ui.Signal[bool]
	Storefront                                                         *ui.Signal[string]
	update                                                             func(func())
	fetch                                                              func(context.Context, applemusic.Request) (*applemusic.Album, error)
	match                                                              func(context.Context, applemusic.Request, applemusic.MatchQuery) (*applemusic.Album, error)
	cover                                                              func(context.Context, applemusic.Artwork, int) ([]byte, error)
	validate                                                           func(context.Context, string) (string, error)
	clearCache                                                         func()
	path                                                               string
	Version                                                            string
	URL, Region, Locale, Format, Template                              *ui.Signal[string]
	LyricsLocale, LyricsExtra                                          *ui.Signal[string]
	LyricsSyllable, LyricsReplace                                      *ui.Signal[bool]
	Rename, Download, Clear, MatchByTrack, M4ASingleValue, SkipConfirm *ui.Signal[bool]
	Fields, Columns                                                    map[string]*ui.Signal[bool]
	TableLayout                                                        *ui.Signal[ui.TableLayout]
	Language, Theme, User                                              *ui.Signal[string]
	Files                                                              *ui.Signal[[]media.File]
	Album                                                              *ui.Signal[*applemusic.Album]
	Cover                                                              *ui.Signal[*ui.Bitmap]
	Slots                                                              *ui.Memo[[]media.Slot]
	Selected, SortKey                                                  *ui.Signal[string]
	Desc, Preview, Fetching, Importing                                 *ui.Signal[bool]
	Notice                                                             *ui.Signal[*Toast]
	Dialog                                                             *ui.Signal[string]
	Writing                                                            *ui.Signal[bool]
	FetchingCover                                                      *ui.Signal[bool]
	PreflightIssues                                                    *ui.Signal[[]media.Result]
	Progress                                                           *ui.Signal[media.Progress]
	Report                                                             *ui.Signal[*media.Report]
	preflightGen                                                       atomic.Uint64
	verifyGen                                                          atomic.Uint64
	cancel                                                             context.CancelFunc
}

func New(s config.Settings, path, version string, c *applemusic.Client, update func(func())) *Model {
	m := &Model{
		Checking:        ui.NewSignal(false),
		Storefront:      ui.NewSignal(storefrontIdle),
		update:          update,
		fetch:           c.Fetch,
		match:           c.Match,
		cover:           c.DownloadCover,
		validate:        c.Validate,
		clearCache:      c.ClearCache,
		path:            path,
		Version:         version,
		URL:             ui.NewSignal(""),
		Region:          ui.NewSignal(s.AppleMusic.Region),
		Locale:          ui.NewSignal(s.AppleMusic.Locale),
		Format:          ui.NewSignal(s.Lyrics.Format),
		Template:        ui.NewSignal(s.Write.Template),
		LyricsLocale:    ui.NewSignal(s.Lyrics.Locale),
		LyricsExtra:     ui.NewSignal(s.Lyrics.Extra),
		LyricsSyllable:  ui.NewSignal(s.Lyrics.Syllable),
		LyricsReplace:   ui.NewSignal(s.Lyrics.Replace),
		Rename:          ui.NewSignal(s.Write.Rename),
		Download:        ui.NewSignal(s.Lyrics.Download),
		Clear:           ui.NewSignal(s.Write.Clear),
		MatchByTrack:    ui.NewSignal(s.Write.MatchByTrack),
		M4ASingleValue:  ui.NewSignal(s.Write.M4ASingleValue),
		SkipConfirm:     ui.NewSignal(s.UI.SkipConfirm),
		Language:        ui.NewSignal(s.UI.Language),
		Theme:           ui.NewSignal(s.UI.Theme),
		User:            ui.NewSignal(s.AppleMusic.MediaUserToken),
		Fields:          map[string]*ui.Signal[bool]{},
		Columns:         map[string]*ui.Signal[bool]{},
		TableLayout:     ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		Files:           ui.NewSignalFunc([]media.File(nil), func(_, _ []media.File) bool { return false }),
		Album:           ui.NewSignal[*applemusic.Album](nil),
		Cover:           ui.NewSignal[*ui.Bitmap](nil),
		Selected:        ui.NewSignal(""),
		SortKey:         ui.NewSignal(""),
		Desc:            ui.NewSignal(false),
		Preview:         ui.NewSignal(true),
		Fetching:        ui.NewSignal(false),
		Importing:       ui.NewSignal(false),
		Notice:          ui.NewSignal[*Toast](nil),
		Dialog:          ui.NewSignal(dialogNone),
		Writing:         ui.NewSignal(false),
		FetchingCover:   ui.NewSignal(false),
		PreflightIssues: ui.NewSignalFunc([]media.Result(nil), func(_, _ []media.Result) bool { return false }),
		Progress:        ui.NewSignal(media.Progress{}),
		Report:          ui.NewSignal[*media.Report](nil),
	}
	for _, k := range config.Fields {
		m.Fields[k] = ui.NewSignal(s.Write.Fields[k])
	}
	for _, k := range config.Columns {
		m.Columns[k] = ui.NewSignal(s.UI.Columns[k])
	}
	m.Slots = ui.NewMemoFunc(func() []media.Slot { return media.Match(m.Files.Get(), m.Album.Get(), m.MatchByTrack.Get()) }, func(_, _ []media.Slot) bool { return false })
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
			Rename:         m.Rename.Peek(),
			Template:       m.Template.Peek(),
			Clear:          m.Clear.Peek(),
			MatchByTrack:   m.MatchByTrack.Peek(),
			M4ASingleValue: m.M4ASingleValue.Peek(),
			Fields:         map[string]bool{},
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
		m.Notice.Set(&Toast{Type: kit.ToastError, Key: "toast.saveError"})
	}
}

func (m *Model) Import(paths []string) {
	if m.Importing.Peek() || m.Writing.Peek() || m.Dialog.Peek() != dialogNone || len(paths) == 0 {
		return
	}
	m.Importing.Set(true)
	go func() {
		files, err := media.Scan(paths)
		m.update(func() {
			m.Importing.Set(false)
			if err != nil {
				m.Notice.Set(&Toast{Type: kit.ToastWarning, Key: "toast.scanError"})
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

func (m *Model) MoveRows(rows []int, to int) {
	if len(rows) == 0 {
		return
	}
	m.SortKey.Set("")
	m.Files.Set(ui.MoveItems(m.Files.Peek(), rows, to))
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

func (m *Model) RemoveSelected() bool {
	if m.Importing.Peek() || m.Writing.Peek() || m.Dialog.Peek() != dialogNone {
		return false
	}
	path := m.Selected.Peek()
	if path == "" {
		return false
	}
	files := m.Files.Peek()
	idx := slices.IndexFunc(files, func(f media.File) bool { return f.Path == path })
	if idx < 0 {
		return false
	}
	next := slices.Delete(slices.Clone(files), idx, idx+1)
	if len(next) == 0 {
		m.Selected.Set("")
		m.SortKey.Set("")
		m.Desc.Set(false)
		m.Files.Set(nil)
		return true
	}
	m.Selected.Set(next[min(idx, len(next)-1)].Path)
	m.Files.Set(next)
	return true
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

func (m *Model) busy() bool {
	return m.Fetching.Get() || m.Writing.Get()
}

func (m *Model) busyPeek() bool {
	return m.Fetching.Peek() || m.Writing.Peek()
}
