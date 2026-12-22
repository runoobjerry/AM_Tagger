package ui

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

var interfaceFont string

func templateFamily() string {
	if runtime.GOOS == "windows" {
		return "Consolas, monospace"
	}
	return "SF Mono, Menlo, monospace"
}

func appTheme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	t.Background, t.Surface = s.Hex("#f8f8f8"), s.Hex("#ffffff")
	t.Text, t.TextMuted = s.Hex("#1f1f1f"), s.Hex("#666666")
	t.SurfaceHover, t.SurfacePressed = s.Hex("#f7f7f7"), s.Hex("#f0f0f0")
	t.Border = s.Hex("#d4d4d4")
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface = s.Hex("#000000"), s.Hex("#0d0d0d")
		t.Text, t.TextMuted = s.Hex("#e6e6e6"), s.Hex("#b4b4b4")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#1c1c1c"), s.Hex("#252525")
		t.Border = s.Hex("#2e2e2e")
	}
	t.Accent = accent
	t.AccentText = s.Hex("#ffffff")
	t.AccentHover = t.Accent.MixOklab(t.Text, 0.12)
	t.AccentPressed = t.Accent.MixOklab(s.Hex("#000000"), 0.17)
	t.Focus, t.Selection = t.Accent, t.Accent.Alpha(0.26)
	t.Font, t.FontSize, t.Radius = interfaceFont, 14, 8
	return t
}

var (
	accent        = s.Hex("#FA243C")
	textTertiary  = s.LightDark(s.Hex("#8a8a8a"), s.Hex("#8f8f8f"))
	elevated      = s.LightDark(s.Hex("#ffffff"), s.Hex("#1a1a1a"))
	borderHover   = s.LightDark(s.Hex("#b8b8b8"), s.Hex("#444444"))
	borderSubtle  = s.LightDark(s.RGBA(12, 12, 12, 0.08), s.RGBA(230, 230, 230, 0.08))
	fill          = s.LightDark(s.RGBA(0, 0, 0, .12), s.RGBA(255, 255, 255, .16))
	fillSecondary = s.LightDark(s.RGBA(0, 0, 0, .06), s.RGBA(255, 255, 255, .10))
	fillTertiary  = s.LightDark(s.RGBA(0, 0, 0, .03), s.RGBA(255, 255, 255, .06))
	tint          = s.LightDark(accent.Alpha(0.09), accent.Alpha(0.16))
	card          = s.Of(s.Background(s.Palette.Surface), s.BorderColor(borderSubtle), s.BorderWidth(1), s.Radius(15), s.Padding(16), s.Gap(12))
	row           = s.Of(s.Align(s.Center), s.Gap(8))
	grow          = s.Of(s.Grow(1), s.MinWidth(0))

	// Typography scale (Lobe-inspired orthogonal presets: scale, tone, format).
	textDisplay  = s.Of(s.FontSize(24), s.FontWeight(600), s.LetterSpacing(-0.5))
	textTitle    = s.Of(s.FontSize(20), s.FontWeight(600), s.LetterSpacing(-0.3))
	textSubtitle = s.Of(s.FontSize(16), s.FontWeight(600))
	textBody     = s.Of(s.FontSize(14), s.FontWeight(400))
	textCaption  = s.Of(s.FontSize(12), s.FontWeight(400))

	// Semantic text tones.
	tonePrimary   = s.TextColor(s.Palette.Text)
	toneSecondary = s.TextColor(s.Palette.TextMuted)
	toneTertiary  = s.TextColor(textTertiary)
	toneAccent    = s.TextColor(s.Palette.Accent)
	toneSuccess   = s.TextColor(s.Palette.Success)
	toneDanger    = s.TextColor(s.Palette.Danger)

	// Text format modifiers.
	textMedium   = s.FontWeight(500)
	textStrong   = s.FontWeight(600)
	textCode     = s.Font(templateFamily())
	textEllipsis = s.SingleLine(true)
)

func appMark() {
	ui.Box().Style(s.Size(34), s.Background(s.Palette.Accent), s.Radius(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(lucide.Music()).Style(s.Size(21), s.TextColor(s.Palette.AccentText))
	})
}

func sectionTitle[T ui.StringValue](icon *ui.SVG, label T) {
	ui.Row().Style(row).Children(func() {
		ui.Icon(icon).Style(s.Size(18), toneAccent)
		ui.Text(label).Style(textSubtitle)
	})
}
