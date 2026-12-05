package render

import (
	"errors"
	"fmt"
	"image"
	"math"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter"
	"gotero/internal/pdf/geom"
)

const maxImagePixels = 1 << 28

type rawImage struct {
	w, h, ncomp, bpc int
	data             []byte
	alpha            []byte
	cs               color.Space
	reduced          int
}

type pimage struct {
	w, h int
	n    int
	pix  []uint8
}

func (p *pimage) size() int64 { return int64(len(p.pix)) + 64 }

type imgKind uint8

const (
	kindColor imgKind = iota
	kindKeyAlpha
	kindMask
	kindSMask
)

type imgKey struct {
	ref   cos.Ref
	level int
	kind  imgKind
}

type imageInfo struct {
	dict      cos.Dict
	w, h      int
	bpc       int
	stencil   bool
	cs        color.Space
	decode    []float64
	interp    bool
	interpSet bool
	filter    cos.Name
	parms     cos.Dict
	data      []byte
	ref       cos.Ref
	cacheable bool
	colorKey  []int
}

func (info *imageInfo) expectedBytes() int {
	if info.w <= 0 || info.h <= 0 {
		return 0
	}
	ncomp, bpc := 1, info.bpc
	if info.stencil {
		ncomp, bpc = 1, 1
	} else {
		if info.cs != nil {
			ncomp = info.cs.N()
		}
		if bpc <= 0 {
			bpc = 8
		}
	}
	if ncomp <= 0 {
		return 0
	}
	need := int64((info.w*ncomp*bpc+7)/8) * int64(info.h)
	if need <= 0 || need > filter.DefaultLimit {
		return 0
	}
	return int(need)
}

func (r *Renderer) drawImageXObject(s *cos.Stream) {
	if r.opt.NoPaint || r.opt.NoImages {
		return
	}
	info, err := r.imageInfo(s.Dict)
	if err != nil {
		return
	}
	info.ref = s.Ref
	info.cacheable = s.Ref != (cos.Ref{})
	r.drawImage(info, func() error {
		data, f, parms, err := r.doc.ImageStreamDataHintCtx(r.ctx, s, filter.DefaultLimit, info.expectedBytes())
		if err != nil && data == nil {
			return err
		}
		info.data, info.filter, info.parms = data, f, parms
		return nil
	})
}

var inlineKeys = map[cos.Name]cos.Name{
	"BPC": "BitsPerComponent", "CS": "ColorSpace", "D": "Decode", "DP": "DecodeParms",
	"F": "Filter", "H": "Height", "IM": "ImageMask", "I": "Interpolate", "W": "Width", "L": "Length",
}

var inlineNames = map[cos.Name]cos.Name{
	"G": "DeviceGray", "RGB": "DeviceRGB", "CMYK": "DeviceCMYK", "I": "Indexed",
	"AHx": "ASCIIHexDecode", "A85": "ASCII85Decode", "LZW": "LZWDecode", "Fl": "FlateDecode",
	"RL": "RunLengthDecode", "CCF": "CCITTFaxDecode", "DCT": "DCTDecode",
}

func expandInline(d cos.Dict) cos.Dict {
	out := cos.Dict{}
	for k, v := range d {
		if f, ok := inlineKeys[k]; ok {
			k = f
		}
		switch k {
		case "Filter":
			if n, ok := v.(cos.Name); ok {
				if f, ok := inlineNames[n]; ok {
					v = f
				}
			} else if arr, ok := v.(cos.Array); ok {
				na := make(cos.Array, len(arr))
				for i, e := range arr {
					if n, ok := e.(cos.Name); ok {
						if f, ok := inlineNames[n]; ok {
							e = f
						}
					}
					na[i] = e
				}
				v = na
			}
		case "ColorSpace":
			if n, ok := v.(cos.Name); ok {
				if f, ok := inlineNames[n]; ok && n != "I" {
					v = f
				}
			} else if arr, ok := v.(cos.Array); ok && len(arr) > 0 {
				if n, ok := arr[0].(cos.Name); ok && (n == "I" || n == "Indexed") {
					na := append(cos.Array{cos.Name("Indexed")}, arr[1:]...)
					if len(na) > 1 {
						if b, ok := na[1].(cos.Name); ok {
							if f, ok := inlineNames[b]; ok {
								na[1] = f
							}
						}
					}
					v = na
				}
			}
		}
		out[k] = v
	}
	return out
}

