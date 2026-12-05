package render

import (
	"encoding/binary"
	"image"
	"math"
	"math/bits"
	"runtime"
	"sync"

	"gotero/internal/pdf/geom"
)

var (
	popcount8 [256]uint8
	nibblePop [256]uint16
	pairPop   [256]uint32
)

func init() {
	for i := 0; i < 256; i++ {
		b := uint8(i)
		popcount8[i] = uint8(bits.OnesCount8(b))
		hi := uint16(bits.OnesCount8(b >> 4))
		lo := uint16(bits.OnesCount8(b & 0x0f))
		nibblePop[i] = hi | (lo << 8)
		p0 := uint32(bits.OnesCount8((b >> 6) & 3))
		p1 := uint32(bits.OnesCount8((b >> 4) & 3))
		p2 := uint32(bits.OnesCount8((b >> 2) & 3))
		p3 := uint32(bits.OnesCount8(b & 3))
		pairPop[i] = p0 | (p1 << 8) | (p2 << 16) | (p3 << 24)
	}
}

func parallelRows(totalRows int, minWork int, totalWork int, fn func(y0, y1 int)) {
	workers := min(runtime.GOMAXPROCS(0), 8)
	if workers <= 1 || totalRows < 32 || totalWork < minWork {
		fn(0, totalRows)
		return
	}
	if workers > totalRows/8 {
		workers = max(1, totalRows/8)
	}
	var wg sync.WaitGroup
	wg.Add(workers - 1)
	for w := 0; w < workers; w++ {
		y0 := w * totalRows / workers
		y1 := (w + 1) * totalRows / workers
		if w == workers-1 {
			fn(y0, y1)
		} else {
			go func(a, b int) {
				defer wg.Done()
				fn(a, b)
			}(y0, y1)
		}
	}
	wg.Wait()
}

// build1BitImage directly unpacks and/or downsamples a 1-bit monochrome/mask
// image from packed bits into an 8-bit grayscale pimage without per-pixel
// bit unpacking or LUT conversion.
func build1BitImage(data []byte, w, h, k int, v0, v1 uint8) *pimage {
	f := 1 << k
	ow, oh := (w+f-1)/f, (h+f-1)/f
	out := &pimage{w: ow, h: oh, n: 1, pix: make([]uint8, ow*oh)}
	stride := (w + 7) >> 3
	if stride == 0 || h == 0 {
		return out
	}

	// k == 0: 1:1 unpack via 256-entry 8-byte LUT
	if k == 0 {
		var lut [256][8]uint8
		for b := 0; b < 256; b++ {
			for bit := 0; bit < 8; bit++ {
				if (b>>(7-uint(bit)))&1 != 0 {
					lut[b][bit] = v1
				} else {
					lut[b][bit] = v0
				}
			}
		}
		fullBytes := w >> 3
		remBits := w & 7
		parallelRows(h, 256*256, w*h, func(y0, y1 int) {
			for y := y0; y < y1; y++ {
				src := data[y*stride : y*stride+stride]
				dst := out.pix[y*w : y*w+w]
				for bi := 0; bi < fullBytes; bi++ {
					entry := lut[src[bi]]
					o := bi << 3
					copy(dst[o:o+8], entry[:])
				}
				if remBits > 0 {
					entry := lut[src[fullBytes]]
					o := fullBytes << 3
					copy(dst[o:o+remBits], entry[:remBits])
				}
			}
		})
		return out
	}

	// Trailing-bit mask for the final byte of each source row so padding bits are ignored.
	tailMask := byte(0xff)
	if rem := w & 7; rem != 0 {
		tailMask = byte(0xff << uint(8-rem))
	}
	lastByteIdx := stride - 1

	mapCount := func(ones, total int) uint8 {
		num := ones*int(v1) + (total-ones)*int(v0) + total/2
		return uint8(num / total)
	}

	switch k {
	case 1: // 2x2 blocks -> 4 output pixels per input byte
		var lut4 [5]uint8
		for c := 0; c <= 4; c++ {
			lut4[c] = mapCount(c, 4)
		}
		fullBytes := w >> 3 // each full byte yields 4 complete 2-pixel blocks
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy0 := oy << 1
				sy1 := min(sy0+2, h)
				rows := sy1 - sy0
				dst := out.pix[oy*ow : oy*ow+ow]
				if rows == 2 {
					r0 := data[sy0*stride : sy0*stride+stride]
					r1 := data[(sy0+1)*stride : (sy0+1)*stride+stride]
					for bi := 0; bi < fullBytes; bi++ {
						s := pairPop[r0[bi]] + pairPop[r1[bi]]
						o := bi << 2
						dst[o] = lut4[s&0xff]
						dst[o+1] = lut4[(s>>8)&0xff]
						dst[o+2] = lut4[(s>>16)&0xff]
						dst[o+3] = lut4[s>>24]
					}
					for bx := fullBytes << 2; bx < ow; bx++ {
						sx := bx << 1
						cx := min(2, w-sx)
						bi := sx >> 3
						sh := uint(6 - (sx & 7))
						mask := byte(0x03)
						if cx == 1 {
							mask = 0x02
						}
						ones := int(popcount8[(r0[bi]>>sh)&mask]) + int(popcount8[(r1[bi]>>sh)&mask])
						dst[bx] = mapCount(ones, cx*2)
					}
				} else {
					r0 := data[sy0*stride : sy0*stride+stride]
					for bx := 0; bx < ow; bx++ {
						sx := bx << 1
						cx := min(2, w-sx)
						bi := sx >> 3
						sh := uint(6 - (sx & 7))
						mask := byte(0x03)
						if cx == 1 {
							mask = 0x02
						}
						ones := int(popcount8[(r0[bi]>>sh)&mask])
						dst[bx] = mapCount(ones, cx)
					}
				}
			}
		})
		return out

	case 2: // 4x4 blocks -> 2 output pixels per input byte
		var lut16 [17]uint8
		for c := 0; c <= 16; c++ {
			lut16[c] = mapCount(c, 16)
		}
		fullBytes := w >> 3 // each full byte yields 2 complete 4-pixel blocks
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy0 := oy << 2
				sy1 := min(sy0+4, h)
				rows := sy1 - sy0
				dst := out.pix[oy*ow : oy*ow+ow]
				if rows == 4 {
					r0 := data[sy0*stride : sy0*stride+stride]
					r1 := data[(sy0+1)*stride : (sy0+1)*stride+stride]
					r2 := data[(sy0+2)*stride : (sy0+2)*stride+stride]
					r3 := data[(sy0+3)*stride : (sy0+3)*stride+stride]
					for bi := 0; bi < fullBytes; bi++ {
						s := nibblePop[r0[bi]] + nibblePop[r1[bi]] + nibblePop[r2[bi]] + nibblePop[r3[bi]]
						o := bi << 1
						dst[o] = lut16[s&0xff]
						dst[o+1] = lut16[s>>8]
					}
					for bx := fullBytes << 1; bx < ow; bx++ {
						sx := bx << 2
						cx := min(4, w-sx)
						bi := sx >> 3
						sh := uint(4 - (sx & 7))
						mask := byte(0x0f << uint(4-cx)) & 0x0f
						ones := int(popcount8[(r0[bi]>>sh)&mask]) +
							int(popcount8[(r1[bi]>>sh)&mask]) +
							int(popcount8[(r2[bi]>>sh)&mask]) +
							int(popcount8[(r3[bi]>>sh)&mask])
						dst[bx] = mapCount(ones, cx*4)
					}
				} else {
					for bx := 0; bx < ow; bx++ {
						sx := bx << 2
						cx := min(4, w-sx)
						bi := sx >> 3
						sh := uint(4 - (sx & 7))
						mask := byte(0x0f << uint(4-cx)) & 0x0f
						ones := 0
						for sy := sy0; sy < sy1; sy++ {
							ones += int(popcount8[(data[sy*stride+bi]>>sh)&mask])
						}
						dst[bx] = mapCount(ones, cx*rows)
					}
				}
			}
		})
		return out

	case 3: // 8x8 blocks -> 1 output pixel per input byte
		var lut64 [65]uint8
		for c := 0; c <= 64; c++ {
			lut64[c] = mapCount(c, 64)
		}
		fullCols := w >> 3
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy0 := oy << 3
				sy1 := min(sy0+8, h)
				rows := sy1 - sy0
				dst := out.pix[oy*ow : oy*ow+ow]
				if rows == 8 {
					r0 := data[sy0*stride : sy0*stride+stride]
					r1 := data[(sy0+1)*stride : (sy0+1)*stride+stride]
					r2 := data[(sy0+2)*stride : (sy0+2)*stride+stride]
					r3 := data[(sy0+3)*stride : (sy0+3)*stride+stride]
					r4 := data[(sy0+4)*stride : (sy0+4)*stride+stride]
					r5 := data[(sy0+5)*stride : (sy0+5)*stride+stride]
					r6 := data[(sy0+6)*stride : (sy0+6)*stride+stride]
					r7 := data[(sy0+7)*stride : (sy0+7)*stride+stride]
					for bx := 0; bx < fullCols; bx++ {
						c := int(popcount8[r0[bx]]) + int(popcount8[r1[bx]]) +
							int(popcount8[r2[bx]]) + int(popcount8[r3[bx]]) +
							int(popcount8[r4[bx]]) + int(popcount8[r5[bx]]) +
							int(popcount8[r6[bx]]) + int(popcount8[r7[bx]])
						dst[bx] = lut64[c]
					}
					if fullCols < ow {
						cx := w - (fullCols << 3)
						c := int(popcount8[r0[lastByteIdx]&tailMask]) + int(popcount8[r1[lastByteIdx]&tailMask]) +
							int(popcount8[r2[lastByteIdx]&tailMask]) + int(popcount8[r3[lastByteIdx]&tailMask]) +
							int(popcount8[r4[lastByteIdx]&tailMask]) + int(popcount8[r5[lastByteIdx]&tailMask]) +
							int(popcount8[r6[lastByteIdx]&tailMask]) + int(popcount8[r7[lastByteIdx]&tailMask])
						dst[fullCols] = mapCount(c, cx*8)
					}
				} else {
					for bx := 0; bx < ow; bx++ {
						cx := min(8, w-(bx<<3))
						mask := byte(0xff)
						if bx == lastByteIdx {
							mask = tailMask
						}
						ones := 0
						for sy := sy0; sy < sy1; sy++ {
							ones += int(popcount8[data[sy*stride+bx]&mask])
						}
						dst[bx] = mapCount(ones, cx*rows)
					}
				}
			}
		})
		return out

	default: // k >= 4: each block is bpb = 1<<(k-3) bytes wide
		bpb := 1 << (k - 3)
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy0 := oy << k
				sy1 := min(sy0+f, h)
				rows := sy1 - sy0
				dst := out.pix[oy*ow : oy*ow+ow]
				for bx := 0; bx < ow; bx++ {
					bStart := bx * bpb
					bEnd := min(bStart+bpb, stride)
					cx := min(f, w-(bx<<k))
					ones := 0
					for sy := sy0; sy < sy1; sy++ {
						row := data[sy*stride:]
						bi := bStart
						// Fast 8-byte popcount chunks when away from last partial byte
						lim := bEnd
						if lim == stride && tailMask != 0xff {
							lim--
						}
						for ; bi+8 <= lim; bi += 8 {
							ones += bits.OnesCount64(binary.LittleEndian.Uint64(row[bi : bi+8]))
						}
						for ; bi < lim; bi++ {
							ones += int(popcount8[row[bi]])
						}
						if lim < bEnd {
							ones += int(popcount8[row[lim]&tailMask])
						}
					}
					dst[bx] = mapCount(ones, cx*rows)
				}
			}
		})
		return out
	}
}

