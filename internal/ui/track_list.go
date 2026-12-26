package ui

import (
	"fmt"
	"slices"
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
		m.Notice.Set(&Toast{Key: "toast.scanError"})
		return
	}
	m.Import(paths)
}

func (m *Model) table() {
	ui.Column().Style(kit.Card, kit.Grow, s.Height(s.Fill)).Children(func() {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("files.title")).Style(kit.TextTitle)
			ui.Text(func() string {
				n := 0
				for _, f := range m.Files.Get() {
					if f.Checked {
						n++
					}
				}
				return fmt.Sprintf("%s %d / %d", m.tr("files.selected"), n, len(m.Files.Get()))
			}).Style(kit.TextCaption, kit.ToneSecondary, kit.Grow)
			importDisabled := func() bool { return m.Importing.Get() || m.Writing.Get() }
			kit.ButtonGroup(false,
				kit.GroupItem(m.tr("files.importFiles"), lucide.Files(), func() { m.pick(false) }).Disabled(importDisabled),
				kit.GroupItem(m.tr("files.importFolder"), lucide.FolderOpen(), func() { m.pick(true) }).Disabled(importDisabled),
			)
			kit.IconButton(m.tr("files.clear"), lucide.Trash2(), m.ClearFiles).Disabled(func() bool {
				return len(m.Files.Get()) == 0 || m.Importing.Get() || m.Writing.Get()
			})
			kit.Popover(func(open func()) ui.Element {
				return kit.IconButton(m.tr("files.columns"), lucide.Columns3(), open)
			}, func() {
				for _, k := range config.Columns {
					kit.Checkbox(m.Columns[k], m.tr("field."+k)).OnChange(m.save)
				}
			})
			ui.Show(func() bool { return !m.Preview.Get() }, func() {
				kit.IconButton(m.tr("files.openPreview"), lucide.PanelRightOpen(), func() { m.Preview.Set(true) })
			})
		})
		ui.Column().Style(kit.Grow, s.Width(s.Fill), s.MinHeight(0), s.Radius(kit.Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
			ui.Column().Style(s.Overflow(s.ScrollBoth), kit.Grow, s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				m.rows()
			})
			ui.Show(func() bool { return len(m.Files.Get()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(42), s.Left(0), s.Right(0), s.Bottom(0)).Children(func() {
					kit.Empty(lucide.ListMusic(), m.tr("files.empty"), m.tr("files.dropHint"))
				})
			})
		})
	})
}

var (
	trackLine       = s.Of(s.Width(s.Fill), s.Height(42), s.NoShrink(true), s.Align(s.Center))
	trackCellWide   = s.Of(s.Width(190), s.PaddingX(6), s.Grow(1), s.NoShrink(true))
	trackCellMedium = s.Of(s.Width(146), s.PaddingX(6), s.Grow(1), s.NoShrink(true))
	trackCellNarrow = s.Of(s.Width(110), s.PaddingX(6), s.Grow(1), s.NoShrink(true))
)

func columnWidth(key string) float32 {
	switch key {
	case config.ColumnFilename:
		return 190
	case config.FieldTitle, config.FieldArtist, config.FieldAlbum, config.FieldAlbumArtist:
		return 146
	}
	return 110
}

func columnCellStyle(key string) s.Attr {
	switch key {
	case config.ColumnFilename:
		return trackCellWide
	case config.FieldTitle, config.FieldArtist, config.FieldAlbum, config.FieldAlbumArtist:
		return trackCellMedium
	}
	return trackCellNarrow
}

