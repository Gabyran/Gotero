package pdf

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	stdjpeg "image/jpeg"
	"math"
	"sync"
	"testing"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

// makeScanPageImage builds a realistic scanned book/paper page:
// cream paper background with horizontal text-like lines, margins, and a figure box.
func makeScanPageImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w; x++ {
			// Subtle paper grain
			v := uint8(244 - ((x*7 + y*13) & 7))
			o := x * 4
			row[o], row[o+1], row[o+2], row[o+3] = v, v-2, v-8, 255
		}
	}
	// Draw ~45 lines of fake text strokes
	marginX := w / 10
	marginY := h / 12
	lineH := (h - 2*marginY) / 48
	for line := 0; line < 45; line++ {
		if line%9 == 8 {
			continue // paragraph gap
		}
		y0 := marginY + line*lineH
		y1 := y0 + max(2, lineH/3)
		for y := y0; y < y1 && y < h; y++ {
			row := img.Pix[y*img.Stride:]
			for x := marginX; x < w-marginX; x++ {
				// Word gaps and stroke texture
				if (x/32+line)%7 == 0 {
					continue
				}
				if ((x*3+y*5+line*11)%5) < 3 {
					o := x * 4
					row[o], row[o+1], row[o+2] = 28, 28, 32
				}
			}
		}
	}
	// Draw a color diagram block
	bx0, by0 := w/4, h*3/5
	bx1, by1 := w*3/4, h*4/5
	for y := by0; y < by1; y++ {
		for x := bx0; x < bx1; x++ {
			r := uint8(80 + (x-bx0)*150/max(1, bx1-bx0))
			g := uint8(110 + (y-by0)*120/max(1, by1-by0))
			b := uint8(200 - (x-bx0)*120/max(1, bx1-bx0))
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	return img
}

// makeScan1Bit builds a realistic 1-bit scanned text page (BlackIs1=true: 1=black, 0=white).
func makeScan1Bit(w, h int) []byte {
	stride := (w + 7) >> 3
	buf := make([]byte, stride*h)
	marginX := w / 10
	marginY := h / 12
	lineH := (h - 2*marginY) / 52
	for line := 0; line < 50; line++ {
		if line%10 == 9 {
			continue
		}
		y0 := marginY + line*lineH
		y1 := y0 + max(4, lineH/3)
		for y := y0; y < y1 && y < h; y++ {
			row := buf[y*stride : (y+1)*stride]
			for x := marginX; x < w-marginX; x++ {
				if (x/64+line)%6 == 0 {
					continue
				}
				if ((x/2 + y/2 + line) % 3) != 0 {
					row[x>>3] |= 0x80 >> uint(x&7)
				}
			}
		}
	}
	return buf
}

func makeJPEGScanPDF(w, h int) []byte {
	img := makeScanPageImage(w, h)
	var jb bytes.Buffer
	if err := stdjpeg.Encode(&jb, img, &stdjpeg.Options{Quality: 82}); err != nil {
		panic(err)
	}
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode >>", w, h)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Im0 5 0 R >> >>", tobj{dict: dict, stream: jb.Bytes()})
}

func makeFlateRGBScanPDF(w, h int) []byte {
	img := makeScanPageImage(w, h)
	raw := make([]byte, w*h*3)
	for y := 0; y < h; y++ {
		src := img.Pix[y*img.Stride : y*img.Stride+w*4]
		dst := raw[y*w*3 : (y+1)*w*3]
		for x := 0; x < w; x++ {
			dst[3*x] = src[4*x]
			dst[3*x+1] = src[4*x+1]
			dst[3*x+2] = src[4*x+2]
		}
	}
	var zb bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&zb, zlib.BestSpeed)
	_, _ = zw.Write(raw)
	_ = zw.Close()
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode >>", w, h)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Im0 5 0 R >> >>", tobj{dict: dict, stream: zb.Bytes()})
}

func makeFlate1BitScanPDF(w, h int) []byte {
	bits := makeScan1Bit(w, h)
	// Invert so 1=white, 0=black (standard DeviceGray default decode [0 1])
	for i := range bits {
		bits[i] = ^bits[i]
	}
	var zb bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&zb, zlib.BestSpeed)
	_, _ = zw.Write(bits)
	_ = zw.Close()
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /FlateDecode >>", w, h)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Im0 5 0 R >> >>", tobj{dict: dict, stream: zb.Bytes()})
}

// --- Minimal CCITT Group 4 (K=-1) encoder for realistic 600 DPI scanned fax PDFs ---

type bitWriter struct {
	buf []byte
	cur uint64
	nb  uint
}

func (bw *bitWriter) write(code uint32, n uint) {
	bw.cur = bw.cur<<n | uint64(code&(uint32(1)<<n-1))
	bw.nb += n
	for bw.nb >= 8 {
		bw.nb -= 8
		bw.buf = append(bw.buf, byte(bw.cur>>bw.nb))
	}
}

