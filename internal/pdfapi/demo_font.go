package pdfapi

import (
	"image"
	"image/color"
)

var digitGlyphs = map[rune][7]uint8{
	'0': {0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110},
	'1': {0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'2': {0b01110, 0b10001, 0b00001, 0b00010, 0b00100, 0b01000, 0b11111},
	'3': {0b11111, 0b00010, 0b00100, 0b00010, 0b00001, 0b10001, 0b01110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110},
	'6': {0b00110, 0b01000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00010, 0b01100},
}

func digitWidth(s string, size float32) float32 {
	return float32(len([]rune(s))) * size * 0.78
}

func drawDigits(dst *image.RGBA, s string, x, y, size, scale float32, c color.RGBA) {
	px := size * scale / 9
	if px < 1 {
		px = 1
	}
	cx := x * scale
	cy := y * scale
	for _, r := range s {
		g, ok := digitGlyphs[r]
		if !ok {
			cx += 6 * px
			continue
		}
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if g[row]&(1<<uint(4-col)) == 0 {
					continue
				}
				fillRect(dst, cx+float32(col)*px, cy+float32(row)*px, cx+float32(col+1)*px, cy+float32(row+1)*px, c)
			}
		}
		cx += 6 * px
	}
}

func mapPoint(x, y float32, rot int, paper Size, scale float32) (float32, float32) {
	switch rot {
	case 90:
		return (paper.H - y) * scale, x * scale
	case 180:
		return (paper.W - x) * scale, (paper.H - y) * scale
	case 270:
		return y * scale, (paper.W - x) * scale
	}
	return x * scale, y * scale
}

func drawDigitsAt(dst *image.RGBA, s string, x, y, size, scale float32, rot int, paper Size, ox, oy float32, c color.RGBA) {
	px := size / 9
	cx := x
	cy := y
	for _, r := range s {
		g, ok := digitGlyphs[r]
		if !ok {
			cx += 6 * px
			continue
		}
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if g[row]&(1<<uint(4-col)) == 0 {
					continue
				}
				ax, ay := mapPoint(cx+float32(col)*px-ox, cy+float32(row)*px-oy, rot, paper, scale)
				bx, by := mapPoint(cx+float32(col+1)*px-ox, cy+float32(row+1)*px-oy, rot, paper, scale)
				fillRect(dst, min(ax, bx), min(ay, by), max(ax, bx), max(ay, by), c)
			}
		}
		cx += 6 * px
	}
}
