package kit

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/lucide"
)

const (
	toastWidth   = 360
	toastGap     = 12
	toastPeek    = 12
	toastLimit   = 3
	toastTimeout = 5 * time.Second
)

var (
	cssEase       = ui.CubicBezier(.25, .1, .25, 1)
	toastEase     = ui.CubicBezier(.22, 1, .36, 1)
	toastStack    = ui.Animation{Duration: 400 * time.Millisecond, Ease: toastEase}
	toastFade     = ui.Animation{Duration: 200 * time.Millisecond, Ease: EaseOut, NonMotion: true}
	toastSize     = ui.Animation{Duration: 150 * time.Millisecond, Ease: cssEase}
	toastPresence = s.Of(
		s.Origin(.5, 1),
		s.Enter(s.Opacity(0), s.TranslatePercent(0, 150)),
		s.Exit(s.Opacity(0), s.TranslatePercent(0, 150)),
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Colors: true, Animation: toastStack}),
	)
)

// ToastType classifies the semantic level of a toast notification.
type ToastType uint8

const (
	ToastInfo ToastType = iota
	ToastSuccess
	ToastWarning
	ToastError
)

// ToastItem describes a single notification pushed to a ToastController.
type ToastItem struct {
	ID     string
	Type   ToastType
	Title  string
	Detail string
}

// ToastController pushes notifications into a mounted toast host.
type ToastController struct {
	host *toastHost
}

// Push inserts or refreshes a toast card in the stack.
func (c *ToastController) Push(item ToastItem) {
	if c == nil || c.host == nil {
		return
	}
	c.host.add(item)
}

type toastEntry struct {
	id      string
	kind    *ui.Signal[ToastType]
	title   *ui.Signal[string]
	detail  *ui.Signal[string]
	height  *ui.Signal[float32]
	left    time.Duration
	since   time.Time
	cancel  func()
	focused bool
}

type toastLayout struct {
	depth     int
	y, scale  float32
	front     float32
	collapsed bool
}

type toastHost struct {
	ctx        *ui.Context
	closeLabel func() string
	list       *ui.Signal[[]*toastEntry]
	expanded   *ui.Signal[bool]
	hover      bool
}

// MountToastHost mounts a stacked-card toast viewport into the top-most overlay layer.
func MountToastHost(ctx *ui.Context, closeLabel func() string) *ToastController {
	if closeLabel == nil {
		closeLabel = func() string { return "Close" }
	}

	h := &toastHost{
		ctx:        ctx,
		closeLabel: closeLabel,
		list:       ui.NewSignalFunc[[]*toastEntry](nil, nil),
		expanded:   ui.NewSignal(false),
	}
	ui.OnCleanup(func() {
		for _, en := range h.list.Peek() {
			if en.cancel != nil {
				en.cancel()
				en.cancel = nil
			}
		}
	})

	// Mount inside ToastViewportBase's top-most overlay layer so toasts stay above modals.
	ui.ToastViewportBase(func(v ui.Element) {
		v.Hidden(true)
		anchor := ui.Box().
			Style(s.Position(s.Absolute), s.Bottom(16), s.Right(16), s.Width(toastWidth), s.Height(0)).
			OnHover(func(in bool) {
				h.hover = in
				h.timers()
			})
		anchor.Children(func() {
			// Transparent hover bridge covering the collapsed deck or expanded stack (including gaps).
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Dynamic(func() s.Attr {
				return s.Height(h.totalHeight())
			}))
			ui.For(h.shown, func(en *toastEntry) *toastEntry { return en }, func(en *toastEntry) {
				h.card(en)
			})
		})
	}, func(ui.ToastParts) {})

	return &ToastController{host: h}
}

func (h *toastHost) shown() []*toastEntry {
	l := h.list.Get()
	return l[max(len(l)-toastLimit, 0):]
}

func (h *toastHost) totalHeight() float32 {
	toasts := h.shown()
	n := len(toasts)
	if n == 0 {
		return 0
	}
	if h.expanded.Get() {
		total := float32(0)
		for _, en := range toasts {
			total += en.height.Get()
		}
		return total + toastGap*float32(max(n-1, 0))
	}
	front := toasts[n-1].height.Get()
	if front <= 0 {
		return 0
	}
	return front + toastPeek*float32(max(n-1, 0))
}

func (h *toastHost) layoutFor(target *toastEntry) toastLayout {
	toasts := h.shown()
	n := len(toasts)
	if n == 0 {
		return toastLayout{scale: 1}
	}
	expanded := h.expanded.Get()
	front := toasts[n-1].height.Get()
	offset := float32(0)
	for k := n - 1; k >= 0; k-- {
		en := toasts[k]
		depth := n - 1 - k
		if en == target {
			if expanded {
				return toastLayout{depth: depth, y: offset, scale: 1, front: front}
			}
			scale := 1 - 0.05*float32(depth)
			return toastLayout{
				depth:     depth,
				y:         float32(depth)*toastPeek + (1-scale)*front,
				scale:     scale,
				front:     front,
				collapsed: depth > 0,
			}
		}
		offset += en.height.Get() + toastGap
	}
	return toastLayout{scale: 1, front: front}
}