func (bw *bitWriter) flush() []byte {
	if bw.nb > 0 {
		bw.buf = append(bw.buf, byte(bw.cur<<(8-bw.nb)))
		bw.nb = 0
		bw.cur = 0
	}
	return bw.buf
}

type hcode struct {
	code uint32
	bits uint
}

var (
	ccittWhiteTerm = [64]hcode{
		{0x35, 8}, {0x07, 6}, {0x07, 4}, {0x08, 4}, {0x0b, 4}, {0x0c, 4}, {0x0e, 4}, {0x0f, 4},
		{0x13, 5}, {0x14, 5}, {0x07, 5}, {0x08, 5}, {0x08, 6}, {0x03, 6}, {0x34, 6}, {0x35, 6},
		{0x2a, 6}, {0x2b, 6}, {0x27, 7}, {0x0c, 7}, {0x08, 7}, {0x17, 7}, {0x03, 7}, {0x04, 7},
		{0x28, 7}, {0x2b, 7}, {0x13, 7}, {0x24, 7}, {0x18, 7}, {0x02, 8}, {0x03, 8}, {0x1a, 8},
		{0x1b, 8}, {0x12, 8}, {0x13, 8}, {0x14, 8}, {0x15, 8}, {0x16, 8}, {0x17, 8}, {0x28, 8},
		{0x29, 8}, {0x2a, 8}, {0x2b, 8}, {0x2c, 8}, {0x2d, 8}, {0x04, 8}, {0x05, 8}, {0x0a, 8},
		{0x0b, 8}, {0x52, 8}, {0x53, 8}, {0x54, 8}, {0x55, 8}, {0x24, 8}, {0x25, 8}, {0x58, 8},
		{0x59, 8}, {0x5a, 8}, {0x5b, 8}, {0x4a, 8}, {0x4b, 8}, {0x32, 8}, {0x33, 8}, {0x34, 8},
	}
	ccittWhiteMake = [40]hcode{
		{0x1b, 5}, {0x12, 5}, {0x17, 6}, {0x37, 7}, {0x36, 8}, {0x37, 8}, {0x64, 8}, {0x65, 8},
		{0x68, 8}, {0x67, 8}, {0xcc, 9}, {0xcd, 9}, {0xd2, 9}, {0xd3, 9}, {0xd4, 9}, {0xd5, 9},
		{0xd6, 9}, {0xd7, 9}, {0xd8, 9}, {0xd9, 9}, {0xda, 9}, {0xdb, 9}, {0x98, 9}, {0x99, 9},
		{0x9a, 9}, {0x18, 6}, {0x9b, 9},
		{0x08, 11}, {0x0c, 11}, {0x0d, 11}, {0x12, 12}, {0x13, 12}, {0x14, 12}, {0x15, 12},
		{0x16, 12}, {0x17, 12}, {0x1c, 12}, {0x1d, 12}, {0x1e, 12}, {0x1f, 12},
	}
	ccittBlackTerm = [64]hcode{
		{0x37, 10}, {0x02, 3}, {0x03, 2}, {0x02, 2}, {0x03, 3}, {0x03, 4}, {0x02, 4}, {0x03, 5},
		{0x05, 6}, {0x04, 6}, {0x04, 7}, {0x05, 7}, {0x07, 7}, {0x04, 8}, {0x07, 8}, {0x18, 9},
		{0x17, 10}, {0x18, 10}, {0x08, 10}, {0x67, 11}, {0x68, 11}, {0x6c, 11}, {0x37, 11}, {0x28, 11},
		{0x17, 11}, {0x18, 11}, {0xca, 12}, {0xcb, 12}, {0xcc, 12}, {0xcd, 12}, {0x68, 12}, {0x69, 12},
		{0x6a, 12}, {0x6b, 12}, {0xd2, 12}, {0xd3, 12}, {0xd4, 12}, {0xd5, 12}, {0xd6, 12}, {0xd7, 12},
		{0x6c, 12}, {0x6d, 12}, {0xda, 12}, {0xdb, 12}, {0x54, 12}, {0x55, 12}, {0x56, 12}, {0x57, 12},
		{0x64, 12}, {0x65, 12}, {0x52, 12}, {0x53, 12}, {0x24, 12}, {0x37, 12}, {0x38, 12}, {0x27, 12},
		{0x28, 12}, {0x58, 12}, {0x59, 12}, {0x2b, 12}, {0x2c, 12}, {0x5a, 12}, {0x66, 12}, {0x67, 12},
	}
	ccittBlackMake = [40]hcode{
		{0x0f, 10}, {0xc8, 12}, {0xc9, 12}, {0x5b, 12}, {0x33, 12}, {0x34, 12}, {0x35, 12}, {0x6c, 13},
		{0x6d, 13}, {0x4a, 13}, {0x4b, 13}, {0x4c, 13}, {0x4d, 13}, {0x72, 13}, {0x73, 13}, {0x74, 13},
		{0x75, 13}, {0x76, 13}, {0x77, 13}, {0x52, 13}, {0x53, 13}, {0x54, 13}, {0x55, 13}, {0x5a, 13},
		{0x5b, 13}, {0x64, 13}, {0x65, 13},
		{0x08, 11}, {0x0c, 11}, {0x0d, 11}, {0x12, 12}, {0x13, 12}, {0x14, 12}, {0x15, 12},
		{0x16, 12}, {0x17, 12}, {0x1c, 12}, {0x1d, 12}, {0x1e, 12}, {0x1f, 12},
	}
)

