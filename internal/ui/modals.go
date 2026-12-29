package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/config"
	"am-tagger/internal/media"
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

func (m *Model) modals() {
	kit.ModalHost(m.Dialog,
		kit.ModalSpec{
			Kind:    dialogSettings,
			Width:   640,
			Padding: 20,
			Gap:     24,
			Body:    m.settings,
		},
		kit.ModalSpec{
			Kind:    dialogFields,
			Width:   640,
			Padding: 20,
			Gap:     24,
			Body:    m.fieldsModal,
		},
		kit.ModalSpec{
			Kind: dialogTemplate,
			Body: m.templateModal,
		},
		kit.ModalSpec{
			Kind:    dialogLyrics,
			Width:   640,
			Padding: 20,
			Gap:     24,
			Body:    m.lyricsModal,
		},
		kit.ModalSpec{
			Kind: dialogConfirm,
			Body: m.confirmModal,
		},
		kit.ModalSpec{
			Kind:     dialogWrite,
			CanClose: func() bool { return !m.Writing.Peek() },
			Body:     m.writeModal,
		},
		kit.ModalSpec{
			Kind: dialogCover,
			Body: m.coverModal,
		},
	)
}

func (m *Model) fieldsModal(closeDialog func()) {
	kit.ModalHeader(lucide.Tags(), m.tr("fields.title"), m.tr("common.close"), closeDialog, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		kit.FormSectionActions(lucide.Tags(), m.tr("fields.fieldsSection"), func() {
			for _, option := range []string{"all", "none"} {
				kit.SecondaryButton(m.tr("common."+option), func() {
					for _, v := range m.Fields {
						v.Set(option == "all")
					}
					m.save()
				})
			}
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				for row := range slices.Chunk(config.Fields, 3) {
					ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
						for _, k := range row {
							label := m.tr("field." + k)
							if k == config.FieldTrack || k == config.FieldDisc {
								label += " / " + m.tr("field."+k+"_total")
							}
							kit.Checkbox(m.Fields[k], label).Style(kit.Grow, s.Basis(0)).OnChange(m.save)
						}
						for range 3 - len(row) {
							ui.Box().Style(kit.Grow, s.Basis(0))
						}
					})
				}
			})
		})
		kit.FormSection(lucide.SlidersHorizontal(), m.tr("fields.optionsSection"), func() {
			kit.FormRow(m.tr("fields.m4aSingleValue"), m.tr("fields.m4aSingleValueDesc"), func() {
				kit.Switch(m.M4ASingleValue, m.tr("fields.m4aSingleValue")).OnChange(m.save)
			})
			kit.FormRow(m.tr("fields.clear"), m.tr("fields.clearDesc"), func() {
				ui.Row().Style(kit.Row, s.Gap(8)).Children(func() {
					ui.Show(m.Clear, func() { ui.Icon(lucide.TriangleAlert()).Style(s.Size(16), kit.ToneDanger) })
					kit.Switch(m.Clear, m.tr("fields.clear")).OnChange(m.save)
				})
			})
		})
	})
}

func (m *Model) templateModal(closeDialog func()) {
	kit.ModalHeader(lucide.FilePenLine(), m.tr("template.title"), m.tr("common.close"), closeDialog, nil)
	ui.Text(m.tr("template.preset")).Style(kit.TextCaption, kit.ToneSecondary)
	// Scope the font to both the trigger and its popup.
	kit.WithMonospace(func() {
		kit.Select(m.Template, media.Presets, nil).Style(s.Width(s.Fill)).OnChange(m.save)
	})
	ui.Text(m.tr("template.format")).Style(kit.TextCaption, kit.ToneSecondary)
	kit.Input(m.Template, kit.InputProps{
		Monospace: true,
		OnChange:  m.save,
	}).Style(s.Width(s.Fill))
	for row := range slices.Chunk(media.Placeholders, 3) {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			for _, v := range row {
				btn := kit.FilledButton(v, func() { m.Template.Set(m.Template.Peek() + v); m.save() }).
					Style(kit.TextCode, kit.TextCaption, s.Height(kit.ControlHeightSM), s.Radius(kit.RadiusSM), kit.Grow, s.Basis(0))
				if hint := placeholderHint(v); hint != "" {
					btn.Tooltip(m.tr(hint))
				}
			}
		})
	}
	name := func() string {
		if file := m.Filename(true); file != "" {
			return file
		}
		return m.tr("preview.waiting")
	}
	ui.Row().Style(kit.Row, s.Width(s.Fill), s.Padding(12), s.Radius(kit.Radius), s.Background(kit.Tint)).Children(func() {
		ui.Icon(lucide.FileMusic()).Style(s.Size(17), kit.ToneAccent)
		ui.Text(name).Style(kit.Grow, kit.TextEllipsis).Tooltip(name)
	})
}

