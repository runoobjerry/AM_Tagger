package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui/lucide"
)

var modalKinds = []string{"settings", "fields", "template", "confirm", "write", "cover"}

func modalFor(item *ui.Signal[string], kinds []string, refuse func(kind string) bool, fn func(kind string, panel ui.Element)) {
	opens := make(map[string]*ui.Signal[bool], len(kinds))
	for _, k := range kinds {
		open := ui.NewSignal(item.Peek() == k)
		opens[k] = open
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && item.Peek() == k {
				if refuse != nil && refuse(k) {
					open.Set(true)
					return
				}
				item.Set("")
			}
		})
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(modalBackdrop)
			panel.Style(modalPanel)
			fn(k, panel)
		})
	}
	ui.Watch(item.Get, func(current, _ string) {
		for k, open := range opens {
			open.Set(k == current)
		}
	})
}

func (m *Model) modals(deny *ui.Signal[int]) {
	closeDialog := func() { m.Dialog.Set("") }
	refuse := func(kind string) bool {
		if kind == "write" && m.Writing.Peek() {
			deny.Set(deny.Peek() + 1)
			return true
		}
		return false
	}
	modalFor(m.Dialog, modalKinds, refuse, func(kind string, panel ui.Element) {
		switch kind {
		case "settings":
			panel.Style(s.Width(640), s.Padding(20), s.Gap(24))
			m.settings(closeDialog)
			return
		case "fields":
			ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
				sectionTitle(lucide.Tags(), m.tr("fields"))
				ui.Box().Style(grow)
				for _, option := range []string{"all", "none"} {
					ui.Button(m.tr(option)).Style(secondary).OnClick(func() {
						for _, v := range m.Fields {
							v.Set(option == "all")
						}
						m.save()
					})
				}
				tool(m.tr("close"), lucide.X(), closeDialog)
			})
			for pair := range 8 {
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					for _, k := range config.Fields[pair*2 : pair*2+2] {
						label := m.tr(k)
						if k == "track" || k == "disc" {
							label += " / " + m.tr(k+"_total")
						}
						checkbox(m.Fields[k], label).Style(grow, s.Basis(0)).OnChange(m.save)
					}
				})
			}
			ui.Divider().Style(s.Background(borderSubtle))
			ui.Row().Style(row, s.Width(s.Fill), s.Padding(10), s.Radius(9), s.Background(fillTertiary), s.When(m.Clear, s.Background(tint))).Children(func() {
				checkbox(m.Clear, m.tr("clear")).OnChange(m.save)
				ui.Show(m.Clear, func() { ui.Icon(lucide.TriangleAlert()).Style(s.Size(16), toneDanger) })
			})
			return
		case "template":
			ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
				sectionTitle(lucide.FilePenLine(), m.tr("template"))
				ui.Box().Style(grow)
				tool(m.tr("close"), lucide.X(), closeDialog)
			})
			preset := ui.NewSignal(m.Template.Peek())
			ui.Text(m.tr("preset")).Style(textCaption, toneSecondary)
			// Scope the font to both the trigger and its popup.
			ctx := ui.Current()
			ui.Themed(func() *ui.Theme {
				t := *ctx.Theme()
				t.Font = templateFamily()
				return &t
			}).Style(s.Width(s.Fill), s.Background(s.Transparent)).Children(func() {
				selectField(preset, media.Presets, nil).Style(s.Width(s.Fill)).OnChange(func() { m.Template.Set(preset.Peek()); m.save() })
			})
			ui.Text(m.tr("format")).Style(textCaption, toneSecondary)
			ui.TextInput(m.Template).OnChange(m.save).Style(textCode, field, s.Width(s.Fill))
			for r := range 3 {
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					for _, v := range media.Placeholders[3*r : 3*r+3] {
						ui.Button(v).Tooltip(m.tr(placeholderHint(v))).Style(filled, textCode, textCaption, s.Height(controlHeightSM), s.Radius(radiusSM), grow, s.Basis(0)).OnClick(func() { m.Template.Set(m.Template.Peek() + v); m.save() })
					}
				})
			}
			name := func() string {
				if file := m.Filename(true); file != "" {
					return file
				}
				return m.tr("waiting")
			}
			ui.Row().Style(row, s.Width(s.Fill), s.Padding(12), s.Radius(10), s.Background(tint)).Children(func() {
				ui.Icon(lucide.FileMusic()).Style(s.Size(17), toneAccent)
				ui.Text(name).Style(grow, textEllipsis).Tooltip(name)
			})
			return
		case "confirm":
			sectionTitle(lucide.Save(), func() string { return fmt.Sprintf("%s (%d)", m.tr("confirm"), m.Count()) })
			rename := m.toggleText(false)
			if m.Rename.Peek() {
				rename = m.Template.Peek()
			}
			lyrics := m.toggleText(false)
			if m.Download.Peek() {
				lyrics = m.tr(m.Format.Peek())
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12), s.Radius(10), s.Background(fillTertiary)).Children(func() {
				summary := func(key, value string) {
					ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
						ui.Text(m.tr(key)).Style(textCaption, toneSecondary)
						ui.Text(value).Style(grow, s.TextAlign(s.End), textEllipsis, s.When(key == "rename" && m.Rename.Peek(), textCode), s.When(key == "clear" && m.Clear.Peek(), toneDanger)).Tooltip(value)
					})
				}
				summary("rename", rename)
				summary("download", lyrics)
				summary("clear", m.toggleText(m.Clear.Peek()))
			})
			if issues := m.batch().Preflight(); len(issues) > 0 {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(120), toneDanger, s.Gap(6)).Children(func() {
					for _, issue := range issues {
						ui.Text(filepath.Base(issue.Source)+" · "+m.tr(reason(issue.Err))).Style(textEllipsis, s.Width(s.Fill)).Tooltip(issue.Source)
					}
				})
			}
			skip := ui.NewSignal(false)
			ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
				checkbox(skip, m.tr("skip"))
				ui.Box().Style(grow)
				ui.Button(m.tr("cancel")).Style(secondary).OnClick(closeDialog)
				ui.PrimaryButton(m.tr("confirm")).Style(primary).OnClick(func() { m.Confirm(skip.Peek()) })
			})
			return
		case "write":
			denyX := ui.NewAnimated(0, ui.Animation{})
			panel.Style(ui.LivePose(ui.AnimatedPose{X: denyX}))
			seen := deny.Peek()
			ui.Watch(deny.Get, func(n, _ int) {
				if n != seen {
					seen = n
					denyX.Play(modalDenyKeyframes)
				}
			})
			ui.Show(m.Writing, func() {
				sectionTitle(lucide.Save(), m.tr("writing"))
				ui.ProgressBar(func() float64 { p := m.Progress.Get(); return float64(p.Done) / float64(max(p.Total, 1)) }).Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(fillTertiary))
				ui.Text(func() string {
					p := m.Progress.Get()
					return fmt.Sprintf("%d / %d   %s → %s", p.Done, p.Total, filepath.Base(p.Source), p.Target)
				}).Style(s.Width(s.Fill))
				ui.Button(m.tr("cancel")).Style(secondary).OnClick(m.Cancel)
			}, func() {
				r := m.Report.Peek()
				if r == nil || r.Failed == 0 {
					return
				}
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					ui.Icon(lucide.CircleX()).Style(s.Size(18), toneDanger)
					ui.Text(m.tr("writeErrorTitle")).Style(textSubtitle)
				})
				ui.Text(m.tr("writeErrorDesc")).Style(textBody, tonePrimary, s.Width(s.Fill))
				ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.MaxHeight(240), s.Padding(12), s.Gap(8), s.Radius(10), s.Background(fillTertiary), s.BorderWidth(1), s.BorderColor(borderSubtle)).Children(func() {
					for _, item := range r.Items {
						if item.Err == nil {
							continue
						}
						detail := m.tr(reason(item.Err))
						if item.Published {
							detail = m.tr("published") + " " + item.Target + " · " + detail
						}
						ui.Row().Style(row, s.Gap(6), s.NoShrink(true)).Tooltip(item.Source).Children(func() {
							ui.Icon(lucide.CircleX()).Style(s.Size(15), s.NoShrink(true), toneDanger)
							ui.Text(fmt.Sprintf("[%s]", filepath.Base(item.Source))).Style(textBody, textMedium, tonePrimary, s.NoWrap(true), s.NoShrink(true))
							ui.Text(detail).Style(textBody, toneSecondary, s.NoWrap(true), s.NoShrink(true))
						})
					}
				})
				ui.PrimaryButton(m.tr("close")).Style(primary, s.AlignSelf(s.End)).OnClick(closeDialog)
			})
			return
		case "cover":
			if img := m.Cover.Peek(); img != nil {
				ui.Image(img).Style(s.Size(500), s.Radius(12))
			}
		}
		ui.PrimaryButton(m.tr("close")).Style(primary, s.AlignSelf(s.End)).OnClick(closeDialog)
	})
}

func reason(err error) string {
	switch {
	case errors.Is(err, media.ErrTemplate):
		return "invalidTemplate"
	case errors.Is(err, media.ErrPath):
		return "unsafe"
	case errors.Is(err, media.ErrConflict), errors.Is(err, os.ErrExist):
		return "conflict"
	case errors.Is(err, media.ErrChanged):
		return "changed"
	case errors.Is(err, os.ErrNotExist):
		return "missing"
	case errors.Is(err, os.ErrPermission):
		return "permission"
	default:
		return "io"
	}
}

func placeholderHint(v string) string {
	switch v {
	case "{title}":
		return "phTitle"
	case "{artist}":
		return "phArtist"
	case "{album}":
		return "phAlbum"
	case "{album_artist}":
		return "phAlbumArtist"
	case "{track}":
		return "phTrack"
	case "{track:02d}":
		return "phTrack02d"
	case "{track_total}":
		return "phTrackTotal"
	case "{disc}":
		return "phDisc"
	case "{disc_total}":
		return "phDiscTotal"
	default:
		return ""
	}
}