func (r *Renderer) inlineLength(d cos.Dict) int {
	d = expandInline(d)
	if l, ok := cos.AsInt(r.resolve(d["Length"])); ok && l > 0 {
		return l
	}
	if f := r.resolve(d["Filter"]); f != nil {
		if arr, ok := f.(cos.Array); !ok || len(arr) > 0 {
			return 0
		}
	}
	w, _ := cos.AsInt(r.resolve(d["Width"]))
	h, _ := cos.AsInt(r.resolve(d["Height"]))
	if w <= 0 || h <= 0 {
		return 0
	}
	if m, _ := cos.AsBool(r.resolve(d["ImageMask"])); m {
		return (w + 7) / 8 * h
	}
	bpc, ok := cos.AsInt(r.resolve(d["BitsPerComponent"]))
	if !ok {
		return 0
	}
	cs, err := color.Load(r.doc, r.colorSpaceObj(r.resolve(d["ColorSpace"])))
	if err != nil || cs == nil {
		return 0
	}
	return (w*cs.N()*bpc + 7) / 8 * h
}

func (r *Renderer) drawInlineImage(d cos.Dict, data []byte) {
	if r.opt.NoPaint || r.opt.NoImages {
		return
	}
	d = expandInline(d)
	info, err := r.imageInfo(d)
	if err != nil {
		return
	}
	r.drawImage(info, func() error {
		var names []cos.Object
		var parms []cos.Object
		switch f := r.resolve(d["Filter"]).(type) {
		case cos.Name:
			names = []cos.Object{f}
			parms = []cos.Object{r.resolve(d["DecodeParms"])}
		case cos.Array:
			names = f
			if pa, ok := r.resolve(d["DecodeParms"]).(cos.Array); ok {
				parms = pa
			}
		}
		for i, nObj := range names {
			n, _ := cos.AsName(r.resolve(nObj))
			var p cos.Dict
			if i < len(parms) {
				p, _ = cos.AsDict(r.resolve(parms[i]))
			}
			if filter.IsImageFilter(string(n)) {
				info.filter, info.parms = n, p
				break
			}
			out, err := cos.DecodeInline(n, p, data, filter.DefaultLimit)
			if err != nil && len(out) == 0 {
				return err
			}
			data = out
		}
		info.data = data
		return nil
	})
}

func (r *Renderer) imageInfo(d cos.Dict) (*imageInfo, error) {
	info := &imageInfo{dict: d}
	info.w, _ = cos.AsInt(r.resolve(d["Width"]))
	info.h, _ = cos.AsInt(r.resolve(d["Height"]))
	if info.w <= 0 || info.h <= 0 || int64(info.w)*int64(info.h) > maxImagePixels {
		return nil, errors.New("render: bad image size")
	}
	info.stencil, _ = cos.AsBool(r.resolve(d["ImageMask"]))
	info.bpc, _ = cos.AsInt(r.resolve(d["BitsPerComponent"]))
	if v, ok := cos.AsBool(r.resolve(d["Interpolate"])); ok {
		info.interp, info.interpSet = v, true
	}
	if info.stencil {
		info.bpc = 1
	} else if cso := r.resolve(d["ColorSpace"]); cso != nil {
		cs, err := color.Load(r.doc, r.colorSpaceObj(cso))
		if err == nil {
			info.cs = cs
		}
	}
	if arr, ok := cos.AsArray(r.resolve(d["Decode"])); ok {
		for _, v := range arr {
			info.decode = append(info.decode, num(r.resolve(v)))
		}
	}
	if arr, ok := cos.AsArray(r.resolve(d["Mask"])); ok {
		for _, v := range arr {
			n, _ := cos.AsInt(r.resolve(v))
			info.colorKey = append(info.colorKey, n)
		}
	}
	return info, nil
}

