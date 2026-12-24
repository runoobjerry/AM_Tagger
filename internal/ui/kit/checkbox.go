package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

// Checkbox renders a themed two-state checkbox with an optional visible label.
func Checkbox(checked *ui.Signal[bool], label string) ui.Element {
	return checkControl(ui.CheckboxBase(checked), label, label, func() ui.CheckState {
		if checked.Get() {
			return ui.CheckOn
		}
		return ui.CheckOff
	})
}

// TriCheckbox renders a themed tri-state checkbox (off / mixed / on) without visible text.
func TriCheckbox(state *ui.Signal[ui.CheckState], ariaLabel string) ui.Element {
	return checkControl(ui.CheckboxStateBase(state), "", ariaLabel, state.Get)
}

var (
	checkboxControlStyle = s.Of(s.Gap(8), s.Cursor(s.CursorPointer), TextBody, TonePrimary)
	checkboxBoxStyle     = s.Of(
		s.Size(16), s.NoShrink(true), s.Radius(RadiusXS), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Surface), s.TextColor(s.Palette.AccentText), s.Align(s.Center), s.Justify(s.Center),
		s.GroupHover(s.BorderColor(BorderHover)), ColorMotion,
	)
	checkboxCheckedStyle = s.Of(s.Background(Accent), s.BorderColor(Accent), s.GroupHover(s.BorderColor(Accent)))
)

func checkControl(base ui.Element, text, ariaLabel string, state func() ui.CheckState) ui.Element {
	return base.Group().Label(ariaLabel).Style(checkboxControlStyle).Children(func() {
		ui.Box().Style(checkboxBoxStyle, s.When(func() bool { return state() != ui.CheckOff }, checkboxCheckedStyle)).Children(func() {
			ui.DynamicOn(state, func(v ui.CheckState) {
				switch v {
				case ui.CheckOn:
					ui.Icon(lucide.Check()).Style(s.Size(12))
				case ui.CheckMixed:
					ui.Icon(lucide.Minus()).Style(s.Size(12))
				case ui.CheckOff:
				}
			})
		})
		if text != "" {
			ui.Text(text).Style(TextEllipsis)
		}
	})
}
