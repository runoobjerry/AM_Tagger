package ui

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
	toastFade     = ui.Animation{Duration: 200 * time.Millisecond, Ease: easeOut, NonMotion: true}
	toastSize     = ui.Animation{Duration: 150 * time.Millisecond, Ease: cssEase}
	toastPresence = s.Of(
		s.Origin(.5, 1),
		s.Enter(s.Opacity(0), s.TranslatePercent(0, 150)),
		s.Exit(s.Opacity(0), s.TranslatePercent(0, 150)),
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Colors: true, Animation: toastStack}),
	)
)

type toastEntry struct {
	id      string
	title   *ui.Signal[string]
	detail  *ui.Signal[string]
	height  *ui.Signal[float32]
	left    time.Duration
	since   time.Time
	cancel  func()
	focused bool
}

func (en *toastEntry) stop() {
	if en.cancel != nil {
		en.cancel()
		en.cancel = nil
	}
}

type toastLayout struct {
	y, scale, height float32
	collapsed        bool
}

type toastStackState struct {
	total float32
	items map[*toastEntry]toastLayout
}

type toastHost struct {
	ctx      *ui.Context
	list     *ui.Signal[[]*toastEntry]
	expanded *ui.Signal[bool]
	layout   *ui.Memo[toastStackState]
	hover    bool
}

func (m *Model) toastHost(ctx *ui.Context) {
	h := &toastHost{
		ctx:      ctx,
		list:     ui.NewSignalFunc[[]*toastEntry](nil, nil),
		expanded: ui.NewSignal(false),
	}
	h.layout = ui.NewMemoFunc(h.computeLayout, func(a, b toastStackState) bool { return false })
	ui.OnCleanup(func() {
		for _, en := range h.list.Peek() {
			en.stop()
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
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Dynamic(func() s.Attr {
				return s.Height(h.layout.Get().total)
			}))
			ui.For(h.shown, func(en *toastEntry) *toastEntry { return en }, func(en *toastEntry) {
				m.toastCard(h, en)
			})
		})
	}, func(ui.ToastParts) {})

	ui.Watch(m.Notice.Get, func(n, _ *Toast) {
		if n != nil {
			h.add(n.Key, m.trf(n.Key, n.Args), n.Detail)
		}
	})
}

func (h *toastHost) shown() []*toastEntry {
	l := h.list.Get()
	return l[max(len(l)-toastLimit, 0):]
}

func (h *toastHost) computeLayout() toastStackState {
	toasts := h.shown()
	n := len(toasts)
	if n == 0 {
		return toastStackState{}
	}
	expanded := h.expanded.Get()
	front := toasts[n-1].height.Get()
	items := make(map[*toastEntry]toastLayout, n)
	var offset float32
	for k := n - 1; k >= 0; k-- {
		en := toasts[k]
		depth := n - 1 - k
		eh := en.height.Get()
		if expanded {
			items[en] = toastLayout{y: offset, scale: 1, height: eh}
		} else {
			scale := 1 - 0.05*float32(depth)
			th := eh
			if depth > 0 && front > 0 {
				th = front
			}
			items[en] = toastLayout{
				y:         float32(depth)*toastPeek + (1-scale)*front,
				scale:     scale,
				height:    th,
				collapsed: depth > 0,
			}
		}
		offset += eh + toastGap
	}
	var total float32
	switch {
	case expanded:
		total = offset - toastGap
	case front > 0:
		total = front + toastPeek*float32(n-1)
	}
	return toastStackState{total: total, items: items}
}

func (h *toastHost) add(id, title, detail string) {
	list := slices.Clone(h.list.Peek())
	if i := slices.IndexFunc(list, func(o *toastEntry) bool { return o.id == id }); i >= 0 {
		en := list[i]
		en.stop()
		en.title.Set(title)
		en.detail.Set(detail)
		en.left = toastTimeout
		list = append(slices.Delete(list, i, i+1), en)
	} else {
		list = append(list, &toastEntry{
			id:     id,
			title:  ui.NewSignal(title),
			detail: ui.NewSignal(detail),
			height: ui.NewSignal(float32(0)),
			left:   toastTimeout,
		})
	}
	h.list.Set(list)
	h.timers()

	say := title
	if detail != "" {
		say += ". " + detail
	}
	h.ctx.Announce(say)
}

func (h *toastHost) close(en *toastEntry) {
	list := h.list.Peek()
	i := slices.Index(list, en)
	if i < 0 {
		return
	}
	en.stop()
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
			en.stop()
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

func (m *Model) toastCard(h *toastHost, en *toastEntry) {
	yAnim := ui.NewAnimated(0, toastStack)
	scaleAnim := ui.NewAnimated(1, toastStack)
	contentAnim := ui.NewAnimated(1, toastFade)
	heightAnim := ui.NewAnimated(0, toastSize)
	heightReady := false

	ui.Watch(func() toastLayout {
		if l, ok := h.layout.Get().items[en]; ok {
			return l
		}
		return toastLayout{scale: 1}
	}, func(l, _ toastLayout) {
		yAnim.Set(-l.y)
		scaleAnim.Set(l.scale)
		if l.collapsed {
			contentAnim.Set(0)
		} else {
			contentAnim.Set(1)
		}
		if l.height > 0 {
			if !heightReady {
				heightReady = true
				heightAnim.Jump(l.height)
			} else {
				heightAnim.Set(l.height)
			}
		}
	})

	root := ui.Column().Role(ui.RoleStatus).Label(en.title.Get).
		Style(
			popup, toastPresence,
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0),
			s.Padding(0), s.Radius(radiusLG), s.Overflow(s.Clip),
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
				ui.Icon(lucide.Info()).Style(s.Size(18))
			})
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text(en.title).Style(textBody, textMedium, s.LineHeight(1.5), s.Width(s.Fill))
				ui.Show(func() bool { return en.detail.Get() != "" }, func() {
					ui.Text(en.detail).Style(s.Width(s.Fill), textBody, s.LineHeight(1.5), toneSecondary)
				})
			})
			ui.ButtonBase().Label(func() string { _ = m.Language.Get(); return m.tr("close") }).
				Style(s.Size(20), s.NoShrink(true), s.Radius(radiusSM), s.Cursor(s.CursorPointer),
					toneSecondary, s.Hover(s.Background(fillSecondary), tonePrimary), buttonMotion).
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
