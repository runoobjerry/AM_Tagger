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
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

func (m *Model) modals() {
	kit.ModalHost(m.Dialog,
		kit.ModalSpec{
			Kind:    "settings",
			Width:   640,
			Padding: 20,
			Gap:     24,
			Body:    m.settings,
		},
		kit.ModalSpec{
			Kind: "fields",
			Body: m.fieldsModal,
		},
		kit.ModalSpec{
			Kind: "template",
			Body: m.templateModal,
		},
		kit.ModalSpec{
			Kind:    "lyrics",
			Width:   640,
			Padding: 20,
			Gap:     24,
			Body:    m.lyricsModal,
		},
		kit.ModalSpec{
			Kind: "confirm",
			Body: m.confirmModal,
		},
		kit.ModalSpec{
			Kind:     "write",
			CanClose: func() bool { return !m.Writing.Peek() },
			Body:     m.writeModal,
		},
		kit.ModalSpec{
			Kind: "cover",
			Body: m.coverModal,
		},
	)
}

func (m *Model) fieldsModal(closeDialog func()) {
	kit.ModalHeader(lucide.Tags(), m.tr("fields"), m.tr("close"), closeDialog, func() {
		for _, option := range []string{"all", "none"} {
			kit.SecondaryButton(m.tr(option), func() {
				for _, v := range m.Fields {
					v.Set(option == "all")
				}
				m.save()
			})
		}
	})
	for pair := range 8 {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			for _, k := range config.Fields[pair*2 : pair*2+2] {
				label := m.tr(k)
				if k == "track" || k == "disc" {
					label += " / " + m.tr(k+"_total")
				}
				kit.Checkbox(m.Fields[k], label).Style(kit.Grow, s.Basis(0)).OnChange(m.save)
			}
		})
	}
	ui.Divider().Style(s.Background(kit.BorderSubtle))
	ui.Row().Style(kit.Row, s.Width(s.Fill), s.Padding(10), s.Radius(9), s.Background(kit.FillTertiary), s.When(m.Clear, s.Background(kit.Tint))).Children(func() {
		kit.Checkbox(m.Clear, m.tr("clear")).OnChange(m.save)
		ui.Show(m.Clear, func() { ui.Icon(lucide.TriangleAlert()).Style(s.Size(16), kit.ToneDanger) })
	})
}

func (m *Model) templateModal(closeDialog func()) {
	kit.ModalHeader(lucide.FilePenLine(), m.tr("template"), m.tr("close"), closeDialog, nil)
	preset := ui.NewSignal(m.Template.Peek())
	ui.Text(m.tr("preset")).Style(kit.TextCaption, kit.ToneSecondary)
	// Scope the font to both the trigger and its popup.
	kit.WithMonospace(func() {
		kit.Select(preset, media.Presets, nil).Style(s.Width(s.Fill)).OnChange(func() { m.Template.Set(preset.Peek()); m.save() })
	})
	ui.Text(m.tr("format")).Style(kit.TextCaption, kit.ToneSecondary)
	kit.Input(m.Template, kit.InputProps{
		Monospace: true,
		OnChange:  m.save,
	}).Style(s.Width(s.Fill))
	for r := range 3 {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			for _, v := range media.Placeholders[3*r : 3*r+3] {
				kit.FilledButton(v, func() { m.Template.Set(m.Template.Peek() + v); m.save() }).
					Tooltip(m.tr(placeholderHint(v))).
					Style(kit.TextCode, kit.TextCaption, s.Height(kit.ControlHeightSM), s.Radius(kit.RadiusSM), kit.Grow, s.Basis(0))
			}
		})
	}
	name := func() string {
		if file := m.Filename(true); file != "" {
			return file
		}
		return m.tr("waiting")
	}
	ui.Row().Style(kit.Row, s.Width(s.Fill), s.Padding(12), s.Radius(10), s.Background(kit.Tint)).Children(func() {
		ui.Icon(lucide.FileMusic()).Style(s.Size(17), kit.ToneAccent)
		ui.Text(name).Style(kit.Grow, kit.TextEllipsis).Tooltip(name)
	})
}

var lyricsLocales = []string{"", "zh-Hans-CN", "zh-Hant-TW", "en-US", "ja-JP", "ko-KR", "fr-FR", "de-DE", "es-ES", "it-IT", "pt-BR"}

func (m *Model) lyricsModal(closeDialog func()) {
	kit.ModalHeader(lucide.ListMusic(), m.tr("lyricsSettings"), m.tr("close"), closeDialog, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(520), s.Gap(24)).Children(func() {
		kit.FormSection(lucide.FileMusic(), m.tr("lyricsExportSection"), func() {
			kit.FormRow(m.tr("lyricsFormat"), m.tr("lyricsFormatDesc"), func() {
				kit.Select(m.Format, []string{"lrc", "ttml"}, m.tr).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyricsSync"), m.tr("lyricsSyncDesc"), func() {
				kit.Segmented(m.LyricsSyllable, false, []bool{true, false}, func(v bool) string {
					if v {
						return m.tr("lyricsSyllable")
					}
					return m.tr("lyricsLine")
				}).OnChange(m.save)
			})
		})
		kit.FormSection(lucide.Languages(), m.tr("lyricsLocalizationSection"), func() {
			kit.FormRow(m.tr("lyricsLocale"), m.tr("lyricsLocaleDesc"), func() {
				kit.Select(m.LyricsLocale, lyricsLocales, func(v string) string {
					if v == "" {
						return m.tr("followLocale")
					}
					return v
				}).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyricsExtra"), m.tr("lyricsExtraDesc"), func() {
				kit.Select(m.LyricsExtra, []string{"none", "translation", "transliteration", "both"}, func(v string) string {
					switch v {
					case "translation":
						return m.tr("lyricsExtraTranslation")
					case "transliteration":
						return m.tr("lyricsExtraTransliteration")
					case "both":
						return m.tr("lyricsExtraBoth")
					default:
						return m.tr("lyricsExtraNone")
					}
				}).Style(s.Width(180)).OnChange(m.save)
			})
			kit.FormRow(m.tr("lyricsReplace"), m.tr("lyricsReplaceDesc"), func() {
				kit.Segmented(m.LyricsReplace, false, []bool{true, false}, m.toggleText).OnChange(m.save)
			})
		})
	})
}