// downsamplePImage fast-downsamples an 8-bit pimage (n=1 or n=3) by 2^k.
func downsamplePImage(src *pimage, k int) *pimage {
	if k <= 0 || src == nil {
		return src
	}
	for k > 0 && (src.w>>k == 0 || src.h>>k == 0) {
		k--
	}
	if k == 0 {
		return src
	}
	return build8BitDownsample(src.pix, src.w, src.h, src.n, k)
}

// build8BitDownsample downsamples packed 8-bit n-channel pixels (n=1 or n=3) by 2^k.
func build8BitDownsample(data []byte, w, h, n, k int) *pimage {
	f := 1 << k
	ow, oh := (w+f-1)/f, (h+f-1)/f
	out := &pimage{w: ow, h: oh, n: n, pix: make([]uint8, ow*oh*n)}
	stride := w * n

	if k == 1 && n == 3 {
		fullX := w >> 1
		oddX := w&1 != 0
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy := oy << 1
				dst := out.pix[oy*ow*3 : (oy+1)*ow*3]
				if sy+1 < h {
					r0 := data[sy*stride : (sy+1)*stride]
					r1 := data[(sy+1)*stride : (sy+2)*stride]
					for bx := 0; bx < fullX; bx++ {
						s := bx * 6
						d := bx * 3
						dst[d] = uint8((uint32(r0[s]) + uint32(r0[s+3]) + uint32(r1[s]) + uint32(r1[s+3]) + 2) >> 2)
						dst[d+1] = uint8((uint32(r0[s+1]) + uint32(r0[s+4]) + uint32(r1[s+1]) + uint32(r1[s+4]) + 2) >> 2)
						dst[d+2] = uint8((uint32(r0[s+2]) + uint32(r0[s+5]) + uint32(r1[s+2]) + uint32(r1[s+5]) + 2) >> 2)
					}
					if oddX {
						s := fullX * 6
						d := fullX * 3
						dst[d] = uint8((uint32(r0[s]) + uint32(r1[s]) + 1) >> 1)
						dst[d+1] = uint8((uint32(r0[s+1]) + uint32(r1[s+1]) + 1) >> 1)
						dst[d+2] = uint8((uint32(r0[s+2]) + uint32(r1[s+2]) + 1) >> 1)
					}
				} else {
					r0 := data[sy*stride : (sy+1)*stride]
					for bx := 0; bx < fullX; bx++ {
						s := bx * 6
						d := bx * 3
						dst[d] = uint8((uint32(r0[s]) + uint32(r0[s+3]) + 1) >> 1)
						dst[d+1] = uint8((uint32(r0[s+1]) + uint32(r0[s+4]) + 1) >> 1)
						dst[d+2] = uint8((uint32(r0[s+2]) + uint32(r0[s+5]) + 1) >> 1)
					}
					if oddX {
						s := fullX * 6
						d := fullX * 3
						dst[d], dst[d+1], dst[d+2] = r0[s], r0[s+1], r0[s+2]
					}
				}
			}
		})
		return out
	}

	if k == 1 && n == 1 {
		fullX := w >> 1
		oddX := w&1 != 0
		parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
			for oy := oy0; oy < oy1; oy++ {
				sy := oy << 1
				dst := out.pix[oy*ow : (oy+1)*ow]
				if sy+1 < h {
					r0 := data[sy*stride : (sy+1)*stride]
					r1 := data[(sy+1)*stride : (sy+2)*stride]
					for bx := 0; bx < fullX; bx++ {
						s := bx << 1
						dst[bx] = uint8((uint32(r0[s]) + uint32(r0[s+1]) + uint32(r1[s]) + uint32(r1[s+1]) + 2) >> 2)
					}
					if oddX {
						dst[fullX] = uint8((uint32(r0[w-1]) + uint32(r1[w-1]) + 1) >> 1)
					}
				} else {
					r0 := data[sy*stride : (sy+1)*stride]
					for bx := 0; bx < fullX; bx++ {
						s := bx << 1
						dst[bx] = uint8((uint32(r0[s]) + uint32(r0[s+1]) + 1) >> 1)
					}
					if oddX {
						dst[fullX] = r0[w-1]
					}
				}
			}
		})
		return out
	}

	// General k >= 1 for n == 1 or n == 3
	parallelRows(oh, 256*256, w*h, func(oy0, oy1 int) {
		for oy := oy0; oy < oy1; oy++ {
			sy0 := oy << k
			sy1 := min(sy0+f, h)
			rows := sy1 - sy0
			dst := out.pix[oy*ow*n : (oy+1)*ow*n]
			if n == 1 {
				for bx := 0; bx < ow; bx++ {
					sx0 := bx << k
					sx1 := min(sx0+f, w)
					var sum uint32
					for sy := sy0; sy < sy1; sy++ {
						row := data[sy*stride:]
						for sx := sx0; sx < sx1; sx++ {
							sum += uint32(row[sx])
						}
					}
					cnt := uint32((sx1 - sx0) * rows)
					dst[bx] = uint8((sum + cnt/2) / cnt)
				}
			} else {
				for bx := 0; bx < ow; bx++ {
					sx0 := bx << k
					sx1 := min(sx0+f, w)
					var sr, sg, sb uint32
					for sy := sy0; sy < sy1; sy++ {
						row := data[sy*stride:]
						for sx := sx0; sx < sx1; sx++ {
							o := sx * 3
							sr += uint32(row[o])
							sg += uint32(row[o+1])
							sb += uint32(row[o+2])
						}
					}
					cnt := uint32((sx1 - sx0) * rows)
					half := cnt / 2
					d := bx * 3
					dst[d] = uint8((sr + half) / cnt)
					dst[d+1] = uint8((sg + half) / cnt)
					dst[d+2] = uint8((sb + half) / cnt)
				}
			}
		}
	})
	return out
}

