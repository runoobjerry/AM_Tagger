package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

var (
	modalExitEase = ui.CubicBezier(.4, 0, 1, 1)
	modalDenyEase = ui.CubicBezier(.36, .66, .04, 1)

	modalBackdrop = s.Of(
		s.Padding(24),
		s.Background(s.RGBA(0, 0, 0, 0.4)),
		s.Enter(s.Opacity(1), s.Background(s.RGBA(0, 0, 0, 0))),
		s.Exit(s.Opacity(1), s.Background(s.RGBA(0, 0, 0, 0))),
		ui.Animate(&ui.Transition{
			Colors:       true,
			Animation:    ui.Animation{Duration: 180 * time.Millisecond, Ease: SoftEase},
			ExitDuration: 120 * time.Millisecond,
			ExitEase:     modalExitEase,
		}),
	)
	modalPanel = s.Of(
		s.Width(550), s.Gap(14), s.Padding(16),
		s.Background(Elevated), s.Radius(RadiusLG), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: s.RGBA(0, 0, 0, 0.25)}),
		s.Enter(s.Opacity(0), s.Y(8)),
		s.Exit(s.Opacity(0), s.Y(6)),
		ui.Animate(&ui.Transition{
			Opacity:      true,
			Pose:         true,
			Animation:    ui.Animation{Duration: 220 * time.Millisecond, Ease: SoftEase},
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
)

// ModalSpec declares a single dialog mounted by ModalHost.
type ModalSpec struct {
	Kind     string
	Width    float32
	Padding  float32
	Gap      float32
	CanClose func() bool
	Body     func(dismiss func())
}

// ModalHost mounts a set of mutually exclusive dialogs keyed by active.
// If a dialog's CanClose returns false on dismissal, ModalHost keeps it open and plays a deny shake.
func ModalHost(active *ui.Signal[string], specs ...ModalSpec) {
	type entry struct {
		spec ModalSpec
		open *ui.Signal[bool]
		deny *ui.Signal[int]
	}

	entries := make(map[string]*entry, len(specs))
	closeActive := func() { active.Set("") }

	for _, spec := range specs {
		en := &entry{
			spec: spec,
			open: ui.NewSignal(active.Peek() == spec.Kind),
		}
		if spec.CanClose != nil {
			en.deny = ui.NewSignal(0)
		}
		entries[spec.Kind] = en

		ui.Watch(en.open.Get, func(on, _ bool) {
			if !on && active.Peek() == spec.Kind {
				if spec.CanClose != nil && !spec.CanClose() {
					en.open.Set(true)
					en.deny.Set(en.deny.Peek() + 1)
					return
				}
				active.Set("")
			}
		})

		ui.DialogBase(en.open, func(backdrop, panel ui.Element) {
			backdrop.Style(modalBackdrop)
			panel.Style(modalPanel)
			if spec.Width > 0 {
				panel.Style(s.Width(spec.Width))
			}
			if spec.Padding > 0 {
				panel.Style(s.Padding(spec.Padding))
			}
			if spec.Gap > 0 {
				panel.Style(s.Gap(spec.Gap))
			}
			if en.deny != nil {
				denyX := ui.NewAnimated(0, ui.Animation{})
				panel.Style(ui.LivePose(ui.AnimatedPose{X: denyX}))
				seen := en.deny.Peek()
				ui.Watch(en.deny.Get, func(n, _ int) {
					if n != seen {
						seen = n
						denyX.Play(modalDenyKeyframes)
					}
				})
			}
			if spec.Body != nil {
				spec.Body(closeActive)
			}
		})
	}

	ui.Watch(active.Get, func(current, last string) {
		if current == "" && last != "" {
			if en, ok := entries[last]; ok && en.spec.CanClose != nil && !en.spec.CanClose() {
				active.Set(last)
				en.deny.Set(en.deny.Peek() + 1)
				return
			}
		}
		for k, en := range entries {
			en.open.Set(k == current)
		}
	})
}

// ModalHeader renders a standard dialog header with an icon title, optional extra actions, and an optional close icon button.
func ModalHeader[T ui.StringValue](icon *ui.SVG, title T, closeLabel string, onClose func(), extra func()) {
	ui.Row().Style(Row, s.Width(s.Fill)).Children(func() {
		SectionTitle(icon, title)
		ui.Box().Style(Grow)
		if extra != nil {
			extra()
		}
		if onClose != nil {
			IconButton(closeLabel, lucide.X(), onClose)
		}
	})
}