func (r *Renderer) decodeRaw(info *imageInfo, reduce int) (raw *rawImage, err error) {
	defer func() {
		if p := recover(); p != nil {
			raw, err = nil, fmt.Errorf("render: image decode panic: %v", p)
		}
	}()
	raw = &rawImage{w: info.w, h: info.h, bpc: info.bpc, cs: info.cs, data: info.data}
	switch info.filter {
	case "":
	case "DCTDecode", "DCT":
		ct := -1
		if v, ok := cos.AsInt(r.resolve(info.parms["ColorTransform"])); ok {
			ct = v
		}
		denom := 1
		if reduce > 0 && !r.opt.NoImageReduce && !info.stencil && len(info.colorKey) == 0 {
			denom = 1 << min(reduce, 3)
			if info.w/denom < 1 || info.h/denom < 1 {
				denom = 1
			}
		}
		pix, w, h, n, err := filter.DCTScaled(r.ctx, info.data, ct, denom)
		if err != nil {
			return nil, err
		}
		raw.data, raw.w, raw.h, raw.ncomp, raw.bpc = pix, w, h, n, 8
		switch denom {
		case 2:
			raw.reduced = 1
		case 4:
			raw.reduced = 2
		case 8:
			raw.reduced = 3
		}
	default:
		if err := r.decodeExternal(info, raw, reduce); err != nil {
			return nil, err
		}
	}
	if info.stencil {
		raw.ncomp, raw.bpc, raw.cs = 1, 1, nil
	} else {
		if raw.ncomp == 0 {
			if raw.cs == nil {
				return nil, errors.New("render: image without color space")
			}
			raw.ncomp = raw.cs.N()
		}
		if raw.cs == nil || raw.cs.N() != raw.ncomp {
			switch raw.ncomp {
			case 1:
				raw.cs = color.DeviceGray
			case 3:
				raw.cs = color.DeviceRGB
			case 4:
				raw.cs = color.DeviceCMYK
			default:
				return nil, errors.New("render: image component mismatch")
			}
		}
	}
	switch raw.bpc {
	case 1, 2, 4, 8, 16:
	default:
		return nil, errors.New("render: bad bits per component")
	}
	need := (raw.w*raw.ncomp*raw.bpc + 7) / 8 * raw.h
	if len(raw.data) < need {
		d := make([]byte, need)
		copy(d, raw.data)
		raw.data = d
	}
	return raw, nil
}

type downsampler struct {
	w, n, k int
	ow, oh  int
	acc     []uint32
	rows    int
	out     *pimage
	oy      int
	h       int
	y       int
}

func newDownsampler(w, h, n, k int) *downsampler {
	f := 1 << k
	ow, oh := (w+f-1)/f, (h+f-1)/f
	d := &downsampler{w: w, n: n, k: k, ow: ow, oh: oh, h: h}
	d.out = &pimage{w: ow, h: oh, n: n, pix: make([]uint8, ow*oh*n)}
	if k > 0 {
		d.acc = make([]uint32, ow*n)
	}
	return d
}

func (d *downsampler) push(row []uint8) {
	if d.k == 0 {
		copy(d.out.pix[d.y*d.w*d.n:], row[:d.w*d.n])
		d.y++
		return
	}
	n, k := d.n, d.k
	for x := 0; x < d.w; x++ {
		o := (x >> k) * n
		s := x * n
		for c := 0; c < n; c++ {
			d.acc[o+c] += uint32(row[s+c])
		}
	}
	d.rows++
	d.y++
	if d.rows == 1<<k || d.y == d.h {
		f := 1 << k
		dst := d.out.pix[d.oy*d.ow*n:]
		for bx := 0; bx < d.ow; bx++ {
			cx := f
			if bx == d.ow-1 && d.w%f != 0 {
				cx = d.w % f
			}
			cnt := uint32(cx * d.rows)
			for c := 0; c < n; c++ {
				i := bx*n + c
				dst[i] = uint8((d.acc[i] + cnt/2) / cnt)
				d.acc[i] = 0
			}
		}
		d.rows = 0
		d.oy++
	}
}

func unpackRow(src []byte, w, ncomp, bpc int, out []uint8) {
	n := w * ncomp
	switch bpc {
	case 8:
		copy(out[:n], src)
	case 16:
		for i := 0; i < n; i++ {
			out[i] = src[2*i]
		}
	case 1:
		for i := 0; i < n; i++ {
			out[i] = (src[i>>3] >> (7 - uint(i&7))) & 1
		}
	case 2:
		for i := 0; i < n; i++ {
			out[i] = (src[i>>2] >> (6 - 2*uint(i&3))) & 3
		}
	case 4:
		for i := 0; i < n; i++ {
			out[i] = (src[i>>1] >> (4 - 4*uint(i&1))) & 15
		}
	}
}

func isGraySpace(cs color.Space) bool {
	switch cs.Family() {
	case "DeviceGray", "CalGray":
		return true
	case "ICCBased":
		return cs.N() == 1
	}
	return false
}

type converter struct {
	n     int
	ncomp int
	lut   []uint8
	dec   [][]float64
	cs    color.Space
	memo  map[uint32][3]uint8
	comps []float64
	copy  bool
}

