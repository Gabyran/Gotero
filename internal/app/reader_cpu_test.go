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

func TestNativeReaderPointerMoveNoRedundantCanvasRepaint(t *testing.T) {
	r, tt := splitReader(t, 12, reader.NewMemoryAnnotations())
	r.sideOpen = true
	r.sideTab = 0
	r.changed()
	settle(tt, 14)

	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Fatalf("page 0 text unavailable: %v", err)
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	firstRect := page.Chars[0].Rect
	for _, ch := range page.Chars {
		if ch.Line == page.Chars[0].Line {
			firstRect = firstRect.Union(ch.Rect)
		}
	}
	textDR := pane.layout.DisplayRect(box, firstRect)
	textX := pane.canvasX + box.X - pane.scrollX + textDR.X0 + 4
	textY := pane.canvasY + box.Y - pane.scroll + textDR.Y0 + textDR.H()/2

	marginX := pane.canvasX + box.X - pane.scrollX + 12
	marginY := pane.canvasY + box.Y - pane.scroll + 12
	tt.MoveTo(ui.Point{X: marginX, Y: marginY})
	tt.Frame()

	drawsBefore := r.frame
	for i := 0; i < 80; i++ {
		tt.MoveTo(ui.Point{X: marginX + float32(i%10), Y: marginY + float32(i/10)})
		tt.Frame()
	}
	if got := r.frame - drawsBefore; got != 0 {
		t.Fatalf("idle pointer moves triggered %d full canvas draws, want 0", got)
	}

	drawsBefore = r.frame
	tt.MoveTo(ui.Point{X: textX, Y: textY})
	tt.Frame()
	if cur := r.sig().cursor.Peek(); cur != s.CursorText {
		t.Fatalf("cursor over text = %v, want CursorText", cur)
	}
	if got := r.frame - drawsBefore; got != 0 {
		t.Fatalf("cursor-only change over text triggered %d canvas draws, want 0", got)
	}

	drawsBefore = r.frame
	tt.Press(ui.Point{X: textX, Y: textY}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: textX + textDR.W() - 6, Y: textY})
	tt.Frame()
	tt.Release(ui.Point{X: textX + textDR.W() - 6, Y: textY})
	tt.Frame()
	if r.sel.Empty() {
		t.Fatal("drag selection did not select text")
	}
	if r.frame <= drawsBefore {
		t.Fatalf("active drag selection did not repaint canvas: draws %d -> %d", drawsBefore, r.frame)
	}
}

func TestNativeReaderTileArrivalDoesNotRebuildTabsOrSidebar(t *testing.T) {
	a, ids := perfTabsApp(t, 1)
	a.tabs().initSigs()
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		doc, err := demoDoc(12)
		if err != nil {
			return nil, err
		}
		var rr *nativeReader
		opts := nativeOptions{
			Key:         tab.key,
			Title:       tab.title,
			Author:      "Gabi",
			Store:       reader.NewMemoryAnnotations(),
			LibraryID:   1,
			LibraryType: "user",
			Wake: func() {
				a.onUI(func() {
					if rr != nil {
						rr.wp3bBump()
					}
					a.bumpTabs()
				})
			},
		}
		rr = newNativeReader(doc, opts)
		return rr, nil
	}
	tt := newV1Tester(t, a.rootView, 1240, 900)
	tt.Frame()
	a.openTab(ids[0])
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("reader tab did not load")
	}
	tab.r.sideOpen = true
	tab.r.sideTab = 0
	tt.Frame()

	tsRev0 := a.tabs().revSig.Peek()
	rRev0 := tab.r.sig().rev.Peek()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(a)
		tt.Frame()
		if tab.r.sched.Stats().Renders >= 2 && len(tab.r.bmps) >= 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	for i := 0; i < 6; i++ {
		drainV1UI(a)
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
	if tab.r.sched.Stats().Renders == 0 || len(tab.r.bmps) == 0 {
		t.Fatalf("tiles did not render: renders=%d bmps=%d", tab.r.sched.Stats().Renders, len(tab.r.bmps))
	}
	if got := a.tabs().revSig.Peek() - tsRev0; got != 0 {
		t.Fatalf("tile arrival bumped tab bar revision %d times, want 0", got)
	}
	if got := tab.r.sig().rev.Peek() - rRev0; got != 0 {
		t.Fatalf("tile arrival bumped reader structural revision %d times, want 0", got)
	}
}

