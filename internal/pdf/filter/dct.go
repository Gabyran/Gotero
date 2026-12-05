package filter

import (
	"bytes"
	"context"
	"errors"
	"image"
	"runtime"
	"sync"

	"gotero/internal/pdf/filter/jpeg"
)

type JPEGInfo struct {
	Width, Height int
	Comps         int
	Adobe         bool
	Transform     int
}

func ScanJPEG(data []byte) (JPEGInfo, int) {
	var info JPEGInfo
	info.Transform = -1
	sof := -1
	i := 0
	for i < len(data)-1 && !(data[i] == 0xFF && data[i+1] == 0xD8) {
		i++
	}
	start := i
	i += 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			i++
			continue
		}
		m := data[i+1]
		if m == 0xFF {
			i++
			continue
		}
		if m == 0xD8 || m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
			i += 2
			continue
		}
		if m == 0xD9 || m == 0xDA {
			break
		}
		n := int(data[i+2])<<8 | int(data[i+3])
		seg := data[i+4 : min(len(data), i+2+n)]
		switch {
		case m == 0xEE && len(seg) >= 12 && string(seg[:5]) == "Adobe":
			info.Adobe = true
			info.Transform = int(seg[11])
		case m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC:
			if sof < 0 && len(seg) >= 6 {
				sof = i
				info.Height = int(seg[1])<<8 | int(seg[2])
				info.Width = int(seg[3])<<8 | int(seg[4])
				info.Comps = int(seg[5])
			}
		}
		i += 2 + n
	}
	return info, start
}