func writeRun(bw *bitWriter, n int, black bool) {
	term, makeTab := &ccittWhiteTerm, &ccittWhiteMake
	if black {
		term, makeTab = &ccittBlackTerm, &ccittBlackMake
	}
	for n >= 2560 {
		c := makeTab[39] // 2560
		bw.write(c.code, c.bits)
		n -= 2560
	}
	if n >= 64 {
		idx := n/64 - 1
		c := makeTab[idx]
		bw.write(c.code, c.bits)
		n %= 64
	}
	c := term[n]
	bw.write(c.code, c.bits)
}

func rowBit(row []byte, x, w int) int {
	if x < 0 || x >= w {
		return 0
	}
	return int(row[x>>3]>>(7-uint(x&7))) & 1
}

func nextChange(row []byte, start, w, cur int) int {
	for x := start; x < w; x++ {
		if rowBit(row, x, w) != cur {
			return x
		}
	}
	return w
}

func encodeCCITTG4(bits []byte, w, h int) []byte {
	stride := (w + 7) >> 3
	var bw bitWriter
	ref := make([]byte, stride)
	for y := 0; y < h; y++ {
		cur := bits[y*stride : (y+1)*stride]
		a0 := -1
		color := 0 // 0=white, 1=black
		for a0 < w {
			var a1 int
			if a0 < 0 {
				a1 = nextChange(cur, 0, w, 0)
			} else {
				a1 = nextChange(cur, a0, w, color)
			}
			// find b1: first changing element on ref to the right of a0 with opposite color to a0
			search := a0 + 1
			b1 := w
			if search < w {
				if a0 < 0 {
					b1 = nextChange(ref, 0, w, 0)
				} else {
					rc := rowBit(ref, search, w)
					if rc != color {
						// if a0>=0 and pixel at a0 had same color on ref, search is already opposite? Check prev
						if rowBit(ref, a0, w) == color {
							b1 = search
						} else {
							p := nextChange(ref, search, w, rc)
							b1 = nextChange(ref, p, w, 1-rc)
						}
					} else {
						b1 = nextChange(ref, search, w, color)
					}
				}
			}
			b2 := w
			if b1 < w {
				b2 = nextChange(ref, b1, w, 1-color)
			}
			if b2 < a1 {
				// Pass mode: 0001
				bw.write(0x1, 4)
				a0 = b2
				continue
			}
			d := a1 - b1
			if d >= -3 && d <= 3 {
				switch d {
				case 0:
					bw.write(0x1, 1)
				case 1:
					bw.write(0x3, 3)
				case -1:
					bw.write(0x2, 3)
				case 2:
					bw.write(0x3, 6)
				case -2:
					bw.write(0x2, 6)
				case 3:
					bw.write(0x3, 7)
				case -3:
					bw.write(0x2, 7)
				}
				a0 = a1
				color ^= 1
				continue
			}
			// Horizontal mode: 001 + M(a0a1) + M(a1a2)
			bw.write(0x1, 3)
			start := a0
			if start < 0 {
				start = 0
			}
			a2 := nextChange(cur, a1, w, 1-color)
			writeRun(&bw, a1-start, color == 1)
			writeRun(&bw, a2-a1, color == 0)
			a0 = a2
		}
		ref = cur
	}
	// EOFB: two EOLs
	bw.write(0x001, 12)
	bw.write(0x001, 12)
	return bw.flush()
}

func makeCCITTG4ScanPDF(w, h int) []byte {
	bits := makeScan1Bit(w, h)
	g4 := encodeCCITTG4(bits, w, h)
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /CCITTFaxDecode /DecodeParms << /K -1 /Columns %d /Rows %d /BlackIs1 false >> >>", w, h, w, h)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Im0 5 0 R >> >>", tobj{dict: dict, stream: g4})
}

// --- Minimal JBIG2 generic arithmetic + shared globals builder ---

type benchMQEnc struct {
	a, c uint32
	ct   int
	b    int
	out  []byte
}

