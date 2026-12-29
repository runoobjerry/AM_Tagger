package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FormSection renders a titled settings section with an icon header and subtle divider.
func FormSection(icon *ui.SVG, title string, body func()) {
	FormSectionActions(icon, title, nil, body)
}

// FormSectionActions renders a titled settings section with optional right-aligned header actions.
func FormSectionActions(icon *ui.SVG, title string, actions, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(Row, s.Width(s.Fill)).Children(func() {
				ui.Icon(icon).Style(s.Size(16), ToneSecondary)
				ui.Text(title).Style(TextSubtitle, Grow)
				if actions != nil {
					actions()
				}
			})
			ui.Divider().Style(s.Background(BorderSubtle))
		})
		body()
	})
}

// FormRow renders a horizontal setting row with a title/description on the left and a control on the right.
func FormRow(label, desc string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Column().Style(Grow, s.Gap(2)).Children(func() {
			ui.Text(label).Style(TextBody, TextMedium)
			ui.Text(desc).Style(TextCaption, ToneSecondary)
		})
		control()
	})
}

// Empty renders a centered empty-state placeholder. When title is non-empty, it renders
// a hero tinted icon badge with title and description; otherwise it renders a compact icon and caption.
func Empty[T ui.StringValue](icon *ui.SVG, title string, desc T) {
	if title != "" {
		ui.Column().Style(Grow, s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Size(72), s.Radius(22), s.Background(Tint), s.Align(s.Center), s.Justify(s.Center), s.MarginBottom(8)).Children(func() {
				ui.Icon(icon).Style(s.Size(36), ToneAccent)
			})
			ui.Text(title).Style(TextTitle)
			ui.Text(desc).Style(TextBody, ToneSecondary)
		})
		return
	}
	ui.Column().Style(Grow, s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
		ui.Icon(icon).Style(s.Size(44), ToneSecondary, s.Opacity(0.55))
		ui.Text(desc).Style(TextCaption, ToneSecondary, s.MaxWidth(245), s.TextAlign(s.Center), s.LineHeight(1.5))
	})
}

// Popover mounts a trigger element and a styled popup panel built on ui.PopoverBase
// with the same enter/exit motion as Select.
func Popover(trigger func(open func()) ui.Element, body func()) {
	open := ui.NewSignal(false)
	el := trigger(func() { open.Set(!open.Peek()) })
	ui.PopoverBase(el, open, func(panel ui.Element) {
		// Enter lives on the layer root (children of a brand-new parent skip Enter),
		// while Exit lives on the inner card so leaveLayer keeps content mounted during exit.
		panel.Style(popupEnter)
		ui.Column().Style(Popup, popupExit, s.Gap(12)).Children(body)
	}, ui.Placement{Offset: 4})
}
