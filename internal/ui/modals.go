package ui

import (
	_ "embed"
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

//go:embed lucide/LICENSE
var lucideLicense string

//go:embed lucide/LICENSE-LobeHub
var lobeLicense string

func (m *Model) modals() {
	closeDialog := func() { m.Dialog.Set("") }
	ui.DialogFor(m.Dialog, func(kind string, panel ui.Element) {
		panel.Style(s.Width(550), s.Gap(14), s.Padding(16), s.Background(elevated), s.Radius(12), s.BorderWidth(0))
		switch kind {
		case "licenses":
			sectionTitle(lucide.Info(), m.tr("licenses"))
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(380), s.Gap(16)).Children(func() {
				if fontLicense != "" {
					ui.Text("Inter").Style(heading)
					ui.Text(fontLicense).Style(muted, s.Width(s.Fill))
				}
				ui.Text("Lobe MyGo · Lucide").Style(heading)
				ui.Text(lobeLicense+"\n"+lucideLicense).Style(muted, s.Width(s.Fill))
			})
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
			})
			for pair := range 8 {
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					for _, k := range config.Fields[pair*2 : pair*2+2] {
						label := m.tr(k)
						if k == "track" || k == "disc" {
							label += " / " + m.tr(k+"_total")
						}
						checkbox(m.Fields[k], label).Style(s.Width(242)).OnChange(m.save)
					}
				})
			}
			ui.Divider()
			ui.Row().Style(row, s.Width(s.Fill), s.Padding(10), s.Radius(9), s.Background(s.Palette.Background), s.When(m.Clear, s.Background(tint))).Children(func() {
				checkbox(m.Clear, m.tr("clear")).OnChange(m.save)
				ui.Show(m.Clear, func() { ui.Icon(lucide.TriangleAlert()).Style(s.Size(16), s.TextColor(s.Palette.Danger)) })
			})
		case "template":
			sectionTitle(lucide.FilePenLine(), m.tr("template"))
			preset := ui.NewSignal(m.Template.Peek())
			ui.Text(m.tr("preset")).Style(muted)
			// Scope the font to both the trigger and its popup.
			ctx := ui.Current()
			ui.Themed(func() *ui.Theme {
				t := *ctx.Theme()
				t.Font = templateFamily()
				return &t
			}).Style(s.Width(s.Fill), s.Background(s.Transparent)).Children(func() {
				selectField(preset, media.Presets, nil).Style(s.Width(s.Fill)).OnChange(func() { m.Template.Set(preset.Peek()); m.save() })
			})
			ui.Text(m.tr("format")).Style(muted)
			ui.TextInput(m.Template).OnChange(m.save).Style(templateFont, field, s.Width(s.Fill))
			for r := range 3 {
				ui.Row().Style(row).Children(func() {
					for _, v := range media.Placeholders[3*r : 3*r+3] {
						ui.Button(v).Style(filled, templateFont, s.FontSize(12), s.Width(155)).OnClick(func() { m.Template.Set(m.Template.Peek() + v); m.save() })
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
				ui.Icon(lucide.FileMusic()).Style(s.Size(17), s.TextColor(s.Palette.Accent))
				ui.Text(name).Style(grow, ellipsis).Tooltip(name)
			})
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
			ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12), s.Radius(10), s.Background(s.Palette.Background)).Children(func() {
				summary := func(key, value string) {
					ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
						ui.Text(m.tr(key)).Style(muted)
						ui.Text(value).Style(grow, s.TextAlign(s.End), ellipsis, s.When(key == "rename" && m.Rename.Peek(), templateFont), s.When(key == "clear" && m.Clear.Peek(), s.TextColor(s.Palette.Danger))).Tooltip(value)
					})
				}
				summary("rename", rename)
				summary("download", lyrics)
				summary("clear", m.toggleText(m.Clear.Peek()))
			})
			if issues := m.batch().Preflight(); len(issues) > 0 {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(120), s.TextColor(s.Palette.Danger), s.Gap(6)).Children(func() {
					for _, issue := range issues {
						ui.Text(filepath.Base(issue.Source)+" · "+m.tr(reason(issue.Err))).Style(ellipsis, s.Width(s.Fill)).Tooltip(issue.Source)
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
				if r == nil {
					return
				}
				sectionTitle(lucide.ListMusic(), m.tr("result"))
				ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
					for i, k := range []string{"success", "skipped", "failed"} {
						ui.Column().Style(card, grow, s.Basis(0), s.Gap(4), s.Background(s.Palette.Background), s.BorderWidth(0)).Children(func() {
							ui.Text(m.tr(k)).Style(muted)
							ui.Text(fmt.Sprint([]int{r.Success, r.Skipped, r.Failed}[i])).Style(heading, s.FontSize(23), s.When(i == 0, s.TextColor(s.Palette.Success)), s.When(i == 2 && r.Failed > 0, s.TextColor(s.Palette.Danger)))
						})
					}
				})
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(240), s.Gap(10)).Children(func() {
					for _, item := range r.Items {
						line := m.tr(item.Status) + " · " + filepath.Base(item.Source)
						if item.Err != nil {
							if item.Published {
								line += " · " + m.tr("published") + " " + item.Target
							}
							line += " · " + m.tr(reason(item.Err))
						}
						ui.Text(line).Style(s.Width(s.Fill)).Tooltip(item.Source)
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