func TestAIRevealStopsFrameLoopWhileWaitingForTokens(t *testing.T) {
	r, tt := splitReader(t, 4, reader.NewMemoryAnnotations())
	tt.Frame()
	k := r.aiState()
	k.initSigs()
	k.run = &aiRun{phase: aiWriting}
	k.rev = &aiReveal{}
	r.uiMu.Lock()
	c := r.uiCtx
	r.uiMu.Unlock()
	if c == nil {
		t.Fatal("reader uiCtx not bound")
	}

	stream0 := k.streamSig.Peek()
	if more := r.aiStepReveal(c); more {
		t.Fatal("aiStepReveal kept frame loop running while waiting with empty partial text")
	}
	if got := k.streamSig.Peek() - stream0; got != 0 {
		t.Fatalf("aiStepReveal bumped streamSig %d times with no text change, want 0", got)
	}

	k.run.partial.WriteString("Hello streaming answer for Gotero.")
	stream1 := k.streamSig.Peek()
	r.aiStepReveal(c)
	if k.rev.shown == 0 {
		t.Fatal("aiStepReveal did not advance shown text after chunk arrived")
	}
	if k.streamSig.Peek() <= stream1 {
		t.Fatal("aiStepReveal did not bump streamSig when text advanced")
	}

	k.rev.shown = k.run.partial.Len()
	stream2 := k.streamSig.Peek()
	if more := r.aiStepReveal(c); more {
		t.Fatal("aiStepReveal kept frame loop running after catching up to partial stream")
	}
	if got := k.streamSig.Peek() - stream2; got != 0 {
		t.Fatalf("aiStepReveal bumped streamSig %d times after catching up, want 0", got)
	}
}

type countingPDFDoc struct {
	pdfapi.Document
	mu    sync.Mutex
	calls map[int]int
}

func (d *countingPDFDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	d.mu.Lock()
	if d.calls == nil {
		d.calls = map[int]int{}
	}
	d.calls[page]++
	d.mu.Unlock()
	return d.Document.Text(ctx, page)
}

func (d *countingPDFDoc) textCalls(page int) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls[page]
}

func TestNativeReaderHoverAndColFocusParsePageTextOnce(t *testing.T) {
	base, err := demoDoc(6)
	if err != nil {
		t.Fatal(err)
	}
	cd := &countingPDFDoc{Document: base}
	r := newNativeReader(cd, nativeOptions{
		Key:         "CPUCOUNT",
		Title:       "CPU Count",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
		SkipFreeOS:  true,
		Translate:   trFake(),
	})
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1200, 800)
	settle(tt, 10)

	pane := r.panes[0]
	box := pane.layout.Pages[0]
	px := pane.canvasX + box.X - pane.scrollX + box.W*0.35
	py := pane.canvasY + box.Y - pane.scroll + box.H*0.25

	for i := 0; i < 6; i++ {
		tt.MoveTo(ui.Point{X: px + float32(i*4), Y: py})
		tt.Frame()
	}
	_ = r.detectPageColumns(0)
	_ = r.trCardFontSize()
	if got := cd.textCalls(0); got != 1 {
		t.Fatalf("doc.Text(0) called %d times across hover, col-focus, and card sizing; want 1", got)
	}
}

func TestNativeReaderDragWithinSameCharSkipsRedundantRepaint(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	settle(tt, 10)

	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) < 6 {
		t.Fatalf("page 0 text unavailable: %v", err)
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	dr0 := pane.layout.DisplayRect(box, page.Chars[0].Rect)
	dr5 := pane.layout.DisplayRect(box, page.Chars[5].Rect)

	startX := pane.canvasX + box.X - pane.scrollX + dr0.X0 + dr0.W()/2
	startY := pane.canvasY + box.Y - pane.scroll + dr0.Y0 + dr0.H()/2
	endX := pane.canvasX + box.X - pane.scrollX + dr5.X0 + dr5.W()/2
	endY := pane.canvasY + box.Y - pane.scroll + dr5.Y0 + dr5.H()/2

	tt.Press(ui.Point{X: startX, Y: startY}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: endX, Y: endY})
	tt.Frame()
	if r.sel.Empty() {
		t.Fatal("selection empty after drag to char 5")
	}

	drawsBefore := r.frame
	for i := 0; i < 20; i++ {
		dx := float32((i%3)-1) * 0.2
		dy := float32((i/3%3)-1) * 0.2
		tt.MoveTo(ui.Point{X: endX + dx, Y: endY + dy})
		tt.Frame()
	}
	sameCharDraws := r.frame - drawsBefore
	tt.Release(ui.Point{X: endX, Y: endY})
	tt.Frame()
	if sameCharDraws != 0 {
		t.Fatalf("same-char drag moves triggered %d redundant canvas draws, want 0", sameCharDraws)
	}
}