var benchQeTable = [47][4]uint32{
	{0x5601, 1, 1, 1}, {0x3401, 2, 6, 0}, {0x1801, 3, 9, 0}, {0x0ac1, 4, 12, 0},
	{0x0521, 5, 29, 0}, {0x0221, 38, 33, 0}, {0x5601, 7, 6, 1}, {0x5401, 8, 14, 0},
	{0x4801, 9, 14, 0}, {0x3801, 10, 14, 0}, {0x3001, 11, 17, 0}, {0x2401, 12, 18, 0},
	{0x1c01, 13, 20, 0}, {0x1601, 29, 21, 0}, {0x5601, 15, 14, 1}, {0x5401, 16, 14, 0},
	{0x5101, 17, 15, 0}, {0x4801, 18, 16, 0}, {0x3801, 19, 17, 0}, {0x3401, 20, 18, 0},
	{0x3001, 21, 19, 0}, {0x2801, 22, 19, 0}, {0x2401, 23, 20, 0}, {0x2201, 24, 21, 0},
	{0x1c01, 25, 22, 0}, {0x1801, 26, 23, 0}, {0x1601, 27, 24, 0}, {0x1401, 28, 25, 0},
	{0x1201, 29, 26, 0}, {0x1101, 30, 27, 0}, {0x0ac1, 31, 28, 0}, {0x09c1, 32, 29, 0},
	{0x08a1, 33, 30, 0}, {0x0521, 34, 31, 0}, {0x0441, 35, 32, 0}, {0x02a1, 36, 33, 0},
	{0x0221, 37, 34, 0}, {0x0141, 38, 35, 0}, {0x0111, 39, 36, 0}, {0x0085, 40, 37, 0},
	{0x0049, 41, 38, 0}, {0x0025, 42, 39, 0}, {0x0015, 43, 40, 0}, {0x0009, 44, 41, 0},
	{0x0005, 45, 42, 0}, {0x0001, 45, 43, 0}, {0x5601, 46, 46, 0},
}

func newBenchMQEnc() *benchMQEnc { return &benchMQEnc{a: 0x8000, ct: 12, b: -1} }

func (e *benchMQEnc) emit(v int) {
	if e.b >= 0 {
		e.out = append(e.out, byte(e.b))
	}
	e.b = v
}

func (e *benchMQEnc) byteOut() {
	cur := e.b
	if cur < 0 {
		cur = 0
	}
	if cur == 0xff {
		e.emit(int(e.c >> 20))
		e.c &= 0xfffff
		e.ct = 7
		return
	}
	if e.c < 0x8000000 {
		e.emit(int(e.c >> 19))
		e.c &= 0x7ffff
		e.ct = 8
		return
	}
	cur++
	if e.b >= 0 {
		e.b = cur
	}
	if cur == 0xff {
		e.c &= 0x7ffffff
		e.emit(int(e.c >> 20))
		e.c &= 0xfffff
		e.ct = 7
		return
	}
	e.emit(int(e.c >> 19))
	e.c &= 0x7ffff
	e.ct = 8
}

func (e *benchMQEnc) renorm() {
	for {
		e.a <<= 1
		e.c <<= 1
		e.ct--
		if e.ct == 0 {
			e.byteOut()
		}
		if e.a&0x8000 != 0 {
			break
		}
	}
}

func (e *benchMQEnc) encode(cx []byte, i int, bit int) {
	s := cx[i]
	idx := s >> 1
	mps := int(s & 1)
	q := benchQeTable[idx]
	qe := q[0]
	e.a -= qe
	if bit == mps {
		if e.a&0x8000 == 0 {
			if e.a < qe {
				e.a = qe
			} else {
				e.c += qe
			}
			cx[i] = byte(q[1]<<1) | byte(mps)
			e.renorm()
		} else {
			e.c += qe
		}
		return
	}
	if e.a < qe {
		e.c += qe
	} else {
		e.a = qe
	}
	if q[3] == 1 {
		mps = 1 - mps
	}
	cx[i] = byte(q[2]<<1) | byte(mps)
	e.renorm()
}

func (e *benchMQEnc) flush() []byte {
	t := e.c + e.a
	e.c |= 0xffff
	if e.c >= t {
		e.c -= 0x8000
	}
	e.c <<= uint(e.ct)
	e.byteOut()
	e.c <<= uint(e.ct)
	e.byteOut()
	if e.b != 0xff {
		e.emit(0xff)
	}
	e.emit(0xac)
	e.emit(-1)
	return e.out
}

func jbSeg(num uint32, typ byte, refs []uint32, page byte, body []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, num)
	b.WriteByte(typ & 0x3f)
	b.WriteByte(byte(len(refs) << 5))
	for _, r := range refs {
		b.WriteByte(byte(r))
	}
	b.WriteByte(page)
	_ = binary.Write(&b, binary.BigEndian, uint32(len(body)))
	b.Write(body)
	return b.Bytes()
}

