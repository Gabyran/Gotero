package app

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func libraryPDF(t *testing.T, envKey string) string {
	t.Helper()
	path := os.Getenv(envKey)
	if path == "" {
		t.Skipf("set %s to a PDF path", envKey)
	}
	if _, err := os.Stat(path); err != nil {
		t.Skipf("%s points at a missing file", envKey)
	}
	return path
}

func openReal(t *testing.T, path string) (pdfapi.Document, func()) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	return doc, func() {
		doc.Close()
		f.Close()
	}
}

func waitPage(t *testing.T, r *nativeReader, tt *ui.Tester, page int, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r.layout != nil && r.bmps[r.pageRequest(page).Key()] != nil {
			for i := 0; i < 3; i++ {
				tt.Frame()
				time.Sleep(4 * time.Millisecond)
			}
			return
		}
		time.Sleep(8 * time.Millisecond)
	}
	t.Fatalf("page %d never rendered", page)
}

func writeShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame for %s", path)
	}
	if !shouldWriteTestShots() && strings.Contains(filepath.ToSlash(path), "/screenshots/") {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func seedFromFile(t *testing.T, r *nativeReader) int {
	t.Helper()
	ctx := context.Background()
	anns, err := r.doc.FileAnnotations(ctx)
	if err != nil || len(anns) == 0 {
		return 0
	}
	st := reader.NewMemoryAnnotations()
	for _, a := range anns {
		page, _, err := nreader.ParsePosition(string(a.Position), 0)
		if err != nil {
			continue
		}
		_, rects, err := nreader.ParsePosition(string(a.Position), r.pageH(page))
		if err != nil {
			continue
		}
		na := nreader.Annotation{
			Key:       reader.GenerateKey(),
			Type:      a.Type,
			Text:      a.Text,
			Comment:   a.Comment,
			Color:     a.Color,
			Page:      page,
			PageLabel: a.PageLabel,
			SortIndex: a.SortIndex,
			Rects:     rects,
			Position:  string(a.Position),
		}
		if err := st.SaveAnnotation(ctx, r.toReader(na)); err != nil {
			t.Fatal(err)
		}
	}
	r.opts.Store = st
	r.loadAnnotations()
	return len(r.annots)
}

func nativeBudgetFromEnv() nativeBudget {
	var b nativeBudget
	fmt.Sscan(os.Getenv("GOTERO_MEM_LIMIT"), &b.MemLimitMB)
	return b
}

func stepPage(t *testing.T, r *nativeReader, tt *ui.Tester, page int, limit time.Duration) bool {
	t.Helper()
	r.jumpTo(page)
	key := r.pageRequest(page).Key()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r.bmps[key] != nil {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return false
}

func enOnly(t *testing.T) {
	en := libraryPDF(t, "GOTERO_PDF_EN")
	doc, done := openReal(t, en)
	defer done()
	r := newNativeReader(doc, nativeOptions{Key: "REALEN", Title: filepath.Base(en), Budget: nativeBudgetFromEnv()})
	defer r.close()
	tt := newV1Tester(t, r.view, 1400, 900)
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	r.fit = true
	r.relayout(1150)
	base := nowRSSMB()
	peak := base
	start := time.Now()
	rendered := 0
	for i := 0; i < r.pages; i++ {
		if !stepPage(t, r, tt, i, 8*time.Second) {
			break
		}
		rendered++
		if m := rssMB(); m > peak {
			peak = m
		}
	}
	t.Logf("en %d pages: base=%dMB peak=%dMB stable=%dMB took=%s rendered=%d renders=%d",
		r.pages, base, peak, nowRSSMB(), time.Since(start).Round(time.Millisecond), rendered, r.sched.Stats().Renders)
	if peak > 250 {
		t.Fatalf("en peak RSS %dMB", peak)
	}
}

func TestReaderRealMemory(t *testing.T) {
	if os.Getenv("GOTERO_READER_MEM") == "" {
		t.Skip("set GOTERO_READER_MEM=1 to measure real PDFs")
	}
	if os.Getenv("GOTERO_MEM_CASE") == "en" {
		enOnly(t)
		return
	}
	big := libraryPDF(t, "GOTERO_PDF_BIG")
	doc, done := openReal(t, big)
	defer done()
	r := newNativeReader(doc, nativeOptions{Key: "REALMEM", Title: filepath.Base(big), Budget: nativeBudgetFromEnv()})
	defer r.close()
	tt := newV1Tester(t, r.view, 1400, 900)
	for i := 0; i < 10; i++ {
		tt.Frame()
	}
	r.fit = true
	r.relayout(1150)
	tt.Frame()
	base := rssMB()
	peak := base
	start := time.Now()
	for i := 0; i < 100; i++ {
		if !stepPage(t, r, tt, i, 8*time.Second) {
			t.Fatalf("page %d never rendered", i)
		}
		if m := rssMB(); m > peak {
			peak = m
		}
		if os.Getenv("GOTERO_FREE_OS") != "" && i%10 == 9 {
			debug.FreeOSMemory()
		}
		if i%20 == 19 {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			t.Logf("page %d now=%dMB heap=%dMB inuse=%dMB sys=%dMB bitmaps=%d bytes=%.1fMB",
				i, nowRSSMB(), ms.HeapAlloc>>20, ms.HeapInuse>>20, ms.Sys>>20, len(r.bmps), float64(r.bitmapBytes)/(1<<20))
		}
	}
	first100 := time.Since(start)
	stable := nowRSSMB()
	st := r.sched.Stats()
	t.Logf("big 100 pages: base=%dMB peak=%dMB stable=%dMB took=%s renders=%d canceled=%d avg=%s cache=%.1fMB bitmaps=%d bytes=%.1fMB",
		base, peak, stable, first100.Round(time.Millisecond), st.Renders, st.Canceled, st.Average,
		float64(r.cache.Bytes())/(1<<20), len(r.bmps), float64(r.bitmapBytes)/(1<<20))

	start = time.Now()
	rendered := 0
	for i := 100; i < r.pages; i++ {
		if stepPage(t, r, tt, i, 8*time.Second) {
			rendered++
		}
		if m := rssMB(); m > peak {
			peak = m
		}
		if os.Getenv("GOTERO_FREE_OS") != "" && i%10 == 9 {
			debug.FreeOSMemory()
		}
		if i%20 == 19 {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			t.Logf("page %d now=%dMB heap=%dMB inuse=%dMB sys=%dMB bitmaps=%d bytes=%.1fMB",
				i, nowRSSMB(), ms.HeapAlloc>>20, ms.HeapInuse>>20, ms.Sys>>20, len(r.bmps), float64(r.bitmapBytes)/(1<<20))
		}
	}
	full := time.Since(start)
	peak2 := rssMB()
	t.Logf("whole book %d pages: peak=%dMB stable=%dMB took=%s rendered=%d renders=%d bitmaps=%d bytes=%.1fMB",
		r.pages, peak2, rssMB(), full.Round(time.Millisecond), rendered, r.sched.Stats().Renders,
		len(r.bmps), float64(r.bitmapBytes)/(1<<20))
	if peak > 250 {
		t.Fatalf("100 page peak RSS %dMB over budget", peak)
	}
	en := libraryPDF(t, "GOTERO_PDF_EN")
	doc2, done2 := openReal(t, en)
	defer done2()
	r2 := newNativeReader(doc2, nativeOptions{Key: "REALEN2", Title: filepath.Base(en), Budget: nativeBudgetFromEnv()})
	defer r2.close()
	tt2 := newV1Tester(t, r2.view, 1400, 900)
	for i := 0; i < 10; i++ {
		tt2.Frame()
	}
	r2.fit = true
	r2.relayout(1150)
	base3 := nowRSSMB()
	peak3 := base3
	start3 := time.Now()
	for i := 0; i < r2.pages; i++ {
		if !stepPage(t, r2, tt2, i, 8*time.Second) {
			break
		}
		if m := rssMB(); m > peak3 {
			peak3 = m
		}
	}
	t.Logf("en %d pages: base=%dMB peak=%dMB stable=%dMB took=%s renders=%d bitmaps=%d",
		r2.pages, base3, peak3, nowRSSMB(), time.Since(start3).Round(time.Millisecond),
		r2.sched.Stats().Renders, len(r2.bmps))
}

func inkPixels(img *image.RGBA) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			c := img.RGBAAt(x, y)
			if c.R < 90 && c.G < 90 && c.B < 90 {
				n++
			}
		}
	}
	return n
}

