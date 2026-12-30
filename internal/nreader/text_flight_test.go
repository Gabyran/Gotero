package nreader

import (
	"context"
	"sync"
	"testing"
	"time"

	"gotero/internal/pdfapi"
)

type heldTextDoc struct {
	countingTextDoc
	entered chan struct{}
	release chan struct{}
}

func newHeldTextDoc() *heldTextDoc {
	d := &heldTextDoc{entered: make(chan struct{}, 16), release: make(chan struct{})}
	d.quads = [][]pdfapi.Quad{{{Text: "held", Rects: []pdfapi.Rect{{X0: 60, Y0: 100, X1: 120, Y1: 112}}}}}
	return d
}

func (d *heldTextDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	d.calls.Add(1)
	d.entered <- struct{}{}
	select {
	case <-d.release:
		return d.quads[page], nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestTextLayerConcurrentReadersShareOneExtraction(t *testing.T) {
	doc := newHeldTextDoc()
	tl := NewTextLayer(doc)
	texts := make([]string, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range texts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			texts[i], errs[i] = tl.PageText(context.Background(), 0)
		}()
	}
	<-doc.entered
	select {
	case <-doc.entered:
		t.Error("a second reader started its own extraction of the same page")
	case <-time.After(50 * time.Millisecond):
	}
	close(doc.release)
	wg.Wait()
	for i := range texts {
		if errs[i] != nil || texts[i] != "held" {
			t.Fatalf("reader %d got %q, %v", i, texts[i], errs[i])
		}
	}
	if got := doc.calls.Load(); got != 1 {
		t.Fatalf("doc.Text ran %d times, want 1", got)
	}
}

func TestTextLayerReaderSurvivesAnotherReaderCancelling(t *testing.T) {
	doc := newHeldTextDoc()
	tl := NewTextLayer(doc)
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		_, err := tl.PageText(ctx, 0)
		first <- err
	}()
	<-doc.entered
	second := make(chan error, 1)
	var got string
	go func() {
		var err error
		got, err = tl.PageText(context.Background(), 0)
		second <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-first; err != context.Canceled {
		t.Fatalf("cancelled reader got %v, want context.Canceled", err)
	}
	close(doc.release)
	if err := <-second; err != nil || got != "held" {
		t.Fatalf("surviving reader got %q, %v", got, err)
	}
}

func TestTextLayerForgetDropsExtractionStillRunning(t *testing.T) {
	doc := newHeldTextDoc()
	tl := NewTextLayer(doc)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = tl.Page(context.Background(), 0)
	}()
	<-doc.entered
	tl.Forget()
	close(doc.release)
	<-done
	if _, ok := tl.CachedPage(0); ok {
		t.Fatal("text extracted before Forget came back into the cache")
	}
}