func defaultDecode(cs color.Space, ncomp, bpc int) []float64 {
	d := make([]float64, 2*ncomp)
	for i := 0; i < ncomp; i++ {
		if cs != nil && cs.Family() == "Indexed" {
			d[2*i], d[2*i+1] = 0, float64(int(1)<<bpc-1)
			continue
		}
		lo, hi := 0.0, 1.0
		if cs != nil {
			lo, hi = color.Range(cs, i)
		}
		d[2*i], d[2*i+1] = lo, hi
	}
	return d
}

func newConverter(cs color.Space, ncomp, bpc int, decode []float64, mode imgKind) *converter {
	vb := bpc
	if vb == 16 {
		vb = 8
	}
	maxv := float64(int(1)<<vb - 1)
	if len(decode) < 2*ncomp {
		if mode == kindMask {
			decode = []float64{0, 1}
		} else {
			decode = defaultDecode(cs, ncomp, bpc)
		}
	}
	cv := &converter{ncomp: ncomp, cs: cs}
	cv.dec = make([][]float64, ncomp)
	ident := true
	for c := 0; c < ncomp; c++ {
		t := make([]float64, int(maxv)+1)
		lo, hi := decode[2*c], decode[2*c+1]
		for v := range t {
			t[v] = lo + float64(v)*(hi-lo)/maxv
		}
		cv.dec[c] = t
		if lo != 0 || hi != 1 {
			ident = false
		}
	}
	switch mode {
	case kindMask:
		cv.n = 1
		cv.lut = make([]uint8, len(cv.dec[0]))
		for v, f := range cv.dec[0] {
			cv.lut[v] = to8(float32(1 - clamp01(f)))
		}
		return cv
	case kindSMask:
		cv.n = 1
		cv.lut = make([]uint8, len(cv.dec[0]))
		for v, f := range cv.dec[0] {
			cv.lut[v] = to8(float32(clamp01(f)))
		}
		return cv
	}
	cv.n = 3
	if isGraySpace(cs) {
		cv.n = 1
	}
	cv.comps = make([]float64, ncomp)
	if ncomp == 1 {
		cv.lut = make([]uint8, len(cv.dec[0])*cv.n)
		for v, f := range cv.dec[0] {
			cv.comps[0] = f
			rr, g, b := cs.RGB(cv.comps)
			if cv.n == 1 {
				cv.lut[v] = to8(float32(rr))
			} else {
				cv.lut[3*v], cv.lut[3*v+1], cv.lut[3*v+2] = to8(float32(rr)), to8(float32(g)), to8(float32(b))
			}
		}
		return cv
	}
	if ncomp == 3 && ident && vb == 8 && (cs.Family() == "DeviceRGB" || (cs.Family() == "ICCBased" && cs.(*color.ICC).Alternate().Family() == "DeviceRGB")) {
		cv.copy = true
		return cv
	}
	if ncomp <= 4 {
		cv.memo = map[uint32][3]uint8{}
	}
	return cv
}

func (cv *converter) row(vals []uint8, w int, out []uint8) {
	switch {
	case cv.lut != nil && cv.n == 1:
		for i := 0; i < w; i++ {
			out[i] = cv.lut[vals[i]]
		}
	case cv.lut != nil:
		for i := 0; i < w; i++ {
			j := 3 * int(vals[i])
			out[3*i], out[3*i+1], out[3*i+2] = cv.lut[j], cv.lut[j+1], cv.lut[j+2]
		}
	case cv.copy:
		copy(out[:3*w], vals)
	default:
		nc := cv.ncomp
		for i := 0; i < w; i++ {
			px := vals[i*nc : i*nc+nc]
			var key uint32
			if cv.memo != nil {
				for _, v := range px {
					key = key<<8 | uint32(v)
				}
				if c, ok := cv.memo[key]; ok {
					cv.put(out, i, c)
					continue
				}
			}
			for c := 0; c < nc; c++ {
				cv.comps[c] = cv.dec[c][px[c]]
			}
			rr, g, b := cv.cs.RGB(cv.comps)
			c := [3]uint8{to8(float32(rr)), to8(float32(g)), to8(float32(b))}
			if cv.memo != nil {
				if len(cv.memo) > 1<<16 {
					clear(cv.memo)
				}
				cv.memo[key] = c
			}
			cv.put(out, i, c)
		}
	}
}

func (cv *converter) identity() bool {
	if cv.copy {
		return true
	}
	if cv.n != 1 || len(cv.lut) != 256 {
		return false
	}
	for v, o := range cv.lut {
		if int(o) != v {
			return false
		}
	}
	return true
}

