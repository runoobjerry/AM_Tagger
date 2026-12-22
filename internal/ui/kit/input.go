package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// InputProps configures a single-line text input with optional prefix icon, password masking and monospace font.
type InputProps struct {
	Large       bool
	Prefix      *ui.SVG
	Placeholder string
	Label       string
	Password    bool
	Monospace   bool
	Disabled    func() bool
	OnChange    func()
	OnSubmit    func()
}

// Input renders a styled text input, automatically positioning any prefix icon.
func Input(value *ui.Signal[string], p InputProps) ui.Element {
	h := float32(ControlHeight)
	styles := []s.Attr{Field}
	if p.Monospace {
		styles = append(styles, TextCode)
	}
	if p.Large {
		h = ControlHeightLG
		styles = append(styles, s.Height(h))
	}

	buildInput := func(extra ...s.Attr) *ui.TextInputElement {
		el := ui.TextInput(value)
		if p.Placeholder != "" {
			el.Placeholder(p.Placeholder)
		}
		if p.Label != "" {
			el.Label(p.Label)
		}
		if p.Password {
			el.Password(true)
		}
		if p.Disabled != nil {
			el.Disabled(p.Disabled)
		}
		if p.OnChange != nil {
			el.OnChange(p.OnChange)
		}
		if p.OnSubmit != nil {
			el.OnSubmit(p.OnSubmit)
		}
		all := make([]s.Attr, 0, len(styles)+len(extra))
		all = append(all, styles...)
		all = append(all, extra...)
		el.Style(all...)
		return el
	}

	if p.Prefix == nil {
		return buildInput().Element
	}

	iconSize := float32(16)
	if p.Large {
		iconSize = 18
	}
	iconTop := (h - iconSize) / 2
	leftPad := 12 + iconSize + 8

	wrapper := ui.Box()
	wrapper.Children(func() {
		buildInput(s.Width(s.Fill), s.Padding(0, 12, 0, leftPad))
		ui.Icon(p.Prefix).Style(s.Position(s.Absolute), s.Left(12), s.Top(iconTop), s.Size(iconSize), ToneSecondary)
	})
	return wrapper
}