var lyricsLocales = append([]string{""}, catalogLocales...)

func (m *Model) lyricsModal(closeDialog func()) {
	kit.ModalHeader(lucide.ListMusic(), m.tr("lyrics.title"), m.tr("common.close"), closeDialog, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		kit.FormSection(lucide.FileMusic(), m.tr("lyrics.exportSection"), func() {
			kit.FormRow(m.tr("lyrics.format"), m.tr("lyrics.formatDesc"), func() {
				kit.Select(m.Format, config.LyricsFormats, func(v string) string {
					return m.tr("lyrics.format." + v)
				}).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyrics.sync"), m.tr("lyrics.syncDesc"), func() {
				kit.Segmented(m.LyricsSyllable, false, []bool{true, false}, func(v bool) string {
					if v {
						return m.tr("lyrics.sync.syllable")
					}
					return m.tr("lyrics.sync.line")
				}).OnChange(m.save)
			})
		})
		kit.FormSection(lucide.Languages(), m.tr("lyrics.localizationSection"), func() {
			kit.FormRow(m.tr("lyrics.locale"), m.tr("lyrics.localeDesc"), func() {
				kit.Select(m.LyricsLocale, lyricsLocales, func(v string) string {
					if v == "" {
						return m.tr("lyrics.locale.follow")
					}
					return catalogLocaleLabel(v)
				}).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyrics.extra"), m.tr("lyrics.extraDesc"), func() {
				kit.Select(m.LyricsExtra, config.LyricsExtras, func(v string) string {
					return m.tr("lyrics.extra." + v)
				}).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyrics.replace"), m.tr("lyrics.replaceDesc"), func() {
				kit.Switch(m.LyricsReplace, m.tr("lyrics.replace")).OnChange(m.save)
			})
		})
	})
}

func (m *Model) confirmModal(closeDialog func()) {
	kit.SectionTitle(lucide.Save(), func() string { return fmt.Sprintf("%s (%d)", m.tr("write.confirmTitle"), m.Count()) })
	matchMode := m.tr("write.matchMode.order")
	if m.MatchByTrack.Peek() {
		matchMode = m.tr("write.matchMode.track")
	}
	rename := m.toggleText(false)
	if m.Rename.Peek() {
		rename = m.Template.Peek()
	}
	lyrics := m.toggleText(false)
	if m.Download.Peek() {
		lyrics = m.tr("lyrics.format." + m.Format.Peek())
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12), s.Radius(kit.Radius), s.Background(kit.FillTertiary)).Children(func() {
		summary := func(key, value string) {
			ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
				ui.Text(m.tr(key)).Style(kit.TextCaption, kit.ToneSecondary)
				ui.Text(value).Style(kit.Grow, s.TextAlign(s.End), kit.TextEllipsis, s.When(key == "toolbar.rename" && m.Rename.Peek(), kit.TextCode), s.When(key == "fields.clear" && m.Clear.Peek(), kit.ToneDanger)).Tooltip(value)
			})
		}
		summary("write.matchMode", matchMode)
		summary("toolbar.rename", rename)
		summary("toolbar.download", lyrics)
		summary("fields.clear", m.toggleText(m.Clear.Peek()))
	})
	ui.Show(func() bool { return len(m.PreflightIssues.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(120), kit.ToneDanger, s.Gap(6)).Children(func() {
			for _, issue := range m.PreflightIssues.Peek() {
				ui.Text(filepath.Base(issue.Source)+" · "+m.tr(reason(issue.Err))).Style(kit.TextEllipsis, s.Width(s.Fill)).Tooltip(issue.Source)
			}
		})
	})
	skip := ui.NewSignal(false)
	ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
		kit.Checkbox(skip, m.tr("write.skip"))
		ui.Box().Style(kit.Grow)
		kit.SecondaryButton(m.tr("common.cancel"), closeDialog)
		kit.PrimaryButton(m.tr("write.confirm"), func() { m.Confirm(skip.Peek()) })
	})
}

