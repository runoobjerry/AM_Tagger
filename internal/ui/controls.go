package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

// Lobe MyGo (301314e), middle controls and large album actions.
// Use the native bases so focus, typeahead and accessibility stay with MyGo.
var (
	containerColor = s.LightDark(s.Hex("#ffffff"), s.Hex("#0d0d0d"))
	elevated       = s.LightDark(s.Hex("#ffffff"), s.Hex("#1a1a1a"))
	controlText    = s.LightDark(s.Hex("#1f1f1f"), s.Hex("#e6e6e6"))
	secondaryText  = s.LightDark(s.Hex("#666666"), s.Hex("#b4b4b4"))
	tertiaryText   = s.LightDark(s.Hex("#8a8a8a"), s.Hex("#8f8f8f"))
	placeholder    = s.LightDark(s.Hex("#b0b0b0"), s.Hex("#6b6b6b"))
	edge           = s.LightDark(s.Hex("#e3e3e3"), s.Hex("#202020"))
	subtleEdge     = s.LightDark(s.Hex("#eeeeee"), s.Hex("#1a1a1a"))
	fill           = s.LightDark(s.RGBA(0, 0, 0, .12), s.RGBA(255, 255, 255, .16))
	fillSecondary  = s.LightDark(s.RGBA(0, 0, 0, .06), s.RGBA(255, 255, 255, .10))
	fillTertiary   = s.LightDark(s.RGBA(0, 0, 0, .03), s.RGBA(255, 255, 255, .06))
	easeOut        = ui.CubicBezier(.215, .61, .355, 1)
	controlMotion  = ui.Animation{Duration: 150 * time.Millisecond, Ease: easeOut}
	colorMotion    = ui.Animate(&ui.Transition{Colors: true, Animation: controlMotion})
	buttonMotion   = ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.CubicBezier(.32, .72, 0, 1)}})
	button         = s.Of(s.Height(32), s.Padding(0, 14), s.Gap(6), s.Radius(6), s.FontSize(13), s.FontWeight(500),
		s.Cursor(s.CursorPointer), s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(controlText), buttonMotion)
	largeButton = s.Of(s.Height(40), s.PaddingX(16), s.FontSize(14), s.Radius(8))
	primary     = s.Of(button, s.Background(accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	secondary = s.Of(button, s.Background(containerColor), s.BorderColor(edge),
		s.Hover(s.Background(s.LightDark(s.Hex("#f7f7f7"), s.Hex("#1c1c1c"))), s.BorderColor(s.LightDark(s.Hex("#d3d3d3"), s.Hex("#303030")))),
		s.Pressed(s.Background(s.LightDark(s.Hex("#f0f0f0"), s.Hex("#252525")))))
	filled     = s.Of(button, s.Background(fillTertiary), s.Hover(s.Background(fillSecondary)), s.Pressed(s.Background(fill)))
	fieldFocus = s.Of(s.BorderColor(accent), s.Shadow(s.BoxShadow{Spread: 2, Color: accent.Alpha(.12)}))
	field      = s.Of(s.Height(32), s.Padding(0, 12), s.Radius(8), s.FontSize(14), s.TextColor(controlText),
		s.PlaceholderColor(placeholder), s.Background(containerColor), s.BorderWidth(1), s.BorderColor(subtleEdge),
		s.Hover(s.BorderColor(edge)), s.Focused(fieldFocus), s.Disabled(s.TextColor(placeholder)),
		ui.Animate(&ui.Transition{Colors: true, Shadow: true, Animation: controlMotion}))
	popup = s.Of(s.Background(elevated), s.Radius(8), s.BorderWidth(0), s.Padding(12), s.TextColor(controlText),
		s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, .16)}))
)

func tool(label string, svg *ui.SVG, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(button, s.Size(36), s.Padding(0), s.TextColor(tertiaryText),
		s.Hover(s.Background(fillSecondary), s.TextColor(secondaryText)), s.Pressed(s.Background(fillSecondary), s.TextColor(controlText))).
		OnClick(fn).Children(func() { ui.Icon(svg).Style(s.Size(20)) })
}

