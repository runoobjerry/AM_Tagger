package ui

import (
	_ "embed"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"am-tagger/internal/ui/kit"
)

//go:embed app_icon.png
var appIconPNG []byte

var (
	interfaceFont string
	appIconOnce   sync.Once
	appIconBitmap *ui.Bitmap
)

func appTheme(dark bool) *ui.Theme {
	return kit.Theme(dark, interfaceFont)
}

func appIcon() *ui.Bitmap {
	appIconOnce.Do(func() {
		appIconBitmap, _ = ui.DecodeBitmapScaled(appIconPNG, 128)
	})
	return appIconBitmap
}

func appMark() {
	ui.Image(appIcon()).Style(s.Size(34))
}
