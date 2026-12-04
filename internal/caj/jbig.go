package caj

import (
	"context"
	"fmt"
)

const (
	maxJBIGDimension = 32768
	maxJBIGOutput    = 128 << 20 // 128 MiB
)

// ITU-T T.82 Table 24 probability estimation tables used by CNKI's JBigCodec.
var jbigLSZ = [256]uint32{
	0x5a1d,
	0x2586, 0x1114, 0x080b, 0x03d8, 0x01da, 0x00e5, 0x006f, 0x0036,
	0x001a, 0x000d, 0x0006, 0x0003, 0x0001, 0x5a7f, 0x3f25, 0x2cf2,
	0x207c, 0x17b9, 0x1182, 0x0cef, 0x09a1, 0x072f, 0x055c, 0x0406,
	0x0303, 0x0240, 0x01b1, 0x0144, 0x00f5, 0x00b7, 0x008a, 0x0068,
	0x004e, 0x003b, 0x002c, 0x5ae1, 0x484c, 0x3a0d, 0x2ef1, 0x261f,
	0x1f33, 0x19a8, 0x1518, 0x1177, 0x0e74, 0x0bfb, 0x09f8, 0x0861,
	0x0706, 0x05cd, 0x04de, 0x040f, 0x0363, 0x02d4, 0x025c, 0x01f8,
	0x01a4, 0x0160, 0x0125, 0x00f6, 0x00cb, 0x00ab, 0x008f, 0x5b12,
	0x4d04, 0x412c, 0x37d8, 0x2fe8, 0x293c, 0x2379, 0x1edf, 0x1aa9,
	0x174e, 0x1424, 0x119c, 0x0f6b, 0x0d51, 0x0bb6, 0x0a40, 0x5832,
	0x4d1c, 0x438e, 0x3bdd, 0x34ee, 0x2eae, 0x299a, 0x2516, 0x5570,
	0x4ca9, 0x44d9, 0x3e22, 0x3824, 0x32b4, 0x2e17, 0x56a8, 0x4f46,
	0x47e5, 0x41cf, 0x3c3d, 0x375e, 0x5231, 0x4c0f, 0x4639, 0x415e,
	0x5627, 0x50e7, 0x4b85, 0x5597, 0x504f, 0x5a10, 0x5522, 0x59eb,
}

var jbigNLPS = [256]uint8{
	1,
	14, 16, 18, 20, 23, 25, 28, 30,
	33, 35, 9, 10, 12, 15, 36, 38,
	39, 40, 42, 43, 45, 46, 48, 49,
	51, 52, 54, 56, 57, 59, 60, 62,
	63, 32, 33, 37, 64, 65, 67, 68,
	69, 70, 72, 73, 74, 75, 77, 78,
	79, 48, 50, 50, 51, 52, 53, 54,
	55, 56, 57, 58, 59, 61, 61, 65,
	80, 81, 82, 83, 84, 86, 87, 87,
	72, 72, 74, 74, 75, 77, 77, 80,
	88, 89, 90, 91, 92, 93, 86, 88,
	95, 96, 97, 99, 99, 93, 95, 101,
	102, 103, 104, 99, 105, 106, 107, 103,
	105, 108, 109, 110, 111, 110, 112, 112,
}

var jbigNMPS = [256]uint8{
	1,
	2, 3, 4, 5, 6, 7, 8, 9,
	10, 11, 12, 13, 13, 15, 16, 17,
	18, 19, 20, 21, 22, 23, 24, 25,
	26, 27, 28, 29, 30, 31, 32, 33,
	34, 35, 9, 37, 38, 39, 40, 41,
	42, 43, 44, 45, 46, 47, 48, 49,
	50, 51, 52, 53, 54, 55, 56, 57,
	58, 59, 60, 61, 62, 63, 32, 65,
	66, 67, 68, 69, 70, 71, 72, 73,
	74, 75, 76, 77, 78, 79, 48, 81,
	82, 83, 84, 85, 86, 87, 71, 89,
	90, 91, 92, 93, 94, 86, 96, 97,
	98, 99, 100, 93, 102, 103, 104, 99,
	106, 107, 103, 109, 107, 111, 109, 111,
}

var jbigSWITCH = [256]uint8{
	1,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 1, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 1, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 1,
	0, 0, 0, 0, 0, 0, 0, 0,
	0, 0, 0, 0, 0, 0, 0, 1,
	0, 0, 0, 0, 0, 0, 0, 1,
	0, 0, 0, 0, 0, 0, 1, 0,
	0, 0, 0, 0, 0, 0, 0, 0,
	1, 0, 0, 0, 0, 1, 0, 1,
}

