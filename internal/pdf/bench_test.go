package pdf

import (
	"image"
	"math"
	"os"
	"runtime/metrics"
	"sync"
	"testing"
	"time"

	"gotero/internal/pdf/geom"
)

const benchTile = 256

func readTestPDF(b *testing.B, name string) []byte {
	b.Helper()
	data, err := os.ReadFile(testPath(name))
	if err != nil {
		b.Fatal(err)
	}
	return data
}

func pageImage(p *Page, scale float64) *image.RGBA {
	w, h := p.Size()
	return image.NewRGBA(image.Rect(0, 0, int(math.Ceil(w*scale)), int(math.Ceil(h*scale))))
}

type tile struct {
	area geom.Rect
}

func pageTiles(p *Page, scale float64) []tile {
	w, h := p.Size()
	pw, ph := int(math.Ceil(w*scale)), int(math.Ceil(h*scale))
	var out []tile
	for y := 0; y < ph; y += benchTile {
		for x := 0; x < pw; x += benchTile {
			out = append(out, tile{geom.Rect{
				X0: float64(x) / scale, Y0: float64(y) / scale,
				X1: float64(x+benchTile) / scale, Y1: float64(y+benchTile) / scale,
			}})
		}
	}
	return out
}

type heapPeak struct {
	stop chan struct{}
	wg   sync.WaitGroup
	peak uint64
}

func watchHeap() *heapPeak {
	h := &heapPeak{stop: make(chan struct{})}
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		t := time.NewTicker(time.Millisecond)
		defer t.Stop()
		for {
			metrics.Read(s)
			h.peak = max(h.peak, s[0].Value.Uint64())
			select {
			case <-h.stop:
				return
			case <-t.C:
			}
		}
	}()
	return h
}

func (h *heapPeak) done() uint64 {
	close(h.stop)
	h.wg.Wait()
	return h.peak
}

const benchPages = 100

type benchDoc struct{ name, path string }

func benchDocs() []benchDoc {
	docs := []benchDoc{{"big", testPath("big")}}
	if p := os.Getenv("PDF_BENCH_DOC"); p != "" {
		docs = append(docs, benchDoc{"env", p})
	}
	return docs
}

func reportMemory(b *testing.B, h *heapPeak, pages int) {
	peak := h.done()
	b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(pages), "ms/page")
	b.ReportMetric(float64(peak)/(1<<20), "peak-heap-MB")
	b.ReportMetric(maxRSS()/(1<<20), "maxrss-MB")
}