// tryBlitAlignedOpaque directly resamples and writes an axis-aligned opaque
// image into the canvas destination RGBA image, bypassing raster coverage mask
// allocation, span copying, and float64 per-pixel sampling.
func (c *Canvas) tryBlitAlignedOpaque(rect image.Rectangle, d *Draw, img *pimage, inv geom.Matrix, smooth bool) bool {
	if img == nil || (img.n != 1 && img.n != 3) {
		return false
	}
	if d.Blend != BlendNormal || d.SoftMask != nil || d.Alpha < 1 {
		return false
	}
	L := c.top()
	if L.knockout || L.shape != nil {
		return false
	}
	r := rect.Intersect(c.clipRect(d)).Intersect(L.img.Rect)
	if r.Empty() {
		return true
	}
	toImg := geom.Matrix{float64(img.w), 0, 0, -float64(img.h), 0, float64(img.h)}
	m := inv.Mul(toImg)
	const eps = 1e-9

	isAxis := math.Abs(m[1]) < eps && math.Abs(m[2]) < eps
	isRot90 := !isAxis && math.Abs(m[0]) < eps && math.Abs(m[3]) < eps
	if !isAxis && !isRot90 {
		return false
	}

	blit := func(sub image.Rectangle) {
		if sub.Empty() {
			return
		}
		if isAxis {
			blitAxisAligned(L.img, sub, img, m[0], m[4], m[3], m[5], smooth)
		} else {
			blitRotated90(L.img, sub, img, m[2], m[4], m[1], m[5], smooth)
		}
	}

	if d.Clip == nil || d.Clip.Mask == nil {
		blit(r)
		return true
	}
	// Fractional rectangular CropBox/clip masks have a guaranteed-opaque interior
	// covering ~99.8% of pixels and 1px partial-coverage edges.
	inner := r.Intersect(d.Clip.OpaqueRect)
	if inner.Empty() {
		return false
	}
	blit(inner)
	// Composite the thin edge strips (top, bottom, left, right) outside inner via FillRect.
	if inner != r {
		edgeDraw := *d
		edgeDraw.Paint = &imagePaint{img: newSampler(img, inv, smooth)}
		if r.Min.Y < inner.Min.Y {
			c.FillRect(image.Rect(r.Min.X, r.Min.Y, r.Max.X, inner.Min.Y), &edgeDraw)
		}
		if inner.Max.Y < r.Max.Y {
			c.FillRect(image.Rect(r.Min.X, inner.Max.Y, r.Max.X, r.Max.Y), &edgeDraw)
		}
		if r.Min.X < inner.Min.X {
			c.FillRect(image.Rect(r.Min.X, inner.Min.Y, inner.Min.X, inner.Max.Y), &edgeDraw)
		}
		if inner.Max.X < r.Max.X {
			c.FillRect(image.Rect(inner.Max.X, inner.Min.Y, r.Max.X, inner.Max.Y), &edgeDraw)
		}
	}
	// 90° or 270° rotated: m[0] == 0 && m[3] == 0
	return true
}

// sample1DTable precomputes 1D sampling (either bilinear or area) for axis-aligned masked blits.
type sampleAxis struct {
	area  bool
	taps  []tap1D
	spans []areaSpan
	wts   []uint16
}