func (cv *converter) put(out []uint8, i int, c [3]uint8) {
	if cv.n == 1 {
		out[i] = c[0]
		return
	}
	out[3*i], out[3*i+1], out[3*i+2] = c[0], c[1], c[2]
}

func buildImage(raw *rawImage, decode []float64, k int, mode imgKind, colorKey []int) (*pimage, *pimage) {
	k -= raw.reduced
	if k < 0 {
		k = 0
	}
	for k > 0 && (raw.w>>k == 0 || raw.h>>k == 0) {
		k--
	}
	cv := newConverter(raw.cs, raw.ncomp, raw.bpc, decode, mode)
	noKeyAlpha := !(mode == kindColor && len(colorKey) >= 2*raw.ncomp) && !(mode == kindColor && raw.alpha != nil)
	if noKeyAlpha {
		// Fast path 1: 8-bit identity (copy or fast downsample without row scratch buffers)
		if raw.bpc == 8 && raw.ncomp == cv.n && cv.identity() && len(raw.data) >= raw.w*raw.h*cv.n {
			n := raw.w * raw.h * cv.n
			if k == 0 {
				return &pimage{w: raw.w, h: raw.h, n: cv.n, pix: raw.data[:n:n]}, nil
			}
			if cv.n == 1 || cv.n == 3 {
				return build8BitDownsample(raw.data[:n], raw.w, raw.h, cv.n, k), nil
			}
		}
		// Fast path 2: 1-bit monochrome / mask packed downsampler & unpacker
		if raw.bpc == 1 && raw.ncomp == 1 && cv.n == 1 && len(cv.lut) >= 2 {
			stride := (raw.w + 7) >> 3
			if len(raw.data) >= stride*raw.h {
				return build1BitImage(raw.data, raw.w, raw.h, k, cv.lut[0], cv.lut[1]), nil
			}
		}
	}
	ds := newDownsampler(raw.w, raw.h, cv.n, k)
	var ka *downsampler
	key := colorKey
	if mode == kindColor && len(key) >= 2*raw.ncomp {
		ka = newDownsampler(raw.w, raw.h, 1, k)
		if raw.bpc == 16 {
			key = make([]int, len(colorKey))
			for i, v := range colorKey {
				key[i] = v >> 8
			}
		}
	} else if mode == kindColor && raw.alpha != nil {
		ka = newDownsampler(raw.w, raw.h, 1, k)
	}
	stride := (raw.w*raw.ncomp*raw.bpc + 7) / 8
	vals := make([]uint8, raw.w*raw.ncomp)
	out := make([]uint8, raw.w*cv.n)
	var arow []uint8
	if ka != nil {
		arow = make([]uint8, raw.w)
	}
	for y := 0; y < raw.h; y++ {
		unpackRow(raw.data[y*stride:], raw.w, raw.ncomp, raw.bpc, vals)
		cv.row(vals, raw.w, out)
		ds.push(out)
		if ka == nil {
			continue
		}
		if raw.alpha != nil && len(key) < 2*raw.ncomp {
			copy(arow, raw.alpha[y*raw.w:])
		} else {
			nc := raw.ncomp
			for x := 0; x < raw.w; x++ {
				a := uint8(0)
				for c := 0; c < nc; c++ {
					v := int(vals[x*nc+c])
					if v < key[2*c] || v > key[2*c+1] {
						a = 255
						break
					}
				}
				arow[x] = a
			}
		}
		ka.push(arow)
	}
	if ka != nil {
		return ds.out, ka.out
	}
	return ds.out, nil
}

func levelFor(w, h int, m geom.Matrix) (int, float64) {
	lx := math.Hypot(m[0], m[1])
	ly := math.Hypot(m[2], m[3])
	if lx < 1e-9 || ly < 1e-9 {
		return 0, 1
	}
	spp := math.Min(float64(w)/lx, float64(h)/ly)
	if spp < 1.5 {
		return 0, spp
	}
	k := int(math.Floor(math.Log2(spp) + 0.5))
	if k > 16 {
		k = 16
	}
	return k, spp / float64(int(1)<<k)
}

