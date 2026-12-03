package jpx

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

type pnm struct {
	w, h, nc, maxv int
	pix            []int32
}

func readPNM(t testing.TB, name string) *pnm {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(bytes.NewReader(data))
	var hdr [4]string
	for i := 0; i < 4; {
		b, err := r.ReadByte()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		switch {
		case b == '#':
			if _, err := r.ReadString('\n'); err != nil {
				t.Fatal(err)
			}
		case b == ' ' || b == '\n' || b == '\r' || b == '\t':
			if hdr[i] != "" {
				i++
			}
		default:
			hdr[i] += string(b)
		}
	}
	magic := hdr[0]
	w, _ := strconv.Atoi(hdr[1])
	h, _ := strconv.Atoi(hdr[2])
	maxv, _ := strconv.Atoi(hdr[3])
	p := &pnm{w: w, h: h, maxv: maxv, nc: 1}
	if magic == "P6" {
		p.nc = 3
	}
	n := w * h * p.nc
	p.pix = make([]int32, n)
	for i := range p.pix {
		if maxv > 255 {
			var v uint16
			if err := binary.Read(r, binary.BigEndian, &v); err != nil {
				t.Fatal(err)
			}
			p.pix[i] = int32(v)
		} else {
			b, err := r.ReadByte()
			if err != nil {
				t.Fatal(err)
			}
			p.pix[i] = int32(b)
		}
	}
	return p
}

