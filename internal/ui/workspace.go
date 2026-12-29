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

	"am-tagger/internal/config"
	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

var supportedLanguages = []string{config.LangEN, config.LangZH}

var catalogLocaleOptions = []struct {
	code  string
	label string
}{
	{code: "zh-Hans-CN", label: "简体中文"},
	{code: "zh-Hant-TW", label: "繁體中文"},
	{code: "en-US", label: "English"},
	{code: "ja-JP", label: "日本語"},
	{code: "ko-KR", label: "한국어"},
	{code: "fr-FR", label: "Français"},
	{code: "de-DE", label: "Deutsch"},
	{code: "es-ES", label: "Español"},
	{code: "it-IT", label: "Italiano"},
	{code: "pt-BR", label: "Português"},
}

var catalogLocales = func() []string {
	codes := make([]string, len(catalogLocaleOptions))
	for i, option := range catalogLocaleOptions {
		codes[i] = option.code
	}
	return codes
}()

//go:embed i18n/*.json
var messages embed.FS

var catalog = func() *i18n.Catalog {
	dir, err := fs.Sub(messages, "i18n")
	if err != nil {
		panic(err)
	}
	c, err := i18n.NewCatalog(dir, config.LangEN)
	if err != nil {
		panic(err)
	}
	return c
}()

func MatchLanguage(preferred []string) string {
	if m := i18n.Match(preferred, supportedLanguages); m != "" {
		return m
	}
	return config.LangEN
}

func (m *Model) tr(key string) string { return catalog.Format(m.Language.Peek(), key, nil) }
func (m *Model) trf(key string, args map[string]any) string {
	return catalog.Format(m.Language.Peek(), key, args)
}

func catalogLocaleLabel(locale string) string {
	for _, option := range catalogLocaleOptions {
		if option.code == locale {
			return option.label
		}
	}
	return locale
}

func (m *Model) View() {
	ctx := ui.Current()
	light, dark := appTheme(false), appTheme(true)
	ui.Watch(m.Theme.Get, func(v, _ string) {
		src := mygo.ThemeSystem
		switch v {
		case config.ThemeDark:
			ctx.SetTheme(dark)
			src = mygo.ThemeDark
		case config.ThemeLight:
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
	ui.Watch(m.Dialog.Get, func(current, last string) {
		if last == dialogSettings && current != dialogSettings && m.User.Peek() == "" && m.Storefront.Peek() == storefrontInvalid {
			m.Storefront.Set(storefrontIdle)
		}
	})
	vibrancy := ctx.Vibrancy()
	ui.DynamicOn(m.Language.Get, func(string) {
		ui.Column().Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.When(func() bool { return !vibrancy.Get() }, s.Background(s.Palette.Background)),
		).OnFileDrop(m.Import).Children(func() {
			m.titleBar(ctx)
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(14), s.Gap(12)).Children(func() {
				m.workspace()
			})
		})
		m.modals()
	})
}

func (m *Model) titleBar(ctx *ui.Context) {
	bar := ctx.TitleBar()
	vibrancy := ctx.Vibrancy()
	ui.Row().DragWindow().Style(
		s.Width(s.Fill), s.NoShrink(true),
		s.When(func() bool { return !vibrancy.Get() }, s.Background(s.Palette.Background)),
		s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 32)
			if b.Left > 0 {
				pad := max(b.Left, b.Right) + 12
				return s.Of(s.Height(h), s.Padding(0, pad, 0, pad), s.Justify(s.Center))
			}
			return s.Of(s.Height(h), s.Padding(0, b.Right+12, 0, 12), s.Justify(s.Start))
		}),
	).Children(func() {
		ui.Text("AM Tagger").Style(kit.TextBody, kit.TextMedium, kit.TonePrimary, kit.TextEllipsis)
	})
}