func buildSampleAxis(dstStart, dstLen, srcLen, stride int, scale, offset float64) sampleAxis {
	if math.Abs(scale) > 1.25 {
		sp, wt := buildAreaTable(dstStart, dstLen, srcLen, scale, offset)
		return sampleAxis{area: true, spans: sp, wts: wt}
	}
	taps := make([]tap1D, dstLen)
	for i := 0; i < dstLen; i++ {
		s := scale*(float64(dstStart+i)+0.5) + offset - 0.5
		f0 := math.Floor(s)
		w := uint32((s - f0) * 256)
		i0 := clampInt(int(f0), 0, srcLen-1)
		i1 := clampInt(int(f0)+1, 0, srcLen-1)
		taps[i] = tap1D{i0: int32(i0 * stride), i1: int32(i1 * stride), w0: 256 - w, w1: w}
	}
	return sampleAxis{taps: taps}
}

func evalMaskRow(axX sampleAxis, ySpan areaSpan, yWts []uint16, yTap tap1D, yArea bool, pix []uint8, sw int, dw int, out []uint8) {
	if !axX.area && !yArea {
		r0 := pix[yTap.i0 : yTap.i0+int32(sw)]
		r1 := pix[yTap.i1 : yTap.i1+int32(sw)]
		wy0, wy1 := yTap.w0, yTap.w1
		for x, t := range axX.taps {
			top := uint32(r0[t.i0])*t.w0 + uint32(r0[t.i1])*t.w1
			bot := uint32(r1[t.i0])*t.w0 + uint32(r1[t.i1])*t.w1
			out[x] = uint8((top*wy0 + bot*wy1 + 32768) >> 16)
		}
		return
	}
	// General separable area/bilinear evaluation for 1-channel mask
	sampleRow := func(sy int) []uint8 {
		return pix[sy*sw : sy*sw+sw]
	}
	evalX := func(srow []uint8, x int) uint32 {
		if !axX.area {
			t := axX.taps[x]
			return (uint32(srow[t.i0])*t.w0 + uint32(srow[t.i1])*t.w1 + 128) >> 8
		}
		sp := axX.spans[x]
		var acc uint32
		p := int(sp.start)
		wo := int(sp.wOff)
		for j := 0; j < int(sp.count); j++ {
			acc += uint32(srow[p+j]) * uint32(axX.wts[wo+j])
		}
		return (acc + 128) >> 8
	}
	if !yArea {
		r0 := sampleRow(int(yTap.i0) / sw)
		r1 := sampleRow(int(yTap.i1) / sw)
		wy0, wy1 := yTap.w0, yTap.w1
		for x := 0; x < dw; x++ {
			v0 := evalX(r0, x)
			v1 := evalX(r1, x)
			out[x] = uint8((v0*wy0 + v1*wy1 + 128) >> 8)
		}
		return
	}
	cnt := int(ySpan.count)
	wo := int(ySpan.wOff)
	if cnt == 1 {
		r0 := sampleRow(int(ySpan.start))
		for x := 0; x < dw; x++ {
			out[x] = uint8(evalX(r0, x))
		}
		return
	}
	if cnt == 2 {
		r0 := sampleRow(int(ySpan.start))
		r1 := sampleRow(int(ySpan.start + 1))
		w0, w1 := uint32(yWts[wo]), uint32(yWts[wo+1])
		for x := 0; x < dw; x++ {
			out[x] = uint8((evalX(r0, x)*w0 + evalX(r1, x)*w1 + 128) >> 8)
		}
		return
	}
	if cnt == 3 {
		r0 := sampleRow(int(ySpan.start))
		r1 := sampleRow(int(ySpan.start + 1))
		r2 := sampleRow(int(ySpan.start + 2))
		w0, w1, w2 := uint32(yWts[wo]), uint32(yWts[wo+1]), uint32(yWts[wo+2])
		for x := 0; x < dw; x++ {
			out[x] = uint8((evalX(r0, x)*w0 + evalX(r1, x)*w1 + evalX(r2, x)*w2 + 128) >> 8)
		}
		return
	}
	for x := 0; x < dw; x++ {
		var acc uint32
		for j := 0; j < cnt; j++ {
			acc += evalX(sampleRow(int(ySpan.start)+j), x) * uint32(yWts[wo+j])
		}
		out[x] = uint8((acc + 128) >> 8)
	}
}

