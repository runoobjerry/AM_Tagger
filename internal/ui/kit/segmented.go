package kit

import (
	"fmt"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Segmented renders a Lobe-style filled segmented control bound directly to a comparable value signal.
// The native SegmentedBase retains radio-group accessibility and arrow-key navigation.
func Segmented[T comparable](selected *ui.Signal[T], block bool, options []T, format func(T) string) ui.Element {
	if format == nil {
		format = func(v T) string { return fmt.Sprint(v) }
	}
	idx := ui.NewSignal(max(0, slices.Index(options, selected.Peek())))
	ui.Watch(selected.Get, func(v, _ T) {
		if i := slices.Index(options, v); i >= 0 && i != idx.Peek() {
			idx.Set(i)
		}
	})

	parts := ui.SegmentedBase(idx)
	track := parts.Group.Style(s.Padding(3), s.Gap(4), s.Radius(Radius), s.BorderWidth(1),
		s.BorderColor(BorderSubtle),
		s.Background(s.Palette.Background),
		s.When(block, s.Width(s.Fill))).
		OnChange(func() {
			if i := idx.Peek(); i >= 0 && i < len(options) {
				selected.Set(options[i])
			}
		})

	press := ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: EaseOut}})
	slide := ui.Animate(&ui.Transition{Match: idx, Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: EaseOut}})
	track.Children(func() {
		for i, opt := range options {
			label := format(opt)
			parts.Segment().Label(label).Style(
				s.Height(ControlHeightSM), s.PaddingX(12), s.Radius(RadiusSM), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				TextBody, TextMedium, ToneSecondary,
				s.Checked(TonePrimary), s.Hover(TonePrimary), s.Pressed(s.Scale(0.98)), press,
				s.When(block, s.Grow(1), s.Basis(0)),
			).Children(func() {
				ui.Show(func() bool { return idx.Get() == i }, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.ZIndex(-1),
						s.Radius(RadiusSM), s.Background(Elevated), slide)
				})
				ui.Text(label).Style(TextEllipsis)
			})
		}
	})
	return track
}
