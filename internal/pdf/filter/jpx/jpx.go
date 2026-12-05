package jpx

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

type Palette struct {
	Entries [][]int32
	BPC     []int
	Signed  []bool
}

type Image struct {
	Width, Height int
	NumComps      int
	BPC           []int
	Signed        []bool
	Data          [][]int32
	ColorSpace    int
	ICC           []byte
	HasAlpha      bool
	Palette       *Palette
}

const (
	CSUnknown   = 0
	CSCMYK      = 12
	CSsRGB      = 16
	CSGreyscale = 17
	CSsYCC      = 18
)

var (
	ErrFormat      = errors.New("jpx: invalid data")
	ErrUnsupported = errors.New("jpx: unsupported feature")
)

const maxSamples = 1 << 28

func Decode(ctx context.Context, data []byte, reduce int) (img *Image, err error) {
	defer func() {
		if r := recover(); r != nil {
			img, err = nil, fmt.Errorf("%w: %v", ErrFormat, r)
		}
	}()
	if reduce < 0 {
		reduce = 0
	}
	var info *jp2Info
	cs := data
	if isJP2(data) {
		info, err = parseJP2(data)
		if err != nil {
			return nil, err
		}
		cs = info.codestream
	} else if len(data) < 2 || data[0] != 0xFF || data[1] != 0x4F {
		i := bytes.Index(data, []byte{0xFF, 0x4F, 0xFF, 0x51})
		if i < 0 || i > 1024 {
			return nil, fmt.Errorf("%w: not a JPEG 2000 file", ErrFormat)
		}
		cs = data[i:]
	}
	img, err = decodeCodestream(ctx, cs, reduce)
	if err != nil {
		return nil, err
	}
	if info != nil {
		info.apply(img)
	}
	return img, nil
}

