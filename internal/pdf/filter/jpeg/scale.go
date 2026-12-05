package jpeg

import (
	"image"
	"io"
)

func DecodeScaled(r io.Reader, denom int) (image.Image, error) {
	return DecodeScaledContext(nil, r, denom)
}

func scaleDim(n, denom int) int { return (n + denom - 1) / denom }

func clampU8(v int32) uint8 {
	if uint32(v) <= 255 {
		return uint8(v)
	}
	if v < 0 {
		return 0
	}
	return 255
}

func (d *decoder) blockDest(x, y, compIndex int) ([]byte, int, error) {
	var dst []byte
	var stride int
	if d.nComp == 1 {
		dst, stride = d.img1.Pix[y*d.img1.Stride+x:], d.img1.Stride
	} else {
		switch compIndex {
		case 0:
			dst, stride = d.img3.Y[y*d.img3.YStride+x:], d.img3.YStride
		case 1:
			dst, stride = d.img3.Cb[y*d.img3.CStride+x:], d.img3.CStride
		case 2:
			dst, stride = d.img3.Cr[y*d.img3.CStride+x:], d.img3.CStride
		case 3:
			dst, stride = d.blackPix[y*d.blackStride+x:], d.blackStride
		default:
			return nil, 0, UnsupportedError("too many components")
		}
	}
	return dst, stride, nil
}

// reconstructBlockDC writes a DC-only 8x8 (or scaled) block directly without
// running IDCT or 64-element dequantization. Mathematically bit-exact.
func (d *decoder) reconstructBlockDC(dc int32, bx, by, compIndex int) error {
	qt0 := d.quant[d.comp[compIndex].tq][0]
	v := clampU8(((dc*qt0 + 4) >> 3) + 128)
	eh, ev := 1, 1
	if d.flex {
		eh, ev = d.comp[compIndex].expandH, d.comp[compIndex].expandV
	}
	pw, ph := 8*eh/d.scale, 8*ev/d.scale
	dst, stride, err := d.blockDest(bx*pw, by*ph, compIndex)
	if err != nil {
		return err
	}
	if pw == 8 && ph == 8 {
		for y := 0; y < 8; y++ {
			row := dst[y*stride : y*stride+8]
			row[0], row[1], row[2], row[3] = v, v, v, v
			row[4], row[5], row[6], row[7] = v, v, v, v
		}
		return nil
	}
	if pw == 4 && ph == 4 {
		for y := 0; y < 4; y++ {
			row := dst[y*stride : y*stride+4]
			row[0], row[1], row[2], row[3] = v, v, v, v
		}
		return nil
	}
	if pw == 2 && ph == 2 {
		dst[0], dst[1] = v, v
		dst[stride], dst[stride+1] = v, v
		return nil
	}
	if pw == 1 && ph == 1 {
		dst[0] = v
		return nil
	}
	for y := 0; y < ph; y++ {
		row := dst[y*stride : y*stride+pw]
		for i := range row {
			row[i] = v
		}
	}
	return nil
}

// idctScale2 computes the exact 2x2 box average of an 8x8 IDCT directly from
// un-dequantized natural-order DCT coefficients b and natural-order quant table q.
// Row 4 and column 4 vanish identically in 2x2 box averaging.
func idctScale2(b *block, q *block, dst []byte, stride int) {
	// Horizontal 8->4 pass on rows {0, 1, 2, 3, 5, 6, 7} (row 4 is identically zero).
	var tmp [7][4]int32
	rows := [7]int{0, 8, 16, 24, 40, 48, 56}
	for ri, off := range rows {
		x0 := b[off] * q[off]
		x1 := b[off+1] * q[off+1]
		x2 := b[off+2] * q[off+2]
		x3 := b[off+3] * q[off+3]
		x5 := b[off+5] * q[off+5]
		x6 := b[off+6] * q[off+6]
		x7 := b[off+7] * q[off+7]
		if (x1 | x2 | x3 | x5 | x6 | x7) == 0 {
			tmp[ri][0] = x0
			tmp[ri][1] = x0
			tmp[ri][2] = x0
			tmp[ri][3] = x0
			continue
		}
		ev0 := x0 << 13
		ev26 := 7568*x2 - 3135*x6
		a := ev0 + ev26
		bb := ev0 - ev26
		d0 := 10498*x1 + 3686*x3 - 2463*x5 - 2088*x7
		d1 := 4348*x1 - 8900*x3 + 5946*x5 - 865*x7
		tmp[ri][0] = (a + d0 + 4096) >> 13
		tmp[ri][1] = (bb + d1 + 4096) >> 13
		tmp[ri][2] = (bb - d1 + 4096) >> 13
		tmp[ri][3] = (a - d0 + 4096) >> 13
	}
	// Vertical 7->4 pass on the 4 columns.
	for c := 0; c < 4; c++ {
		x0 := tmp[0][c]
		x1 := tmp[1][c]
		x2 := tmp[2][c]
		x3 := tmp[3][c]
		x5 := tmp[4][c]
		x6 := tmp[5][c]
		x7 := tmp[6][c]
		ev0 := x0 << 13
		ev26 := 7568*x2 - 3135*x6
		a := ev0 + ev26
		bb := ev0 - ev26
		d0 := 10498*x1 + 3686*x3 - 2463*x5 - 2088*x7
		d1 := 4348*x1 - 8900*x3 + 5946*x5 - 865*x7
		dst[c] = clampU8(((a + d0 + 32768) >> 16) + 128)
		dst[stride+c] = clampU8(((bb + d1 + 32768) >> 16) + 128)
		dst[2*stride+c] = clampU8(((bb - d1 + 32768) >> 16) + 128)
		dst[3*stride+c] = clampU8(((a - d0 + 32768) >> 16) + 128)
	}
}

