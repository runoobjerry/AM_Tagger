package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

// Lobe UI design tokens (https://ui.lobehub.com/design-tokens).
// Use the native bases so focus, typeahead and accessibility stay with MyGo.
const (
	controlHeightSM = 28
	controlHeight   = 36
	controlHeightLG = 40

	radiusXS = 4
	radiusSM = 6
	radius   = 8
	radiusLG = 12
)

var (
	placeholder   = s.LightDark(s.Hex("#b0b0b0"), s.Hex("#6b6b6b"))
	easeOut       = ui.CubicBezier(.215, .61, .355, 1)
	softEase      = ui.CubicBezier(.32, .72, 0, 1)
	modalExitEase = ui.CubicBezier(.4, 0, 1, 1)
	modalDenyEase = ui.CubicBezier(.36, .66, .04, 1)
	controlMotion = ui.Animation{Duration: 150 * time.Millisecond, Ease: easeOut}
	colorMotion   = ui.Animate(&ui.Transition{Colors: true, Animation: controlMotion})
	buttonMotion  = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: softEase}})
	modalBackdrop = s.Of(
		s.Padding(24),
		s.Background(s.RGBA(0, 0, 0, 0.4)),
		s.Enter(s.Opacity(0)),
		s.Exit(s.Opacity(0)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Animation:    ui.Animation{Duration: 180 * time.Millisecond, Ease: softEase},
			ExitDuration: 120 * time.Millisecond,
			ExitEase:     modalExitEase,
		}),
	)
	modalPanel = s.Of(
		s.Width(550), s.Gap(14), s.Padding(16),
		s.Background(elevated), s.Radius(radiusLG), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.25)}),
		s.Enter(s.Opacity(0), s.Scale(.97)),
		s.Exit(s.Opacity(0), s.Scale(.98)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: softEase},
			ExitDuration: 120 * time.Millisecond,
			ExitEase:     modalExitEase,
		}),
	)
	modalDenyKeyframes = []ui.Keyframe{
		{At: 0, Value: 0},
		{At: 56 * time.Millisecond, Value: -5, Ease: modalDenyEase},
		{At: 112 * time.Millisecond, Value: 5, Ease: modalDenyEase},
		{At: 168 * time.Millisecond, Value: -3, Ease: modalDenyEase},
		{At: 224 * time.Millisecond, Value: 2, Ease: modalDenyEase},
		{At: 280 * time.Millisecond, Value: 0, Ease: modalDenyEase},
	}
	button        = s.Of(s.Height(controlHeight), s.Padding(0, 14), s.Gap(6), s.Radius(radius), textBody, textMedium,
		s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Transparent), tonePrimary, buttonMotion)
	largeButton = s.Of(s.Height(controlHeightLG), s.PaddingX(16), s.Radius(radius))
	primary     = s.Of(button, s.Background(accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	secondary = s.Of(button, s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(borderHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)))
	filled     = s.Of(button, s.Background(fillTertiary), s.Hover(s.Background(fillSecondary)), s.Pressed(s.Background(fill)))
	fieldFocus = s.Of(s.BorderColor(accent), s.Shadow(s.BoxShadow{Spread: 2, Color: accent.Alpha(.12)}))
	field      = s.Of(s.Height(controlHeight), s.Padding(0, 12), s.Radius(radius), textBody, tonePrimary,
		s.PlaceholderColor(placeholder), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Hover(s.BorderColor(borderHover)), s.Focused(fieldFocus), s.Disabled(s.TextColor(placeholder)),
		ui.Animate(&ui.Transition{Colors: true, Shadow: true, Animation: controlMotion}))
	popup = s.Of(s.Background(elevated), s.Radius(radius), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Padding(12), tonePrimary,
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
)

func tool(label string, svg *ui.SVG, fn func()) ui.Element {
	return toolIcon(label, svg, 18, fn)
}

func toolIcon(label string, svg *ui.SVG, iconSize float32, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(button, s.Size(controlHeight), s.Padding(0), toneTertiary,
		s.Hover(s.Background(fillSecondary), toneSecondary), s.Pressed(s.Background(fillSecondary), tonePrimary)).
		OnClick(fn).Children(func() { ui.Icon(svg).Style(s.Size(iconSize)) })
}

func action(label string, svg *ui.SVG, variant s.Attr, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Style(variant).OnClick(fn).Children(func() {
		ui.Icon(svg).Style(s.Size(16))
		ui.Text(label).Style(textEllipsis)
	})
}

func checkbox(checked *ui.Signal[bool], label string) ui.Element {
	return checkControl(ui.CheckboxBase(checked), label, func() ui.CheckState {
		if checked.Get() {
			return ui.CheckOn
		}
		return ui.CheckOff
	})
}

func checkControl(base ui.Element, label string, state func() ui.CheckState) ui.Element {
	return base.Group().Label(label).Style(s.Gap(8), s.Cursor(s.CursorPointer), textBody, tonePrimary).Children(func() {
		ui.Box().Style(s.Size(16), s.NoShrink(true), s.Radius(radiusXS), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface), s.TextColor(s.Palette.AccentText), s.Align(s.Center), s.Justify(s.Center),
			s.GroupHover(s.BorderColor(borderHover)),
			s.When(func() bool { return state() != ui.CheckOff }, s.Background(accent), s.BorderColor(accent), s.GroupHover(s.BorderColor(accent))),
			colorMotion).Children(func() {
			ui.DynamicOn(state, func(v ui.CheckState) {
				switch v {
				case ui.CheckOn:
					ui.Icon(lucide.Check()).Style(s.Size(12))
				case ui.CheckMixed:
					ui.Icon(lucide.Minus()).Style(s.Size(12))
				}
			})
		})
		if label != "" {
			ui.Text(label).Style(textEllipsis)
		}
	})
}

func selectField(selected *ui.Signal[string], options []string, name func(string) string) ui.Element {
	if name == nil {
		name = func(v string) string { return v }
	}
	sel := ui.SelectBase(selected)
	current := func() string { return name(selected.Get()) }
	trigger := sel.Trigger.Value(current).Style(field, s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.When(sel.Open, fieldFocus, s.Hover(fieldFocus)))
	trigger.Children(func() {
		ui.Text(current).Style(grow, textEllipsis)
		ui.Icon(lucide.ChevronDown()).Style(s.Size(16), s.NoShrink(true), toneSecondary,
			s.When(sel.Open, s.Rotate(180)), ui.Animate(&ui.Transition{Pose: true, Animation: controlMotion}))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(popup, s.Padding(4), s.MaxHeight(256), s.Overflow(s.Scroll))
		for _, v := range options {
			label := name(v)
			sel.Item(v).Label(label).Style(s.Padding(6, 12), s.MinHeight(controlHeight), s.Gap(8), s.Align(s.Center), s.AlignSelf(s.Stretch),
				textBody, s.Radius(radiusSM), s.Cursor(s.CursorPointer), s.Focused(s.Background(fillTertiary)), colorMotion).Children(func() {
				ui.Text(label).Style(grow, textEllipsis)
				ui.Show(func() bool { return selected.Get() == v }, func() {
					ui.Icon(lucide.Check()).Style(s.Size(14), s.TextColor(accent), s.MarginLeft(8))
				})
			})
		}
	})
	return trigger
}

func (m *Model) feedback(ctx *ui.Context) {
	ctx.SetTooltipStyle(s.Of(popup, s.Padding(4, 8), s.Radius(radiusSM), s.MaxWidth(320), textCaption, toneSecondary))
	m.toastHost(ctx)
}
