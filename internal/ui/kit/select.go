package kit

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

var (
	selectExitEase    = ui.CubicBezier(.4, 0, 1, 1)
	selectPopupEnter  = s.Of(
		s.Enter(s.Opacity(0), s.Scale(.96), s.Y(-4)),
		ui.Animate(&ui.Transition{
			Opacity:   true,
			Pose:      true,
			Flip:      true,
			Animation: ui.Animation{Duration: 160 * time.Millisecond, Ease: SoftEase},
		}),
	)
	selectPopupExit = s.Of(
		s.Exit(s.Opacity(0), s.Scale(.96), s.Y(-4)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			ExitDuration: 110 * time.Millisecond,
			ExitEase:     selectExitEase,
		}),
	)
)

// Select renders a themed dropdown built on ui.SelectBase for any comparable option type.
func Select[T comparable](selected *ui.Signal[T], options []T, format func(T) string) ui.Element {
	if format == nil {
		format = func(v T) string { return fmt.Sprint(v) }
	}
	sel := ui.SelectBase(selected)
	current := func() string { return format(selected.Get()) }
	trigger := sel.Trigger.Value(current).Style(Field, s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.When(sel.Open, FieldFocus, s.Hover(FieldFocus)))
	trigger.Children(func() {
		ui.Text(current).Style(Grow, TextEllipsis)
		ui.Icon(lucide.ChevronDown()).Style(s.Size(16), s.NoShrink(true), ToneSecondary,
			s.When(sel.Open, s.Rotate(180)), ui.Animate(&ui.Transition{Pose: true, Animation: ControlMotion}))
	})
	sel.Popup(func(panel ui.Element) {
		// Enter lives on the layer root (children of a brand-new parent skip Enter),
		// while Exit lives on the inner card so leaveLayer keeps options mounted during exit.
		panel.Style(selectPopupEnter)
		ui.Column().Style(Popup, selectPopupExit, s.Width(s.Fill), s.Padding(4), s.MaxHeight(256), s.Overflow(s.Scroll)).Children(func() {
			for _, v := range options {
				label := format(v)
				sel.Item(v).Label(label).Style(s.Padding(6, 12), s.MinHeight(ControlHeight), s.Gap(8), s.Align(s.Center), s.AlignSelf(s.Stretch),
					TextBody, s.Radius(RadiusSM), s.Cursor(s.CursorPointer), s.Focused(s.Background(FillTertiary)), ColorMotion).Children(func() {
					ui.Text(label).Style(Grow, TextEllipsis)
					ui.Show(func() bool { return selected.Get() == v }, func() {
						ui.Icon(lucide.Check()).Style(s.Size(14), s.TextColor(Accent), s.MarginLeft(8))
					})
				})
			}
		})
	})
	return trigger
}
