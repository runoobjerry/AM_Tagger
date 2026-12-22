package ui

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

func (m *Model) pick(dir bool) {
	opts := mygo.OpenDialogOptions{Multiple: true, Directory: dir}
	if !dir {
		opts.Filters = []mygo.FileFilter{{Name: "M4A / MP4", Extensions: []string{"m4a", "mp4"}}}
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil {
		m.Notice.Set(&Toast{Key: "scanError"})
		return
	}
	m.Import(paths)
}

func (m *Model) table() {
	ui.Column().Style(kit.Card, kit.Grow, s.Height(s.Fill)).Children(func() {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("files")).Style(kit.TextTitle)
			ui.Text(func() string {
				n := 0
				for _, f := range m.Files.Get() {
					if f.Checked {
						n++
					}
				}
				return fmt.Sprintf("%s %d / %d", m.tr("selected"), n, len(m.Files.Get()))
			}).Style(kit.TextCaption, kit.ToneSecondary, kit.Grow)
			kit.ButtonGroup(false,
				kit.GroupItem(m.tr("chooseFiles"), lucide.Files(), func() { m.pick(false) }).Disabled(m.Importing.Get),
				kit.GroupItem(m.tr("chooseFolder"), lucide.FolderOpen(), func() { m.pick(true) }).Disabled(m.Importing.Get),
			)
			kit.IconButton(m.tr("clearFiles"), lucide.Trash2(), m.ClearFiles).Disabled(func() bool {
				return len(m.Files.Get()) == 0 || m.Importing.Get() || m.Writing.Get()
			})
			kit.Popover(func(open func()) ui.Element {
				return kit.IconButton(m.tr("columns"), lucide.Columns3(), open)
			}, func() {
				for _, k := range config.Columns {
					kit.Checkbox(m.Columns[k], m.tr(k)).OnChange(m.save)
				}
			})
			ui.Show(func() bool { return !m.Preview.Get() }, func() {
				kit.IconButton(m.tr("open"), lucide.PanelRightOpen(), func() { m.Preview.Set(true) })
			})
		})
		ui.Column().Style(kit.Grow, s.Width(s.Fill), s.MinHeight(0), s.Radius(kit.Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
			viewport := ui.Column().Style(s.Overflow(s.ScrollBoth), kit.Grow, s.Width(s.Fill), s.MinHeight(0))
			size := viewport.Size()
			viewport.Children(func() {
				ui.Dynamic(func() { m.rows(size) })
			})
		})
	})
}

func (m *Model) rows(viewport ui.Reader[ui.Size]) {
	slots := m.Slots.Get()
	matched := m.Album.Get() != nil
	var columns []string
	width := float32(104)
	size := func(key string) float32 {
		switch key {
		case "filename":
			return 190
		case "title", "artist", "album", "album_artist":
			return 146
		}
		return 110
	}
	for _, key := range config.Columns {
		if m.Columns[key].Get() {
			columns = append(columns, key)
			width += size(key)
		}
	}
	ui.Column().Style(
		s.Width(func() float32 { return max(width, viewport.Get().Width) }),
		s.MinHeight(func() float32 { return viewport.Get().Height }),
	).Children(func() {
		checked := 0
		for _, slot := range slots {
			if slot.File.Checked {
				checked++
			}
		}
		state := ui.CheckOff
		if checked > 0 {
			state = ui.CheckMixed
			if checked == len(slots) {
				state = ui.CheckOn
			}
		}
		all := ui.NewSignal(state)
		cell := func(k string) s.Attr {
			return s.Of(s.Width(size(k)), s.PaddingX(6), s.Grow(1), s.NoShrink(true))
		}
		line := s.Of(s.Width(s.Fill), s.Height(42), s.NoShrink(true), s.Align(s.Center))
		ui.Row().Style(line, s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Box().Style(s.Width(32))
			kit.TriCheckbox(all, m.tr("all")).Disabled(len(slots) == 0).Style(s.Width(26)).OnChange(func() { m.Check(-1, all.Peek() == ui.CheckOn) })
			ui.Text(m.tr("index")).Style(kit.TextCaption, kit.ToneSecondary, s.Width(46))
			for _, k := range columns {
				active := func() bool { return m.SortKey.Get() == k }
				ui.ButtonBase().Label(m.tr(k)).Style(cell(k), s.Height(s.Fill), s.Cursor(s.CursorPointer),
					s.Justify(s.Start), s.Gap(5), kit.TextCaption, kit.TextStrong, kit.ToneSecondary,
					s.Hover(kit.TonePrimary), kit.ButtonMotion,
					s.When(active, kit.ToneAccent, s.Hover(kit.ToneAccent)),
				).OnClick(func() { m.Sort(k) }).Children(func() {
					ui.Text(m.tr(k))
					ui.Show(active, func() {
						ui.Icon(func() *ui.SVG {
							if m.Desc.Get() {
								return lucide.ArrowDown()
							}
							return lucide.ArrowUp()
						}).Style(s.Size(14))
					})
				})
			}
		})
		ui.Column().Style(kit.Grow, s.Width(s.Fill)).Children(func() {
			if len(slots) == 0 {
				kit.Empty(lucide.ListMusic(), m.tr("empty"), m.tr("dropHint"))
				return
			}
			for i, slot := range slots {
				f := slot.File
				selected := func() bool { return m.Selected.Get() == f.Path }
				ui.Row().Style(line,
					s.When(i > 0, s.BorderWidth(1, 0, 0, 0), s.BorderColor(kit.BorderSubtle)),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.When(selected, s.Background(kit.Tint), s.Hover(s.Background(kit.Tint))),
					s.When(!f.Checked, s.Opacity(0.5)),
				).OnClick(func() { m.Selected.Set(f.Path) }).
					OnDrop(func(from int, _ ui.Point) { m.Move(from, i) }).
					Children(func() {
						ui.Icon(lucide.GripVertical()).Style(s.Size(14), s.MarginX(9), kit.ToneSecondary).Tooltip(m.tr("move")).Drag(i)
						check := ui.NewSignal(f.Checked)
						kit.Checkbox(check, "").Label(f.Values["filename"]).Style(s.Width(26)).OnChange(func() { m.Check(i, check.Peek()) })
						n := strconv.Itoa(i + 1)
						if slot.Track == nil && matched {
							n = "--"
						}
						ui.Text(n).Style(s.Width(46), kit.TextCaption, kit.ToneSecondary)
						for _, k := range columns {
							value := f.Values[k]
							tip := value
							if k == "filename" {
								tip = f.Path
							}
							ui.Text(value).Style(cell(k), kit.TextEllipsis, s.When(k == "filename", kit.TextMedium)).Tooltip(tip)
						}
					})
			}
		})
	})
}