func encodeJBIG2GenericT0(bits []byte, w, h int) []byte {
	stride := (w + 7) >> 3
	get := func(x, y int) int {
		if x < 0 || y < 0 || x >= w || y >= h {
			return 0
		}
		return int(bits[y*stride+x>>3]>>(7-uint(x&7))) & 1
	}
	mq := newBenchMQEnc()
	cx := make([]byte, 1<<16)
	pts := [16][2]int{
		{-2, -2}, {-1, -2}, {0, -2}, {1, -2}, {2, -2},
		{-3, -1}, {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, {2, -1}, {3, -1},
		{-4, 0}, {-3, 0}, {-2, 0}, {-1, 0},
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := 0
			for _, pt := range pts {
				c = c<<1 | get(x+pt[0], y+pt[1])
			}
			mq.encode(cx, c, get(x, y))
		}
	}
	arith := mq.flush()

	var out bytes.Buffer
	// Segment 0: Page Info (type 48)
	var pi [19]byte
	binary.BigEndian.PutUint32(pi[0:4], uint32(w))
	binary.BigEndian.PutUint32(pi[4:8], uint32(h))
	out.Write(jbSeg(0, 48, nil, 1, pi[:]))

	// Segment 1: Immediate Generic Region (type 38), template 0, nominal AT
	var gr bytes.Buffer
	_ = binary.Write(&gr, binary.BigEndian, uint32(w))
	_ = binary.Write(&gr, binary.BigEndian, uint32(h))
	_ = binary.Write(&gr, binary.BigEndian, uint32(0)) // x
	_ = binary.Write(&gr, binary.BigEndian, uint32(0)) // y
	gr.WriteByte(0)                                    // op OR
	gr.WriteByte(0)                                    // flags: arith, template 0, tpgdon=0
	gr.Write([]byte{3, 0xff, 0xfd, 0xff, 2, 0xfe, 0xfe, 0xfe})
	gr.Write(arith)
	out.Write(jbSeg(1, 38, nil, 1, gr.Bytes()))

	// Segment 2: End of Page (type 49)
	out.Write(jbSeg(2, 49, nil, 1, nil))
	return out.Bytes()
}

func makeJBIG2GenericScanPDF(w, h int) []byte {
	bits := makeScan1Bit(w, h)
	jb := encodeJBIG2GenericT0(bits, w, h)
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	dict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /JBIG2Decode >>", w, h)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Im0 5 0 R >> >>", tobj{dict: dict, stream: jb})
}

func benchEncodeInt(e *benchMQEnc, cx []byte, v int, oob bool) {
	prev := 1
	put := func(b int) {
		e.encode(cx, prev, b)
		if prev < 256 {
			prev = prev<<1 | b
		} else {
			prev = (prev<<1|b)&511 | 256
		}
	}
	putBits := func(v int64, n int) {
		for i := n - 1; i >= 0; i-- {
			put(int(v>>uint(i)) & 1)
		}
	}
	if oob {
		put(1)
		put(0)
		putBits(0, 2)
		return
	}
	m := int64(v)
	if m < 0 {
		put(1)
		m = -m
	} else {
		put(0)
	}
	switch {
	case m < 4:
		put(0)
		putBits(m, 2)
	case m < 20:
		put(1)
		put(0)
		putBits(m-4, 4)
	case m < 84:
		put(1)
		put(1)
		put(0)
		putBits(m-20, 6)
	case m < 340:
		put(1)
		put(1)
		put(1)
		put(0)
		putBits(m-84, 8)
	default:
		put(1)
		put(1)
		put(1)
		put(1)
		put(0)
		putBits(m-340, 12)
	}
}

func benchEncodeID(e *benchMQEnc, cx []byte, id, codeLen int) {
	prev := 1
	for i := codeLen - 1; i >= 0; i-- {
		b := (id >> uint(i)) & 1
		e.encode(cx, prev, b)
		prev = prev<<1 | b
	}
}