func decodeCodestream(ctx context.Context, data []byte, reduce int) (*Image, error) {
	cs, err := parseCodestream(data)
	if err != nil {
		return nil, err
	}
	if cs.ht {
		return nil, fmt.Errorf("%w: HTJ2K", ErrUnsupported)
	}
	nc := len(cs.comps)
	minL := 32
	for c := 0; c < nc; c++ {
		minL = min(minL, cs.styleFor(nil, c).levels)
		for _, ti := range cs.tiles {
			if ti != nil {
				minL = min(minL, cs.styleFor(ti, c).levels)
			}
		}
	}
	reduce = min(reduce, minL)
	gx0, gy0 := ceilDivPow2(cs.xosiz, reduce), ceilDivPow2(cs.yosiz, reduce)
	W := ceilDivPow2(cs.xsiz, reduce) - gx0
	H := ceilDivPow2(cs.ysiz, reduce) - gy0
	if W <= 0 || H <= 0 {
		return nil, fmt.Errorf("%w: empty image", ErrFormat)
	}
	if W*H > maxSamples || W*H*nc > maxSamples {
		return nil, fmt.Errorf("%w: image too large (%dx%dx%d)", ErrUnsupported, W, H, nc)
	}
	planes := make([]plane, nc)
	for c := range planes {
		ci := cs.comps[c]
		p := &planes[c]
		p.x0 = ceilDivPow2(ceilDiv(cs.xosiz, ci.dx), reduce)
		p.y0 = ceilDivPow2(ceilDiv(cs.yosiz, ci.dy), reduce)
		p.w = ceilDivPow2(ceilDiv(cs.xsiz, ci.dx), reduce) - p.x0
		p.h = ceilDivPow2(ceilDiv(cs.ysiz, ci.dy), reduce) - p.y0
		p.data = make([]int32, p.w*p.h)
	}
	decoded := 0
	var firstErr error
	for t := range cs.tiles {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		ti := cs.tiles[t]
		if ti == nil || len(ti.parts) == 0 {
			continue
		}
		if err := decodeTile(ctx, cs, t, reduce, planes); err != nil {
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			if errors.Is(err, ErrUnsupported) {
				return nil, err
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		decoded++
	}
	if decoded == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("%w: no tile data", ErrFormat)
	}
	img := &Image{Width: W, Height: H, NumComps: nc}
	img.BPC = make([]int, nc)
	img.Signed = make([]bool, nc)
	img.Data = make([][]int32, nc)
	for c := range planes {
		ci := cs.comps[c]
		img.BPC[c] = ci.prec
		img.Signed[c] = ci.signed
		p := &planes[c]
		if p.w == W && p.h == H {
			img.Data[c] = p.data
			continue
		}
		img.Data[c] = upsample(p, ci.dx, ci.dy, W, H, gx0, gy0)
	}
	return img, nil
}

func upsample(p *plane, dx, dy, W, H, gx0, gy0 int) []int32 {
	out := make([]int32, W*H)
	if p.w <= 0 || p.h <= 0 {
		return out
	}
	xm := make([]int, W)
	for x := range xm {
		xm[x] = min(max((gx0+x)/dx-p.x0, 0), p.w-1)
	}
	for y := 0; y < H; y++ {
		j := min(max((gy0+y)/dy-p.y0, 0), p.h-1)
		src := p.data[j*p.w : j*p.w+p.w]
		dst := out[y*W : y*W+W]
		for x, i := range xm {
			dst[x] = src[i]
		}
	}
	return out
}

func (im *Image) Bytes8() []byte {
	nc := im.NumComps
	n := im.Width * im.Height
	out := make([]byte, n*nc)
	if nc == 3 && len(im.Data) >= 3 &&
		len(im.BPC) >= 3 && im.BPC[0] == 8 && im.BPC[1] == 8 && im.BPC[2] == 8 &&
		(len(im.Signed) == 0 || (!im.Signed[0] && !im.Signed[1] && !im.Signed[2])) {
		d0, d1, d2 := im.Data[0], im.Data[1], im.Data[2]
		if len(d0) >= n && len(d1) >= n && len(d2) >= n {
			d0, d1, d2 = d0[:n], d1[:n], d2[:n]
			for i := 0; i < n; i++ {
				o := i * 3
				v0, v1, v2 := d0[i], d1[i], d2[i]
				if uint32(v0) > 255 {
					if v0 < 0 {
						v0 = 0
					} else {
						v0 = 255
					}
				}
				if uint32(v1) > 255 {
					if v1 < 0 {
						v1 = 0
					} else {
						v1 = 255
					}
				}
				if uint32(v2) > 255 {
					if v2 < 0 {
						v2 = 0
					} else {
						v2 = 255
					}
				}
				out[o], out[o+1], out[o+2] = byte(v0), byte(v1), byte(v2)
			}
			return out
		}
	}
	if nc == 1 && len(im.Data) >= 1 &&
		len(im.BPC) >= 1 && im.BPC[0] == 8 &&
		(len(im.Signed) == 0 || !im.Signed[0]) {
		d0 := im.Data[0]
		if len(d0) >= n {
			d0 = d0[:n]
			for i, v := range d0 {
				if uint32(v) > 255 {
					if v < 0 {
						v = 0
					} else {
						v = 255
					}
				}
				out[i] = byte(v)
			}
			return out
		}
	}
	for c := 0; c < nc && c < len(im.Data); c++ {
		prec := 8
		if c < len(im.BPC) && im.BPC[c] > 0 {
			prec = min(im.BPC[c], 30)
		}
		var off int32
		if c < len(im.Signed) && im.Signed[c] {
			off = 1 << uint(prec-1)
		}
		maxv := int32(1)<<uint(prec) - 1
		src := im.Data[c]
		if len(src) > n {
			src = src[:n]
		}
		switch {
		case prec == 8:
			for i, v := range src {
				v += off
				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}
				out[i*nc+c] = byte(v)
			}
		case prec > 8:
			sh := uint(prec - 8)
			for i, v := range src {
				v += off
				if v < 0 {
					v = 0
				} else if v > maxv {
					v = maxv
				}
				out[i*nc+c] = byte(v >> sh)
			}
		default:
			var lut [256]byte
			for i := int32(0); i <= maxv; i++ {
				lut[i] = byte((i*255 + maxv/2) / maxv)
			}
			for i, v := range src {
				v += off
				if v < 0 {
					v = 0
				} else if v > maxv {
					v = maxv
				}
				out[i*nc+c] = lut[v]
			}
		}
	}
	return out
}

type cmapEntry struct{ cmp, mtyp, pcol int }

type cdefEntry struct{ cn, typ, asoc int }

type jp2Info struct {
	cs         int
	icc        []byte
	haveColr   bool
	pal        *Palette
	cmap       []cmapEntry
	cdef       []cdefEntry
	codestream []byte
}

func isJP2(d []byte) bool {
	if len(d) < 8 {
		return false
	}
	switch string(d[4:8]) {
	case "jP  ", "ftyp", "jp2h", "jp2c":
		return true
	}
	return false
}

func parseJP2(d []byte) (*jp2Info, error) {
	info := &jp2Info{}
	info.walk(d, 0)
	if info.codestream == nil {
		i := bytes.Index(d, []byte{0xFF, 0x4F, 0xFF, 0x51})
		if i < 0 {
			return nil, fmt.Errorf("%w: no codestream box", ErrFormat)
		}
		info.codestream = d[i:]
	}
	return info, nil
}

func (info *jp2Info) walk(d []byte, depth int) {
	for len(d) >= 8 {
		l := uint64(binary.BigEndian.Uint32(d))
		typ := string(d[4:8])
		h := uint64(8)
		switch l {
		case 0:
			l = uint64(len(d))
		case 1:
			if len(d) < 16 {
				return
			}
			l, h = binary.BigEndian.Uint64(d[8:]), 16
		}
		if l > uint64(len(d)) {
			l = uint64(len(d))
		}
		if l < h {
			return
		}
		body := d[h:l]
		switch typ {
		case "jp2h":
			if depth < 4 {
				info.walk(body, depth+1)
			}
		case "colr":
			info.parseColr(body)
		case "pclr":
			info.parsePclr(body)
		case "cmap":
			for i := 0; i+4 <= len(body); i += 4 {
				info.cmap = append(info.cmap, cmapEntry{be16(body[i:]), int(body[i+2]), int(body[i+3])})
			}
		case "cdef":
			if len(body) >= 2 {
				n := be16(body)
				for i := 0; i < n && 2+6*i+6 <= len(body); i++ {
					b := body[2+6*i:]
					info.cdef = append(info.cdef, cdefEntry{be16(b), be16(b[2:]), be16(b[4:])})
				}
			}
		case "jp2c":
			if info.codestream == nil {
				info.codestream = body
			}
		}
		d = d[l:]
	}
}

