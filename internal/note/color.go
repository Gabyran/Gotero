package note

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

var cssNamedColors = map[string]string{
	"black":          "#000000",
	"white":          "#ffffff",
	"red":            "#ff0000",
	"green":          "#008000",
	"blue":           "#0000ff",
	"yellow":         "#ffff00",
	"orange":         "#ffa500",
	"purple":         "#800080",
	"pink":           "#ffc0cb",
	"brown":          "#a52a2a",
	"gray":           "#808080",
	"grey":           "#808080",
	"darkgray":       "#a9a9a9",
	"darkgrey":       "#a9a9a9",
	"lightgray":      "#d3d3d3",
	"lightgrey":      "#d3d3d3",
	"silver":         "#c0c0c0",
	"maroon":         "#800000",
	"olive":          "#808000",
	"lime":           "#00ff00",
	"aqua":           "#00ffff",
	"cyan":           "#00ffff",
	"teal":           "#008080",
	"navy":           "#000080",
	"fuchsia":        "#ff00ff",
	"magenta":        "#ff00ff",
	"gold":           "#ffd700",
	"crimson":        "#dc143c",
	"darkred":        "#8b0000",
	"darkgreen":      "#006400",
	"darkblue":       "#00008b",
	"indigo":         "#4b0082",
	"violet":         "#ee82ee",
	"coral":          "#ff7f50",
	"tomato":         "#ff6347",
	"steelblue":      "#4682b4",
	"slategray":      "#708090",
	"slategrey":      "#708090",
	"darkslategray":  "#2f4f4f",
	"darkslategrey":  "#2f4f4f",
	"dimgray":        "#696969",
	"dimgrey":        "#696969",
	"forestgreen":    "#228b22",
	"royalblue":      "#4169e1",
	"dodgerblue":     "#1e90ff",
	"deepskyblue":    "#00bfff",
	"skyblue":        "#87ceeb",
	"seagreen":       "#2e8b57",
	"chocolate":      "#d2691e",
	"sienna":         "#a0522d",
	"peru":           "#cd853f",
	"tan":            "#d2b48c",
	"beige":          "#f5f5dc",
	"ivory":          "#fffff0",
	"khaki":          "#f0e68c",
	"lavender":       "#e6e6fa",
	"plum":           "#dda0dd",
	"orchid":         "#da70d6",
	"salmon":         "#fa8072",
	"turquoise":      "#40e0d0",
	"wheat":          "#f5deb3",
	"whitesmoke":     "#f5f5f5",
	"lightyellow":    "#ffffe0",
	"lightblue":      "#add8e6",
	"lightgreen":     "#90ee90",
	"lightpink":      "#ffb6c1",
	"lightcoral":     "#f08080",
	"mistyrose":      "#ffe4e1",
	"aliceblue":      "#f0f8ff",
	"honeydew":       "#f0fff0",
	"mintcream":      "#f5fffa",
	"lemonchiffon":   "#fffacd",
	"papayawhip":     "#ffefd5",
	"seashell":       "#fff5ee",
	"snow":           "#fffafa",
	"cornsilk":       "#fff8dc",
	"oldlace":        "#fdf5e6",
	"linen":          "#faf0e6",
	"antiquewhite":   "#faebd7",
	"blanchedalmond": "#ffebcd",
	"bisque":         "#ffe4c4",
	"peachpuff":      "#ffdab9",
	"navajowhite":    "#ffdead",
	"moccasin":       "#ffe4b5",
}

const defaultMarkColorHex = "#fff3a3"

func parseCSSColor(s string) (ui.Color, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" || s == "transparent" || s == "inherit" || s == "initial" || s == "unset" || s == "currentcolor" {
		return ui.Color{}, false
	}
	if hex, ok := cssNamedColors[s]; ok {
		s = hex
	}
	if strings.HasPrefix(s, "#") {
		h := s[1:]
		if len(h) == 3 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
		} else if len(h) == 4 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2], h[3], h[3]})
		}
		if len(h) != 6 && len(h) != 8 {
			return ui.Color{}, false
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ui.Color{}, false
		}
		if len(h) == 8 {
			a := uint8(v)
			if a == 0 {
				return ui.Color{}, false
			}
			return ui.Color{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: a}, true
		}
		return ui.RGB(uint8(v>>16), uint8(v>>8), uint8(v)), true
	}
	if inner, ok := strings.CutPrefix(s, "rgba("); ok {
		s = "rgb(" + inner
	}
	if inner, ok := strings.CutPrefix(s, "rgb("); ok {
		if !strings.HasSuffix(inner, ")") {
			return ui.Color{}, false
		}
		inner = strings.TrimSuffix(inner, ")")
		parts := strings.FieldsFunc(inner, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(parts) < 3 || len(parts) > 4 {
			return ui.Color{}, false
		}
		var c [4]float64
		c[3] = 1
		for i, p := range parts {
			f, err := strconv.ParseFloat(strings.TrimSuffix(p, "%"), 64)
			if err != nil {
				return ui.Color{}, false
			}
			if strings.HasSuffix(p, "%") {
				if i == 3 {
					f /= 100
				} else {
					f = f / 100 * 255
				}
			}
			c[i] = f
		}
		if c[3] <= 0 {
			return ui.Color{}, false
		}
		clamp := func(v float64) uint8 {
			if v < 0 {
				return 0
			}
			if v > 255 {
				return 255
			}
			return uint8(v + 0.5)
		}
		if c[3] > 1 {
			c[3] = 1
		}
		return ui.RGBA(clamp(c[0]), clamp(c[1]), clamp(c[2]), float32(c[3])), true
	}
	return ui.Color{}, false
}

func formatCSSColor(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d, %d, %d, %.3g)", c.R, c.G, c.B, float32(c.A)/255)
}