// tryBlitAlignedMasked fast-composites an axis-aligned stencil (img == nil, solid color)
// or masked image (img != nil, alpha != nil) directly onto dst, skipping transparent
// mask pixels (m == 0) which dominate scanned MRC pages.
func (c *Canvas) tryBlitAlignedMasked(rect image.Rectangle, d *Draw, img *pimage, alpha *pimage, inv geom.Matrix, smooth bool, dim float64) bool {
	if alpha == nil || alpha.n != 1 {
		return false
	}
	if img != nil && img.n != 1 && img.n != 3 {
		return false
	}
	if d.Blend != BlendNormal || d.SoftMask != nil || d.Alpha <= 0 {
		return false
	}
	L := c.top()
	if L.knockout || L.shape != nil {
		return false
	}
	r := rect.Intersect(c.clipRect(d)).Intersect(L.img.Rect)
	if r.Empty() {
		return true
	}
	toAlpha := geom.Matrix{float64(alpha.w), 0, 0, -float64(alpha.h), 0, float64(alpha.h)}
	ma := inv.Mul(toAlpha)
	const eps = 1e-9
	if math.Abs(ma[1]) >= eps || math.Abs(ma[2]) >= eps {
		return false
	}
	var mi geom.Matrix
	if img != nil {
		toImg := geom.Matrix{float64(img.w), 0, 0, -float64(img.h), 0, float64(img.h)}
		mi = inv.Mul(toImg)
		if math.Abs(mi[1]) >= eps || math.Abs(mi[2]) >= eps {
			return false
		}
	}

	alphaScale := uint32(math.Round(math.Max(0, math.Min(1, d.Alpha)) * 255))
	if img != nil && dim > 0 && dim < 1 {
		alphaScale = uint32(float64(alphaScale) * dim)
	}
	if alphaScale == 0 {
		return true
	}

	blitMasked := func(sub image.Rectangle) {
		if sub.Empty() {
			return
		}
		dw, dh := sub.Dx(), sub.Dy()
		axX := buildSampleAxis(sub.Min.X, dw, alpha.w, 1, ma[0], ma[4])
		axY := buildSampleAxis(sub.Min.Y, dh, alpha.h, alpha.w, ma[3], ma[5])

		var imgX, imgY sampleAxis
		if img != nil {
			imgX = buildSampleAxis(sub.Min.X, dw, img.w, img.n, mi[0], mi[4])
			imgY = buildSampleAxis(sub.Min.Y, dh, img.h, img.w*img.n, mi[3], mi[5])
		}

		// Solid stencil color (pre-scaled by d.Color[3] and alphaScale)
		colR, colG, colB := uint32(d.Color[0]), uint32(d.Color[1]), uint32(d.Color[2])
		colA := mul255(uint32(d.Color[3]), alphaScale)

		parallelRows(dh, 64*64, dw*dh, func(ry0, ry1 int) {
			maskRow := make([]uint8, dw)
			for dy := ry0; dy < ry1; dy++ {
				var ys areaSpan
				var yt tap1D
				if axY.area {
					ys = axY.spans[dy]
				} else {
					yt = axY.taps[dy]
				}
				evalMaskRow(axX, ys, axY.wts, yt, axY.area, alpha.pix, alpha.w, dw, maskRow)
				drow := L.img.Pix[L.img.PixOffset(sub.Min.X, sub.Min.Y+dy):]

				if img == nil {
					// Stencil mask with solid fill color
					for x := 0; x < dw; x++ {
						m := uint32(maskRow[x])
						if m == 0 {
							continue
						}
						sa := mul255(colA, m)
						o := x * 4
						if sa == 255 {
							drow[o], drow[o+1], drow[o+2], drow[o+3] = uint8(colR), uint8(colG), uint8(colB), 255
							continue
						}
						ia := 255 - sa
						drow[o] = uint8(mul255(colR, sa) + mul255(uint32(drow[o]), ia))
						drow[o+1] = uint8(mul255(colG, sa) + mul255(uint32(drow[o+1]), ia))
						drow[o+2] = uint8(mul255(colB, sa) + mul255(uint32(drow[o+2]), ia))
						drow[o+3] = uint8(sa + mul255(uint32(drow[o+3]), ia))
					}
					continue
				}

				// Masked image (e.g. MRC foreground layer + 1-bit text mask)
				// Only sample img where maskRow[x] > 0!
				in := img.n
				istride := img.w * in
				for x := 0; x < dw; x++ {
					m := uint32(maskRow[x])
					if m == 0 {
						continue
					}
					var cr, cg, cb uint32
					if !imgX.area && !imgY.area {
						tx := imgX.taps[x]
						ty := imgY.taps[dy]
						r0 := img.pix[ty.i0:]
						r1 := img.pix[ty.i1:]
						if in == 1 {
							top := uint32(r0[tx.i0])*tx.w0 + uint32(r0[tx.i1])*tx.w1
							bot := uint32(r1[tx.i0])*tx.w0 + uint32(r1[tx.i1])*tx.w1
							cr = (top*ty.w0 + bot*ty.w1 + 32768) >> 16
							cg, cb = cr, cr
						} else {
							tr := uint32(r0[tx.i0])*tx.w0 + uint32(r0[tx.i1])*tx.w1
							tg := uint32(r0[tx.i0+1])*tx.w0 + uint32(r0[tx.i1+1])*tx.w1
							tb := uint32(r0[tx.i0+2])*tx.w0 + uint32(r0[tx.i1+2])*tx.w1
							br := uint32(r1[tx.i0])*tx.w0 + uint32(r1[tx.i1])*tx.w1
							bg := uint32(r1[tx.i0+1])*tx.w0 + uint32(r1[tx.i1+1])*tx.w1
							bb := uint32(r1[tx.i0+2])*tx.w0 + uint32(r1[tx.i1+2])*tx.w1
							cr = (tr*ty.w0 + br*ty.w1 + 32768) >> 16
							cg = (tg*ty.w0 + bg*ty.w1 + 32768) >> 16
							cb = (tb*ty.w0 + bb*ty.w1 + 32768) >> 16
						}
					} else {
						// Nearest-bilinear/area fallback for single non-zero mask pixel
						sy := mi[3]*(float64(sub.Min.Y+dy)+0.5) + mi[5] - 0.5
						sx := mi[0]*(float64(sub.Min.X+x)+0.5) + mi[4] - 0.5
						fx0, fy0 := math.Floor(sx), math.Floor(sy)
						wx := uint32((sx - fx0) * 256)
						wy := uint32((sy - fy0) * 256)
						x0 := clampInt(int(fx0), 0, img.w-1) * in
						x1 := clampInt(int(fx0)+1, 0, img.w-1) * in
						y0 := clampInt(int(fy0), 0, img.h-1) * istride
						y1 := clampInt(int(fy0)+1, 0, img.h-1) * istride
						r0, r1 := img.pix[y0:], img.pix[y1:]
						wx0, wy0 := 256-wx, 256-wy
						if in == 1 {
							top := uint32(r0[x0])*wx0 + uint32(r0[x1])*wx
							bot := uint32(r1[x0])*wx0 + uint32(r1[x1])*wx
							cr = (top*wy0 + bot*wy + 32768) >> 16
							cg, cb = cr, cr
						} else {
							tr := uint32(r0[x0])*wx0 + uint32(r0[x1])*wx
							tg := uint32(r0[x0+1])*wx0 + uint32(r0[x1+1])*wx
							tb := uint32(r0[x0+2])*wx0 + uint32(r0[x1+2])*wx
							br := uint32(r1[x0])*wx0 + uint32(r1[x1])*wx
							bg := uint32(r1[x0+1])*wx0 + uint32(r1[x1+1])*wx
							bb := uint32(r1[x0+2])*wx0 + uint32(r1[x1+2])*wx
							cr = (tr*wy0 + br*wy + 32768) >> 16
							cg = (tg*wy0 + bg*wy + 32768) >> 16
							cb = (tb*wy0 + bb*wy + 32768) >> 16
						}
					}
					sa := mul255(alphaScale, m)
					o := x * 4
					if sa == 255 {
						drow[o], drow[o+1], drow[o+2], drow[o+3] = uint8(cr), uint8(cg), uint8(cb), 255
						continue
					}
					ia := 255 - sa
					drow[o] = uint8(mul255(cr, sa) + mul255(uint32(drow[o]), ia))
					drow[o+1] = uint8(mul255(cg, sa) + mul255(uint32(drow[o+1]), ia))
					drow[o+2] = uint8(mul255(cb, sa) + mul255(uint32(drow[o+2]), ia))
					drow[o+3] = uint8(sa + mul255(uint32(drow[o+3]), ia))
				}
			}
		})
	}

	if d.Clip == nil || d.Clip.Mask == nil {
		blitMasked(r)
		return true
	}
	inner := r.Intersect(d.Clip.OpaqueRect)
	if inner.Empty() {
		return false
	}
	blitMasked(inner)
	if inner != r {
		edgeDraw := *d
		ep := &imagePaint{alpha: newSampler(alpha, inv, true), dim: dim}
		if img == nil {
			ep.color = d.Color
		} else {
			ep.img = newSampler(img, inv, smooth)
		}
		edgeDraw.Paint = ep
		if r.Min.Y < inner.Min.Y {
			c.FillRect(image.Rect(r.Min.X, r.Min.Y, r.Max.X, inner.Min.Y), &edgeDraw)
		}
		if inner.Max.Y < r.Max.Y {
			c.FillRect(image.Rect(r.Min.X, inner.Max.Y, r.Max.X, r.Max.Y), &edgeDraw)
		}
		if r.Min.X < inner.Min.X {
			c.FillRect(image.Rect(r.Min.X, inner.Min.Y, inner.Min.X, inner.Max.Y), &edgeDraw)
		}
		if inner.Max.X < r.Max.X {
			c.FillRect(image.Rect(inner.Max.X, inner.Min.Y, r.Max.X, inner.Max.Y), &edgeDraw)
		}
	}
	return true
}

