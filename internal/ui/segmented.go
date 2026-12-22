package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Lobe MyGo's filled, middle Segmented (pkg/action/segmented.go, 301314e).
// The native base retains radio-group accessibility and arrow-key navigation.
func segmented(selected *ui.Signal[int], block bool, labels ...string) ui.Element {
	parts := ui.SegmentedBase(selected)
	track := parts.Group.Style(s.Padding(3), s.Gap(4), s.Radius(radius), s.BorderWidth(1),
		s.BorderColor(borderSubtle),
		s.Background(s.Palette.Background),
		s.When(block, s.Width(s.Fill)))
	press := ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 120 * time.Millisecond, Ease: easeOut}})
	slide := ui.Animate(&ui.Transition{Match: selected, Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: easeOut}})
	track.Children(func() {
		for i, label := range labels {
			parts.Segment().Label(label).Style(
				s.Height(controlHeightSM), s.PaddingX(12), s.Radius(radiusSM), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				textBody, textMedium, toneSecondary,
				s.Checked(tonePrimary), s.Hover(tonePrimary), s.Pressed(s.Scale(0.98)), press,
				s.When(block, s.Grow(1), s.Basis(0)),
			).Children(func() {
				ui.Show(func() bool { return selected.Get() == i }, func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.ZIndex(-1),
						s.Radius(radiusSM), s.Background(elevated), slide)
				})
				ui.Text(label).Style(textEllipsis)
			})
		}
	})
	return track
}
