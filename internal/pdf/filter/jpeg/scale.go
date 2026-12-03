package jpeg

import (
	"image"
	"io"
)

func DecodeScaled(r io.Reader, denom int) (image.Image, error) {
	return DecodeScaledContext(nil, r, denom)
}

func scaleDim(n, denom int) int { return (n + denom - 1) / denom }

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

func (d *decoder) reconstructBlockScaled(b *block, bx, by, compIndex int) error {
	qt := &d.quant[d.comp[compIndex].tq]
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
		v := uint8(max(0, min(255, int((int32(b[0])*qt[0]+4)>>3)+128)))
		for y := 0; y < ph; y++ {
			row := dst[y*stride : y*stride+pw]
			for i := range row {
				row[i] = v
			}
		}
		return nil
	}

	for zig := 0; zig < blockSize; zig++ {
		b[unzig[zig]] *= qt[zig]
	}
	idct(b)
	var samples [blockSize]uint8
	for i, v := range b {
		samples[i] = uint8(max(0, min(255, v+128)))
	}

	if eh == 1 && ev == 1 {
		if d.scale == 2 {
			for y := 0; y < 4; y++ {
				a := samples[y*16 : y*16+8]
				b := samples[y*16+8 : y*16+16]
				row := dst[y*stride:]
				for x := 0; x < 4; x++ {
					sum := int(a[2*x]) + int(a[2*x+1]) + int(b[2*x]) + int(b[2*x+1])
					row[x] = uint8((sum + 2) >> 2)
				}
			}
			return nil
		}
		if d.scale == 4 {
			for y := 0; y < 2; y++ {
				row := dst[y*stride:]
				for x := 0; x < 2; x++ {
					sum := 0
					for yy := 0; yy < 4; yy++ {
						base := (y*4+yy)*8 + x*4
						sum += int(samples[base]) + int(samples[base+1]) + int(samples[base+2]) + int(samples[base+3])
					}
					row[x] = uint8((sum + 8) >> 4)
				}
			}
			return nil
		}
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