func TestNativeReaderZoomKeepsAnchor(t *testing.T) {
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "big.pdf"))
	defer done()
	r := newNativeReader(doc, nativeOptions{Key: "ANCHOR", Title: "big.pdf"})
	defer r.close()
	tt := newV1Tester(t, r.view, 1000, 800)
	tt.Frame()
	r.jumpTo(40)
	tt.Frame()
	x, y := r.viewW/2, r.viewH/3
	p0, pt0, _ := r.pagePoint(x, y)
	r.zoomBy(2, x, y)
	tt.Frame()
	p1, pt1, _ := r.pagePoint(x, y)
	if p0 != p1 || math.Abs(float64(pt0.X-pt1.X)) > 2 || math.Abs(float64(pt0.Y-pt1.Y)) > 2 {
		t.Fatalf("anchor moved: page %d %+v -> page %d %+v", p0, pt0, p1, pt1)
	}
	if r.layout.Width <= r.viewW {
		t.Fatalf("zoomed layout %.0f not wider than view %.0f", r.layout.Width, r.viewW)
	}
	r.wheel(ui.ScrollEvent{DX: 300, Precise: true})
	if r.scrollX <= 0 {
		t.Fatal("no horizontal scroll")
	}
}

func TestNativeReaderTilesLargePages(t *testing.T) {
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	defer done()
	r := newNativeReader(doc, nativeOptions{Key: "TILES", Title: "en.pdf"})
	defer r.close()
	tt := newV1Tester(t, r.view, 1000, 800)
	tt.SetScale(2)
	tt.Frame()
	r.zoomBy(6/r.zoom, r.viewW/2, r.viewH/2)
	tt.Frame()
	tiles := r.pageTiles(r.currentPage())
	if len(tiles) < 2 {
		t.Fatalf("page at %.0f%% not tiled: %+v", r.zoom*100, tiles)
	}
	for _, q := range tiles {
		if q.W > tileSize || q.H > tileSize {
			t.Fatalf("tile too big %+v", q)
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for r.missing(r.pageTiles(r.currentPage())) && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if r.missing(r.pageTiles(r.currentPage())) {
		t.Fatal("tiles never rendered")
	}
	if r.bitmapBytes > r.maxBitmapMem {
		t.Fatalf("bitmaps %dMB over budget", r.bitmapBytes>>20)
	}
	if inkPixels(tt.Image()) < 100 {
		t.Fatal("tiled page blank")
	}
}