type tap1D struct {
	i0, i1 int32
	w0, w1 uint32
}

type areaSpan struct {
	start int32
	count int32
	wOff  int32
}

func buildAreaTable(dstStart, dstLen, srcLen int, scale, offset float64) ([]areaSpan, []uint16) {
	spans := make([]areaSpan, dstLen)
	absScale := math.Abs(scale)
	// Exact pixel footprint in source space is [center - half, center + half]
	half := absScale * 0.5
	if half < 0.5 {
		half = 0.5
	}
	maxTaps := int(math.Ceil(2*half)) + 2
	weights := make([]uint16, 0, dstLen*maxTaps)
	for i := 0; i < dstLen; i++ {
		c := scale*(float64(dstStart+i)+0.5) + offset
		lo := c - half
		hi := c + half
		if lo > hi {
			lo, hi = hi, lo
		}
		i0 := int(math.Floor(lo))
		i1 := int(math.Ceil(hi)) - 1
		if i1 < i0 {
			i1 = i0
		}
		wOff := len(weights)
		if i0 >= srcLen-1 {
			spans[i] = areaSpan{start: int32(srcLen - 1), count: 1, wOff: int32(wOff)}
			weights = append(weights, 256)
			continue
		}
		if i1 <= 0 {
			spans[i] = areaSpan{start: 0, count: 1, wOff: int32(wOff)}
			weights = append(weights, 256)
			continue
		}
		// Accumulate clamped coverage in float64, normalize to sum == 256.
		c0 := clampInt(i0, 0, srcLen-1)
		c1 := clampInt(i1, 0, srcLen-1)
		cnt := c1 - c0 + 1
		var stackW [16]float64
		var wf []float64
		if cnt <= len(stackW) {
			wf = stackW[:cnt]
			clear(wf)
		} else {
			wf = make([]float64, cnt)
		}
		total := 0.0
		for k := i0; k <= i1; k++ {
			a := math.Max(lo, float64(k))
			b := math.Min(hi, float64(k+1))
			ov := b - a
			if ov <= 0 {
				continue
			}
			ck := clampInt(k, 0, srcLen-1)
			wf[ck-c0] += ov
			total += ov
		}
		if total <= 0 {
			spans[i] = areaSpan{start: int32(clampInt(int(math.Floor(c)), 0, srcLen-1)), count: 1, wOff: int32(wOff)}
			weights = append(weights, 256)
			continue
		}
		invTot := 256.0 / total
		sumW := 0
		maxIdx := 0
		maxW := -1
		for j := 0; j < cnt; j++ {
			q := int(math.Round(wf[j] * invTot))
			weights = append(weights, uint16(q))
			sumW += q
			if q > maxW {
				maxW = q
				maxIdx = j
			}
		}
		if sumW != 256 {
			weights[wOff+maxIdx] = uint16(int(weights[wOff+maxIdx]) + (256 - sumW))
		}
		spans[i] = areaSpan{start: int32(c0), count: int32(cnt), wOff: int32(wOff)}
	}
	return spans, weights
}

