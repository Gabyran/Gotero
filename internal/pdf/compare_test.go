package pdf

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const (
	ssimThreshold     = 0.45
	halfSSIMThreshold = 0.75
)

func luma(img image.Image) ([]float64, int, int) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out[y*w+x] = (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(bb)) / 257
		}
	}
	return out, w, h
}

func ssim(a, b []float64, w, h int) float64 {
	const win, step = 8, 4
	const c1, c2 = (0.01 * 255) * (0.01 * 255), (0.03 * 255) * (0.03 * 255)
	sum, n := 0.0, 0
	for y := 0; y+win <= h; y += step {
		for x := 0; x+win <= w; x += step {
			var ma, mb float64
			lo := 255.0
			for j := 0; j < win; j++ {
				for i := 0; i < win; i++ {
					k := (y+j)*w + x + i
					ma += a[k]
					mb += b[k]
					lo = min(lo, a[k], b[k])
				}
			}
			if lo >= 250 {
				continue
			}
			ma /= win * win
			mb /= win * win
			var va, vb, cov float64
			for j := 0; j < win; j++ {
				for i := 0; i < win; i++ {
					k := (y+j)*w + x + i
					da, db := a[k]-ma, b[k]-mb
					va += da * da
					vb += db * db
					cov += da * db
				}
			}
			va /= win*win - 1
			vb /= win*win - 1
			cov /= win*win - 1
			sum += ((2*ma*mb + c1) * (2*cov + c2)) / ((ma*ma + mb*mb + c1) * (va + vb + c2))
			n++
		}
	}
	if n == 0 {
		return 1
	}
	return sum / float64(n)
}

func half(a []float64, w, h int) ([]float64, int, int) {
	hw, hh := w/2, h/2
	out := make([]float64, hw*hh)
	for y := 0; y < hh; y++ {
		for x := 0; x < hw; x++ {
			k := 2*y*w + 2*x
			out[y*hw+x] = (a[k] + a[k+1] + a[k+w] + a[k+w+1]) / 4
		}
	}
	return out, hw, hh
}

func refDir() string {
	if d := os.Getenv("PDF_RENDER_REFS"); d != "" {
		return d
	}
	return filepath.Join("testdata", "ref")
}

func TestRenderMatchesReference(t *testing.T) {
	refs, _ := filepath.Glob(filepath.Join(refDir(), "*.png"))
	if len(refs) == 0 {
		t.Skip("no reference renders")
	}
	sort.Strings(refs)
	var scores []string
	for _, ref := range refs {
		base := strings.TrimSuffix(filepath.Base(ref), ".png")
		i := strings.LastIndexByte(base, '-')
		name := base[:i]
		page, _ := strconv.Atoi(base[i+1:])
		f, err := os.Open(ref)
		if err != nil {
			t.Fatal(err)
		}
		want, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		doc, err := OpenFile(testPath(name), Options{})
		if err != nil {
			t.Fatal(err)
		}
		p, _ := doc.Page(page)
		w, h := p.Size()
		dst := image.NewRGBA(image.Rect(0, 0, int(math.Round(w)), int(math.Round(h))))
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		doc.Close()
		if dst.Bounds().Size() != want.Bounds().Size() {
			t.Errorf("%s: size %v, reference %v", base, dst.Bounds().Size(), want.Bounds().Size())
			continue
		}
		a, iw, ih := luma(dst)
		b, _, _ := luma(want)
		s := ssim(a, b, iw, ih)
		blank := make([]float64, len(a))
		for i := range blank {
			blank[i] = 255
		}
		sb := ssim(blank, b, iw, ih)
		ha, hw, hh := half(a, iw, ih)
		hb, _, _ := half(b, iw, ih)
		s2 := ssim(ha, hb, hw, hh)
		sh := make([]float64, len(a))
		for y := 0; y < ih; y++ {
			for x := 0; x < iw; x++ {
				sh[y*iw+x] = 255
				if x >= 3 {
					sh[y*iw+x] = a[y*iw+x-3]
				}
			}
		}
		hs, _, _ := half(sh, iw, ih)
		ss2 := ssim(hs, hb, hw, hh)
		scores = append(scores, fmt.Sprintf("%s=%.4f/%.4f(blank %.4f shift3 %.4f)", base, s, s2, sb, ss2))
		if s < ssimThreshold || s2 < halfSSIMThreshold {
			t.Errorf("%s: SSIM %.4f/%.4f below %.2f/%.2f", base, s, s2, ssimThreshold, halfSSIMThreshold)
		}
		if sb >= s || ss2 >= halfSSIMThreshold {
			t.Errorf("%s: controls blank %.4f shift3 %.4f not rejected", base, sb, ss2)
		}
		if out := os.Getenv("PDF_RENDER_OUT"); out != "" {
			if f, err := os.Create(filepath.Join(out, base+".png")); err == nil {
				png.Encode(f, dst)
				f.Close()
			}
		}
	}
	t.Log(strings.Join(scores, " "))
}