//nolint:gocyclo,funlen // declarative MyGo list view binds row selection, columns, and drag reorder in a single mount
func (m *Model) rows() {
	paths := ui.NewMemoFunc(func() []string {
		files := m.Files.Get()
		out := make([]string, len(files))
		for i, f := range files {
			out[i] = f.Path
		}
		return out
	}, slices.Equal)
	pathIndex := ui.NewMemoFunc(func() map[string]int {
		ps := paths.Get()
		idx := make(map[string]int, len(ps))
		for i, p := range ps {
			idx[p] = i
		}
		return idx
	}, nil)
	selected := ui.NewSelector(m.Selected)
	allState := ui.NewMemo(func() ui.CheckState {
		files := m.Files.Get()
		checked := 0
		for _, f := range files {
			if f.Checked {
				checked++
			}
		}
		if checked == 0 {
			return ui.CheckOff
		}
		if checked == len(files) {
			return ui.CheckOn
		}
		return ui.CheckMixed
	})
	all := ui.NewSignal(ui.CheckOff)
	ui.Watch(allState.Get, func(v, _ ui.CheckState) { all.Set(v) })

	totalWidth := ui.NewMemo(func() float32 {
		w := float32(104)
		for _, key := range config.Columns {
			if m.Columns[key].Get() {
				w += columnWidth(key)
			}
		}
		return w
	})

	ui.Column().Style(
		s.Width(s.Fill),
		s.MinWidth(totalWidth.Get),
		s.MinHeight(s.Fill),
	).Children(func() {
		ui.Row().Style(trackLine, s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Box().Style(s.Width(32))
			kit.TriCheckbox(all, m.tr("common.all")).Disabled(func() bool { return len(paths.Get()) == 0 }).Style(s.Width(26)).OnChange(func() {
				m.Check(-1, all.Peek() == ui.CheckOn)
			})
			ui.Text(m.tr("files.index")).Style(kit.TextCaption, kit.ToneSecondary, s.Width(46))
			for _, k := range config.Columns {
				ui.Show(m.Columns[k], func() {
					active := func() bool { return m.SortKey.Get() == k }
					ui.ButtonBase().Label(m.tr("field."+k)).Style(columnCellStyle(k), s.Height(s.Fill), s.Cursor(s.CursorPointer),
						s.Justify(s.Start), s.Gap(5), kit.TextCaption, kit.TextStrong, kit.ToneSecondary,
						s.Hover(kit.TonePrimary), kit.ButtonMotion,
						s.When(active, kit.ToneAccent, s.Hover(kit.ToneAccent)),
					).OnClick(func() { m.Sort(k) }).Children(func() {
						ui.Text(m.tr("field." + k))
						ui.Show(active, func() {
							ui.Icon(func() *ui.SVG {
								if m.Desc.Get() {
									return lucide.ArrowDown()
								}
								return lucide.ArrowUp()
							}).Style(s.Size(14))
						})
					})
				})
			}
		})
		ui.Column().Style(kit.Grow, s.Width(s.Fill)).Children(func() {
			ui.For(paths, func(p string) string { return p }, func(path string) {
				rowIdx := ui.NewMemo(func() int {
					if i, ok := pathIndex.Get()[path]; ok {
						return i
					}
					return -1
				})
				rowChecked := ui.NewMemo(func() bool {
					i := rowIdx.Get()
					files := m.Files.Get()
					if i < 0 || i >= len(files) {
						return false
					}
					return files[i].Checked
				})
				rowNum := ui.NewMemo(func() string {
					i := rowIdx.Get()
					if i < 0 {
						return ""
					}
					if m.Album.Get() != nil {
						slots := m.Slots.Get()
						if i >= len(slots) || slots[i].Track == nil {
							return "--"
						}
					}
					return strconv.Itoa(i + 1)
				})
				filename := ui.NewMemo(func() string {
					i := rowIdx.Get()
					files := m.Files.Get()
					if i < 0 || i >= len(files) {
						return ""
					}
					return files[i].Values[config.ColumnFilename]
				})
				check := ui.NewSignal(false)
				ui.Watch(rowChecked.Get, func(v, _ bool) { check.Set(v) })

				ui.Row().Style(trackLine,
					s.When(func() bool { return rowIdx.Get() > 0 }, s.BorderWidth(1, 0, 0, 0), s.BorderColor(kit.BorderSubtle)),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
					s.When(func() bool { return selected.Is(path) }, s.Background(kit.Tint), s.Hover(s.Background(kit.Tint))),
					s.When(func() bool { return !rowChecked.Get() }, s.Opacity(0.5)),
				).OnClick(func() { m.Selected.Set(path) }).
					OnDrop(func(from string, _ ui.Point) { m.MovePath(from, path) }).
					Children(func() {
						ui.Icon(lucide.GripVertical()).Style(s.Size(14), s.MarginX(9), kit.ToneSecondary).Tooltip(m.tr("files.move")).Drag(path)
						kit.Checkbox(check, "").Label(filename).Style(s.Width(26)).OnChange(func() { m.CheckPath(path, check.Peek()) })
						ui.Text(rowNum).Style(s.Width(46), kit.TextCaption, kit.ToneSecondary)
						for _, k := range config.Columns {
							ui.Show(m.Columns[k], func() {
								val := filename
								if k != config.ColumnFilename {
									val = ui.NewMemo(func() string {
										i := rowIdx.Get()
										files := m.Files.Get()
										if i < 0 || i >= len(files) {
											return ""
										}
										return files[i].Values[k]
									})
								}
								el := ui.Text(val).Style(columnCellStyle(k), kit.TextEllipsis, s.When(k == config.ColumnFilename, kit.TextMedium))
								if k == config.ColumnFilename {
									el.Tooltip(path)
								} else {
									el.Tooltip(val)
								}
							})
						}
					})
			})
		})
	})
}