func blitAxisAligned(dst *image.RGBA, r image.Rectangle, img *pimage, mx, ox, my, oy float64, smooth bool) {
	dw, dh := r.Dx(), r.Dy()
	sw, sh, n := img.w, img.h, img.n
	pix := img.pix
	srcStride := sw * n

	if !smooth {
		xIdx := make([]int32, dw)
		for i := 0; i < dw; i++ {
			sx := mx*(float64(r.Min.X+i)+0.5) + ox
			xIdx[i] = int32(clampInt(int(math.Floor(sx)), 0, sw-1) * n)
		}
		parallelRows(dh, 256*256, dw*dh, func(ry0, ry1 int) {
			for dy := ry0; dy < ry1; dy++ {
				sy := my*(float64(r.Min.Y+dy)+0.5) + oy
				iy := clampInt(int(math.Floor(sy)), 0, sh-1)
				srow := pix[iy*srcStride:]
				drow := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+dy):]
				if n == 1 {
					for i, xi := range xIdx {
						v := uint32(srow[xi])
						binary.LittleEndian.PutUint32(drow[i*4:i*4+4], v|v<<8|v<<16|0xff000000)
					}
				} else {
					for i, xi := range xIdx {
						d := i * 4
						drow[d] = srow[xi]
						drow[d+1] = srow[xi+1]
						drow[d+2] = srow[xi+2]
						drow[d+3] = 255
					}
				}
			}
		})
		return
	}

	// Separable area filter when downscaling significantly (replaces 4x supersampled float bilinear)
	if math.Abs(mx) > 1.25 || math.Abs(my) > 1.25 {
		xSpans, xWts := buildAreaTable(r.Min.X, dw, sw, mx, ox)
		ySpans, yWts := buildAreaTable(r.Min.Y, dh, sh, my, oy)
		type area3 struct {
			p0, p1, p2 int32
			w0, w1, w2 uint32
		}
		var x3 []area3
		maxXCnt := int32(0)
		for i := range xSpans {
			if xSpans[i].count > maxXCnt {
				maxXCnt = xSpans[i].count
			}
		}
		if maxXCnt <= 3 {
			x3 = make([]area3, dw)
			for i, sp := range xSpans {
				p0 := sp.start
				p1 := min(p0+1, int32(sw-1))
				p2 := min(p0+2, int32(sw-1))
				var w0, w1, w2 uint32
				w0 = uint32(xWts[sp.wOff])
				if sp.count >= 2 {
					w1 = uint32(xWts[sp.wOff+1])
				}
				if sp.count >= 3 {
					w2 = uint32(xWts[sp.wOff+2])
				}
				x3[i] = area3{p0: p0 * int32(n), p1: p1 * int32(n), p2: p2 * int32(n), w0: w0, w1: w1, w2: w2}
			}
		}
		parallelRows(dh, 64*64, dw*dh, func(ry0, ry1 int) {
			// Per-worker direct-mapped 4-slot cache of horizontally resampled source rows
			hRowW := dw * n
			const cacheSlots = 4
			var slotY [cacheSlots]int32
			for i := range slotY {
				slotY[i] = -1
			}
			slotBuf := make([]uint8, cacheSlots*hRowW)

			horizRow := func(sy int32) []uint8 {
				s := sy & (cacheSlots - 1)
				out := slotBuf[s*int32(hRowW) : (s+1)*int32(hRowW)]
				if slotY[s] == sy {
					return out
				}
				slotY[s] = sy
				srow := pix[int(sy)*srcStride : int(sy)*srcStride+srcStride]
				if x3 != nil {
					if n == 1 {
						for x, t := range x3 {
							out[x] = uint8((uint32(srow[t.p0])*t.w0 + uint32(srow[t.p1])*t.w1 + uint32(srow[t.p2])*t.w2 + 128) >> 8)
						}
					} else {
						for x, t := range x3 {
							o := x * 3
							p0, p1, p2 := t.p0, t.p1, t.p2
							w0, w1, w2 := t.w0, t.w1, t.w2
							out[o] = uint8((uint32(srow[p0])*w0 + uint32(srow[p1])*w1 + uint32(srow[p2])*w2 + 128) >> 8)
							out[o+1] = uint8((uint32(srow[p0+1])*w0 + uint32(srow[p1+1])*w1 + uint32(srow[p2+1])*w2 + 128) >> 8)
							out[o+2] = uint8((uint32(srow[p0+2])*w0 + uint32(srow[p1+2])*w1 + uint32(srow[p2+2])*w2 + 128) >> 8)
						}
					}
					return out
				}
				if n == 1 {
					for x := 0; x < dw; x++ {
						sp := xSpans[x]
						var acc uint32
						p := int(sp.start)
						wo := int(sp.wOff)
						for j := 0; j < int(sp.count); j++ {
							acc += uint32(srow[p+j]) * uint32(xWts[wo+j])
						}
						out[x] = uint8((acc + 128) >> 8)
					}
				} else {
					for x := 0; x < dw; x++ {
						sp := xSpans[x]
						o := x * 3
						var ar, ag, ab uint32
						p := int(sp.start) * 3
						wo := int(sp.wOff)
						for j := 0; j < int(sp.count); j++ {
							w := uint32(xWts[wo+j])
							ar += uint32(srow[p]) * w
							ag += uint32(srow[p+1]) * w
							ab += uint32(srow[p+2]) * w
							p += 3
						}
						out[o] = uint8((ar + 128) >> 8)
						out[o+1] = uint8((ag + 128) >> 8)
						out[o+2] = uint8((ab + 128) >> 8)
					}
				}
				return out
			}

			var rowPtrs [16][]uint8
			for dy := ry0; dy < ry1; dy++ {
				ys := ySpans[dy]
				drow := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+dy):]
				if ys.count == 2 {
					r0 := horizRow(ys.start)
					r1 := horizRow(ys.start + 1)
					w0 := uint32(yWts[ys.wOff])
					w1 := uint32(yWts[ys.wOff+1])
					if n == 1 {
						for x := 0; x < dw; x++ {
							v := (uint32(r0[x])*w0 + uint32(r1[x])*w1 + 128) >> 8
							binary.LittleEndian.PutUint32(drow[x*4:x*4+4], v|v<<8|v<<16|0xff000000)
						}
					} else {
						for x := 0; x < dw; x++ {
							s := x * 3
							d := x * 4
							drow[d] = uint8((uint32(r0[s])*w0 + uint32(r1[s])*w1 + 128) >> 8)
							drow[d+1] = uint8((uint32(r0[s+1])*w0 + uint32(r1[s+1])*w1 + 128) >> 8)
							drow[d+2] = uint8((uint32(r0[s+2])*w0 + uint32(r1[s+2])*w1 + 128) >> 8)
							drow[d+3] = 255
						}
					}
					continue
				}
				if ys.count == 3 {
					r0 := horizRow(ys.start)
					r1 := horizRow(ys.start + 1)
					r2 := horizRow(ys.start + 2)
					w0 := uint32(yWts[ys.wOff])
					w1 := uint32(yWts[ys.wOff+1])
					w2 := uint32(yWts[ys.wOff+2])
					if n == 1 {
						for x := 0; x < dw; x++ {
							v := (uint32(r0[x])*w0 + uint32(r1[x])*w1 + uint32(r2[x])*w2 + 128) >> 8
							binary.LittleEndian.PutUint32(drow[x*4:x*4+4], v|v<<8|v<<16|0xff000000)
						}
					} else {
						for x := 0; x < dw; x++ {
							s := x * 3
							d := x * 4
							drow[d] = uint8((uint32(r0[s])*w0 + uint32(r1[s])*w1 + uint32(r2[s])*w2 + 128) >> 8)
							drow[d+1] = uint8((uint32(r0[s+1])*w0 + uint32(r1[s+1])*w1 + uint32(r2[s+1])*w2 + 128) >> 8)
							drow[d+2] = uint8((uint32(r0[s+2])*w0 + uint32(r1[s+2])*w1 + uint32(r2[s+2])*w2 + 128) >> 8)
							drow[d+3] = 255
						}
					}
					continue
				}
				if ys.count == 1 {
					r0 := horizRow(ys.start)
					if n == 1 {
						for x := 0; x < dw; x++ {
							v := uint32(r0[x])
							binary.LittleEndian.PutUint32(drow[x*4:x*4+4], v|v<<8|v<<16|0xff000000)
						}
					} else {
						for x := 0; x < dw; x++ {
							s := x * 3
							d := x * 4
							drow[d], drow[d+1], drow[d+2], drow[d+3] = r0[s], r0[s+1], r0[s+2], 255
						}
					}
					continue
				}
				// General count > 3 (e.g. NoImageReduce high downscale)
				cnt := int(ys.count)
				var rows [][]uint8
				if cnt <= len(rowPtrs) {
					rows = rowPtrs[:cnt]
				} else {
					rows = make([][]uint8, cnt)
				}
				for j := 0; j < cnt; j++ {
					// Copy out if cnt > cacheSlots so cache slots don't overwrite each other
					if cnt <= cacheSlots {
						rows[j] = horizRow(ys.start + int32(j))
					} else {
						tmp := make([]uint8, hRowW)
						copy(tmp, horizRow(ys.start+int32(j)))
						rows[j] = tmp
					}
				}
				wo := int(ys.wOff)
				if n == 1 {
					for x := 0; x < dw; x++ {
						var acc uint32
						for j := 0; j < cnt; j++ {
							acc += uint32(rows[j][x]) * uint32(yWts[wo+j])
						}
						v := (acc + 128) >> 8
						binary.LittleEndian.PutUint32(drow[x*4:x*4+4], v|v<<8|v<<16|0xff000000)
					}
				} else {
					for x := 0; x < dw; x++ {
						s := x * 3
						var ar, ag, ab uint32
						for j := 0; j < cnt; j++ {
							w := uint32(yWts[wo+j])
							ar += uint32(rows[j][s]) * w
							ag += uint32(rows[j][s+1]) * w
							ab += uint32(rows[j][s+2]) * w
						}
						d := x * 4
						drow[d] = uint8((ar + 128) >> 8)
						drow[d+1] = uint8((ag + 128) >> 8)
						drow[d+2] = uint8((ab + 128) >> 8)
						drow[d+3] = 255
					}
				}
			}
		})
		return
	}

	// Fast bilinear (dx <= 1.25 && dy <= 1.25): precompute horizontal tap table ONCE
	xtaps := make([]tap1D, dw)
	for i := 0; i < dw; i++ {
		sx := mx*(float64(r.Min.X+i)+0.5) + ox - 0.5
		fx0 := math.Floor(sx)
		wx := uint32((sx - fx0) * 256)
		x0 := clampInt(int(fx0), 0, sw-1)
		x1 := clampInt(int(fx0)+1, 0, sw-1)
		xtaps[i] = tap1D{i0: int32(x0 * n), i1: int32(x1 * n), w0: 256 - wx, w1: wx}
	}
	parallelRows(dh, 128*128, dw*dh, func(ry0, ry1 int) {
		for dy := ry0; dy < ry1; dy++ {
			sy := my*(float64(r.Min.Y+dy)+0.5) + oy - 0.5
			fy0 := math.Floor(sy)
			wy := uint32((sy - fy0) * 256)
			wy0 := 256 - wy
			y0 := clampInt(int(fy0), 0, sh-1)
			y1 := clampInt(int(fy0)+1, 0, sh-1)
			r0 := pix[y0*srcStride:]
			r1 := pix[y1*srcStride:]
			drow := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+dy):]
			if n == 1 {
				for x := 0; x < dw; x++ {
					t := xtaps[x]
					top := uint32(r0[t.i0])*t.w0 + uint32(r0[t.i1])*t.w1
					bot := uint32(r1[t.i0])*t.w0 + uint32(r1[t.i1])*t.w1
					v := (top*wy0 + bot*wy + 32768) >> 16
					binary.LittleEndian.PutUint32(drow[x*4:x*4+4], v|v<<8|v<<16|0xff000000)
				}
			} else {
				for x := 0; x < dw; x++ {
					t := xtaps[x]
					i0, i1, w0, w1 := t.i0, t.i1, t.w0, t.w1
					tr := uint32(r0[i0])*w0 + uint32(r0[i1])*w1
					tg := uint32(r0[i0+1])*w0 + uint32(r0[i1+1])*w1
					tb := uint32(r0[i0+2])*w0 + uint32(r0[i1+2])*w1
					br := uint32(r1[i0])*w0 + uint32(r1[i1])*w1
					bg := uint32(r1[i0+1])*w0 + uint32(r1[i1+1])*w1
					bb := uint32(r1[i0+2])*w0 + uint32(r1[i1+2])*w1
					d := x * 4
					drow[d] = uint8((tr*wy0 + br*wy + 32768) >> 16)
					drow[d+1] = uint8((tg*wy0 + bg*wy + 32768) >> 16)
					drow[d+2] = uint8((tb*wy0 + bb*wy + 32768) >> 16)
					drow[d+3] = 255
				}
			}
		}
	})
}

