package ui

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

//go:embed i18n/*.json
var messages embed.FS
var catalog = func() *i18n.Catalog {
	dir, err := fs.Sub(messages, "i18n")
	if err != nil {
		panic(err)
	}
	c, err := i18n.NewCatalog(dir, "zh-CN")
	if err != nil {
		panic(err)
	}
	return c
}()

func (m *Model) tr(key string) string { return catalog.Format(m.Language.Peek(), key, nil) }
func (m *Model) trf(key string, args map[string]any) string {
	return catalog.Format(m.Language.Peek(), key, args)
}

func (m *Model) View() {
	ctx := ui.Current()
	light, dark := appTheme(false), appTheme(true)
	ui.Watch(m.Theme.Get, func(v, _ string) {
		src := mygo.ThemeSystem
		switch v {
		case "dark":
			ctx.SetTheme(dark)
			src = mygo.ThemeDark
		case "light":
			ctx.SetTheme(light)
			src = mygo.ThemeLight
		default:
			ctx.SetThemes(light, dark)
		}
		if mygo.App.IsReady() {
			mygo.Theme.SetSource(src)
		}
	})
	m.feedback(ctx)
	deny := ui.NewSignal(0)
	ui.Watch(m.Dialog.Get, func(current, last string) {
		if current == "" && last == "write" && m.Writing.Peek() {
			m.Dialog.Set("write")
			deny.Set(deny.Peek() + 1)
		}
		if (last == "settings") != (current == "settings") {
			m.Storefront.Set("-")
		}
	})
	ui.DynamicOn(m.Language.Get, func(string) {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).OnFileDrop(m.Import).Children(func() {
			m.titleBar(ctx)
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(14), s.Gap(12)).Children(func() {
				m.workspace()
			})
		})
		m.modals(deny)
	})
}

func (m *Model) titleBar(ctx *ui.Context) {
	bar := ctx.TitleBar()
	ui.Row().DragWindow().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(s.Palette.Background), s.Align(s.Center), s.Dynamic(func() s.Attr {
		b := bar.Get()
		h := max(b.Height, 32)
		if b.Left > 0 {
			pad := max(b.Left, b.Right) + 12
			return s.Of(s.Height(h), s.Padding(0, pad, 0, pad), s.Justify(s.Center))
		}
		return s.Of(s.Height(h), s.Padding(0, b.Right+12, 0, 12), s.Justify(s.Start))
	})).Children(func() {
		ui.Text("AM Tagger").Style(textBody, textMedium, tonePrimary, textEllipsis)
	})
}

func (m *Model) workspace() {
	ui.Column().Style(card, s.Width(s.Fill)).Children(func() {
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Box().Style(grow, s.Basis(0)).Children(func() {
				ui.TextInput(m.URL).Placeholder(m.tr("url")).OnChange(m.release).OnSubmit(m.Fetch).Label(m.tr("url")).Style(field, s.Width(s.Fill), s.Height(controlHeightLG), s.Padding(0, 12, 0, 38), s.Radius(radius)).Disabled(m.Fetching)
				ui.Icon(lucide.Link2()).Style(s.Position(s.Absolute), s.Left(12), s.Top(11), s.Size(18), toneSecondary)
			})
			ui.PrimaryButton("").Label(func() string {
				if m.Fetching.Get() {
					return m.tr("fetching")
				}
				return m.tr("fetch")
			}).Style(primary, largeButton).Disabled(func() bool { return m.Fetching.Get() || m.Checking.Get() }).OnClick(m.Fetch).Children(func() {
				ui.Show(m.Fetching, func() { ui.Spinner().Style(s.Size(16), s.TextColor(s.Palette.AccentText)); ui.Text(m.tr("fetching")) }, func() { ui.Icon(lucide.CloudDownload()).Style(s.Size(16)); ui.Text(m.tr("fetch")) })
			})
			writeLabel := func() string { return fmt.Sprintf("%s (%d)", m.tr("write"), m.Count()) }
			writeDisabled := func() bool { return m.Count() == 0 || m.Importing.Get() || m.Fetching.Get() || m.Checking.Get() }
			groupSegment := s.Of(button, largeButton, s.Height(s.Fill), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent),
				s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
			ui.Row().Role(ui.RoleGroup).Style(s.Height(controlHeightLG), s.Align(s.Stretch), s.NoShrink(true), s.Radius(radius),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Overflow(s.Clip),
				s.Hover(s.BorderColor(borderHover)), colorMotion).Children(func() {
				ui.ButtonBase().Label(writeLabel).Style(groupSegment).Disabled(writeDisabled).OnClick(m.RequestWrite).Children(func() {
					ui.Icon(lucide.Save()).Style(s.Size(16))
					ui.Text(writeLabel)
				})
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.NoShrink(true), s.Background(s.Palette.Border))
				ui.ButtonBase().Label(m.tr("editFields")).Tooltip(m.tr("editFields")).Style(groupSegment, s.Width(controlHeightLG), s.Padding(0)).OnClick(func() { m.Dialog.Set("fields") }).Children(func() {
					ui.Icon(lucide.Tags()).Style(s.Size(16))
				})
			})
		})
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("region")).Style(textCaption, toneSecondary)
			selectField(m.Region, []string{"sg", "us", "cn", "hk", "tw", "jp", "kr", "gb", "ca", "au", "de", "fr", "it", "es", "in", "br", "mx", "nz", "my", "th", "id", "ph", "vn"}, strings.ToUpper).Style(s.MinWidth(74)).Disabled(m.Fetching).OnChange(m.regionChanged)
			ui.Text(m.tr("locale")).Style(textCaption, toneSecondary)
			selectField(m.Locale, []string{"zh-Hans-CN", "zh-Hant-TW", "en-US", "ja-JP", "ko-KR", "fr-FR", "de-DE", "es-ES", "it-IT", "pt-BR"}, nil).Style(s.MinWidth(124)).Disabled(m.Fetching).OnChange(m.regionChanged)
			separator()
			ui.Row().Style(row, s.Gap(2)).Children(func() {
				checkbox(m.Rename, m.tr("rename")).OnChange(m.save)
				tool(m.tr("template"), lucide.Settings2(), func() { m.Dialog.Set("template") })
			})
			separator()
			checkbox(m.Download, m.tr("download")).OnChange(m.save)
			selectField(m.Format, []string{"lrc", "ttml", "txt"}, m.tr).Style(s.MinWidth(140)).OnChange(m.save)
			ui.Box().Style(grow)
			tool(m.tr("settings"), lucide.Settings(), func() { m.Dialog.Set("settings") })
		})
	})
	ui.Row().Style(grow, s.Width(s.Fill), s.Gap(12)).Children(func() {
		m.table()
		ui.Show(m.Preview, m.preview)
	})
}

func separator() {
	ui.Box().Style(s.Width(1), s.Height(20), s.Background(borderSubtle), s.MarginX(9))
}
func (m *Model) regionChanged() { m.release(); m.save() }
