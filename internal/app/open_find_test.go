package app

import (
	"bytes"
	"context"
	"testing"
	"time"

	"gotero/internal/pdfapi"
)

func TestFlowReaderFindOnOpen(t *testing.T) {
	var body string
	for i := 0; i < 40; i++ {
		body += "<p>Relleno sin nada que buscar.</p>"
	}
	body += "<p>Aquí está la aguja escondida.</p>"
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>Primera página sin la palabra.</p>"},
		{title: "Dos", body: body},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.Find = "aguja"
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		n, _ := r.hitCount()
		if r.searchDone() && n > 0 && r.currentPos().Chapter == 1 && r.layout != nil && r.jump == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	flowSettle(tt, 3)
	n, idx := r.hitCount()
	if n != 1 || idx != 0 {
		t.Fatalf("hits = %d idx = %d", n, idx)
	}
	hits := r.hitList()
	if hits[0].Chapter != 1 {
		t.Fatalf("hit chapter = %d", hits[0].Chapter)
	}
	pos := r.currentPos()
	if pos.Chapter != 1 {
		t.Fatalf("position = %+v, hit = %+v", pos, hits[0])
	}
	top := r.blockTop(hits[0].Block) - r.scroll.Y()
	if top < 0 || top > r.listRect.H {
		t.Fatalf("first hit is off screen: top = %v, viewport = %v", top, r.listRect.H)
	}
}

func TestNativeReaderFindOnOpen(t *testing.T) {
	doc, err := pdfapi.Demo{Pages: 12, Title: "Find on open"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{Key: "ATT00002", Title: "find.pdf", Find: "Chapter 2"})
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 4)
	if len(r.hits) == 0 {
		t.Fatal("no hits after opening")
	}
	if r.hitIdx != 0 || r.query != "Chapter 2" {
		t.Fatalf("query = %q idx = %d", r.query, r.hitIdx)
	}
	if r.currentPage() != r.hits[0].Page {
		t.Fatalf("page = %d, first hit = %d", r.currentPage(), r.hits[0].Page)
	}
}
