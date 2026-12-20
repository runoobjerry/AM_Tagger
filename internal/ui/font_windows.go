package ui

import (
	_ "embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// Inter 4.1, SIL OFL 1.1. Only Windows builds include the font.
//
//go:embed fonts/InterVariable.ttf
var inter []byte

//go:embed fonts/LICENSE.txt
var interLicense string

func init() {
	if err := ui.RegisterFont(inter, "Inter"); err != nil {
		panic(fmt.Errorf("register embedded Inter font: %w", err))
	}
	fontLicense = interLicense
	interfaceFont = "Inter, Microsoft YaHei UI, Microsoft YaHei"
}