func (h *toastHost) add(item ToastItem) {
	list := slices.Clone(h.list.Peek())
	if i := slices.IndexFunc(list, func(o *toastEntry) bool { return o.id == item.ID }); i >= 0 {
		en := list[i]
		if en.cancel != nil {
			en.cancel()
			en.cancel = nil
		}
		en.kind.Set(item.Type)
		en.title.Set(item.Title)
		en.detail.Set(item.Detail)
		en.left = toastTimeout
		list = append(slices.Delete(list, i, i+1), en)
	} else {
		list = append(list, &toastEntry{
			id:     item.ID,
			kind:   ui.NewSignal(item.Type),
			title:  ui.NewSignal(item.Title),
			detail: ui.NewSignal(item.Detail),
			height: ui.NewSignal(float32(0)),
			left:   toastTimeout,
		})
	}
	h.list.Set(list)
	h.timers()

	say := item.Title
	if item.Detail != "" {
		say += ". " + item.Detail
	}
	h.ctx.Announce(say)
}

func (h *toastHost) close(en *toastEntry) {
	list := h.list.Peek()
	i := slices.Index(list, en)
	if i < 0 {
		return
	}
	if en.cancel != nil {
		en.cancel()
		en.cancel = nil
	}
	next := slices.Delete(slices.Clone(list), i, i+1)
	h.list.Set(next)
	if len(next) == 0 {
		h.hover = false
	}
	h.timers()
}

func (h *toastHost) timers() {
	now := h.ctx.Now()
	list := h.list.Peek()
	paused := h.hover || slices.ContainsFunc(list, func(en *toastEntry) bool { return en.focused })
	h.expanded.Set(paused && len(list) > 0)
	for _, en := range list {
		switch {
		case paused && en.cancel != nil:
			en.cancel()
			en.cancel = nil
			en.left = max(en.left-now.Sub(en.since), 0)
		case !paused && en.cancel == nil:
			en.since = now
			en.cancel = h.ctx.After(en.left, func() {
				en.cancel = nil
				h.close(en)
			})
		}
	}
}

func (h *toastHost) card(en *toastEntry) {
	init := ui.Untrack(func() toastLayout { return h.layoutFor(en) })
	yAnim := ui.NewAnimated(-init.y, toastStack)
	scaleAnim := ui.NewAnimated(init.scale, toastStack)
	initShown := float32(1)
	if init.collapsed {
		initShown = 0
	}
	contentAnim := ui.NewAnimated(initShown, toastFade)
	heightAnim := ui.NewAnimated(0, toastSize)
	heightReady := false

	ui.Watch(func() toastLayout { return h.layoutFor(en) }, func(l, _ toastLayout) {
		yAnim.Set(-l.y)
		scaleAnim.Set(l.scale)
		if l.collapsed {
			contentAnim.Set(0)
		} else {
			contentAnim.Set(1)
		}
	})
	ui.Watch(func() float32 {
		l := h.layoutFor(en)
		target := en.height.Get()
		if l.collapsed && l.front > 0 {
			target = l.front
		}
		return target
	}, func(target, _ float32) {
		if target <= 0 {
			return
		}
		if !heightReady {
			heightReady = true
			heightAnim.Jump(target)
			return
		}
		heightAnim.Set(target)
	})

	root := ui.Column().Role(ui.RoleStatus).Label(en.title.Get).
		Style(
			Popup, toastPresence,
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0),
			s.Padding(0), s.Radius(RadiusLG), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				if v := heightAnim.Get(); v > 0 {
					return s.Height(v)
				}
				return s.Attr{}
			}),
			ui.LivePose(ui.AnimatedPose{Y: yAnim, Scale: scaleAnim}),
		).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Key == ui.KeyEscape && k.Mods == 0 {
				h.close(en)
				return true
			}
			return false
		})

	var body ui.Element
	root.Children(func() {
		body = ui.Row().Style(
			s.Width(s.Fill), s.NoShrink(true), s.Align(s.Start), s.Gap(12), s.Padding(12, 16),
			ui.LiveOpacity(contentAnim),
		)
		body.Children(func() {
			ui.Row().Style(s.Height(21), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(func() *ui.SVG { return toastIcon(en.kind.Get()) }).Style(
					s.Size(18),
					s.Dynamic(func() s.Attr { return toastTone(en.kind.Get()) }),
				)
			})
			ui.Column().Style(Grow, s.Gap(4)).Children(func() {
				ui.Text(en.title).Style(TextBody, TextMedium, s.LineHeight(1.5), s.Width(s.Fill))
				ui.Show(func() bool { return en.detail.Get() != "" }, func() {
					ui.Text(en.detail).Style(s.Width(s.Fill), TextBody, s.LineHeight(1.5), ToneSecondary)
				})
			})
			ui.ButtonBase().Label(h.closeLabel).
				Style(s.Size(20), s.NoShrink(true), s.Radius(RadiusSM), s.Cursor(s.CursorPointer),
					ToneSecondary, s.Hover(s.Background(FillSecondary), TonePrimary), ButtonMotion).
				OnFocus(func(in bool) {
					en.focused = in
					h.timers()
				}).
				OnClick(func() { h.close(en) }).
				Children(func() { ui.Icon(lucide.X()).Style(s.Size(14)) })
		})
	})

	bodySize := body.Size()
	ui.Watch(bodySize.Get, func(sz, _ ui.Size) {
		if sz.Height > 0 {
			en.height.Set(sz.Height)
		}
	})
}

func toastIcon(kind ToastType) *ui.SVG {
	switch kind {
	case ToastSuccess:
		return lucide.CircleCheck()
	case ToastWarning:
		return lucide.CircleAlert()
	case ToastError:
		return lucide.CircleX()
	case ToastInfo:
		return lucide.Info()
	default:
		return lucide.Info()
	}
}

func toastTone(kind ToastType) s.Attr {
	switch kind {
	case ToastSuccess:
		return ToneSuccess
	case ToastWarning:
		return ToneWarning
	case ToastError:
		return ToneDanger
	case ToastInfo:
		return TonePrimary
	default:
		return TonePrimary
	}
}