func load(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeFile(t testing.TB, name string, reduce int) *Image {
	t.Helper()
	img, err := Decode(context.Background(), load(t, name), reduce)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return img
}

func checkShape(t *testing.T, name string, img *Image, ref *pnm) {
	t.Helper()
	if img.Width != ref.w || img.Height != ref.h || img.NumComps != ref.nc {
		t.Fatalf("%s: got %dx%dx%d, want %dx%dx%d", name, img.Width, img.Height, img.NumComps, ref.w, ref.h, ref.nc)
	}
	for c := 0; c < img.NumComps; c++ {
		if len(img.Data[c]) != img.Width*img.Height {
			t.Fatalf("%s: component %d has %d samples", name, c, len(img.Data[c]))
		}
	}
}

func compareExact(t *testing.T, name string, img *Image, ref *pnm) {
	t.Helper()
	checkShape(t, name, img, ref)
	bad := 0
	for c := 0; c < ref.nc; c++ {
		for i := 0; i < ref.w*ref.h; i++ {
			if img.Data[c][i] != ref.pix[i*ref.nc+c] {
				if bad < 5 {
					t.Errorf("%s: comp %d pixel (%d,%d): got %d want %d", name, c, i%ref.w, i/ref.w, img.Data[c][i], ref.pix[i*ref.nc+c])
				}
				bad++
			}
		}
	}
	if bad > 0 {
		t.Errorf("%s: %d mismatched samples", name, bad)
	}
}

func psnr(img *Image, ref *pnm) float64 {
	var se float64
	n := 0
	for c := 0; c < ref.nc; c++ {
		for i := 0; i < ref.w*ref.h; i++ {
			d := float64(img.Data[c][i] - ref.pix[i*ref.nc+c])
			se += d * d
			n++
		}
	}
	if se == 0 {
		return math.Inf(1)
	}
	m := float64(ref.maxv)
	return 10 * math.Log10(m*m/(se/float64(n)))
}

func box(typ string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	return append(append(out, typ...), body...)
}

func wrapJP2(cs []byte, w, h, nc int, extra ...[]byte) []byte {
	ihdr := binary.BigEndian.AppendUint32(nil, uint32(h))
	ihdr = binary.BigEndian.AppendUint32(ihdr, uint32(w))
	ihdr = binary.BigEndian.AppendUint16(ihdr, uint16(nc))
	ihdr = append(ihdr, 7, 7, 0, 0)
	hdr := append([][]byte{box("ihdr", ihdr), box("colr", []byte{1, 0, 0, 0, 0, 0, 16})}, extra...)
	return bytes.Join([][]byte{
		box("jP  ", []byte{0x0D, 0x0A, 0x87, 0x0A}),
		box("ftyp", []byte("jp2 \x00\x00\x00\x00jp2 ")),
		box("jp2h", hdr...),
		box("jp2c", cs),
	}, nil)
}

type tilePart struct {
	sot  []byte
	hdr  []byte
	tile int
	body []byte
}

func splitCodestream(t *testing.T, cs []byte) ([]byte, []tilePart) {
	t.Helper()
	pos := 2
	for be16(cs[pos:]) != mSOT {
		pos += 2 + be16(cs[pos+2:])
	}
	main := cs[:pos]
	var parts []tilePart
	for pos+2 <= len(cs) && be16(cs[pos:]) == mSOT {
		start := pos
		psot := be32(cs[pos+6:])
		tp := tilePart{tile: be16(cs[pos+4:]), sot: cs[pos : pos+12]}
		pos += 12
		hs := pos
		for be16(cs[pos:]) != mSOD {
			pos += 2 + be16(cs[pos+2:])
		}
		tp.hdr = cs[hs:pos]
		tp.body = cs[pos+2 : start+psot]
		parts = append(parts, tp)
		pos = start + psot
	}
	return main, parts
}

func splitPackets(t *testing.T, body []byte) (hdrs, bodies []byte) {
	t.Helper()
	pos := 0
	for pos < len(body) {
		if body[pos] != 0xFF || body[pos+1] != 0x91 {
			t.Fatalf("expected SOP at %d", pos)
		}
		bodies = append(bodies, body[pos:pos+6]...)
		pos += 6
		e := bytes.Index(body[pos:], []byte{0xFF, 0x92})
		if e < 0 {
			t.Fatal("missing EPH")
		}
		hdrs = append(hdrs, body[pos:pos+e+2]...)
		pos += e + 2
		n := bytes.Index(body[pos:], []byte{0xFF, 0x91})
		if n < 0 {
			n = len(body) - pos
		}
		bodies = append(bodies, body[pos:pos+n]...)
		pos += n
	}
	return
}

func marker(m int, payload []byte) []byte {
	out := []byte{byte(m >> 8), byte(m)}
	out = binary.BigEndian.AppendUint16(out, uint16(2+len(payload)))
	return append(out, payload...)
}

func buildPacked(t *testing.T, cs []byte, usePPM bool) []byte {
	main, parts := splitCodestream(t, cs)
	var ppm []byte
	var out []byte
	var tps [][]byte
	for _, tp := range parts {
		hdrs, bodies := splitPackets(t, tp.body)
		th := slices.Clone(tp.hdr)
		if usePPM {
			ppm = binary.BigEndian.AppendUint32(ppm, uint32(len(hdrs)))
			ppm = append(ppm, hdrs...)
		} else {
			for z := 0; len(hdrs) > 0; z++ {
				n := min(len(hdrs), 1000)
				th = append(th, marker(0xFF61, append([]byte{byte(z)}, hdrs[:n]...))...)
				hdrs = hdrs[n:]
			}
		}
		sot := slices.Clone(tp.sot)
		binary.BigEndian.PutUint32(sot[6:], uint32(12+len(th)+2+len(bodies)))
		tps = append(tps, slices.Concat(sot, th, []byte{0xFF, 0x93}, bodies))
	}
	out = append(out, main...)
	if usePPM {
		for z := 0; len(ppm) > 0; z++ {
			n := min(len(ppm), 700)
			out = append(out, marker(0xFF60, append([]byte{byte(z)}, ppm[:n]...))...)
			ppm = ppm[n:]
		}
	}
	for _, tp := range tps {
		out = append(out, tp...)
	}
	return append(out, 0xFF, 0xD9)
}
