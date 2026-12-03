package filter

import (
	"bytes"
	"context"
	"errors"
	"image"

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
	var b bytes.Buffer
	b.Grow(len(data) + 32)
	b.Write(data[start : start+2])
	if !info.Adobe && transform >= 0 {
		b.Write([]byte{0xFF, 0xEE, 0, 14, 'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, byte(transform)})
	}
	b.Write(data[start+2:])
	return b.Bytes()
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
		src = append(src, 0xFF, 0xD9)
		img, err = jpeg.DecodeScaledContext(ctx, bytes.NewReader(src), denom)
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
		pix = make([]byte, w*h*3)
		for y := 0; y < h; y++ {
			row := pix[y*w*3 : (y+1)*w*3]
			for x := 0; x < w; x++ {
				yi := m.YOffset(x+b.Min.X, y+b.Min.Y)
				ci := m.COffset(x+b.Min.X, y+b.Min.Y)
				row[3*x], row[3*x+1], row[3*x+2] = ycc(m.Y[yi], m.Cb[ci], m.Cr[ci])
			}
		}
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
