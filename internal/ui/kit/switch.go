package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	switchTrackStyle = s.Of(
		s.Width(40), s.Height(22), s.NoShrink(true), s.Padding(2), s.Radius(99),
		s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Background(Fill), s.Hover(s.Background(BorderHover)), ColorMotion,
	)
	switchTrackOnStyle = s.Of(
		s.Background(Accent), s.Hover(s.Background(s.Palette.AccentHover)),
	)
	switchThumbStyle = s.Of(
		s.Size(18), s.Radius(99), s.Background(s.Palette.AccentText),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, .2)}),
		ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: EaseOut}}),
	)
	switchThumbOnStyle = s.Translate(18, 0)
)

// Switch renders a Lobe-style toggle switch built on MyGo's native SwitchBase.
func Switch(on *ui.Signal[bool], ariaLabel string) ui.Element {
	return ui.SwitchBase(on).Label(ariaLabel).Style(
		switchTrackStyle,
		s.When(on.Get, switchTrackOnStyle),
	).Children(func() {
		ui.Box().Style(switchThumbStyle, s.When(on.Get, switchThumbOnStyle))
	})
}