// blitRotated90 handles 90° and 270° rotated opaque images (m[0]==0 && m[3]==0).
// sx = m2*py + ox, sy = m1*px + oy
func blitRotated90(dst *image.RGBA, r image.Rectangle, img *pimage, m2, ox, m1, oy float64, smooth bool) {
	dw, dh := r.Dx(), r.Dy()
	sw, sh, n := img.w, img.h, img.n
	pix := img.pix
	srcStride := sw * n

	if !smooth {
		ytaps := make([]int32, dw)
		for i := 0; i < dw; i++ {
			sy := m1*(float64(r.Min.X+i)+0.5) + oy
			ytaps[i] = int32(clampInt(int(math.Floor(sy)), 0, sh-1) * srcStride)
		}
		parallelRows(dh, 256*256, dw*dh, func(ry0, ry1 int) {
			for dy := ry0; dy < ry1; dy++ {
				sx := m2*(float64(r.Min.Y+dy)+0.5) + ox
				ix := clampInt(int(math.Floor(sx)), 0, sw-1) * n
				drow := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+dy):]
				if n == 1 {
					for i, yo := range ytaps {
						v := uint32(pix[int(yo)+ix])
						binary.LittleEndian.PutUint32(drow[i*4:i*4+4], v|v<<8|v<<16|0xff000000)
					}
				} else {
					for i, yo := range ytaps {
						o := int(yo) + ix
						d := i * 4
						drow[d], drow[d+1], drow[d+2], drow[d+3] = pix[o], pix[o+1], pix[o+2], 255
					}
				}
			}
		})
		return
	}

	// Precompute vertical-in-source taps indexed by dst x
	ytaps := make([]tap1D, dw)
	for i := 0; i < dw; i++ {
		sy := m1*(float64(r.Min.X+i)+0.5) + oy - 0.5
		fy0 := math.Floor(sy)
		wy := uint32((sy - fy0) * 256)
		y0 := clampInt(int(fy0), 0, sh-1)
		y1 := clampInt(int(fy0)+1, 0, sh-1)
		ytaps[i] = tap1D{i0: int32(y0 * srcStride), i1: int32(y1 * srcStride), w0: 256 - wy, w1: wy}
	}
	parallelRows(dh, 128*128, dw*dh, func(ry0, ry1 int) {
		for dy := ry0; dy < ry1; dy++ {
			sx := m2*(float64(r.Min.Y+dy)+0.5) + ox - 0.5
			fx0 := math.Floor(sx)
			wx := uint32((sx - fx0) * 256)
			wx0 := 256 - wx
			x0 := clampInt(int(fx0), 0, sw-1) * n
			x1 := clampInt(int(fx0)+1, 0, sw-1) * n
			drow := dst.Pix[dst.PixOffset(r.Min.X, r.Min.Y+dy):]
			if n == 1 {
				for i := 0; i < dw; i++ {
					t := ytaps[i]
					top := uint32(pix[int(t.i0)+x0])*wx0 + uint32(pix[int(t.i0)+x1])*wx
					bot := uint32(pix[int(t.i1)+x0])*wx0 + uint32(pix[int(t.i1)+x1])*wx
					v := (top*t.w0 + bot*t.w1 + 32768) >> 16
					binary.LittleEndian.PutUint32(drow[i*4:i*4+4], v|v<<8|v<<16|0xff000000)
				}
			} else {
				for i := 0; i < dw; i++ {
					t := ytaps[i]
					p00 := int(t.i0) + x0
					p01 := int(t.i0) + x1
					p10 := int(t.i1) + x0
					p11 := int(t.i1) + x1
					tr := uint32(pix[p00])*wx0 + uint32(pix[p01])*wx
					tg := uint32(pix[p00+1])*wx0 + uint32(pix[p01+1])*wx
					tb := uint32(pix[p00+2])*wx0 + uint32(pix[p01+2])*wx
					br := uint32(pix[p10])*wx0 + uint32(pix[p11])*wx
					bg := uint32(pix[p10+1])*wx0 + uint32(pix[p11+1])*wx
					bb := uint32(pix[p10+2])*wx0 + uint32(pix[p11+2])*wx
					d := i * 4
					drow[d] = uint8((tr*t.w0 + br*t.w1 + 32768) >> 16)
					drow[d+1] = uint8((tg*t.w0 + bg*t.w1 + 32768) >> 16)
					drow[d+2] = uint8((tb*t.w0 + bb*t.w1 + 32768) >> 16)
					drow[d+3] = 255
				}
			}
		}
	})
}