// idctScale4 computes the exact 4x4 box average of an 8x8 IDCT directly from
// un-dequantized natural-order DCT coefficients b and natural-order quant table q.
// All even AC frequencies (rows/cols 2, 4, 6) vanish identically.
func idctScale4(b *block, q *block, dst []byte, stride int) {
	var e [5]int32
	var o [5]int32
	rows := [5]int{0, 8, 24, 40, 56}
	for ri, off := range rows {
		e[ri] = b[off] * q[off]
		x1 := b[off+1] * q[off+1]
		x3 := b[off+3] * q[off+3]
		x5 := b[off+5] * q[off+5]
		x7 := b[off+7] * q[off+7]
		if (x1 | x3 | x5 | x7) != 0 {
			o[ri] = (7423*x1 - 2607*x3 + 1742*x5 - 1477*x7 + 4096) >> 13
		}
	}
	ee := e[0] << 13
	eo := o[0] << 13
	oe := 7423*e[1] - 2607*e[2] + 1742*e[3] - 1477*e[4]
	oo := 7423*o[1] - 2607*o[2] + 1742*o[3] - 1477*o[4]
	dst[0] = clampU8(((ee + eo + oe + oo + 32768) >> 16) + 128)
	dst[1] = clampU8(((ee - eo + oe - oo + 32768) >> 16) + 128)
	dst[stride] = clampU8(((ee + eo - oe - oo + 32768) >> 16) + 128)
	dst[stride+1] = clampU8(((ee - eo - oe + oo + 32768) >> 16) + 128)
}

func (d *decoder) reconstructBlockScaled(b *block, bx, by, compIndex int) error {
	tq := d.comp[compIndex].tq
	eh, ev := 1, 1
	if d.flex {
		eh, ev = d.comp[compIndex].expandH, d.comp[compIndex].expandV
	}
	pw, ph := 8*eh/d.scale, 8*ev/d.scale
	dst, stride, err := d.blockDest(bx*pw, by*ph, compIndex)
	if err != nil {
		return err
	}

	if d.scale == 8 {
		qt := &d.quant[tq]
		v := clampU8(((b[0]*qt[0] + 4) >> 3) + 128)
		if pw == 1 && ph == 1 {
			dst[0] = v
			return nil
		}
		for y := 0; y < ph; y++ {
			row := dst[y*stride : y*stride+pw]
			for i := range row {
				row[i] = v
			}
		}
		return nil
	}

	if eh == 1 && ev == 1 {
		if d.scale == 2 {
			idctScale2(b, &d.quantNat[tq], dst, stride)
			return nil
		}
		if d.scale == 4 {
			idctScale4(b, &d.quantNat[tq], dst, stride)
			return nil
		}
	}

	qt := &d.quant[tq]
	for zig := 0; zig < blockSize; zig++ {
		b[unzig[zig]] *= qt[zig]
	}
	idct(b)
	var samples [blockSize]uint8
	for i, v := range b {
		samples[i] = clampU8(v + 128)
	}

	xRep, yRep := max(1, eh/d.scale), max(1, ev/d.scale)
	xAvg, yAvg := max(1, d.scale/eh), max(1, d.scale/ev)
	for py := 0; py < ph; py++ {
		var yStart, yEnd int
		if ev > d.scale {
			yStart, yEnd = py/yRep, py/yRep+1
		} else {
			yStart, yEnd = py*yAvg, py*yAvg+yAvg
		}
		row := dst[py*stride:]
		for px := 0; px < pw; px++ {
			var xStart, xEnd int
			if eh > d.scale {
				xStart, xEnd = px/xRep, px/xRep+1
			} else {
				xStart, xEnd = px*xAvg, px*xAvg+xAvg
			}
			sum, n := 0, 0
			for sy := yStart; sy < yEnd; sy++ {
				for sx := xStart; sx < xEnd; sx++ {
					sum += int(samples[sy*8+sx])
					n++
				}
			}
			row[px] = uint8((sum + n/2) / n)
		}
	}
	return nil
}