func gridfit(m geom.Matrix) (geom.Matrix, image.Rectangle, bool) {
	const eps = 1e-6
	snap := func(a, b float64) (float64, float64) {
		lo, hi := math.Min(a, b), math.Max(a, b)
		x0, x1 := math.Round(lo), math.Round(hi)
		if x1 <= x0 {
			x1 = x0 + 1
		}
		return x0, x1
	}
	if math.Abs(m[1]) < eps && math.Abs(m[2]) < eps {
		x0, x1 := snap(m[4], m[4]+m[0])
		y0, y1 := snap(m[5], m[5]+m[3])
		n := geom.Matrix{x1 - x0, 0, 0, y1 - y0, x0, y0}
		if m[0] < 0 {
			n[0], n[4] = -n[0], x1
		}
		if m[3] < 0 {
			n[3], n[5] = -n[3], y1
		}
		return n, image.Rect(int(x0), int(y0), int(x1), int(y1)), true
	}
	if math.Abs(m[0]) < eps && math.Abs(m[3]) < eps {
		x0, x1 := snap(m[4], m[4]+m[2])
		y0, y1 := snap(m[5], m[5]+m[1])
		n := geom.Matrix{0, y1 - y0, x1 - x0, 0, x0, y0}
		if m[2] < 0 {
			n[2], n[4] = -n[2], x1
		}
		if m[1] < 0 {
			n[1], n[5] = -n[1], y1
		}
		return n, image.Rect(int(x0), int(y0), int(x1), int(y1)), true
	}
	return m, image.Rectangle{}, false
}

var unitSquare = func() *geom.Path {
	p := &geom.Path{}
	p.MoveTo(0, 0)
	p.LineTo(1, 0)
	p.LineTo(1, 1)
	p.LineTo(0, 1)
	p.Close()
	return p
}()

func (r *Renderer) cachedImage(info *imageInfo, k int, kind imgKind, load func() (*pimage, *pimage)) (*pimage, *pimage) {
	if !info.cacheable {
		return load()
	}
	key := imgKey{ref: info.ref, level: k, kind: kind}
	akey := imgKey{ref: info.ref, level: k, kind: kindKeyAlpha}
	if img, ok := r.cache.image(key); ok {
		var a *pimage
		if kind == kindColor {
			a, _ = r.cache.image(akey)
		}
		return img, a
	}
	// If a higher-resolution level (j < k) is already cached, downsample in memory
	// instead of re-reading and re-decoding the compressed stream.
	if hi, j, ok := r.cache.imageHigher(info.ref, k, kind); ok && (hi.n == 1 || hi.n == 3) {
		var hiA *pimage
		if kind == kindColor {
			hiA, _ = r.cache.image(imgKey{ref: info.ref, level: j, kind: kindKeyAlpha})
		}
		if len(info.colorKey) == 0 || hiA != nil {
			dk := k - j
			img := downsamplePImage(hi, dk)
			var a *pimage
			if hiA != nil {
				a = downsamplePImage(hiA, dk)
			}
			r.cache.putImage(key, img)
			if a != nil {
				r.cache.putImage(akey, a)
			}
			return img, a
		}
	}
	return r.cache.doImage(key, load)
}

