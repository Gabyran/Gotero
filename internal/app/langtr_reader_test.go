package app

import (
	"context"
	"gotero/internal/reader"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func trFake() trFunc {
	return func(ctx context.Context, s string, next bool) (trResult, error) {
		if next {
			return trResult{Text: "另一个译文", Detected: "es", Service: "另一个服务"}, nil
		}
		return trResult{Text: "译文：" + s, Detected: "es", Service: "假服务"}, nil
	}
}

func trWaitText(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasText(want) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%q never appeared; got %v", want, tt.Texts())
}

func dragSelectFirstLine(t *testing.T, tt *ui.Tester, r *nativeReader) {
	t.Helper()
	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Skipf("no text on page 0: %v", err)
	}
	line := page.Chars[0].Line
	rect := page.Chars[0].Rect
	for _, ch := range page.Chars {
		if ch.Line == line {
			rect = rect.Union(ch.Rect)
		}
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	dr := pane.layout.DisplayRect(box, rect)
	y := pane.canvasY + box.Y - pane.scroll + dr.Y0 + dr.H()/2
	x0 := pane.canvasX + box.X - pane.scrollX + dr.X0 + 2
	x1 := x0 + dr.W() - 4
	tt.Press(ui.Point{X: x0, Y: y}, 0)
	settle(tt, 1)
	for _, f := range []float32{0.3, 0.6, 1} {
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y})
	}
	settle(tt, 2)
	tt.Release(ui.Point{X: x1, Y: y})
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatalf("the drag did not select text at %v,%v", x0, y)
	}
}

func TestPDFSelectionTranslateShowsCard(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器划词翻译卡片")
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()
	dragSelectFirstLine(t, tt, r)
	text := r.sel.Text
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "译文："+text)
	if !tt.HasText("假服务") {
		t.Fatal("card does not name the service")
	}
	if !tt.HasText("复制译文") || !tt.HasText("存为批注评论") || !tt.HasText("换一个服务重译") {
		t.Fatalf("card is missing actions: %v", tt.Texts())
	}
	if err := tt.Click("原文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("收起原文") {
		t.Fatalf("source did not expand: %v", tt.Texts())
	}
}

func TestPDFCardCopyAndAnnotate(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器复制译文与存批注")
	st := reader.NewMemoryAnnotations()
	r, tt := splitReader(t, 8, st)
	r.opts.Translate = trFake()
	dragSelectFirstLine(t, tt, r)
	text := r.sel.Text
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "译文："+text)
	if err := tt.Click("复制译文"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "译文："+text {
		t.Fatalf("clipboard = %q, want %q", got, "译文："+text)
	}
	if err := tt.Click("存为批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range list {
		if a.Data.AnnotationComment == "译文："+text && a.Data.AnnotationType == "highlight" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no highlight with the translation as comment: %+v", list)
	}
}

func TestPDFTranslateRetriesWithAnotherService(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器换服务重译")
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()
	dragSelectFirstLine(t, tt, r)
	text := r.sel.Text
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "译文："+text)
	if err := tt.Click("换一个服务重译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "另一个译文")
	if !tt.HasText("另一个服务") {
		t.Fatal("card did not switch service")
	}
}

func TestPDFAutoTranslateAfterSelection(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()
	r.opts.Pref = func(key, def string) string {
		if key == prefTrAuto {
			return "true"
		}
		return def
	}
	dragSelectFirstLine(t, tt, r)
	want := "译文：" + strings.TrimSpace(r.sel.Text)
	tt.Advance(trAutoDelay + 100*time.Millisecond)
	deadline := time.Now().Add(3 * time.Second)
	for r.tr.text() != want {
		if time.Now().After(deadline) {
			t.Fatalf("auto translation = %q, want %q", r.tr.text(), want)
		}
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPDFTranslateErrorShownInPlainWords(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器翻译出错提示")
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
		return trResult{}, &trFriendlyError{"密钥不对或已失效，去设置里重新填一下"}
	}
	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "密钥不对或已失效，去设置里重新填一下")
}

func TestPDFManualTranslateDoesNotTriggerAutoAgain(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器手动翻译不重复触发")
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	calls := 0
	r.opts.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
		calls++
		return trResult{Text: "译文：" + s, Service: "假服务"}, nil
	}
	r.opts.Pref = func(key, def string) string {
		if key == prefTrAuto {
			return "true"
		}
		return def
	}
	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "译文："+r.sel.Text)
	for i := 0; i < 5; i++ {
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestPDFTranslationCardDragsAndScrolls(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器翻译卡片拖动")
	long := ""
	for i := 0; i < 300; i++ {
		long += "译文很长。"
	}
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
		return trResult{Text: long, Detected: "es", Service: "假服务"}, nil
	}
	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && r.tr.text() != long {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if r.tr.text() != long {
		t.Fatal("translation did not arrive")
	}
	card, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("card not found")
	}
	if card.H > 360 {
		t.Fatalf("card height = %v, long text was not scrolled", card.H)
	}
	tt.Press(ui.Point{X: card.X + 30, Y: card.Y + 10}, 0)
	tt.MoveTo(ui.Point{X: card.X + 30, Y: card.Y + 70})
	tt.Release(ui.Point{X: card.X + 30, Y: card.Y + 70})
	tt.Frame()
	if r.tr.offset.Peek().Y < 40 {
		t.Fatalf("card did not move: %+v", r.tr.offset.Peek())
	}
}

