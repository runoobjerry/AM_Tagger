package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	buttonBase = s.Of(
		s.Height(ControlHeight), s.Padding(0, 14), s.Gap(6), s.Radius(Radius),
		TextBody, TextMedium, s.Cursor(s.CursorPointer),
		s.BorderWidth(1), s.BorderColor(s.Transparent), TonePrimary, ButtonMotion,
	)

	buttonPrimary = s.Of(buttonBase, s.Background(Accent), s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	buttonSecondary = s.Of(buttonBase, s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(BorderHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)))
	buttonFilled = s.Of(buttonBase, s.Background(FillTertiary),
		s.Hover(s.Background(FillSecondary)), s.Pressed(s.Background(Fill)))

	groupSegmentBase = s.Of(buttonBase, s.Height(s.Fill), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent),
		s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	groupSegmentLarge = s.Of(groupSegmentBase, s.PaddingX(16))
	buttonGroupBase   = s.Of(
		s.Align(s.Stretch), s.NoShrink(true), s.Radius(Radius),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Overflow(s.Clip),
		s.Hover(s.BorderColor(BorderHover)), ColorMotion,
	)

	primaryGroupSegmentBase = s.Of(buttonBase, s.Height(s.Fill), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent),
		s.TextColor(s.Palette.AccentText),
		s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	primaryGroupSegmentLarge = s.Of(primaryGroupSegmentBase, s.PaddingX(16))
	primaryButtonGroupBase   = s.Of(
		s.Align(s.Stretch), s.NoShrink(true), s.Radius(Radius),
		s.BorderWidth(1), s.BorderColor(s.Transparent), s.Background(Accent), s.Overflow(s.Clip), ColorMotion,
	)
)

// PrimaryButton renders a primary-emphasis action button.
func PrimaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return ui.PrimaryButton(label).Style(buttonPrimary).OnClick(onClick)
}

// SecondaryButton renders a bordered secondary action button.
func SecondaryButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return ui.Button(label).Style(buttonSecondary).OnClick(onClick)
}

// FilledButton renders a subtle filled action button.
func FilledButton[T ui.StringValue](label T, onClick func()) ui.Element {
	return ui.Button(label).Style(buttonFilled).OnClick(onClick)
}

// IconButton renders a square toolbar icon button with tooltip and accessible label.
func IconButton(label string, icon *ui.SVG, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(
		buttonBase, s.Size(ControlHeight), s.NoShrink(true), s.Padding(0), ToneTertiary,
		s.Hover(s.Background(FillSecondary), ToneSecondary),
		s.Pressed(s.Background(FillSecondary), TonePrimary),
	).OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Size(18))
	})
}

// ButtonGroupItem describes a single segment inside a ButtonGroup.
type ButtonGroupItem struct {
	disabled func() bool
	render   func(h float32, seg s.Attr, disabled func() bool)
}

// Disabled attaches a reactive disabled predicate to a ButtonGroupItem.
func (item ButtonGroupItem) Disabled(fn func() bool) ButtonGroupItem {
	item.disabled = fn
	return item
}

// GroupItem creates a labeled icon segment for ButtonGroup.
func GroupItem[T ui.StringValue](label T, icon *ui.SVG, onClick func()) ButtonGroupItem {
	return ButtonGroupItem{
		render: func(_ float32, seg s.Attr, disabled func() bool) {
			el := ui.ButtonBase().Label(label).Style(seg).OnClick(onClick)
			if disabled != nil {
				el.Disabled(disabled)
			}
			el.Children(func() {
				ui.Icon(icon).Style(s.Size(16))
				ui.Text(label).Style(TextEllipsis)
			})
		},
	}
}

// GroupLoadingItem creates a labeled icon segment that swaps to a spinner while loading is true.
func GroupLoadingItem(label, loadingLabel string, icon *ui.SVG, loading func() bool, onClick func()) ButtonGroupItem {
	return ButtonGroupItem{
		render: func(_ float32, seg s.Attr, disabled func() bool) {
			el := ui.ButtonBase().Label(func() string {
				if loading() {
					return loadingLabel
				}
				return label
			}).Style(seg).OnClick(onClick)
			if disabled != nil {
				el.Disabled(disabled)
			}
			el.Children(func() {
				ui.Show(loading, func() {
					ui.Spinner().Style(s.Size(16), s.TextColor(s.Palette.AccentText))
					ui.Text(loadingLabel).Style(TextEllipsis)
				}, func() {
					ui.Icon(icon).Style(s.Size(16))
					ui.Text(label).Style(TextEllipsis)
				})
			})
		},
	}
}

// GroupIcon creates a square icon-only segment for ButtonGroup.
func GroupIcon(label string, icon *ui.SVG, onClick func()) ButtonGroupItem {
	return ButtonGroupItem{
		render: func(h float32, seg s.Attr, disabled func() bool) {
			el := ui.ButtonBase().Label(label).Tooltip(label).Style(seg, s.Width(h), s.Padding(0)).OnClick(onClick)
			if disabled != nil {
				el.Disabled(disabled)
			}
			el.Children(func() {
				ui.Icon(icon).Style(s.Size(16))
			})
		},
	}
}

// ButtonGroup renders adjacent bordered button segments separated by 1px dividers.
func ButtonGroup(large bool, items ...ButtonGroupItem) ui.Element {
	return buttonGroup(large, false, items...)
}

// PrimaryButtonGroup renders adjacent primary-emphasis button segments separated by subtle 1px dividers.
func PrimaryButtonGroup(large bool, items ...ButtonGroupItem) ui.Element {
	return buttonGroup(large, true, items...)
}

func buttonGroup(large, primary bool, items ...ButtonGroupItem) ui.Element {
	h := float32(ControlHeight)
	base := buttonGroupBase
	seg := groupSegmentBase
	divider := s.Background(s.Palette.Border)
	if primary {
		base = primaryButtonGroupBase
		seg = primaryGroupSegmentBase
		divider = s.Background(s.RGBA(255, 255, 255, 0.22))
	}
	if large {
		h = ControlHeightLG
		if primary {
			seg = primaryGroupSegmentLarge
		} else {
			seg = groupSegmentLarge
		}
	}

	group := ui.Row().Role(ui.RoleGroup).Style(base, s.Height(h))
	group.Children(func() {
		for i, item := range items {
			if i > 0 {
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.NoShrink(true), divider)
			}
			item.render(h, seg, item.disabled)
		}
	})
	return group
}