func (m *Model) writeModal(closeDialog func()) {
	ui.Show(m.Writing, func() {
		kit.SectionTitle(lucide.Save(), func() string {
			if m.FetchingCover.Get() {
				return m.tr("write.fetchingCover")
			}
			return m.tr("write.writing")
		})
		progress := ui.AnimateTo(func() float32 {
			p := m.Progress.Get()
			return float32(p.Done) / float32(max(p.Total, 1))
		}, ui.Animation{Duration: 220 * time.Millisecond, Ease: kit.SoftEase})
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.ProgressBar(func() float64 { return float64(progress.Get()) }).Style(kit.Grow, s.Height(4), s.Radius(2), s.Background(kit.FillTertiary))
			ui.Text(func() string {
				p := m.Progress.Get()
				return fmt.Sprintf("%d / %d", p.Done, p.Total)
			}).Style(kit.TextCaption, kit.ToneSecondary, s.NoWrap(true), s.NoShrink(true))
		})
		ui.Text(func() string {
			p := m.Progress.Get()
			if p.Source == "" {
				return ""
			}
			return fmt.Sprintf("%s → %s", filepath.Base(p.Source), p.Target)
		}).Style(s.Width(s.Fill), kit.TextEllipsis)
		kit.SecondaryButton(m.tr("common.cancel"), m.Cancel)
	}, func() {
		r := m.Report.Peek()
		if r == nil || r.Failed == 0 {
			return
		}
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.Icon(lucide.CircleX()).Style(s.Size(18), kit.ToneDanger)
			ui.Text(m.tr("write.errorTitle")).Style(kit.TextSubtitle)
		})
		ui.Text(m.tr("write.errorDesc")).Style(kit.TextBody, kit.TonePrimary, s.Width(s.Fill))
		ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.MaxHeight(240), s.Padding(12), s.Gap(8), s.Radius(kit.Radius), s.Background(kit.FillTertiary), s.BorderWidth(1), s.BorderColor(kit.BorderSubtle)).Children(func() {
			for _, item := range r.Items {
				if item.Err == nil {
					continue
				}
				detail := m.tr(reason(item.Err))
				if item.Published {
					detail = m.tr("write.published") + " " + item.Target + " · " + detail
				}
				ui.Row().Style(kit.Row, s.Gap(6), s.NoShrink(true)).Tooltip(item.Source).Children(func() {
					ui.Icon(lucide.CircleX()).Style(s.Size(15), s.NoShrink(true), kit.ToneDanger)
					ui.Text(fmt.Sprintf("[%s]", filepath.Base(item.Source))).Style(kit.TextBody, kit.TextMedium, kit.TonePrimary, s.NoWrap(true), s.NoShrink(true))
					ui.Text(detail).Style(kit.TextBody, kit.ToneSecondary, s.NoWrap(true), s.NoShrink(true))
				})
			}
		})
		kit.PrimaryButton(m.tr("common.close"), closeDialog).Style(s.AlignSelf(s.End))
	})
}

func (m *Model) coverModal(closeDialog func()) {
	if img := m.Cover.Peek(); img != nil {
		ui.Image(img).Style(s.Size(500), s.Radius(kit.RadiusLG))
	}
	kit.PrimaryButton(m.tr("common.close"), closeDialog).Style(s.AlignSelf(s.End))
}

func (m *Model) toggleText(value bool) string {
	if value {
		return m.tr("common.on")
	}
	return m.tr("common.off")
}

func reason(err error) string {
	switch {
	case errors.Is(err, media.ErrTemplate):
		return "error.invalidTemplate"
	case errors.Is(err, media.ErrFormat):
		return "error.invalidFormat"
	case errors.Is(err, media.ErrPath):
		return "error.unsafe"
	case errors.Is(err, media.ErrConflict), errors.Is(err, os.ErrExist):
		return "error.conflict"
	case errors.Is(err, media.ErrChanged):
		return "error.changed"
	case errors.Is(err, os.ErrNotExist):
		return "error.missing"
	case errors.Is(err, os.ErrPermission):
		return "error.permission"
	default:
		return "error.io"
	}
}

func placeholderHint(v string) string {
	switch v {
	case "{title}":
		return "template.ph.title"
	case "{artist}":
		return "template.ph.artist"
	case "{album}":
		return "template.ph.album"
	case "{album_artist}":
		return "template.ph.album_artist"
	case "{track}":
		return "template.ph.track"
	case "{track:02d}":
		return "template.ph.track_02d"
	case "{track_total}":
		return "template.ph.track_total"
	case "{disc}":
		return "template.ph.disc"
	case "{disc_total}":
		return "template.ph.disc_total"
	default:
		return ""
	}
}