type jbigCodec struct {
	aInterval          uint32
	cRegister          uint32
	ct                 int
	inbuf              []byte
	readCount          int
	mps                [0x1000]uint8
	st                 [0x1000]uint8
	pix                uint8
	bitwidth           int
	height             int
	widthInPaddedBytes int
	out                []byte
}

func (c *jbigCodec) byteIn() {
	var v2 uint32
	if c.readCount < len(c.inbuf) {
		v2 = uint32(c.inbuf[c.readCount]) << 8
		c.readCount++
	}
	c.cRegister += v2
	c.ct = 8
}

func (c *jbigCodec) initDecode(in []byte) {
	c.inbuf = in
	c.readCount = 0
	c.cRegister = 0
	c.ct = 0
	c.pix = 0
	clear(c.mps[:])
	clear(c.st[:])
	c.byteIn()
	c.cRegister <<= 8
	c.byteIn()
	c.cRegister <<= 8
	c.byteIn()
	c.aInterval = 0x10000
}

func (c *jbigCodec) renormDe() {
	for {
		if c.ct == 0 {
			c.byteIn()
		}
		c.aInterval <<= 1
		c.cRegister <<= 1
		c.ct--
		if c.aInterval > 0x7FFF {
			break
		}
	}
	if c.ct == 0 {
		c.byteIn()
	}
}

func (c *jbigCodec) lpsExchange(cx int) {
	stCX := c.st[cx]
	lsz := jbigLSZ[stCX]
	if c.aInterval < lsz {
		c.pix = c.mps[cx]
		c.st[cx] = jbigNMPS[stCX]
	} else {
		v := (c.mps[cx] ^ 1) & 1
		c.pix = v
		c.st[cx] = jbigNLPS[stCX]
		if jbigSWITCH[stCX] == 1 {
			c.mps[cx] = v
		}
	}
	c.cRegister -= c.aInterval << 16
	c.aInterval = lsz
}

func (c *jbigCodec) mpsExchange(cx int) {
	stCX := c.st[cx]
	lsz := jbigLSZ[stCX]
	if c.aInterval >= lsz {
		c.pix = c.mps[cx]
		c.st[cx] = jbigNMPS[stCX]
	} else {
		v := (c.mps[cx] ^ 1) & 1
		c.pix = v
		c.st[cx] = jbigNLPS[stCX]
		if jbigSWITCH[stCX] == 1 {
			c.mps[cx] = v
		}
	}
}

func (c *jbigCodec) decode(cx int) int {
	cx &= 0xFFF
	c.aInterval -= jbigLSZ[c.st[cx]]
	if c.aInterval <= (c.cRegister >> 16) {
		c.lpsExchange(cx)
		c.renormDe()
	} else if c.aInterval <= 0x7FFF {
		c.mpsExchange(cx)
		c.renormDe()
	} else {
		c.pix = c.mps[cx]
	}
	return int(c.pix)
}

func (c *jbigCodec) decode1(cx int) int {
	cx &= 0xFFF
	c.aInterval -= jbigLSZ[c.st[cx]]
	if c.aInterval <= (c.cRegister >> 16) {
		c.lpsExchange(cx)
	} else {
		c.pix = c.mps[cx]
		if c.aInterval > 0x7FFF {
			return int(c.pix)
		}
		c.mpsExchange(cx)
	}
	c.renormDe()
	return int(c.pix)
}

func (c *jbigCodec) getBit(lineOffset, bitOffset int) int {
	if bitOffset < 0 || bitOffset >= c.bitwidth || lineOffset < 0 {
		return 0
	}
	if lineOffset >= c.height {
		lineOffset = c.height - 1
	}
	// CNKI's LibReaderEx uses bitOffset/3 here (identical to >>3 for bitOffset in 0..2).
	idx := c.widthInPaddedBytes*(c.height-lineOffset-1) + bitOffset/3
	if idx < 0 || idx >= len(c.out) {
		return 0
	}
	mask := byte(0x80 >> uint(bitOffset&7))
	if c.out[idx]&mask != 0 {
		return 1
	}
	return 0
}

func (c *jbigCodec) getCX(line, col int) int {
	v4 := 2 * c.getBit(line-1, col+2)
	v5 := 2 * (c.getBit(line-1, col+1) + v4)
	v6 := 8 * (c.getBit(line-1, col) + v5)
	v7 := 2 * (c.getBit(line-2, col+1) + v6)
	return 2 * (c.getBit(line-2, col) + v7)
}

