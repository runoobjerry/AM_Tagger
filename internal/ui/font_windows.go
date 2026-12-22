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

func init() {
	if err := ui.RegisterFont(inter, "Inter"); err != nil {
		panic(fmt.Errorf("register embedded Inter font: %w", err))
	}
	interfaceFont = "Inter, Microsoft YaHei UI, Microsoft YaHei"
}
