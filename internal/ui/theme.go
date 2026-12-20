package ui

import (
	"runtime"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

var interfaceFont, fontLicense string

func templateFamily() string {
	if runtime.GOOS == "windows" {
		return "Consolas, monospace"
	}
	return "SF Mono, Menlo, monospace"
}

func appTheme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	t.Background, t.Surface = s.Hex("#f4f4f6"), s.Hex("#ffffff")
	t.Text, t.TextMuted = s.Hex("#1d1d1f"), s.Hex("#717178")
	t.SurfaceHover, t.SurfacePressed = s.Hex("#ededf0"), s.Hex("#e4e4e8")
	t.Border = s.RGBA(0, 0, 0, 0.10)
	if dark {
		t = ui.DarkTheme()
		t.Background, t.Surface = s.Hex("#141416"), s.Hex("#1e1e21")
		t.Text, t.TextMuted = s.Hex("#f5f5f7"), s.Hex("#a2a2ab")
		t.SurfaceHover, t.SurfacePressed = s.Hex("#303034"), s.Hex("#3a3a3f")
		t.Border = s.RGBA(255, 255, 255, 0.11)
	}
	t.Accent = accent
	t.AccentText = s.Hex("#ffffff")
	t.AccentHover = t.Accent.MixOklab(t.Text, 0.12)
	t.AccentPressed = t.Accent.MixOklab(s.Hex("#000000"), 0.17)
	t.Focus, t.Selection = t.Accent, t.Accent.Alpha(0.26)
	t.Font, t.FontSize, t.Radius = interfaceFont, 13, 8
	return t
}

var (
	accent         = s.Hex("#FA243C")
	hairline       = s.LightDark(s.RGBA(0, 0, 0, 0.065), s.RGBA(255, 255, 255, 0.08))
	tint           = s.LightDark(accent.Alpha(0.09), accent.Alpha(0.16))
	card           = s.Of(s.Background(s.Palette.Surface), s.BorderColor(hairline), s.BorderWidth(1), s.Radius(15), s.Padding(16), s.Gap(12))
	row            = s.Of(s.Align(s.Center), s.Gap(8))
	grow           = s.Of(s.Grow(1), s.MinWidth(0))
	heading        = s.Of(s.FontWeight(700), s.FontSize(17))
	caption        = s.Of(s.FontWeight(600), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	muted          = s.Of(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
	templateFont   = s.Font(templateFamily())
	ellipsis       = s.SingleLine(true)
	sectionHeading = s.Of(s.FontWeight(700), s.FontSize(19), s.LetterSpacing(-0.3))
)

func appMark() {
	ui.Box().Style(s.Size(34), s.Background(s.Palette.Accent), s.Radius(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(lucide.Music()).Style(s.Size(21), s.TextColor(s.Palette.AccentText))
	})
}

func sectionTitle[T ui.StringValue](icon *ui.SVG, label T) {
	ui.Row().Style(row).Children(func() {
		ui.Icon(icon).Style(s.Size(18), s.TextColor(s.Palette.Accent))
		ui.Text(label).Style(s.FontSize(14), s.FontWeight(600))
	})
}