func (c *jbigCodec) makeTypicalLine(number int) {
	if number <= 0 || number >= c.height {
		return
	}
	dstOff := c.widthInPaddedBytes * (c.height - 1 - number)
	srcOff := dstOff + c.widthInPaddedBytes
	if dstOff < 0 || srcOff+c.widthInPaddedBytes > len(c.out) {
		return
	}
	copy(c.out[dstOff:dstOff+c.widthInPaddedBytes], c.out[srcOff:srcOff+c.widthInPaddedBytes])
}

func (c *jbigCodec) lowestDecodeLine(scanlineOffset int, prev1, prev2 []byte, cx int, cur []byte) {
	v9 := cx
	for v10 := 0; v10 < c.bitwidth; v10++ {
		c.decode1(v9)
		v13 := (v9 >> 1) & 0xFDFF
		if c.pix == 1 {
			bIdx := scanlineOffset + (v10 >> 3)
			if bIdx >= 0 && bIdx < len(c.out) {
				c.out[bIdx] |= byte(1 << uint(7-(v10&7)))
			}
			v13 |= 0x200
			cur[v10] = 1
		}
		v11 := v13 | 4
		if prev2[v10+2] != 1 {
			v11 &^= 4
		}
		v9 = v11 | 0x80
		if prev1[v10+3] != 1 {
			v9 &^= 0x80
		}
	}
}

// DecodeJBIG decodes CNKI's proprietary JBIG1 stream into a top-down 1-bit monochrome bitmap
// packed to (width+7)>>3 bytes per row, with 1=white and 0=black (ready for PDF DeviceGray).
func DecodeJBIG(ctx context.Context, in []byte, width, height, bytesPerLine int) ([]byte, error) {
	if width <= 0 || height <= 0 || width > maxJBIGDimension || height > maxJBIGDimension {
		return nil, fmt.Errorf("%w: invalid JBIG dimensions %dx%d", ErrInvalid, width, height)
	}
	minBytes := (width + 7) >> 3
	expectedBPL := ((width + 31) >> 5) << 2
	if bytesPerLine == 0 {
		bytesPerLine = expectedBPL
	}
	if bytesPerLine < minBytes || bytesPerLine > expectedBPL {
		return nil, fmt.Errorf("%w: invalid JBIG stride %d for width %d", ErrInvalid, bytesPerLine, width)
	}
	totalBytes := int64(height) * int64(bytesPerLine)
	if totalBytes <= 0 || totalBytes > maxJBIGOutput {
		return nil, fmt.Errorf("%w: JBIG output too large (%d bytes)", ErrInvalid, totalBytes)
	}

	c := &jbigCodec{
		bitwidth:           width,
		height:             height,
		widthInPaddedBytes: bytesPerLine,
		out:                make([]byte, totalBytes),
	}
	c.initDecode(in)

	lineCap := width + 8
	bufA := make([]byte, lineCap)
	bufB := make([]byte, lineCap)
	bufC := make([]byte, lineCap)

	// prev2 = bufA, prev1 = bufB, cur = bufC
	prev2, prev1, cur := bufA, bufB, bufC
	copyLen := width

	scanlineOffset := bytesPerLine * (height - 1)
	for row := 0; row < height; row++ {
		if ctx != nil && row&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if c.decode(0x29c) != 0 {
			c.makeTypicalLine(row)
			copy(cur[:copyLen], prev1[:copyLen])
		} else {
			clear(cur[:copyLen])
			cx := c.getCX(row, 0)
			c.lowestDecodeLine(scanlineOffset, prev1, prev2, cx, cur)
		}
		scanlineOffset -= bytesPerLine
		prev2, prev1, cur = prev1, cur, prev2
	}

	// Convert bottom-up (0=white, 1=black) with 32-bit stride into
	// top-down (1=white, 0=black) with tightly packed 8-bit stride for PDF DeviceGray.
	outStride := (width + 7) >> 3
	packed := make([]byte, height*outStride)
	remBits := width & 7
	var tailMask byte = 0xFF
	if remBits != 0 {
		tailMask = ^byte((1 << uint(8-remBits)) - 1)
	}
	for y := 0; y < height; y++ {
		srcRow := c.out[(height-1-y)*bytesPerLine:]
		dstRow := packed[y*outStride : (y+1)*outStride]
		for x := 0; x < outStride; x++ {
			dstRow[x] = ^srcRow[x]
		}
		if remBits != 0 {
			// Ensure padding bits beyond width are white (1).
			dstRow[outStride-1] |= ^tailMask
		}
	}
	return packed, nil
}