func (r *Renderer) drawImage(info *imageInfo, fetch func() error) {
	gs := r.gs
	m := gs.ctm
	var rect image.Rectangle
	aligned := false
	m, rect, aligned = gridfit(m)
	var bounds image.Rectangle
	if aligned {
		bounds = rect
	} else {
		bounds = deviceBounds(m.TransformRect(geom.Rect{X1: 1, Y1: 1}))
	}
	if gs.clip != nil {
		bounds = bounds.Intersect(gs.clip.Rect)
	}
	if bounds.Intersect(r.c.Bounds).Empty() {
		return
	}
	fetched := false
	var fetchErr error
	ensure := func() bool {
		if !fetched {
			fetched = true
			fetchErr = fetch()
		}
		return fetchErr == nil
	}
	k, _ := levelFor(info.w, info.h, m)
	kind := kindColor
	if info.stencil {
		kind = kindMask
	}
	img, keyAlpha := r.cachedImage(info, k, kind, func() (*pimage, *pimage) {
		if !ensure() {
			return nil, nil
		}
		raw, err := r.decodeRaw(info, k)
		if err != nil {
			return nil, nil
		}
		return buildImage(raw, info.decode, k, kind, info.colorKey)
	})
	if img == nil {
		return
	}
	var alpha *pimage
	if !info.stencil {
		if sm, ok := cos.AsStream(r.resolve(info.dict["SMask"])); ok {
			alpha = r.loadMaskImage(sm, m, kindSMask)
		} else if ms, ok := cos.AsStream(r.resolve(info.dict["Mask"])); ok {
			alpha = r.loadMaskImage(ms, m, kindMask)
		}
		if alpha == nil {
			alpha = keyAlpha
		}
	}
	inv, ok := m.Invert()
	if !ok {
		return
	}
	smooth := true
	if info.interpSet && !info.interp {
		_, spp := levelFor(info.w, info.h, m)
		if spp < 1 {
			smooth = false
		}
	}
	d := r.drawFor(&gs.fill, gs.fillAlpha)
	p := &imagePaint{}
	if info.stencil {
		if aligned && gs.fill.pattern == nil {
			if r.c.tryBlitAlignedMasked(rect, d, nil, img, inv, smooth, 1) {
				return
			}
		}
		p.alpha = newSampler(img, inv, smooth)
		p.color = d.Color
	} else {
		if r.mapper != nil {
			pageArea := float64(r.c.Bounds.Dx() * r.c.Bounds.Dy())
			imgArea := float64(bounds.Dx() * bounds.Dy())
			if info.cacheable {
				tk := r.mapper.themeCacheKey(info.ref, k, pageArea, imgArea)
				if cimg, cdim, ok := r.cache.themedImage(tk); ok {
					img, p.dim = cimg, cdim
					r.mapper.noteCachedTheme(tk)
				} else {
					img, p.dim = r.mapper.themeImage(img, pageArea, imgArea)
					r.cache.putThemedImage(tk, img, p.dim)
				}
			} else {
				img, p.dim = r.mapper.themeImage(img, pageArea, imgArea)
			}
		}
		// Fast direct axis-aligned opaque or masked blit (bypasses coverage mask, span buffer, float64 sampling)
		if aligned {
			if alpha == nil && (p.dim == 0 || p.dim >= 1) {
				if r.c.tryBlitAlignedOpaque(rect, d, img, inv, smooth) {
					return
				}
			} else if alpha != nil {
				if r.c.tryBlitAlignedMasked(rect, d, img, alpha, inv, smooth, p.dim) {
					return
				}
			}
		}
		p.img = newSampler(img, inv, smooth)
		if alpha != nil {
			p.alpha = newSampler(alpha, inv, true)
		}
	}
	if info.stencil && gs.fill.pattern != nil {
		if !r.patternDraw(&gs.fill, d) {
			return
		}
		p.under = d.Paint
	}
	d.Paint = p
	if aligned {
		r.c.FillRect(rect, d)
	} else {
		r.c.FillPath(unitSquare, m, false, d)
	}
}

func deviceBounds(r geom.Rect) image.Rectangle {
	return image.Rect(int(math.Floor(r.X0)), int(math.Floor(r.Y0)), int(math.Ceil(r.X1)), int(math.Ceil(r.Y1)))
}

func (r *Renderer) loadMaskImage(s *cos.Stream, m geom.Matrix, kind imgKind) *pimage {
	info, err := r.imageInfo(s.Dict)
	if err != nil {
		return nil
	}
	if kind == kindMask {
		info.stencil = true
		info.bpc = 1
	} else {
		info.cs = color.DeviceGray
		info.stencil = false
	}
	info.ref = s.Ref
	info.cacheable = s.Ref != (cos.Ref{})
	k, _ := levelFor(info.w, info.h, m)
	img, _ := r.cachedImage(info, k, kind, func() (*pimage, *pimage) {
		data, f, parms, err := r.doc.ImageStreamDataHintCtx(r.ctx, s, filter.DefaultLimit, info.expectedBytes())
		if err != nil && data == nil {
			return nil, nil
		}
		info.data, info.filter, info.parms = data, f, parms
		raw, err := r.decodeRaw(info, k)
		if err != nil {
			return nil, nil
		}
		if kind == kindSMask {
			raw.ncomp, raw.cs = 1, color.DeviceGray
			if raw.bpc == 0 {
				raw.bpc = 8
			}
		}
		c, _ := buildImage(raw, info.decode, k, kind, nil)
		return c, nil
	})
	return img
}

type sampler struct {
	img    *pimage
	m      geom.Matrix
	smooth bool
	ss     bool
}

func newSampler(img *pimage, inv geom.Matrix, smooth bool) *sampler {
	toImg := geom.Matrix{float64(img.w), 0, 0, -float64(img.h), 0, float64(img.h)}
	m := inv.Mul(toImg)
	s := &sampler{img: img, m: m, smooth: smooth}
	if smooth {
		dx := math.Hypot(m[0], m[1])
		dy := math.Hypot(m[2], m[3])
		s.ss = math.Max(dx, dy) > 1.25
	}
	return s
}

