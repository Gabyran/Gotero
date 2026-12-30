package app

import (
	"context"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type slowTextDoc struct {
	pdfapi.Document
	release   chan struct{}
	mu        sync.Mutex
	started   int
	finished  int
	cancelled int
	closedMid bool
	closed    bool
}

func (d *slowTextDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	d.mu.Lock()
	d.started++
	d.mu.Unlock()
	cancelled := false
	select {
	case <-d.release:
	case <-ctx.Done():
		cancelled = true
	case <-time.After(400 * time.Millisecond):
	}
	d.mu.Lock()
	d.finished++
	if cancelled {
		d.cancelled++
	}
	if d.closed {
		d.closedMid = true
	}
	d.mu.Unlock()
	if cancelled {
		return nil, ctx.Err()
	}
	return d.Document.Text(ctx, page)
}

func (d *slowTextDoc) Close() error {
	d.mu.Lock()
	d.closed = true
	if d.finished < d.started {
		d.closedMid = true
	}
	d.mu.Unlock()
	return d.Document.Close()
}

func (d *slowTextDoc) counts() (started, finished, cancelled int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.started, d.finished, d.cancelled
}

func slowTextReader(t *testing.T) (*nativeReader, *slowTextDoc, *ui.Tester, ui.Point) {
	t.Helper()
	base, err := demoDoc(3)
	if err != nil {
		t.Fatal(err)
	}
	quads, err := base.Text(context.Background(), 0)
	if err != nil || len(quads) == 0 || len(quads[0].Rects) == 0 {
		t.Fatalf("demo page has no text: %v", err)
	}
	doc := &slowTextDoc{Document: base, release: make(chan struct{})}
	r := newNativeReader(doc, nativeOptions{
		Key:         "SLOWTEXT",
		Title:       "Slow Text",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
		SkipFreeOS:  true,
	})
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1200, 800)
	settle(tt, 10)
	ox, oy := textPageOrigin(r)
	line := quads[0].Rects[0]
	z := r.layout.Zoom
	return r, doc, tt, ui.Point{X: ox + (line.X0+line.X1)/2*z, Y: oy + (line.Y0+line.Y1)/2*z}
}

func TestHoverDoesNotWaitForPageText(t *testing.T) {
	r, doc, tt, over := slowTextReader(t)
	for i := range 5 {
		tt.MoveTo(ui.Point{X: over.X + float32(i), Y: over.Y})
		tt.Frame()
	}
	if _, finished, _ := doc.counts(); finished != 0 {
		t.Fatalf("moving the pointer waited for %d page text extraction(s)", finished)
	}
	if cur := r.sig().cursor.Peek(); cur == s.CursorText {
		t.Fatal("cursor claims text before the page text is known")
	}
	close(doc.release)
	for range 200 {
		settle(tt, 1)
		if r.sig().cursor.Peek() == s.CursorText {
			break
		}
	}
	if cur := r.sig().cursor.Peek(); cur != s.CursorText {
		t.Fatalf("cursor = %v after page text arrived under a resting pointer, want CursorText", cur)
	}
	if started, _, _ := doc.counts(); started != 1 {
		t.Fatalf("page text extracted %d times for one hovered page, want 1", started)
	}
}

func TestClosingReaderStopsHoverTextBeforeDocumentCloses(t *testing.T) {
	r, doc, tt, over := slowTextReader(t)
	tt.MoveTo(over)
	tt.Frame()
	for range 200 {
		if started, _, _ := doc.counts(); started > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r.close()
	started, finished, cancelled := doc.counts()
	if started != 1 || finished != 1 || cancelled != 1 {
		t.Fatalf("started=%d finished=%d cancelled=%d after close, want 1/1/1", started, finished, cancelled)
	}
	if doc.closedMid {
		t.Fatal("document closed while hover text was still being extracted")
	}
}

func TestClickSelectsTextWithoutHoveringFirst(t *testing.T) {
	r, doc, tt, over := slowTextReader(t)
	close(doc.release)
	tt.Press(over, 0)
	tt.MoveTo(ui.Point{X: over.X + 60, Y: over.Y})
	tt.Release(ui.Point{X: over.X + 60, Y: over.Y})
	tt.Frame()
	if r.sel.Empty() {
		t.Fatal("dragging right after opening selected nothing")
	}
	if _, ok := r.tl.CachedPage(0); !ok {
		t.Fatal("page text not cached after selecting")
	}
}

func TestHoverTextArrivalUpdatesTheSplitViewUnderThePointer(t *testing.T) {
	r, doc, tt, _ := slowTextReader(t)
	chooseSplit(t, tt, "竖向拆分")
	first, second := r.panes[0], r.panes[1]
	tt.Wheel(ui.Point{X: first.canvasX + first.viewW/2, Y: first.canvasY + first.viewH/2}, 0, 5000, false, 0)
	settle(tt, 4)
	if panePage(first) == 0 || panePage(second) != 0 {
		t.Fatalf("views on pages %d and %d, want the first moved away from page 0", panePage(first), panePage(second))
	}
	quads, err := doc.Document.Text(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	line := quads[0].Rects[0]
	box := second.layout.Pages[0]
	dr := second.layout.DisplayRect(box, line)
	tt.MoveTo(ui.Point{
		X: second.canvasX + box.X - second.scrollX + (dr.X0+dr.X1)/2,
		Y: second.canvasY + box.Y - second.scroll + (dr.Y0+dr.Y1)/2,
	})
	tt.Frame()
	if _, finished, _ := doc.counts(); finished != 0 {
		t.Fatalf("moving the pointer waited for %d page text extraction(s)", finished)
	}
	close(doc.release)
	for range 200 {
		settle(tt, 1)
		if r.sig().cursor.Peek() == s.CursorText {
			return
		}
	}
	t.Fatalf("cursor = %v over text in the second view, want CursorText", r.sig().cursor.Peek())
}

func TestReleasingTheFileStopsHoverTextFirst(t *testing.T) {
	r, doc, tt, over := slowTextReader(t)
	tt.MoveTo(over)
	tt.Frame()
	for range 400 {
		if started, _, _ := doc.counts(); started > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	r.releaseDocument()
	started, _, cancelled := doc.counts()
	doc.mu.Lock()
	closedMid := doc.closedMid
	doc.mu.Unlock()
	if started != 1 || cancelled != 1 || closedMid {
		t.Fatalf("file released under a running hover read: started=%d cancelled=%d closedMid=%v", started, cancelled, closedMid)
	}
}
