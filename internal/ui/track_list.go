package ui

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

const (
	columnCheckID  = "_check"
	columnIndexID  = "_index"
	columnMinWidth = float32(60)
	tableRowHeight = float32(42)
)

func (m *Model) pick(dir bool) {
	opts := mygo.OpenDialogOptions{Multiple: true, Directory: dir}
	if !dir {
		opts.Filters = m.audioFileFilters()
	}
	paths, err := mygo.Dialog.Open(opts)
	if err != nil {
		m.Notice.Set(&Toast{Type: kit.ToastWarning, Key: "toast.scanError"})
		return
	}
	m.Import(paths)
}

func (m *Model) audioFileFilters() []mygo.FileFilter {
	formats := media.SupportedFormats()
	names := make([]string, 0, len(formats))
	allExts := make([]string, 0, len(formats))
	filters := make([]mygo.FileFilter, 1, 1+len(formats))
	for _, f := range formats {
		names = append(names, f.Name)
		allExts = append(allExts, f.Extensions...)
		filters = append(filters, mygo.FileFilter{
			Name:       m.trf("files.filterFormat", map[string]any{"format": f.Name}),
			Extensions: f.Extensions,
		})
	}
	filters[0] = mygo.FileFilter{
		Name:       m.trf("files.filterAudio", map[string]any{"formats": strings.Join(names, ", ")}),
		Extensions: allExts,
	}
	return filters
}

func (m *Model) table() {
	ui.Column().Style(kit.Card, kit.Grow, s.Height(s.Fill)).Children(func() {
		ui.Row().Style(kit.Row, s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("files.title")).Style(kit.TextTitle, s.NoShrink(true))
			ui.Row().Style(kit.Grow, s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Show(func() bool { return len(m.Files.Get()) > 0 }, func() {
					ui.Text(func() string {
						files := m.Files.Get()
						n := 0
						for _, f := range files {
							if f.Checked {
								n++
							}
						}
						return m.trf("files.selected", map[string]any{"selected": n, "total": len(files)})
					}).Style(kit.TextBody, kit.ToneSecondary, kit.TextEllipsis, s.MinWidth(0))
				})
			})
			ui.Row().Style(kit.Row, s.NoShrink(true)).Children(func() {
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
		})
		ui.Column().Style(kit.Grow, s.Width(s.Fill), s.MinHeight(0), s.Radius(kit.Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
			m.rows()
			ui.Show(func() bool { return len(m.Files.Get()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(32), s.Left(0), s.Right(0), s.Bottom(0)).Children(func() {
					kit.Empty(lucide.ListMusic(), m.tr("files.empty"), m.tr("files.dropHint"))
				})
			})
		})
	})
}

func defaultColumnWidth(key string) float32 {
	switch key {
	case config.ColumnFilename:
		return 220
	case config.FieldTitle:
		return 180
	case config.FieldAlbum:
		return 170
	case config.FieldArtist, config.FieldAlbumArtist:
		return 140
	case config.ColumnYear, config.FieldTrack, config.ColumnTrackTotal, config.FieldDisc, config.ColumnDiscTotal:
		return 92
	case config.ColumnFormat:
		return 78
	}
	return 110
}

func columnAlign(key string) s.Alignment {
	switch key {
	case config.ColumnYear, config.FieldTrack, config.ColumnTrackTotal, config.FieldDisc, config.ColumnDiscTotal:
		return s.End
	}
	return s.Start
}

