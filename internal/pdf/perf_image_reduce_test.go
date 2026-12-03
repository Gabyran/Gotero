package pdf

import (
	"context"
	"fmt"
	"image"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type scanPage struct {
	name string
	path string
	page int
}

func perfScanPages(t *testing.T) []scanPage {
	t.Helper()
	var out []scanPage
	for i, spec := range strings.Split(os.Getenv("GOTERO_PERF_SCANS"), ";") {
		spec = strings.TrimSpace(spec)
		if spec == "" {
			continue
		}
		path, page := spec, 0
		if j := strings.LastIndex(spec, "#"); j > 0 {
			n, err := strconv.Atoi(spec[j+1:])
			if err != nil {
				t.Fatalf("GOTERO_PERF_SCANS: %q", spec)
			}
			path, page = spec[:j], n
		}
		out = append(out, scanPage{name: fmt.Sprintf("scan%d", i+1), path: path, page: page})
	}
	if len(out) == 0 {
		t.Skip("set GOTERO_PERF_SCANS=path#page;path#page")
	}
	return out
}

type renderResult struct {
	img      *image.RGBA
	took     time.Duration
	alloc    uint64
	retained uint64
}

func renderOnce(t *testing.T, path string, page int, scale float64, noReduce bool) renderResult {
	t.Helper()
	doc, err := OpenFile(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	p, err := doc.Page(page)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(w*scale), int(h*scale)))
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, NoImageReduce: noReduce}); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return renderResult{
		img:      dst,
		took:     took,
		alloc:    after.TotalAlloc - before.TotalAlloc,
		retained: after.HeapAlloc - before.HeapAlloc,
	}
}

func ssimImages(a, b *image.RGBA) float64 {
	la, w, h := luma(a)
	lb, _, _ := luma(b)
	return ssim(la, lb, w, h)
}

func mbBytes(n uint64) float64 { return float64(n) / (1 << 20) }
