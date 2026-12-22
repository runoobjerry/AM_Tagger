package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/kit"
	"am-tagger/internal/ui/lucide"
)

var interfaceFont string

func appTheme(dark bool) *ui.Theme {
	return kit.Theme(dark, interfaceFont)
}

func appMark() {
	ui.Box().Style(s.Size(34), s.Background(s.Palette.Accent), s.Radius(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(lucide.Music()).Style(s.Size(21), s.TextColor(s.Palette.AccentText))
	})
}
