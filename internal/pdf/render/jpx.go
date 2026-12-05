package render

import (
	"errors"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter/jpx"
)

func init() {
	externalDecoders["JPXDecode"] = decodeJPX
}

func decodeJPX(r *Renderer, info *imageInfo, raw *rawImage, reduce int) error {
	red := min(max(reduce, 0), 5)
	img, err := jpx.Decode(r.ctx, info.data, red)
	if err != nil {
		return err
	}
	w, h, n := img.Width, img.Height, img.NumComps
	if w <= 0 || h <= 0 || n <= 0 {
		return errors.New("render: empty JPX image")
	}
	pix := img.Bytes8()
	if img.HasAlpha && n >= 2 {
		cn := n - 1
		col := make([]byte, w*h*cn)
		var alpha []byte
		smask, _ := cos.AsInt(r.resolve(info.dict["SMaskInData"]))
		if smask != 0 {
			alpha = make([]byte, w*h)
		}
		for i := 0; i < w*h; i++ {
			copy(col[i*cn:i*cn+cn], pix[i*n:i*n+cn])
			if alpha != nil {
				alpha[i] = pix[i*n+cn]
			}
		}
		pix, n = col, cn
		raw.alpha = alpha
	}
	if img.ColorSpace == jpx.CSsYCC && n == 3 {
		for i := 0; i+2 < len(pix); i += 3 {
			pix[i], pix[i+1], pix[i+2] = yccToRGB(pix[i], pix[i+1], pix[i+2])
		}
	}
	raw.data, raw.w, raw.h, raw.ncomp, raw.bpc = pix, w, h, n, 8
	raw.reduced = 0
	for k := 1; k <= red; k++ {
		if (info.w+(1<<k)-1)>>k == w {
			raw.reduced = k
		}
	}
	info.decode = nil
	if raw.cs == nil || raw.cs.N() != n {
		switch {
		case img.ColorSpace == jpx.CSCMYK && n == 4:
			raw.cs = color.DeviceCMYK
		case n == 1:
			raw.cs = color.DeviceGray
		case n == 3:
			raw.cs = color.DeviceRGB
		case n == 4:
			raw.cs = color.DeviceCMYK
		default:
			raw.cs = nil
		}
	}
	return nil
}

func yccToRGB(y, cb, cr uint8) (uint8, uint8, uint8) {
	yy := int32(y) * 0x10101
	c1 := int32(cb) - 128
	c2 := int32(cr) - 128
	return clipJPX16(yy + 91881*c2), clipJPX16(yy - 22554*c1 - 46802*c2), clipJPX16(yy + 116130*c1)
}

func clipJPX16(v int32) uint8 {
	if uint32(v)&0xff000000 == 0 {
		return uint8(v >> 16)
	}
	if v < 0 {
		return 0
	}
	return 255
}