type trFriendlyError struct{ msg string }

func (e *trFriendlyError) Error() string { return e.msg }

func flowTrReader(t *testing.T, auto bool, calls *[]string) (*flowReader, *ui.Tester) {
	t.Helper()
	store := newFlowTestStore()
	if auto {
		store.prefs[prefTrAuto] = "true"
	}
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>La traducción es un arte difícil.</p><p>Otra línea.</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", store, func(o *flowOptions) {
		o.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
			if calls != nil {
				*calls = append(*calls, s)
			}
			return trResult{Text: "翻译：" + s, Detected: "es", Service: "假服务"}, nil
		}
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	return r, tt
}

func TestFlowSelectionTranslateShowsCard(t *testing.T) {
	r, tt := flowTrReader(t, false, nil)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "翻译：La traducción es un arte difícil.")
	if !tt.HasText("复制译文") {
		t.Fatal("card missing actions")
	}
}

func TestFlowTranslateSavesAnnotationComment(t *testing.T) {
	store := newFlowTestStore()
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>La traducción es un arte difícil.</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", store, func(o *flowOptions) {
		o.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
			return trResult{Text: "翻译：" + s, Service: "假服务"}, nil
		}
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "翻译：La traducción es un arte difícil.")
	if err := tt.Click("存为批注评论"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	found := false
	for _, a := range r.annots {
		if a.Comment == "翻译：La traducción es un arte difícil." {
			found = true
		}
	}
	if !found {
		t.Fatalf("comment not saved: %+v", r.annots)
	}
}

func TestFlowAutoTranslateOncePerSelection(t *testing.T) {
	var calls []string
	r, tt := flowTrReader(t, true, &calls)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 2)
	tt.Advance(trAutoDelay + 100*time.Millisecond)
	trWaitText(t, tt, "翻译：La traducción es un arte difícil.")
	for i := 0; i < 5; i++ {
		tt.Advance(200 * time.Millisecond)
		flowSettle(tt, 1)
	}
	if len(calls) != 1 {
		t.Fatalf("auto translate called %d times: %v", len(calls), calls)
	}
}

func TestFlowTranslateDisabledWithoutHook(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>Texto.</p>"}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if tt.HasText("翻译") {
		t.Fatal("translate button shown without a translation service")
	}
}

func TestFlowTranslationCardHugsTextAndAlignsWithBar(t *testing.T) {
	store := newFlowTestStore()
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>Primera línea introductoria para empujar el párrafo principal.</p><p>Ya el cabrero Melantio, mesturero follón que acarreara lanzas y yelmos para los pretendientes, pateaba solgado de una viga con el cuerpo torcido.</p><p>Leodes, el arúspice, suplicaba sin esperanza.</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", store, func(o *flowOptions) {
		o.Translate = func(ctx context.Context, s string, next bool) (trResult, error) {
			return trResult{Text: "译文内容", Detected: "es", Service: "magpie"}, nil
		}
		o.Extras = &flowExtras{
			Has: func(i int) bool { return i == 2 },
			After: func(i int) {
				// Simulate a tall bilingual translation card below block 2.
				ui.Box().Style(s.Height(120))
			},
		}
	})
	tt := newV1Tester(t, r.view, 1000, 760)
	flowSettle(tt, 12)

	selectAllOfRow(tt, r, 3) // block index 2 (1-based row 3)
	flowSettle(tt, 4)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "译文内容")
	flowSettle(tt, 3)

	paraBounds, ok := r.frameParaRects[flowParaKey{Block: 2}]
	if !ok {
		t.Fatal("missing frameParaRects entry for selected block")
	}
	anchor, ok := r.selectionAnchor()
	if !ok {
		t.Fatal("missing selectionAnchor")
	}
	// Anchor must hug the text bounds, NOT include the 120px extra card or bottom paragraph margin.
	if anchor.Y+anchor.H > paraBounds.Y+paraBounds.H+1 {
		t.Fatalf("anchor bottom %v exceeded text bottom %v", anchor.Y+anchor.H, paraBounds.Y+paraBounds.H)
	}

	bar, ok := r.selectionBarRect()
	if !ok {
		t.Fatal("missing selectionBarRect")
	}
	card, ok := r.trCardRect()
	if !ok {
		t.Fatal("missing trCardRect")
	}
	// Selection bar sits right below the text (not 120px+ lower below the extra card),
	// and translation card follows directly under the selection bar (consistent with PDF reader).
	if diff := bar.Y - (paraBounds.Y + paraBounds.H + 8); diff < -1 || diff > 1 {
		t.Fatalf("bar.Y = %v, want paraBottom+8 (%v)", bar.Y, paraBounds.Y+paraBounds.H+8)
	}
	if diff := card.Y - (bar.Y + bar.H + 6); diff < -1 || diff > 1 {
		t.Fatalf("card.Y = %v, want barBottom+6 (%v)", card.Y, bar.Y+bar.H+6)
	}
	// Selection bar (measured width) and translation card must share the same horizontal center.
	barCenter := bar.X + bar.W/2
	cardCenter := card.X + card.W/2
	if d := barCenter - cardCenter; d < -2 || d > 2 {
		t.Fatalf("bar center (%v, w=%v) misaligned with card center (%v, w=%v)", barCenter, bar.W, cardCenter, card.W)
	}
}

