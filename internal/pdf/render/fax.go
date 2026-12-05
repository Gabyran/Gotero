package render

import (
	"errors"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter/ccitt"
	"gotero/internal/pdf/filter/jbig2"
)

func init() {
	externalDecoders["CCITTFaxDecode"] = decodeCCITT
	externalDecoders["CCF"] = decodeCCITT
	externalDecoders["JBIG2Decode"] = decodeJBIG2
}

func decodeCCITT(r *Renderer, info *imageInfo, raw *rawImage, reduce int) error {
	d := info.parms
	p := ccitt.DefaultParams()
	p.Columns = info.w
	if v, ok := cos.AsInt(r.resolve(d["K"])); ok {
		p.K = v
	}
	if v, ok := cos.AsInt(r.resolve(d["Columns"])); ok && v > 0 {
		p.Columns = v
	}
	if v, ok := cos.AsInt(r.resolve(d["Rows"])); ok && v > 0 {
		p.Rows = v
	}
	if v, ok := cos.AsInt(r.resolve(d["DamagedRowsBeforeError"])); ok {
		p.DamagedRowsBeforeError = v
	}
	if v, ok := cos.AsBool(r.resolve(d["BlackIs1"])); ok {
		p.BlackIs1 = v
	}
	if v, ok := cos.AsBool(r.resolve(d["EncodedByteAlign"])); ok {
		p.EncodedByteAlign = v
	}
	if v, ok := cos.AsBool(r.resolve(d["EndOfLine"])); ok {
		p.EndOfLine = v
	}
	if v, ok := cos.AsBool(r.resolve(d["EndOfBlock"])); ok {
		p.EndOfBlock = v
	}
	out, err := ccitt.Decode(info.data, p)
	if err != nil && len(out) == 0 {
		return err
	}
	stride := (p.Columns + 7) / 8
	raw.data = repackBits(out, stride, len(out)/max(stride, 1), info.w, info.h)
	raw.bpc, raw.ncomp = 1, 1
	return nil
}

func decodeJBIG2(r *Renderer, info *imageInfo, raw *rawImage, reduce int) error {
	var parsed *jbig2.Globals
	if s, ok := cos.AsStream(r.resolve(info.parms["JBIG2Globals"])); ok {
		if s.Ref != (cos.Ref{}) && r.cache != nil {
			v, err := r.cache.doGlobals(s.Ref, func() (any, error) {
				gb, err := r.doc.StreamData(s)
				if err != nil && len(gb) == 0 {
					return nil, err
				}
				return jbig2.ParseGlobals(r.ctx, gb)
			})
			if err == nil && v != nil {
				parsed = v.(*jbig2.Globals)
			}
		} else {
			if gb, _ := r.doc.StreamData(s); len(gb) > 0 {
				parsed, _ = jbig2.ParseGlobals(r.ctx, gb)
			}
		}
	}
	img, w, h, err := jbig2.DecodeWithGlobals(r.ctx, info.data, parsed)
	if err != nil && len(img) == 0 {
		return err
	}
	if w <= 0 || h <= 0 {
		return errors.New("render: empty JBIG2 image")
	}
	raw.data = repackBits(img, (w+7)/8, h, info.w, info.h)
	raw.bpc, raw.ncomp = 1, 1
	return nil
}

func repackBits(src []byte, stride, rows, w, h int) []byte {
	ds := (w + 7) / 8
	if stride == ds && rows >= h && len(src) >= ds*h {
		return src[:ds*h]
	}
	dst := make([]byte, ds*h)
	for i := range dst {
		dst[i] = 0xff
	}
	n := min(stride, ds)
	for y := 0; y < min(rows, h); y++ {
		if (y+1)*stride > len(src) {
			break
		}
		copy(dst[y*ds:y*ds+n], src[y*stride:y*stride+n])
	}
	return dst
}