func (info *jp2Info) parseColr(b []byte) {
	if info.haveColr || len(b) < 3 {
		return
	}
	switch b[0] {
	case 1:
		if len(b) >= 7 {
			info.cs = be32(b[3:])
			info.haveColr = true
		}
	case 2, 3:
		info.icc = b[3:]
		info.haveColr = true
	}
}

func (info *jp2Info) parsePclr(b []byte) {
	if len(b) < 3 {
		return
	}
	ne, npc := be16(b), int(b[2])
	if npc == 0 || len(b) < 3+npc || ne == 0 {
		return
	}
	pal := &Palette{Entries: make([][]int32, npc), BPC: make([]int, npc), Signed: make([]bool, npc)}
	nbytes := make([]int, npc)
	for j := 0; j < npc; j++ {
		v := b[3+j]
		pal.BPC[j] = int(v&0x7F) + 1
		pal.Signed[j] = v&0x80 != 0
		nbytes[j] = (pal.BPC[j] + 7) / 8
		pal.Entries[j] = make([]int32, ne)
	}
	p := 3 + npc
	for e := 0; e < ne; e++ {
		for j := 0; j < npc; j++ {
			if p+nbytes[j] > len(b) {
				info.pal = pal
				return
			}
			var v uint32
			for k := 0; k < nbytes[j]; k++ {
				v = v<<8 | uint32(b[p+k])
			}
			p += nbytes[j]
			bpc := pal.BPC[j]
			if bpc < 32 {
				v &= 1<<uint(bpc) - 1
			}
			x := int32(v)
			if pal.Signed[j] && bpc < 32 && v&(1<<uint(bpc-1)) != 0 {
				x = int32(v) - int32(1<<uint(bpc))
			}
			pal.Entries[j][e] = x
		}
	}
	info.pal = pal
}

func (info *jp2Info) apply(img *Image) {
	img.ColorSpace = info.cs
	img.ICC = info.icc
	if info.pal != nil {
		pal := info.pal
		cm := info.cmap
		if len(cm) == 0 {
			for j := range pal.Entries {
				cm = append(cm, cmapEntry{0, 1, j})
			}
		}
		var data [][]int32
		var bpc []int
		var signed []bool
		for _, m := range cm {
			if m.cmp >= img.NumComps {
				continue
			}
			src := img.Data[m.cmp]
			if m.mtyp == 0 || m.pcol >= len(pal.Entries) {
				data = append(data, src)
				bpc = append(bpc, img.BPC[m.cmp])
				signed = append(signed, img.Signed[m.cmp])
				continue
			}
			col := pal.Entries[m.pcol]
			out := make([]int32, len(src))
			last := int32(len(col) - 1)
			for i, v := range src {
				out[i] = col[min(max(v, 0), last)]
			}
			data = append(data, out)
			bpc = append(bpc, pal.BPC[m.pcol])
			signed = append(signed, pal.Signed[m.pcol])
		}
		if len(data) > 0 {
			img.Data, img.BPC, img.Signed, img.NumComps = data, bpc, signed, len(data)
		}
		img.Palette = pal
	}
	if len(info.cdef) > 0 {
		n := img.NumComps
		typ := make([]int, n)
		asoc := make([]int, n)
		for i := range typ {
			typ[i], asoc[i] = 0xFFFF, 0xFFFF
		}
		for _, e := range info.cdef {
			if e.cn < n {
				typ[e.cn], asoc[e.cn] = e.typ, e.asoc
			}
		}
		key := func(i int) int {
			switch typ[i] {
			case 0:
				if asoc[i] >= 1 && asoc[i] < 0xFFFF {
					return asoc[i]
				}
				return 70000
			case 1, 2:
				img.HasAlpha = true
				return 90000
			}
			return 80000
		}
		order := make([]int, n)
		keys := make([]int, n)
		for i := range order {
			order[i] = i
			keys[i] = key(i)
		}
		slices.SortStableFunc(order, func(a, b int) int { return keys[a] - keys[b] })
		data := make([][]int32, n)
		bpc := make([]int, n)
		signed := make([]bool, n)
		for i, o := range order {
			data[i], bpc[i], signed[i] = img.Data[o], img.BPC[o], img.Signed[o]
		}
		img.Data, img.BPC, img.Signed = data, bpc, signed
		if img.HasAlpha && keys[order[n-1]] != 90000 {
			img.HasAlpha = false
		}
	}
}