func action(label string, svg *ui.SVG, variant s.Attr, fn func()) ui.Element {
	return ui.ButtonBase().Label(label).Style(variant).OnClick(fn).Children(func() {
		ui.Icon(svg).Style(s.Size(15))
		ui.Text(label).Style(ellipsis)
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
	return base.Group().Label(label).Style(s.Gap(8), s.Cursor(s.CursorPointer), s.FontSize(14), s.TextColor(controlText)).Children(func() {
		ui.Box().Style(s.Size(16), s.NoShrink(true), s.Radius(4), s.BorderWidth(1), s.BorderColor(subtleEdge),
			s.Background(containerColor), s.TextColor(s.Palette.AccentText), s.Align(s.Center), s.Justify(s.Center),
			s.GroupHover(s.BorderColor(edge)),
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
			ui.Text(label).Style(ellipsis)
		}
	})
}

func selectField(selected *ui.Signal[string], options []string, name func(string) string) ui.Element {
	if name == nil {
		name = func(v string) string { return v }
	}
	sel := ui.SelectBase(selected)
	current := func() string { return name(selected.Get()) }
	trigger := sel.Trigger.Value(current).Style(field, s.Padding(4, 11), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.When(sel.Open, fieldFocus, s.Hover(fieldFocus)))
	trigger.Children(func() {
		ui.Text(current).Style(grow, ellipsis)
		ui.Icon(lucide.ChevronDown()).Style(s.Size(16), s.NoShrink(true), s.TextColor(secondaryText),
			s.When(sel.Open, s.Rotate(180)), ui.Animate(&ui.Transition{Pose: true, Animation: controlMotion}))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(popup, s.Padding(4), s.MaxHeight(256), s.Overflow(s.Scroll))
		for _, v := range options {
			label := name(v)
			sel.Item(v).Label(label).Style(s.Padding(6, 12), s.MinHeight(32), s.Gap(8), s.Align(s.Center), s.AlignSelf(s.Stretch),
				s.FontSize(14), s.Radius(6), s.Cursor(s.CursorPointer), s.Focused(s.Background(fillTertiary)), colorMotion).Children(func() {
				ui.Text(label).Style(grow, ellipsis)
				ui.Show(func() bool { return selected.Get() == v }, func() {
					ui.Icon(lucide.Check()).Style(s.Size(14), s.TextColor(accent), s.MarginLeft(8))
				})
			})
		}
	})
	return trigger
}

func (m *Model) feedback(ctx *ui.Context) {
	ctx.SetTooltipStyle(s.Of(popup, s.Padding(4, 8), s.Radius(6), s.MaxWidth(320), s.FontSize(12), s.TextColor(secondaryText)))
	ui.ToastViewportBase(func(v ui.Element) {
		v.Style(s.Position(s.Absolute), s.Bottom(16), s.Right(16), s.Gap(8))
	}, func(t ui.ToastParts) {
		t.Root.Style(popup, s.Width(360), s.Radius(12), s.Direction(s.Horizontal), s.Gap(12), s.Padding(12, 16))
		ui.Icon(lucide.Info()).Style(s.Size(18))
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Text(t.Title).Style(s.FontSize(14), s.Width(s.Fill))
			if t.Description != "" {
				ui.Text(t.Description).Style(s.Width(s.Fill), s.FontSize(13), s.LineHeight(1.5), s.TextColor(secondaryText))
			}
		})
		t.CloseButton().Label(m.tr("close")).Style(s.Size(20), s.Radius(6), s.Cursor(s.CursorPointer),
			s.TextColor(secondaryText), s.Hover(s.Background(fillSecondary), s.TextColor(controlText)), buttonMotion).
			Children(func() { ui.Icon(lucide.X()).Style(s.Size(14)) })
	})
	ui.Watch(m.Notice.Get, func(n, _ *Toast) {
		if n != nil {
			ctx.AddToast(ui.Toast{ID: n.Key, Title: m.tr(n.Key), Description: n.Detail})
		}
	})
}