func patchJPEG(data []byte, start int, info JPEGInfo, transform int) []byte {
	if info.Adobe || transform < 0 {
		return data[start:]
	}
	out := make([]byte, len(data)-start+16)
	out[0], out[1] = data[start], data[start+1]
	copy(out[2:18], []byte{0xFF, 0xEE, 0, 14, 'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, byte(transform)})
	copy(out[18:], data[start+2:])
	return out
}

func DCT(data []byte, colorTransform int) (pix []byte, w, h, n int, err error) {
	return DCTScaled(nil, data, colorTransform, 1)
}

func DCTScaled(ctx context.Context, data []byte, colorTransform, denom int) (pix []byte, w, h, n int, err error) {
	info, start := ScanJPEG(data)
	if info.Comps == 0 {
		return nil, 0, 0, 0, errors.New("filter: DCT missing SOF")
	}
	tr := -1
	if !info.Adobe {
		switch info.Comps {
		case 3:
			if colorTransform == 0 {
				tr = 0
			} else {
				tr = 1
			}
		case 4:
			if colorTransform == 1 {
				tr = 2
			} else {
				tr = 0
			}
		}
	}
	src := patchJPEG(data, start, info, tr)
	img, err := jpeg.DecodeScaledContext(ctx, bytes.NewReader(src), denom)
	if err != nil && !bytes.HasSuffix(src, []byte{0xFF, 0xD9}) {
		fixed := make([]byte, len(src)+2)
		copy(fixed, src)
		fixed[len(src)] = 0xFF
		fixed[len(src)+1] = 0xD9
		img, err = jpeg.DecodeScaledContext(ctx, bytes.NewReader(fixed), denom)
	}
	if err != nil {
		return nil, 0, 0, 0, err
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	switch m := img.(type) {
	case *image.Gray:
		n = 1
		pix = m.Pix
		if m.Stride != w {
			for y := 1; y < h; y++ {
				copy(pix[y*w:(y+1)*w], m.Pix[y*m.Stride:])
			}
		}
		pix = pix[: w*h : w*h]
	case *image.YCbCr:
		n = 3
		pix = ycbcrToRGB(m, w, h)
	case *image.RGBA:
		n = 3
		pix = make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			s := m.Pix[y*m.Stride:]
			row := pix[y*w*3 : (y+1)*w*3]
			for x := 0; x < w; x++ {
				row[3*x], row[3*x+1], row[3*x+2] = s[4*x], s[4*x+1], s[4*x+2]
			}
		}
	case *image.CMYK:
		n = 4
		pix = make([]byte, w*h*4)
		for y := 0; y < h; y++ {
			s := m.Pix[y*m.Stride : y*m.Stride+4*w]
			row := pix[y*w*4 : (y+1)*w*4]
			for i, v := range s {
				row[i] = 255 - v
			}
		}
	default:
		return nil, 0, 0, 0, errors.New("filter: DCT unsupported color model")
	}
	return pix, w, h, n, nil
}

func ycbcrToRGB(m *image.YCbCr, w, h int) []byte {
	pix := make([]byte, w*h*3)
	b := m.Bounds()
	runStrip := func(y0, y1 int) {
		switch m.SubsampleRatio {
		case image.YCbCrSubsampleRatio420:
			// Process 2 rows x 2 cols per chroma sample (amortizes chroma multiplies 4x).
			pairs := w >> 1
			oddW := w&1 != 0
			y := y0
			if y < y1 && (y+b.Min.Y)&1 != 0 {
				ycbcrRow2x(m, b.Min.X, b.Min.Y+y, w, pairs, oddW, pix[y*w*3:(y+1)*w*3])
				y++
			}
			for ; y+1 < y1; y += 2 {
				yOff0 := m.YOffset(b.Min.X, b.Min.Y+y)
				yOff1 := m.YOffset(b.Min.X, b.Min.Y+y+1)
				cOff := m.COffset(b.Min.X, b.Min.Y+y)
				yr0 := m.Y[yOff0 : yOff0+w]
				yr1 := m.Y[yOff1 : yOff1+w]
				cbr := m.Cb[cOff:]
				crr := m.Cr[cOff:]
				d0 := pix[y*w*3 : (y+1)*w*3]
				d1 := pix[(y+1)*w*3 : (y+2)*w*3]
				for p := 0; p < pairs; p++ {
					c1 := int32(cbr[p]) - 128
					c2 := int32(crr[p]) - 128
					dr := 91881 * c2
					dg := -22554*c1 - 46802*c2
					db := 116130 * c1
					x := p << 1
					o := x * 3
					yy00 := int32(yr0[x]) * 0x10101
					yy01 := int32(yr0[x+1]) * 0x10101
					yy10 := int32(yr1[x]) * 0x10101
					yy11 := int32(yr1[x+1]) * 0x10101
					d0[o] = clip16(yy00 + dr)
					d0[o+1] = clip16(yy00 + dg)
					d0[o+2] = clip16(yy00 + db)
					d0[o+3] = clip16(yy01 + dr)
					d0[o+4] = clip16(yy01 + dg)
					d0[o+5] = clip16(yy01 + db)
					d1[o] = clip16(yy10 + dr)
					d1[o+1] = clip16(yy10 + dg)
					d1[o+2] = clip16(yy10 + db)
					d1[o+3] = clip16(yy11 + dr)
					d1[o+4] = clip16(yy11 + dg)
					d1[o+5] = clip16(yy11 + db)
				}
				if oddW {
					c1 := int32(cbr[pairs]) - 128
					c2 := int32(crr[pairs]) - 128
					dr := 91881 * c2
					dg := -22554*c1 - 46802*c2
					db := 116130 * c1
					o := (w - 1) * 3
					yy0 := int32(yr0[w-1]) * 0x10101
					yy1 := int32(yr1[w-1]) * 0x10101
					d0[o], d0[o+1], d0[o+2] = clip16(yy0+dr), clip16(yy0+dg), clip16(yy0+db)
					d1[o], d1[o+1], d1[o+2] = clip16(yy1+dr), clip16(yy1+dg), clip16(yy1+db)
				}
			}
			if y < y1 {
				ycbcrRow2x(m, b.Min.X, b.Min.Y+y, w, pairs, oddW, pix[y*w*3:(y+1)*w*3])
			}
		case image.YCbCrSubsampleRatio422:
			pairs := w >> 1
			oddW := w&1 != 0
			for y := y0; y < y1; y++ {
				ycbcrRow2x(m, b.Min.X, b.Min.Y+y, w, pairs, oddW, pix[y*w*3:(y+1)*w*3])
			}
		case image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio440:
			for y := y0; y < y1; y++ {
				yOff := m.YOffset(b.Min.X, b.Min.Y+y)
				cOff := m.COffset(b.Min.X, b.Min.Y+y)
				yr := m.Y[yOff : yOff+w]
				cbr := m.Cb[cOff : cOff+w]
				crr := m.Cr[cOff : cOff+w]
				row := pix[y*w*3 : (y+1)*w*3]
				for x := 0; x < w; x++ {
					yy := int32(yr[x]) * 0x10101
					c1 := int32(cbr[x]) - 128
					c2 := int32(crr[x]) - 128
					o := x * 3
					row[o] = clip16(yy + 91881*c2)
					row[o+1] = clip16(yy - 22554*c1 - 46802*c2)
					row[o+2] = clip16(yy + 116130*c1)
				}
			}
		default:
			for y := y0; y < y1; y++ {
				row := pix[y*w*3 : (y+1)*w*3]
				for x := 0; x < w; x++ {
					yi := m.YOffset(x+b.Min.X, y+b.Min.Y)
					ci := m.COffset(x+b.Min.X, y+b.Min.Y)
					row[3*x], row[3*x+1], row[3*x+2] = ycc(m.Y[yi], m.Cb[ci], m.Cr[ci])
				}
			}
		}
	}

	workers := min(runtime.GOMAXPROCS(0), 8)
	if workers <= 1 || h < 64 || w*h < 256*256 {
		runStrip(0, h)
		return pix
	}
	var wg sync.WaitGroup
	wg.Add(workers - 1)
	for i := 0; i < workers; i++ {
		y0 := (i * h / workers) &^ 1
		y1 := ((i + 1) * h / workers) &^ 1
		if i == workers-1 {
			y1 = h
			runStrip(y0, y1)
		} else {
			go func(a, c int) {
				defer wg.Done()
				runStrip(a, c)
			}(y0, y1)
		}
	}
	wg.Wait()
	return pix
}

func ycbcrRow2x(m *image.YCbCr, minX, py, w, pairs int, oddW bool, dst []byte) {
	yOff := m.YOffset(minX, py)
	cOff := m.COffset(minX, py)
	yr := m.Y[yOff : yOff+w]
	cbr := m.Cb[cOff:]
	crr := m.Cr[cOff:]
	for p := 0; p < pairs; p++ {
		c1 := int32(cbr[p]) - 128
		c2 := int32(crr[p]) - 128
		dr := 91881 * c2
		dg := -22554*c1 - 46802*c2
		db := 116130 * c1
		x := p << 1
		o := x * 3
		yy0 := int32(yr[x]) * 0x10101
		yy1 := int32(yr[x+1]) * 0x10101
		dst[o] = clip16(yy0 + dr)
		dst[o+1] = clip16(yy0 + dg)
		dst[o+2] = clip16(yy0 + db)
		dst[o+3] = clip16(yy1 + dr)
		dst[o+4] = clip16(yy1 + dg)
		dst[o+5] = clip16(yy1 + db)
	}
	if oddW {
		c1 := int32(cbr[pairs]) - 128
		c2 := int32(crr[pairs]) - 128
		o := (w - 1) * 3
		yy := int32(yr[w-1]) * 0x10101
		dst[o] = clip16(yy + 91881*c2)
		dst[o+1] = clip16(yy - 22554*c1 - 46802*c2)
		dst[o+2] = clip16(yy + 116130*c1)
	}
}

func ycc(y, cb, cr uint8) (uint8, uint8, uint8) {
	yy := int32(y) * 0x10101
	c1 := int32(cb) - 128
	c2 := int32(cr) - 128
	r := yy + 91881*c2
	g := yy - 22554*c1 - 46802*c2
	b := yy + 116130*c1
	return clip16(r), clip16(g), clip16(b)
}

func clip16(v int32) uint8 {
	if uint32(v)&0xff000000 == 0 {
		return uint8(v >> 16)
	}
	if v < 0 {
		return 0
	}
	return 255
}