func makeJBIG2SharedGlobalsPDF(numPages, numSyms int) []byte {
	// Build a JBIG2Globals stream containing a symbol dictionary with numSyms 24x32 glyphs.
	const sw, sh = 24, 32
	mq := newBenchMQEnc()
	gbCx := make([]byte, 1<<16)
	iadh := make([]byte, 512)
	iadw := make([]byte, 512)
	iaex := make([]byte, 512)
	// Height class 1: height = sh
	benchEncodeInt(mq, iadh, sh, false)
	pts := [16][2]int{
		{-2, -2}, {-1, -2}, {0, -2}, {1, -2}, {2, -2},
		{-3, -1}, {-2, -1}, {-1, -1}, {0, -1}, {1, -1}, {2, -1}, {3, -1},
		{-4, 0}, {-3, 0}, {-2, 0}, {-1, 0},
	}
	for s := 0; s < numSyms; s++ {
		dw := 0
		if s == 0 {
			dw = sw
		}
		benchEncodeInt(mq, iadw, dw, false)
		// Encode glyph bitmap (distinct pattern per symbol)
		var bm [sh][sw]int
		for y := 2; y < sh-2; y++ {
			for x := 2; x < sw-2; x++ {
				if ((x+s)*3+y*5)%7 < 3 {
					bm[y][x] = 1
				}
			}
		}
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				c := 0
				for _, pt := range pts {
					xx, yy := x+pt[0], y+pt[1]
					v := 0
					if xx >= 0 && xx < sw && yy >= 0 && yy < sh {
						v = bm[yy][xx]
					}
					c = c<<1 | v
				}
				mq.encode(gbCx, c, bm[y][x])
			}
		}
	}
	benchEncodeInt(mq, iadw, 0, true) // end height class
	// Export all symbols: 0 non-exported, numSyms exported
	benchEncodeInt(mq, iaex, 0, false)
	benchEncodeInt(mq, iaex, numSyms, false)
	symData := mq.flush()

	var sd bytes.Buffer
	_ = binary.Write(&sd, binary.BigEndian, uint16(0)) // flags: arith, template 0
	sd.Write([]byte{3, 0xff, 0xfd, 0xff, 2, 0xfe, 0xfe, 0xfe})
	_ = binary.Write(&sd, binary.BigEndian, uint32(numSyms)) // numEx
	_ = binary.Write(&sd, binary.BigEndian, uint32(numSyms)) // numNew
	sd.Write(symData)
	globals := jbSeg(0, 0, nil, 0, sd.Bytes())

	// Build a page stream that places 400 symbol instances in a text region
	const pw, ph = 2480, 3508
	const numInst = 400
	tmq := newBenchMQEnc()
	iadt := make([]byte, 512)
	iafs := make([]byte, 512)
	iads := make([]byte, 512)
	codeLen := 0
	for (1 << codeLen) < numSyms {
		codeLen++
	}
	iaid := make([]byte, 1<<(codeLen+1))
	// 20 lines x 20 symbols
	for line := 0; line < 20; line++ {
		if line == 0 {
			benchEncodeInt(tmq, iadt, -100, false) // initial -dt => stripT = 100
			benchEncodeInt(tmq, iadt, 0, false)
			benchEncodeInt(tmq, iafs, 100, false)
		} else {
			benchEncodeInt(tmq, iadt, 120, false)
			benchEncodeInt(tmq, iafs, 0, false)
		}
		for col := 0; col < 20; col++ {
			if col > 0 {
				benchEncodeInt(tmq, iads, 40, false)
			}
			benchEncodeID(tmq, iaid, (line*20+col)%numSyms, codeLen)
		}
		benchEncodeInt(tmq, iads, 0, true) // OOB end strip
	}
	textData := tmq.flush()

	var pageJB bytes.Buffer
	var pi [19]byte
	binary.BigEndian.PutUint32(pi[0:4], pw)
	binary.BigEndian.PutUint32(pi[4:8], ph)
	pageJB.Write(jbSeg(1, 48, nil, 1, pi[:]))

	var tr bytes.Buffer
	_ = binary.Write(&tr, binary.BigEndian, uint32(pw))
	_ = binary.Write(&tr, binary.BigEndian, uint32(ph))
	_ = binary.Write(&tr, binary.BigEndian, uint32(0))
	_ = binary.Write(&tr, binary.BigEndian, uint32(0))
	tr.WriteByte(0)                                    // op OR
	_ = binary.Write(&tr, binary.BigEndian, uint16(0)) // flags: arith, logStrips=0, corner=BL
	_ = binary.Write(&tr, binary.BigEndian, uint32(numInst))
	tr.Write(textData)
	pageJB.Write(jbSeg(2, 6, []uint32{0}, 1, tr.Bytes()))
	pageJB.Write(jbSeg(3, 49, nil, 1, nil))

	// Build multi-page PDF sharing globals (obj 3)
	// Obj 1: Catalog, Obj 2: Pages, Obj 3: Globals stream
	// Per page i: Page obj, Content obj, Image XObject
	var objs []tobj
	kids := bytes.NewBufferString("[")
	objs = append(objs, tobj{dict: "<< /Type /Catalog /Pages 2 0 R >>"})
	objs = append(objs, tobj{}) // placeholder for Pages
	objs = append(objs, tobj{dict: "<< >>", stream: globals})
	content := []byte("q 595 0 0 842 0 0 cm /Im0 Do Q\n")
	for i := 0; i < numPages; i++ {
		pageObj := len(objs) + 1
		contentObj := pageObj + 1
		imgObj := pageObj + 2
		fmt.Fprintf(kids, "%d 0 R ", pageObj)
		objs = append(objs, tobj{
			dict: fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents %d 0 R /Resources << /XObject << /Im0 %d 0 R >> >> >>", contentObj, imgObj),
		})
		objs = append(objs, tobj{dict: "<< >>", stream: content})
		objs = append(objs, tobj{
			dict:   fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 1 /Filter /JBIG2Decode /DecodeParms << /JBIG2Globals 3 0 R >> >>", pw, ph),
			stream: pageJB.Bytes(),
		})
	}
	kids.WriteString("]")
	objs[1].dict = fmt.Sprintf("<< /Type /Pages /Kids %s /Count %d >>", kids.String(), numPages)

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		if o.stream != nil {
			d := o.dict[:len(o.dict)-2] + fmt.Sprintf(" /Length %d >>", len(o.stream))
			fmt.Fprintf(&b, "%d 0 obj\n%s\nstream\n", i+1, d)
			b.Write(o.stream)
			b.WriteString("\nendstream\nendobj\n")
		} else {
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o.dict)
		}
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, x)
	return b.Bytes()
}