func (s *sampler) sample(x, y float64, out *[4]uint32) {
	img := s.img
	n := img.n
	if !s.smooth {
		ix := clampInt(int(math.Floor(x)), 0, img.w-1)
		iy := clampInt(int(math.Floor(y)), 0, img.h-1)
		o := (iy*img.w + ix) * n
		for c := 0; c < n; c++ {
			out[c] += uint32(img.pix[o+c]) << 8
		}
		return
	}
	x -= 0.5
	y -= 0.5
	fx0 := math.Floor(x)
	fy0 := math.Floor(y)
	wx := uint32((x - fx0) * 256)
	wy := uint32((y - fy0) * 256)
	x0 := clampInt(int(fx0), 0, img.w-1)
	x1 := clampInt(int(fx0)+1, 0, img.w-1)
	y0 := clampInt(int(fy0), 0, img.h-1)
	y1 := clampInt(int(fy0)+1, 0, img.h-1)
	r0 := y0 * img.w
	r1 := y1 * img.w
	for c := 0; c < n; c++ {
		a := uint32(img.pix[(r0+x0)*n+c])
		b := uint32(img.pix[(r0+x1)*n+c])
		cc := uint32(img.pix[(r1+x0)*n+c])
		d := uint32(img.pix[(r1+x1)*n+c])
		top := a*(256-wx) + b*wx
		bot := cc*(256-wx) + d*wx
		out[c] += (top*(256-wy) + bot*wy) >> 8
	}
}

func (s *sampler) at(px, py float64, out *[4]uint32) {
	m := s.m
	if s.ss {
		for _, o := range [4][2]float64{{-0.25, -0.25}, {0.25, -0.25}, {-0.25, 0.25}, {0.25, 0.25}} {
			x, y := px+o[0], py+o[1]
			s.sample(m[0]*x+m[2]*y+m[4], m[1]*x+m[3]*y+m[5], out)
		}
		for c := 0; c < s.img.n; c++ {
			out[c] >>= 2
		}
		return
	}
	s.sample(m[0]*px+m[2]*py+m[4], m[1]*px+m[3]*py+m[5], out)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type imagePaint struct {
	img   *sampler
	alpha *sampler
	color [4]uint8
	dim   float64
	under Paint
	tmp   []uint8
}

func (p *imagePaint) Span(x0, y int, out []uint8) {
	n := len(out) / 4
	if p.under != nil {
		p.under.Span(x0, y, out)
	}
	py := float64(y) + 0.5
	for i := 0; i < n; i++ {
		px := float64(x0+i) + 0.5
		var cr, cg, cb uint32
		a := uint32(255)
		if p.img != nil {
			var v [4]uint32
			p.img.at(px, py, &v)
			if p.img.img.n == 1 {
				cr = (v[0] + 128) >> 8
				cg, cb = cr, cr
			} else {
				cr, cg, cb = (v[0]+128)>>8, (v[1]+128)>>8, (v[2]+128)>>8
			}
		} else if p.under == nil {
			cr, cg, cb, a = uint32(p.color[0]), uint32(p.color[1]), uint32(p.color[2]), uint32(p.color[3])
		}
		if p.dim > 0 && p.dim < 1 {
			a = uint32(float64(a) * p.dim)
		}
		if p.alpha != nil {
			var v [4]uint32
			p.alpha.at(px, py, &v)
			m := (v[0] + 128) >> 8
			if m > 255 {
				m = 255
			}
			if p.under != nil {
				o := out[4*i : 4*i+4]
				o[0] = uint8(mul255(uint32(o[0]), m))
				o[1] = uint8(mul255(uint32(o[1]), m))
				o[2] = uint8(mul255(uint32(o[2]), m))
				o[3] = uint8(mul255(uint32(o[3]), m))
				continue
			}
			a = mul255(a, m)
		}
		if cr > 255 {
			cr = 255
		}
		if cg > 255 {
			cg = 255
		}
		if cb > 255 {
			cb = 255
		}
		o := out[4*i : 4*i+4]
		o[0] = uint8(mul255(cr, a))
		o[1] = uint8(mul255(cg, a))
		o[2] = uint8(mul255(cb, a))
		o[3] = uint8(a)
	}
}

func (r *Renderer) decodeExternal(info *imageInfo, raw *rawImage, reduce int) error {
	if dec := externalDecoders[info.filter]; dec != nil {
		return dec(r, info, raw, reduce)
	}
	return fmt.Errorf("render: unsupported image filter %s", info.filter)
}

var externalDecoders = map[cos.Name]func(r *Renderer, info *imageInfo, raw *rawImage, reduce int) error{}