//nolint:gocyclo,funlen // declarative MyGo Table binds frozen columns, custom header styling, selection, and native row reorder
func (m *Model) rows() {
	pathIndex := ui.NewMemoFunc(func() map[string]int {
		files := m.Files.Get()
		idx := make(map[string]int, len(files))
		for i, f := range files {
			idx[f.Path] = i
		}
		return idx
	}, nil)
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

	visibleCols := ui.NewMemo(func() string {
		var keys []string
		for _, k := range config.Columns {
			if m.Columns[k].Get() {
				keys = append(keys, k)
			}
		}
		return strings.Join(keys, ",")
	})

	ui.DynamicOn(visibleCols.Get, func(joined string) {
		cols := []ui.TableColumn{
			{ID: columnCheckID, Width: 40, Fixed: true, Frozen: true, Align: s.Center},
			{ID: columnIndexID, Width: 46, Fixed: true, Frozen: true},
		}
		if joined != "" {
			for k := range strings.SplitSeq(joined, ",") {
				cols = append(cols, ui.TableColumn{
					ID:       k,
					Width:    defaultColumnWidth(k),
					MinWidth: columnMinWidth,
					Frozen:   k == config.ColumnFilename,
					Align:    columnAlign(k),
				})
			}
		}

		tb := ui.Table(m.Files, func(f media.File) string { return f.Path }, cols, func(item media.File, col int) {
			path := item.Path
			id := cols[col].ID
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
			dim := s.When(func() bool { return !rowChecked.Get() }, s.Opacity(0.5))

			switch id {
			case columnCheckID:
				check := ui.NewSignal(item.Checked)
				ui.Watch(rowChecked.Get, func(v, _ bool) { check.Set(v) })
				kit.Checkbox(check, "").Label(item.Values[config.ColumnFilename]).Style(dim).OnChange(func() {
					m.CheckPath(path, check.Peek())
				})
			case columnIndexID:
				num := ui.NewMemo(func() string {
					i := rowIdx.Get()
					if i < 0 {
						return ""
					}
					if m.Album.Get() != nil {
						slots := m.Slots.Get()
						if i >= len(slots) || slots[i].Track == nil {
							return "--"
						}
						return strconv.Itoa(slots[i].TrackIndex)
					}
					return strconv.Itoa(i + 1)
				})
				ui.Text(num).Style(kit.TextCaption, kit.ToneSecondary, dim)
			default:
				val := ui.NewMemo(func() string {
					i := rowIdx.Get()
					files := m.Files.Get()
					if i < 0 || i >= len(files) {
						return ""
					}
					return files[i].Values[id]
				})
				el := ui.Text(val).Style(kit.Grow, kit.TextEllipsis, s.TextAlign(cols[col].Align), dim, s.When(id == config.ColumnFilename, kit.TextMedium))
				if id == config.ColumnFilename {
					el.Tooltip(path)
				} else {
					el.Tooltip(val)
				}
			}
		}).
			RowHeight(tableRowHeight).
			RowLabel(func(f media.File) string { return f.Values[config.ColumnFilename] }).
			Select(m.Selected).
			Columns(m.TableLayout).
			Reorder(m.MoveRows).
			Style(kit.Grow, s.Width(s.Fill), s.MinHeight(0))

		// Keep RowStyle after SelectionColor/SelectionTextColor so they don't overwrite the row border.
		tb.Rows.
			SelectionColor(kit.Tint).
			SelectionTextColor(s.Palette.Text).
			KeepAccent().
			RowStyle(s.Of(s.Radius(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(kit.BorderSubtle))).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods == 0 && (ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace) {
					return m.RemoveSelected()
				}
				return false
			})

		tb.HeaderCell(func(cell ui.Element, col int) {
			id := cols[col].ID
			switch id {
			case columnCheckID:
				cell.Style(s.Padding(0))
				// Position absolutely to bypass ui.Table's hidden empty title node and gap.
				ui.Row().Style(
					s.Position(s.Absolute), s.Insets(0),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					kit.TriCheckbox(all, m.tr("common.all")).Disabled(func() bool { return len(m.Files.Get()) == 0 }).OnChange(func() {
						m.Check(-1, all.Peek() == ui.CheckOn)
					})
				})
			case columnIndexID:
				cell.Label(m.tr("files.index"))
				ui.Row().Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(10), s.Right(10),
					s.Align(s.Center), kit.TextCaption, kit.ToneSecondary,
				).Children(func() {
					ui.Text(m.tr("files.index")).Style(kit.TextEllipsis, s.MinWidth(0))
				})
			default:
				active := func() bool { return m.SortKey.Get() == id }
				cell.Label(m.tr("field." + id)).Focusable().OnClick(func() { m.Sort(id) })
				ui.Effect(func() {
					dir := ui.SortNone
					if active() {
						if m.Desc.Get() {
							dir = ui.SortDescending
						} else {
							dir = ui.SortAscending
						}
					}
					cell.Sort(dir)
				})
				ui.Row().Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(10), s.Right(10),
					s.Align(s.Center), s.Justify(cols[col].Align), s.Gap(5), s.Cursor(s.CursorPointer),
					kit.TextCaption, kit.TextStrong, kit.ToneSecondary,
					s.Hover(kit.TonePrimary), kit.ButtonMotion,
					s.When(active, kit.ToneAccent, s.Hover(kit.ToneAccent)),
				).Children(func() {
					sortIcon := func() {
						ui.Show(active, func() {
							ui.Icon(func() *ui.SVG {
								if m.Desc.Get() {
									return lucide.ArrowDown()
								}
								return lucide.ArrowUp()
							}).Style(s.Size(14), s.NoShrink(true))
						})
					}
					if cols[col].Align == s.End {
						sortIcon()
					}
					ui.Text(m.tr("field."+id)).Style(kit.TextEllipsis, s.MinWidth(0))
					if cols[col].Align != s.End {
						sortIcon()
					}
				})
			}
		})
	})
}