func makeMRCScanPDF(bgW, bgH, maskW, maskH int) []byte {
	// Realistic MRC scanned PDF (like ABBYY FineReader / Adobe ClearScan / CamScanner):
	// 1) Low-res JPEG paper background
	bgImg := image.NewRGBA(image.Rect(0, 0, bgW, bgH))
	for y := 0; y < bgH; y++ {
		for x := 0; x < bgW; x++ {
			v := uint8(244 - ((x + y) & 3))
			bgImg.SetRGBA(x, y, color.RGBA{R: v, G: v - 2, B: v - 7, A: 255})
		}
	}
	var bgJB bytes.Buffer
	_ = stdjpeg.Encode(&bgJB, bgImg, &stdjpeg.Options{Quality: 75})

	// 2) Low-res JPEG text color foreground
	fgImg := image.NewRGBA(image.Rect(0, 0, bgW, bgH))
	for y := 0; y < bgH; y++ {
		for x := 0; x < bgW; x++ {
			fgImg.SetRGBA(x, y, color.RGBA{R: 25, G: 28, B: 38, A: 255})
		}
	}
	var fgJB bytes.Buffer
	_ = stdjpeg.Encode(&fgJB, fgImg, &stdjpeg.Options{Quality: 75})

	// 3) High-res 1-bit CCITT G4 stencil/mask for sharp text strokes
	maskBits := makeScan1Bit(maskW, maskH)
	g4 := encodeCCITTG4(maskBits, maskW, maskH)

	content := []byte("q 595 0 0 842 0 0 cm /Bg Do Q\nq 595 0 0 842 0 0 cm /Fg Do Q\n")
	bgDict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode >>", bgW, bgH)
	fgDict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Mask 7 0 R >>", bgW, bgH)
	maskDict := fmt.Sprintf("<< /Type /XObject /Subtype /Image /ImageMask true /Width %d /Height %d /BitsPerComponent 1 /Filter /CCITTFaxDecode /DecodeParms << /K -1 /Columns %d /Rows %d /BlackIs1 false >> >>", maskW, maskH, maskW, maskH)
	return buildPDFPage("/MediaBox [0 0 595 842]", content, "<< /XObject << /Bg 5 0 R /Fg 6 0 R >> >>",
		tobj{dict: bgDict, stream: bgJB.Bytes()},
		tobj{dict: fgDict, stream: fgJB.Bytes()},
		tobj{dict: maskDict, stream: g4},
	)
}

var (
	scanFixturesOnce sync.Once
	jpegScan300      []byte
	ccittScan600     []byte
	jbig2Scan300     []byte
	jbig2Shared10    []byte
	flateRGB300      []byte
	flate1Bit600     []byte
	mrcScan600       []byte
)

func initScanFixtures() {
	scanFixturesOnce.Do(func() {
		jpegScan300 = makeJPEGScanPDF(2480, 3508)
		ccittScan600 = makeCCITTG4ScanPDF(4960, 7016)
		jbig2Scan300 = makeJBIG2GenericScanPDF(2480, 3508)
		jbig2Shared10 = makeJBIG2SharedGlobalsPDF(10, 200)
		flateRGB300 = makeFlateRGBScanPDF(2480, 3508)
		flate1Bit600 = makeFlate1BitScanPDF(4960, 7016)
		mrcScan600 = makeMRCScanPDF(826, 1169, 4960, 7016)
	})
}

func benchColdRender(b *testing.B, pdfData []byte, scale float64, theme *render.Theme) {
	b.Helper()
	doc, err := OpenBytes(pdfData, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	w, h := p.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(math.Round(w*scale)), int(math.Round(h*scale))))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.cache.Clear()
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Theme: theme}); err != nil {
			b.Fatal(err)
		}
	}
}

