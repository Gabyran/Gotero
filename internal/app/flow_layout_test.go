package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
)

func tallParagraphEPUB(t *testing.T, words int) []byte {
	var sb strings.Builder
	sb.WriteString("<p>")
	for i := 0; i < words; i++ {
		fmt.Fprintf(&sb, "palabra%d ", i)
	}
	sb.WriteString("</p>")
	return buildFlowEPUB(t, []flowTestChapter{{title: "Largo", body: sb.String()}})
}

func TestFlowPositionInsideLongBlock(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, tallParagraphEPUB(t, 900), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	if r.rowRects[2].H <= r.listRect.H {
		t.Fatalf("block not taller than the viewport: %+v", r.rowRects[2])
	}
	r.scrollState().ScrollTo(0, r.rowRects[2].H/2)
	flowSettle(tt, 6)
	pos := r.currentPos()
	if pos.Block != 1 || pos.Offset <= 0 {
		t.Fatalf("position = %+v", pos)
	}
	r.jump = &flowPos{Chapter: 0, Block: pos.Block, Offset: pos.Offset}
	r.saveState()
	again := flowReaderOpts(t, tallParagraphEPUB(t, 900), "application/epub+zip", store, nil)
	tt2 := newV1Tester(t, again.view, 1000, 700)
	flowSettle(tt2, 12)
	got := again.currentPos()
	if got.Block != 1 {
		t.Fatalf("restored block = %d", got.Block)
	}
	if diff := got.Offset - pos.Offset; diff > len(blockText(again.blocks()[1]))/8 || diff < -len(blockText(again.blocks()[1]))/8 {
		t.Fatalf("restored offset %d, want near %d", got.Offset, pos.Offset)
	}
}

func TestFlowPageFlipLongBlock(t *testing.T) {
	r := flowReaderOpts(t, tallParagraphEPUB(t, 900), "application/epub+zip", nil, nil)
	r.pageMode = 1
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	h := r.listRect.H
	line := r.fontSize * r.lineHeight()
	if h <= line*2 {
		t.Fatalf("viewport too short: %v", h)
	}
	before := r.scrollState().Y()
	r.flipPage(1)
	flowSettle(tt, 6)
	step := r.scrollState().Y() - before
	if step < h-line-2 || step > h-line+2 {
		t.Fatalf("page step = %v, want %v", step, h-line)
	}
	pos := r.currentPos()
	if pos.Block != 1 || pos.Offset <= 0 {
		t.Fatalf("position after flip = %+v", pos)
	}
	r.flipPage(-1)
	flowSettle(tt, 6)
	if r.scrollState().Y() != before {
		t.Fatalf("flip back = %v, want %v", r.scrollState().Y(), before)
	}
}

func TestFlowSearchCacheAndCancel(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>nube de ideas</p>"},
		{title: "Dos", body: "<p>sin ideas</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	r.query = "ideas"
	r.runSearch()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n != 2 {
		t.Fatalf("hits = %d", n)
	}
	r.docsMu.Lock()
	r.docs = map[int]*flowChapter{}
	r.docsMu.Unlock()
	r.query = "ideas"
	r.runSearch()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n != 2 {
		t.Fatalf("cached hits = %d", n)
	}
	r.docsMu.Lock()
	parsed := len(r.docs)
	r.docsMu.Unlock()
	if parsed != 0 {
		t.Fatalf("cached search parsed %d chapters again", parsed)
	}
	r.query = "ideas"
	r.runSearch()
	r.query = "otra"
	r.runSearch()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if r.hitLabel() != "没有找到" {
		t.Fatalf("stale search hits remain: %q", r.hitLabel())
	}
	r.docsMu.Lock()
	parsed = len(r.docs)
	r.docsMu.Unlock()
	if parsed > 3 {
		t.Fatalf("cancelled search kept parsing: %d chapters", parsed)
	}
	_ = context.Background()
}

func TestFlowTypographyAndInsets(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "T", body: "<h1>Uno</h1><h2>Dos</h2><h3>Tres</h3><p>Texto</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 8)
	blocks := r.blocks()
	if blocks[1].Level != 1 || blocks[2].Level != 2 || blocks[3].Level != 3 {
		t.Fatalf("levels = %v %v %v", blocks[1].Level, blocks[2].Level, blocks[3].Level)
	}
	ch := r.chapterAt(0)
	h1 := r.spanSpec(ch, blocks[1], blocks[1].Spans[0], s.RGBA(0, 0, 0, 1))
	h2 := r.spanSpec(ch, blocks[2], blocks[2].Spans[0], s.RGBA(0, 0, 0, 1))
	h3 := r.spanSpec(ch, blocks[3], blocks[3].Spans[0], s.RGBA(0, 0, 0, 1))
	if h1.size < 29 || h1.size > 30.5 {
		t.Fatalf("h1 size = %v", h1.size)
	}
	if h2.size < 21.5 || h2.size > 22.8 {
		t.Fatalf("h2 size = %v", h2.size)
	}
	if h3.size != r.fontSize {
		t.Fatalf("h3 size = %v", h3.size)
	}
	if h1.weight != 400 || h2.weight != 400 || h3.weight != 600 {
		t.Fatalf("weights = %d %d %d", h1.weight, h2.weight, h3.weight)
	}
	if r.rowRects[1].Y-r.listRect.Y < 43 {
		t.Fatalf("top inset = %v", r.rowRects[1].Y-r.listRect.Y)
	}
	top, _, bottom, _ := r.blockPadding(blocks[1])
	if top < 40 || top > 41.5 || bottom < 17 || bottom > 18 {
		t.Fatalf("heading padding = %v %v", top, bottom)
	}
}

func TestFlowBannerMeta(t *testing.T) {
	r := flowReaderOpts(t, []byte(`<!doctype html><html><body><p>Hola</p></body></html>`), "text/html", nil, func(o *flowOptions) {
		o.Source = "https://www.es.wikipedia.org/wiki/Modernismo"
		o.SourceDate = "2026-10-21T08:00:00Z"
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 6)
	if !tt.HasText("es.wikipedia.org · 2026-10-21") {
		t.Fatalf("banner meta missing: %v", tt.Texts())
	}
	if first := r.rowRects[1]; first.Y < r.listRect.Y+43 {
		t.Fatalf("first block overlaps the banner: %+v list %+v", first, r.listRect)
	}
}
