//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdf/pdfengine"
)

func p5Book(t *testing.T, env string) string {
	t.Helper()
	p := os.Getenv(env)
	if p == "" {
		t.Skip("set " + env)
	}
	return p
}

type p5Point struct {
	label   string
	heap    uint64
	pool    int64
	idle    int
	live    int
	cache   int64
	tiles   int
	renders int
}

func p5OpenNative(t *testing.T, path string) (*nativeReader, *ui.Tester, func()) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Skip("no book:", err)
	}
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Budget: nativeBudget{
			CacheMB:    96,
			PoolMB:     48,
			Bitmaps:    18,
			BitmapsMB:  96,
			MemLimitMB: 160,
		},
		Key:         "P5" + filepath.Base(path)[:4],
		Title:       filepath.Base(path),
		Engine:      "native",
		SharedLimit: true,
	})
	tt := ui.NewTester(r.view, 1240, 900)
	return r, tt, func() {
		r.close()
		f.Close()
	}
}

func p5Snapshot(t *testing.T, r *nativeReader, label string, peak *uint64) p5Point {
	t.Helper()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	ps := r.pool.Stats()
	ss := r.sched.Stats()
	p := p5Point{
		label:   label,
		heap:    ms.HeapInuse,
		pool:    ps.Bytes,
		idle:    ps.Idle,
		live:    ps.Live,
		cache:   r.cache.Bytes(),
		tiles:   len(r.bmps),
		renders: ss.Renders,
	}
	if peak != nil && p.heap > *peak {
		*peak = p.heap
	}
	t.Logf("%-26s HeapInuse=%6.1fMB pool=%5.1fMB(%d闲置/%d在用) cache=%5.1fMB(%d张) bmps=%2d renders=%3d",
		label, mb(p.heap), mb(uint64(p.pool)), p.idle, p.live, mb(uint64(p.cache)), r.cache.Len(), p.tiles, p.renders)
	return p
}

func p5Wait(tt *ui.Tester, r *nativeReader, ms int) {
	deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
	for len(r.bmps) == 0 && time.Now().Before(deadline) {
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func p5WriteHeap(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	runtime.GC()
	if err := pprof.WriteHeapProfile(f); err != nil {
		t.Fatal(err)
	}
}