func (m *Model) workspace() {
	ui.Column().Style(kit.Card, s.Width(s.Fill)).Children(func() {
		ui.Row().Style(kit.Row, s.Width(s.Fill)).Children(func() {
			kit.Input(m.URL, kit.InputProps{
				Large:       true,
				Prefix:      lucide.Link2(),
				Placeholder: m.tr("toolbar.url"),
				Label:       m.tr("toolbar.url"),
				Disabled:    m.Fetching.Get,
				OnSubmit:    m.Fetch,
			}).Style(kit.Grow, s.Basis(0))
			fetchDisabled := m.busy
			matchDisabled := func() bool {
				return len(m.Files.Get()) == 0 || m.Importing.Get() || m.busy()
			}
			kit.PrimaryButtonGroup(true,
				kit.GroupLoadingItem(m.tr("toolbar.fetch"), m.tr("toolbar.fetching"), lucide.CloudDownload(), m.Fetching.Get, m.Fetch).Disabled(fetchDisabled),
				kit.GroupIcon(m.tr("toolbar.matchLocal"), lucide.Sparkles(), m.MatchLocal).Disabled(matchDisabled),
			)
			writeLabel := func() string { return fmt.Sprintf("%s (%d)", m.tr("toolbar.write"), m.Count()) }
			writeDisabled := func() bool { return m.Count() == 0 || m.Importing.Get() || m.busy() }
			kit.ButtonGroup(true,
				kit.GroupItem(writeLabel, lucide.Save(), m.RequestWrite).Disabled(writeDisabled),
				kit.GroupIcon(m.tr("toolbar.editFields"), lucide.Tags(), func() { m.Dialog.Set(dialogFields) }),
			)
		})
		ui.Row().Style(kit.Row, s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Row().Style(kit.Row, s.Gap(6)).Children(func() {
				ui.Text(m.tr("toolbar.region")).Style(kit.TextCaption, kit.ToneSecondary)
				kit.Select(m.Region, []string{"sg", "us", "cn", "hk", "tw", "jp", "kr", "gb", "ca", "au", "de", "fr", "it", "es", "in", "br", "mx", "nz", "my", "th", "id", "ph", "vn"}, strings.ToUpper).Style(s.MinWidth(74)).Disabled(m.Fetching).OnChange(m.regionChanged)
			})
			ui.Row().Style(kit.Row, s.Gap(6)).Children(func() {
				ui.Text(m.tr("toolbar.locale")).Style(kit.TextCaption, kit.ToneSecondary)
				kit.Select(m.Locale, catalogLocales, catalogLocaleLabel).Style(s.MinWidth(124)).Disabled(m.Fetching).OnChange(m.regionChanged)
			})
			kit.Separator()
			ui.Row().Style(kit.Row, s.Gap(2)).Children(func() {
				kit.Checkbox(m.Rename, m.tr("toolbar.rename")).OnChange(m.save)
				kit.IconButton(m.tr("toolbar.template"), lucide.SlidersHorizontal(), func() { m.Dialog.Set(dialogTemplate) })
			})
			kit.Separator()
			ui.Row().Style(kit.Row, s.Gap(2)).Children(func() {
				ui.Row().Style(kit.Row, s.Gap(6)).Children(func() {
					kit.Checkbox(m.Download, m.tr("toolbar.download")).OnChange(m.save)
					ui.Icon(lucide.Info()).Style(s.Size(15), kit.ToneTertiary, s.NoShrink(true)).Tooltip(m.tr("toolbar.downloadTokenHint"))
				})
				kit.IconButton(m.tr("toolbar.lyricsSettings"), lucide.SlidersHorizontal(), func() { m.Dialog.Set(dialogLyrics) })
			})
			kit.Separator()
			ui.Row().Style(kit.Row, s.Gap(6)).Children(func() {
				kit.Checkbox(m.MatchByTrack, m.tr("toolbar.matchByTrack")).OnChange(m.save)
				ui.Icon(lucide.Info()).Style(s.Size(15), kit.ToneTertiary, s.NoShrink(true)).Tooltip(m.tr("toolbar.matchByTrackHint"))
			})
			ui.Box().Style(kit.Grow)
			kit.IconButton(m.tr("toolbar.settings"), lucide.Settings(), func() { m.Dialog.Set(dialogSettings) })
		})
	})
	ui.Row().Style(kit.Grow, s.Width(s.Fill), s.Gap(12)).Children(func() {
		m.table()
		ui.Show(m.Preview, m.preview)
	})
}

func (m *Model) regionChanged() { m.release(); m.save() }

func (m *Model) feedback(ctx *ui.Context) {
	ctx.SetTooltipStyle(kit.TooltipStyle)
	toasts := kit.MountToastHost(ctx, func() string {
		_ = m.Language.Get()
		return m.tr("common.close")
	})
	ui.Watch(m.Notice.Get, func(n, _ *Toast) {
		if n != nil {
			toasts.Push(kit.ToastItem{
				ID:     n.Key,
				Type:   n.Type,
				Title:  m.trf(n.Key, n.Args),
				Detail: n.Detail,
			})
		}
	})
}
