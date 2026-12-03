package jpeg_test

import (
	"bytes"
	"fmt"
	"image"
	stdjpeg "image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"

	"gotero/internal/pdf/filter/jpeg"
)

type scaleStats struct {
	max  int
	sum  int
	n    int
	skip int
}

func (s scaleStats) mean() float64 {
	if s.n == 0 {
		return 0
	}
	return float64(s.sum) / float64(s.n)
}

func (s *scaleStats) add(d int) {
	if d < 0 {
		d = -d
	}
	s.sum += d
	s.n++
	s.max = max(s.max, d)
}

type plane struct {
	pix            []byte
	stride, off    int
	step           int
	availW, availH int
}

func (p plane) at(x, y int) int { return int(p.pix[y*p.stride+x*p.step+p.off]) }

func planesOf(img image.Image) []plane {
	switch m := img.(type) {
	case *image.Gray:
		return []plane{{m.Pix, m.Stride, 0, 1, m.Stride, len(m.Pix) / m.Stride}}
	case *image.YCbCr:
		return []plane{
			{m.Y, m.YStride, 0, 1, m.YStride, len(m.Y) / m.YStride},
			{m.Cb, m.CStride, 0, 1, m.CStride, len(m.Cb) / m.CStride},
			{m.Cr, m.CStride, 0, 1, m.CStride, len(m.Cr) / m.CStride},
		}
	}
	return nil
}

func avgPlane(w plane, x0, y0, denom int) int {
	sum, n := 0, 0
	for y := y0; y < y0+denom; y++ {
		for x := x0; x < x0+denom; x++ {
			sum += w.at(x, y)
			n++
		}
	}
	return (sum + n/2) / n
}

func comparePlanes(got, want image.Image, denom int) (scaleStats, error) {
	var st scaleStats
	gp, wp := planesOf(got), planesOf(want)
	if len(gp) == 0 || len(gp) != len(wp) {
		return st, fmt.Errorf("plane count %d vs %d", len(gp), len(wp))
	}
	for i := range gp {
		g, w := gp[i], wp[i]
		for py := 0; py < g.availH; py++ {
			if (py+1)*denom > w.availH {
				st.skip += g.availW
				continue
			}
			for px := 0; px < g.availW; px++ {
				if (px+1)*denom > w.availW {
					st.skip++
					continue
				}
				st.add(g.at(px, py) - avgPlane(w, px*denom, py*denom, denom))
			}
		}
	}
	return st, nil
}

func channelCount(img image.Image) int {
	switch img.(type) {
	case *image.CMYK:
		return 4
	case *image.RGBA:
		return 3
	}
	return 0
}

func channelAt(img image.Image, c, x, y int) int {
	switch m := img.(type) {
	case *image.CMYK:
		i := m.PixOffset(x, y)
		return int(m.Pix[i+c])
	case *image.RGBA:
		i := m.PixOffset(x, y)
		return int(m.Pix[i+c])
	}
	return 0
}

func channelSubsampled(img image.Image, c, w, h int) bool {
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if channelAt(img, c, x, y) != channelAt(img, c, x&^1, y&^1) {
				return false
			}
		}
	}
	return true
}

func compareConverted(got, want image.Image, denom int) (scaleStats, error) {
	var st scaleStats
	ch := channelCount(want)
	if ch == 0 || ch != channelCount(got) {
		return st, fmt.Errorf("channel count %d vs %d", ch, channelCount(got))
	}
	w, h := want.Bounds().Dx(), want.Bounds().Dy()
	gw, gh := got.Bounds().Dx(), got.Bounds().Dy()
	for c := 0; c < ch; c++ {
		step := 1
		if channelSubsampled(want, c, w, h) {
			step = 2
		}
		pw, ph := w/step, h/step
		for py := 0; py < gh; py++ {
			y0 := (py / step) * denom
			if y0+denom > ph {
				st.skip += gw
				continue
			}
			for px := 0; px < gw; px++ {
				x0 := (px / step) * denom
				if x0+denom > pw {
					st.skip++
					continue
				}
				sum, n := 0, 0
				for l := 0; l < denom; l++ {
					for k := 0; k < denom; k++ {
						sum += channelAt(want, c, (x0+k)*step, (y0+l)*step)
						n++
					}
				}
				st.add(channelAt(got, c, px, py) - (sum+n/2)/n)
			}
		}
	}
	return st, nil
}

func compareScaled(got, want image.Image, denom int) (scaleStats, error) {
	if channelCount(want) > 0 {
		return compareConverted(got, want, denom)
	}
	return comparePlanes(got, want, denom)
}

func goJPEGFiles(t *testing.T) []string {
	t.Helper()
	dir := filepath.Join(runtime.GOROOT(), "src", "image", "testdata")
	var out []string
	for _, pat := range []string{"*.jpeg", "*.jpg"} {
		names, err := filepath.Glob(filepath.Join(dir, pat))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, names...)
	}
	if len(out) == 0 {
		t.Skip("no jpegs in GOROOT src/image/testdata")
	}
	sort.Strings(out)
	return out
}

func decodeFile(t *testing.T, path string, denom int) (image.Image, image.Image) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := stdjpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s: std decode: %v", filepath.Base(path), err)
	}
	got, err := jpeg.DecodeScaled(bytes.NewReader(data), denom)
	if err != nil {
		t.Fatalf("%s: scaled decode (%d): %v", filepath.Base(path), denom, err)
	}
	return got, want
}
