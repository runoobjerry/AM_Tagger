package ui

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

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

func (m *Model) View() {
	ctx := ui.Current()
	light, dark := appTheme(false), appTheme(true)
	ui.Watch(m.Theme.Get, func(v, _ string) {
		switch v {
		case "dark":
			ctx.SetTheme(dark)
		case "light":
			ctx.SetTheme(light)
		default:
			ctx.SetThemes(light, dark)
		}
	})
	m.feedback(ctx)
	ui.Watch(m.Dialog.Get, func(current, last string) {
		if current == "" && last == "write" && m.Writing.Peek() {
			m.Dialog.Set("write")
		}
	})
	ui.DynamicOn(m.Language.Get, func(string) {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).OnFileDrop(m.Import).Children(func() {
			ui.Column().Style(s.Width(58), s.Height(s.Fill), s.Padding(21, 8), s.Align(s.Center), s.Gap(10)).Children(func() {
				appMark()
				ui.Box().Style(s.Height(6))
				nav := func(key string, icon *ui.SVG, settings bool) {
					active := func() bool { return m.Settings.Get() == settings }
					tool(m.tr(key), icon, func() { m.Settings.Set(settings) }).Style(s.Size(40), s.Radius(6), s.When(active, s.Background(tint), s.TextColor(s.Palette.Accent)))
				}
				nav("home", lucide.House(), false)
				nav("settings", lucide.Settings(), true)
				ui.Box().Style(grow)
				ui.Text(strings.SplitN(m.Version, "-", 2)[0]).Style(muted, s.FontSize(10.5), s.FontWeight(500), ellipsis).Tooltip(m.Version)
			})
			ui.Column().Style(grow, s.Height(s.Fill), s.Padding(14, 14, 14, 2), s.Gap(12)).Children(func() {
				ui.Show(m.Settings, m.settings, m.workspace)
			})
		})
		m.modals()
	})
}

func (m *Model) workspace() {
	ui.Column().Style(card, s.Width(s.Fill)).Children(func() {
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Box().Style(grow, s.Basis(0)).Children(func() {
				ui.TextInput(m.URL).Placeholder(m.tr("url")).OnChange(m.release).OnSubmit(m.Fetch).Label(m.tr("url")).Style(field, s.Width(s.Fill), s.Height(40), s.FontSize(16), s.Padding(0, 12, 0, 38), s.Radius(12)).Disabled(m.Fetching)
				ui.Icon(lucide.Link2()).Style(s.Position(s.Absolute), s.Left(12), s.Top(11), s.Size(18), s.TextColor(s.Palette.TextMuted))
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
			ui.PrimaryButton("").Label(writeLabel).Style(primary, largeButton).Disabled(func() bool { return m.Count() == 0 || m.Importing.Get() || m.Fetching.Get() || m.Checking.Get() }).OnClick(m.RequestWrite).Children(func() {
				ui.Icon(lucide.Save()).Style(s.Size(15))
				ui.Text(writeLabel)
			})
		})
		ui.Row().Style(row, s.Width(s.Fill)).Children(func() {
			ui.Text(m.tr("region")).Style(muted)
			selectField(m.Region, []string{"sg", "us", "cn", "hk", "tw", "jp", "kr", "gb", "ca", "au", "de", "fr", "it", "es", "in", "br", "mx", "nz", "my", "th", "id", "ph", "vn"}, strings.ToUpper).Style(s.MinWidth(74)).Disabled(m.Fetching).OnChange(m.regionChanged)
			ui.Text(m.tr("locale")).Style(muted)
			selectField(m.Locale, []string{"zh-Hans-CN", "zh-Hant-TW", "en-US", "ja-JP", "ko-KR", "fr-FR", "de-DE", "es-ES", "it-IT", "pt-BR"}, nil).Style(s.MinWidth(124)).Disabled(m.Fetching).OnChange(m.regionChanged)
			separator()
			action(m.tr("fields"), lucide.Tags(), secondary, func() { m.Dialog.Set("fields") })
			ui.Row().Style(row, s.Gap(2)).Children(func() {
				checkbox(m.Rename, m.tr("rename")).OnChange(m.save)
				tool(m.tr("template"), lucide.Settings2(), func() { m.Dialog.Set("template") })
			})
			separator()
			checkbox(m.Download, m.tr("download")).OnChange(m.save)
			selectField(m.Format, []string{"lrc", "ttml", "txt"}, m.tr).Style(s.MinWidth(140)).OnChange(m.save)
		})
	})
	ui.Row().Style(grow, s.Width(s.Fill), s.Gap(12)).Children(func() {
		m.table()
		ui.Show(m.Preview, m.preview)
	})
}

func separator() {
	ui.Box().Style(s.Width(1), s.Height(19), s.Background(s.Palette.Border), s.MarginX(9))
}
func (m *Model) regionChanged() { m.release(); m.save() }
