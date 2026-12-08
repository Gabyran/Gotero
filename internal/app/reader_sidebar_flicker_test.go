package app

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func TestNativeReaderThumbnailsSurviveSidebarToggle(t *testing.T) {
	r, tt, _ := scrollReader(t)
	r.setScale(scalePageWidth)
	r.changed()
	if err := tt.Click("缩略图"); err != nil {
		t.Fatal(err)
	}
	ready := func() bool {
		for p := range r.thumbShown {
			if r.bmps[r.thumbRequest(p).Key()] == nil {
				return false
			}
		}
		return len(r.thumbShown) > 0
	}
	deadline := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("thumbnails never rendered")
		}
		settle(tt, 2)
		time.Sleep(5 * time.Millisecond)
	}
	open := r.zoom
	if err := tt.Click("侧栏"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 20)
	if r.zoom == open {
		t.Fatal("fit width did not change zoom with the sidebar closed")
	}
	if err := tt.Click("侧栏"); err != nil {
		t.Fatal(err)
	}
	if !ready() {
		t.Fatal("thumbnails blank on the first frame after reopening the sidebar")
	}
}

type countingImages struct {
	*reader.MemoryAnnotations
	reads atomic.Int32
}

func (s *countingImages) AnnotationImage(ctx context.Context, key string) ([]byte, error) {
	s.reads.Add(1)
	return s.MemoryAnnotations.AnnotationImage(ctx, key)
}

func TestNativeReaderImageThumbPreload(t *testing.T) {
	r, st, tt := thumbReader(t)
	const total = 40
	for i := range total {
		y := float32(700 - (i%4)*150)
		a := nreader.Annotation{
			Key:          fmt.Sprintf("IMG%05d", i),
			Type:         nreader.TypeImage,
			Color:        "#ffd400",
			Page:         i / 4,
			PageLabel:    fmt.Sprint(i/4 + 1),
			Rects:        []pdfapi.Rect{{X0: 100, Y0: y, X1: 300, Y1: y + 100}},
			DateAdded:    wp3bIsoNow(),
			DateModified: wp3bIsoNow(),
		}
		a.SortIndex = nreader.SortIndex(a.Page, i%4, a.Rects)
		if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	counted := &countingImages{MemoryAnnotations: st}
	r.opts.Store = counted
	r.loadAnnotations()
	idle := func() {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		quiet := 0
		for quiet < 5 {
			if time.Now().After(deadline) {
				t.Fatal("thumbnail loading never settles")
			}
			r.imgThumbs.wait()
			tt.Frame()
			r.imgThumbs.mu.Lock()
			pending := len(r.imgThumbs.pending)
			r.imgThumbs.mu.Unlock()
			if pending == 0 {
				quiet++
			} else {
				quiet = 0
			}
		}
	}
	loaded := func() (out []int) {
		for i, a := range r.imgThumbs.order {
			if _, ok := r.thumbBitmap(a); ok {
				out = append(out, i)
			}
		}
		return out
	}
	onScreen := func() (n int) {
		for _, node := range tt.Access().Nodes {
			if node.Label == "图片批注缩略图" && node.Bounds.Y < 900 && node.Bounds.Y+node.Bounds.H > 0 {
				n++
			}
		}
		return n
	}
	idle()
	first := loaded()
	shown := onScreen()
	if shown == 0 || len(first) < shown+imageThumbAhead+2 || len(first) >= imageThumbMax {
		t.Fatalf("loaded %v with %d cards on screen", first, shown)
	}
	at, ok := tt.Find("图片批注缩略图")
	if !ok {
		t.Fatal("no thumbnail on screen")
	}
	for range 60 {
		tt.Scroll(ui.Point{X: at.X + 10, Y: 400}, 0, 300)
		idle()
	}
	if got := loaded(); len(got) > imageThumbMax || got[len(got)-1] != total-1 {
		t.Fatalf("after scrolling to the end loaded %v", got)
	}
	if _, ok := r.thumbBitmap(r.imgThumbs.order[0]); ok {
		t.Fatal("first thumbnail should have been evicted")
	}
	for range 60 {
		tt.Scroll(ui.Point{X: at.X + 10, Y: 400}, 0, -300)
		idle()
	}
	if n := counted.reads.Load(); n > 2*total {
		t.Fatalf("%d image reads for %d annotations scrolled down and back", n, total)
	}
	for i := range shown {
		if _, ok := r.thumbBitmap(r.imgThumbs.order[i]); !ok {
			t.Fatalf("visible thumbnail %d missing after scrolling back, loaded %v", i, loaded())
		}
	}
	if again, _ := tt.Find("图片批注缩略图"); again.H != at.H || again.Y != at.Y {
		t.Fatalf("first card moved: %+v then %+v", at, again)
	}
}