func benchZoomTiled(b *testing.B, pdfData []byte, scale float64) {
	b.Helper()
	doc, err := OpenBytes(pdfData, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	const tilePx = 1024
	dst := image.NewRGBA(image.Rect(0, 0, tilePx, tilePx))
	// 3x4 grid of 1024x1024 tiles (simulating zoomed-in viewport)
	var areas []geom.Rect
	for ty := 0; ty < 4; ty++ {
		for tx := 0; tx < 3; tx++ {
			areas = append(areas, geom.Rect{
				X0: float64(tx*tilePx) / scale,
				Y0: float64(ty*tilePx) / scale,
				X1: float64((tx+1)*tilePx) / scale,
				Y1: float64((ty+1)*tilePx) / scale,
			})
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.cache.Clear()
		for _, area := range areas {
			if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkScan_JPEG300_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, jpegScan300, 1.5, nil)
}

func BenchmarkScan_JPEG300_Retina(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, jpegScan300, 3.0, nil)
}

func BenchmarkScan_JPEG300_Thumb(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, jpegScan300, 0.25, nil)
}

func BenchmarkScan_JPEG300_DarkTheme(b *testing.B) {
	initScanFixtures()
	theme := &render.Theme{Background: [3]uint8{28, 28, 30}, Foreground: [3]uint8{220, 220, 224}, InvertImages: true}
	benchColdRender(b, jpegScan300, 1.5, theme)
}

func BenchmarkScan_JPEG300_ZoomTiled12(b *testing.B) {
	initScanFixtures()
	benchZoomTiled(b, jpegScan300, 5.0)
}

func BenchmarkScan_JPEG300_CachedRerender(b *testing.B) {
	initScanFixtures()
	doc, err := OpenBytes(jpegScan300, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	w, h := p.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(w*1.5), int(h*1.5)))
	_ = p.Render(context.Background(), dst, RenderOptions{Scale: 1.5})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1.5}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkScan_JPEG300_ZoomOutFromCached(b *testing.B) {
	initScanFixtures()
	doc, err := OpenBytes(jpegScan300, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	w, h := p.Size()
	// Warm level 0 (Retina / zoomed)
	hi := image.NewRGBA(image.Rect(0, 0, int(w*4.0), int(h*4.0)))
	mid := image.NewRGBA(image.Rect(0, 0, int(w*1.5), int(h*1.5)))
	thumb := image.NewRGBA(image.Rect(0, 0, int(w*0.25), int(h*0.25)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		doc.cache.Clear()
		_ = p.Render(context.Background(), hi, RenderOptions{Scale: 4.0})
		b.StartTimer()
		_ = p.Render(context.Background(), mid, RenderOptions{Scale: 1.5})
		_ = p.Render(context.Background(), thumb, RenderOptions{Scale: 0.25})
	}
}

func BenchmarkScan_CCITT600_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, ccittScan600, 1.5, nil)
}

func BenchmarkScan_CCITT600_Thumb(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, ccittScan600, 0.25, nil)
}

func BenchmarkScan_CCITT600_DarkTheme(b *testing.B) {
	initScanFixtures()
	theme := &render.Theme{Background: [3]uint8{28, 28, 30}, Foreground: [3]uint8{220, 220, 224}, InvertImages: true}
	benchColdRender(b, ccittScan600, 1.5, theme)
}

func BenchmarkScan_CCITT600_ZoomTiled12(b *testing.B) {
	initScanFixtures()
	benchZoomTiled(b, ccittScan600, 5.0)
}

func BenchmarkScan_JBIG2_Generic300_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, jbig2Scan300, 1.5, nil)
}

func BenchmarkScan_JBIG2_SharedGlobals_10Pages(b *testing.B) {
	initScanFixtures()
	doc, err := OpenBytes(jbig2Shared10, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p0, _ := doc.Page(0)
	w, h := p0.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(w*1.5), int(h*1.5)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.cache.Clear()
		for pg := 0; pg < doc.NumPages(); pg++ {
			p, _ := doc.Page(pg)
			if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1.5}); err != nil {
				b.Fatal(err)
			}
		}
	}
}

func BenchmarkScan_FlateRGB300_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, flateRGB300, 1.5, nil)
}

func BenchmarkScan_FlateRGB300_ZoomTiled12(b *testing.B) {
	initScanFixtures()
	benchZoomTiled(b, flateRGB300, 5.0)
}

func BenchmarkScan_Flate1Bit600_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, flate1Bit600, 1.5, nil)
}

func BenchmarkScan_MRC_FitPage(b *testing.B) {
	initScanFixtures()
	benchColdRender(b, mrcScan600, 1.5, nil)
}

func BenchmarkScan_MRC_CachedRerender(b *testing.B) {
	initScanFixtures()
	doc, err := OpenBytes(mrcScan600, Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	w, h := p.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(math.Round(w*1.5)), int(math.Round(h*1.5))))
	_ = p.Render(context.Background(), dst, RenderOptions{Scale: 1.5})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1.5}); err != nil {
			b.Fatal(err)
		}
	}
}