func TestFlowTranslationCardDoesNotOverlapFlippedSelectionBar(t *testing.T) {
	r, tt := flowTrReader(t, false, nil)
	// Select row 1 (near top of viewport so selectionBar flips below the selection).
	selectAllOfRow(tt, r, 1)
	flowSettle(tt, 4)
	// Scroll slightly so row 1 top is flush with viewport top, forcing bar to flip below.
	if b, ok := r.frameParaRects[flowParaKey{Block: 0}]; ok {
		if dy := b.Y - r.listRect.Y; dy > 2 {
			r.scrollState().ScrollTo(0, r.scrollState().Y()+dy)
			flowSettle(tt, 4)
		}
	}
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "翻译：")
	flowSettle(tt, 3)

	bar, ok := r.selectionBarRect()
	if !ok {
		t.Fatal("missing selectionBarRect")
	}
	card, ok := r.trCardRect()
	if !ok {
		t.Fatal("missing trCardRect")
	}
	anchor, _ := r.selectionAnchor()
	if bar.Y >= anchor.Y+anchor.H && card.Y < bar.Y+bar.H {
		t.Fatalf("card (Y=%v) overlaps flipped selectionBar (Y=%v..%v)", card.Y, bar.Y, bar.Y+bar.H)
	}
}

func flowCardReader(t *testing.T, app *App, fn trFunc) (*flowReader, *ui.Tester) {
	t.Helper()
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>La traducción es un arte difícil.</p><p>Otra línea.</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.App = app
		o.Translate = fn
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	return r, tt
}

func TestFlowTranslationCardCopySourceAndRetry(t *testing.T) {
	_, tt := flowCardReader(t, nil, trFake())
	text := "La traducción es un arte difícil."
	trWaitText(t, tt, "译文："+text)
	if err := tt.Click("复制译文"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "译文："+text {
		t.Fatalf("clipboard = %q, want %q", got, "译文："+text)
	}
	if err := tt.Click("原文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("收起原文") {
		t.Fatalf("source did not expand: %v", tt.Texts())
	}
	if err := tt.Click("换一个服务重译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "另一个译文")
	if !tt.HasText("另一个服务") {
		t.Fatal("card did not switch service")
	}
	if err := tt.Click("收起译文"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 2)
	if tt.HasText("另一个译文") {
		t.Fatal("card did not close")
	}
}

func TestFlowTranslationCardDragsScrollsAndStaysInWindow(t *testing.T) {
	long := strings.Repeat("译文很长。", 300)
	r, tt := flowCardReader(t, nil, func(ctx context.Context, s string, next bool) (trResult, error) {
		return trResult{Text: long, Detected: "es", Service: "假服务"}, nil
	})
	trWaitText(t, tt, "假服务")
	flowSettle(tt, 3)
	card, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("card not found")
	}
	if card.H > 360 {
		t.Fatalf("card height = %v, long text was not scrolled", card.H)
	}
	from := ui.Point{X: card.X + 30, Y: card.Y + 10}
	tt.Drag(from, ui.Point{X: from.X, Y: from.Y + 60})
	flowSettle(tt, 2)
	moved, _ := tt.Find("翻译卡片")
	if r.tr.offset.Peek().Y < 40 || moved.Y-card.Y < 40 {
		t.Fatalf("card did not move: %+v %v -> %v", r.tr.offset.Peek(), card.Y, moved.Y)
	}
	from = ui.Point{X: moved.X + 30, Y: moved.Y + 10}
	tt.Drag(from, ui.Point{X: 5000, Y: 5000})
	flowSettle(tt, 2)
	end, _ := tt.Find("翻译卡片")
	if end.X < 0 || end.Y < 0 || end.X+end.W > 1001 || end.Y+end.H > 701 {
		t.Fatalf("card left the window: %+v", end)
	}
}

func TestTranslationErrorCardOpensTranslateSettings(t *testing.T) {
	a := testApp(t)
	opened := false
	a.openSettingsFn = func() { opened = true }
	_, tt := flowCardReader(t, a, func(ctx context.Context, s string, next bool) (trResult, error) {
		return trResult{}, &trFriendlyError{"还没配置好翻译服务，去设置里填一下"}
	})
	trWaitText(t, tt, "还没配置好翻译服务，去设置里填一下")
	if err := tt.Click("去设置"); err != nil {
		t.Fatalf("settings button missing on error card: %v", err)
	}
	if !opened || a.set.pane != panePlugins || a.set.plug != builtinPluginKey("translate") {
		t.Fatalf("opened=%v pane=%d plug=%q", opened, a.set.pane, a.set.plug)
	}
}