func (m *Model) confirmModal(closeDialog func()) {
	kit.SectionTitle(lucide.Save(), func() string { return fmt.Sprintf("%s (%d)", m.tr("confirm"), m.Count()) })
	rename := m.toggleText(false)
	if m.Rename.Peek() {
		rename = m.Template.Peek()
	}
	lyrics := m.toggleText(false)
	if m.Download.Peek() {
		lyrics = m.tr(m.Format.Peek())
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(14), s.Gap(12), s.Radius(10), s.Background(kit.FillTertiary)).Children(func() {
		summary := func(key, value string) {
			ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
				ui.Text(m.tr(key)).Style(kit.TextCaption, kit.ToneSecondary)
				ui.Text(value).Style(kit.Grow, s.TextAlign(s.End), kit.TextEllipsis, s.When(key == "rename" && m.Rename.Peek(), kit.TextCode), s.When(key == "clear" && m.Clear.Peek(), kit.ToneDanger)).Tooltip(value)
			})
		}
		summary("rename", rename)
		summary("download", lyrics)
		summary("clear", m.toggleText(m.Clear.Peek()))
	})
	if issues := m.batch().Preflight(); len(issues) > 0 {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(120), kit.ToneDanger, s.Gap(6)).Children(func() {
			for _, issue := range issues {
				ui.Text(filepath.Base(issue.Source)+" · "+m.tr(reason(issue.Err))).Style(kit.TextEllipsis, s.Width(s.Fill)).Tooltip(issue.Source)
			}
		})
	}
	skip := ui.NewSignal(false)
	ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
		kit.Checkbox(skip, m.tr("skip"))
		ui.Box().Style(kit.Grow)
		kit.SecondaryButton(m.tr("cancel"), closeDialog)
		kit.PrimaryButton(m.tr("confirm"), func() { m.Confirm(skip.Peek()) })
	})
}

func (m *Model) writeModal(closeDialog func()) {
	ui.Show(m.Writing, func() {
		kit.SectionTitle(lucide.Save(), m.tr("writing"))
		ui.ProgressBar(func() float64 { p := m.Progress.Get(); return float64(p.Done) / float64(max(p.Total, 1)) }).Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(kit.FillTertiary))
		ui.Text(func() string {
			p := m.Progress.Get()
			return fmt.Sprintf("%d / %d   %s → %s", p.Done, p.Total, filepath.Base(p.Source), p.Target)
		}).Style(s.Width(s.Fill))
		kit.SecondaryButton(m.tr("cancel"), m.Cancel)
	}, func() {
		r := m.Report.Peek()
		if r == nil || r.Failed == 0 {
			return
		}
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			ui.Icon(lucide.CircleX()).Style(s.Size(18), kit.ToneDanger)
			ui.Text(m.tr("writeErrorTitle")).Style(kit.TextSubtitle)
		})
		ui.Text(m.tr("writeErrorDesc")).Style(kit.TextBody, kit.TonePrimary, s.Width(s.Fill))
		ui.ScrollView().Style(s.Overflow(s.ScrollBoth), s.Width(s.Fill), s.MaxHeight(240), s.Padding(12), s.Gap(8), s.Radius(10), s.Background(kit.FillTertiary), s.BorderWidth(1), s.BorderColor(kit.BorderSubtle)).Children(func() {
			for _, item := range r.Items {
				if item.Err == nil {
					continue
				}
				detail := m.tr(reason(item.Err))
				if item.Published {
					detail = m.tr("published") + " " + item.Target + " · " + detail
				}
				ui.Row().Style(kit.Row, s.Gap(6), s.NoShrink(true)).Tooltip(item.Source).Children(func() {
					ui.Icon(lucide.CircleX()).Style(s.Size(15), s.NoShrink(true), kit.ToneDanger)
					ui.Text(fmt.Sprintf("[%s]", filepath.Base(item.Source))).Style(kit.TextBody, kit.TextMedium, kit.TonePrimary, s.NoWrap(true), s.NoShrink(true))
					ui.Text(detail).Style(kit.TextBody, kit.ToneSecondary, s.NoWrap(true), s.NoShrink(true))
				})
			}
		})
		kit.PrimaryButton(m.tr("close"), closeDialog).Style(s.AlignSelf(s.End))
	})
}

func (m *Model) coverModal(closeDialog func()) {
	if img := m.Cover.Peek(); img != nil {
		ui.Image(img).Style(s.Size(500), s.Radius(kit.RadiusLG))
	}
	kit.PrimaryButton(m.tr("close"), closeDialog).Style(s.AlignSelf(s.End))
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
