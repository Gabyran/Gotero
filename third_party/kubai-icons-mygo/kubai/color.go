package kubai

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DefaultColor is the accent icons take when Options.Color is unset.
var DefaultColor = style.Hex(defaultHex)

func resolveColor(t *ui.Theme, c style.Color) style.Color {
	if c.Themed() {
		if t == nil {
			t = ui.LightTheme()
		}
		return t.Resolve(c)
	}
	return c
}

func colorRGB(c style.Color) rgb { return rgb{float64(c.R), float64(c.G), float64(c.B)} }
