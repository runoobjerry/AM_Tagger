// Package kit provides Lobe-inspired, domain-agnostic MyGo UI primitives and tokens.
package kit

import (
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Control heights and corner radii aligned with Lobe UI design tokens.
const (
	ControlHeightSM = 28
	ControlHeight   = 36
	ControlHeightLG = 40

	RadiusXS = 4
	RadiusSM = 6
	Radius   = 8
	RadiusLG = 12
)

// MonospaceFont returns the platform monospace font stack.
func MonospaceFont() string {
	if runtime.GOOS == "windows" {
		return "Consolas, monospace"
	}
	return "SF Mono, Menlo, monospace"
}

// Theme builds the application's light or dark MyGo theme using the given UI font.
func Theme(dark bool, font string) *ui.Theme {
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
	t.Accent = Accent
	t.AccentText = s.Hex("#ffffff")
	t.AccentHover = t.Accent.MixOklab(t.Text, 0.12)
	t.AccentPressed = t.Accent.MixOklab(s.Hex("#000000"), 0.17)
	t.Focus, t.Selection = t.Accent, t.Accent.Alpha(0.26)
	t.Font, t.FontSize, t.Radius = font, 14, Radius
	return t
}

var (
	// Semantic colors and surface fills.
	Accent        = s.Hex("#FA243C")
	TextTertiary  = s.LightDark(s.Hex("#8a8a8a"), s.Hex("#8f8f8f"))
	Elevated      = s.LightDark(s.Hex("#ffffff"), s.Hex("#1a1a1a"))
	BorderHover   = s.LightDark(s.Hex("#b8b8b8"), s.Hex("#444444"))
	BorderSubtle  = s.LightDark(s.RGBA(12, 12, 12, 0.08), s.RGBA(230, 230, 230, 0.08))
	Fill          = s.LightDark(s.RGBA(0, 0, 0, .12), s.RGBA(255, 255, 255, .16))
	FillSecondary = s.LightDark(s.RGBA(0, 0, 0, .06), s.RGBA(255, 255, 255, .10))
	FillTertiary  = s.LightDark(s.RGBA(0, 0, 0, .03), s.RGBA(255, 255, 255, .06))
	Tint          = s.LightDark(Accent.Alpha(0.09), Accent.Alpha(0.16))
	Placeholder   = s.LightDark(s.Hex("#b0b0b0"), s.Hex("#6b6b6b"))

	// Shared layout primitives.
	Card = s.Of(s.Background(s.Palette.Surface), s.BorderColor(BorderSubtle), s.BorderWidth(1), s.Radius(15), s.Padding(16), s.Gap(12))
	Row  = s.Of(s.Align(s.Center), s.Gap(8))
	Grow = s.Of(s.Grow(1), s.MinWidth(0))

	// Typography scale (Lobe-inspired orthogonal presets: scale, tone, format).
	TextTitle    = s.Of(s.FontSize(20), s.FontWeight(600), s.LetterSpacing(-0.3))
	TextSubtitle = s.Of(s.FontSize(16), s.FontWeight(600))
	TextBody     = s.Of(s.FontSize(14), s.FontWeight(400))
	TextCaption  = s.Of(s.FontSize(12), s.FontWeight(400))

	// Semantic text tones.
	TonePrimary   = s.TextColor(s.Palette.Text)
	ToneSecondary = s.TextColor(s.Palette.TextMuted)
	ToneTertiary  = s.TextColor(TextTertiary)
	ToneAccent    = s.TextColor(s.Palette.Accent)
	ToneSuccess   = s.TextColor(s.Palette.Success)
	ToneWarning   = s.TextColor(s.Palette.Warning)
	ToneDanger    = s.TextColor(s.Palette.Danger)

	// Text format modifiers.
	TextMedium   = s.FontWeight(500)
	TextStrong   = s.FontWeight(600)
	TextCode     = s.Font(MonospaceFont())
	TextEllipsis = s.SingleLine(true)

	// Motion curves and transitions.
	EaseOut       = ui.CubicBezier(.215, .61, .355, 1)
	SoftEase      = ui.CubicBezier(.32, .72, 0, 1)
	popupExitEase = ui.CubicBezier(.4, 0, 1, 1)
	ControlMotion = ui.Animation{Duration: 90 * time.Millisecond, Ease: EaseOut}
	ColorMotion   = ui.Animate(&ui.Transition{Colors: true, Animation: ControlMotion})
	ButtonMotion  = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 90 * time.Millisecond, Ease: SoftEase}})
	popupEnter    = s.Of(
		s.Enter(s.Opacity(0), s.Y(-4)),
		ui.Animate(&ui.Transition{
			Opacity:   true,
			Pose:      true,
			Flip:      true,
			Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: SoftEase},
		}),
	)
	popupExit = s.Of(
		s.Exit(s.Opacity(0), s.Y(-4)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			ExitDuration: 110 * time.Millisecond,
			ExitEase:     popupExitEase,
		}),
	)

	// Shared surface presets.
	FieldFocus = s.Of(s.BorderColor(Accent), s.Shadow(s.BoxShadow{Spread: 2, Color: Accent.Alpha(.12)}))
	Field      = s.Of(s.Height(ControlHeight), s.Padding(0, 12), s.Radius(Radius), TextBody, TonePrimary,
		s.PlaceholderColor(Placeholder), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(BorderHover)), s.Focused(FieldFocus), s.Disabled(s.TextColor(Placeholder)),
		ui.Animate(&ui.Transition{Colors: true, Shadow: true, Animation: ControlMotion}))
	Popup = s.Of(s.Background(Elevated), s.Radius(Radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(12), TonePrimary,
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
	TooltipStyle = s.Of(Popup, s.Padding(4, 8), s.Radius(RadiusSM), s.MaxWidth(320), TextCaption, ToneSecondary)
)

// SectionTitle renders a subtitle row prefixed with an accent icon.
func SectionTitle[T ui.StringValue](icon *ui.SVG, label T) {
	ui.Row().Style(Row).Children(func() {
		ui.Icon(icon).Style(s.Size(18), ToneAccent)
		ui.Text(label).Style(TextSubtitle)
	})
}

// Separator renders a subtle vertical divider for toolbar rows.
func Separator() {
	ui.Box().Style(s.Width(1), s.Height(20), s.Background(BorderSubtle))
}

// WithMonospace scopes the theme font to MonospaceFont for descendants (including popups).
func WithMonospace(body func()) {
	ctx := ui.Current()
	ui.Themed(func() *ui.Theme {
		t := *ctx.Theme()
		t.Font = MonospaceFont()
		return &t
	}).Style(s.Width(s.Fill), s.Background(s.Transparent)).Children(body)
}
