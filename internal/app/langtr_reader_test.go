package app

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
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
	tt.Press(x0, y)
	settle(tt, 1)
	for _, f := range []float32{0.3, 0.6, 1} {
		tt.Move(x0+(x1-x0)*f, y)
	}
	settle(tt, 2)
	tt.Release(x1, y)
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatalf("the drag did not select text at %v,%v", x0, y)
	}
}

func TestPDFSelectionTranslateShowsCard(t *testing.T) {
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
	text := r.sel.Text
	tt.Advance(trAutoDelay + 100*time.Millisecond)
	trWaitText(t, tt, "译文："+text)
}

func TestPDFTranslateErrorShownInPlainWords(t *testing.T) {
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
	tt := ui.NewTester(r.view, 1000, 700)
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
	tt := ui.NewTester(r.view, 1000, 700)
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
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 10)
	selectAllOfRow(tt, r, 2)
	flowSettle(tt, 3)
	if tt.HasText("翻译") {
		t.Fatal("translate button shown without a translation service")
	}
}

func TestPDFManualTranslateDoesNotTriggerAutoAgain(t *testing.T) {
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
	tt.Press(card.X+30, card.Y+10)
	tt.Move(card.X+30, card.Y+70)
	tt.Release(card.X+30, card.Y+70)
	tt.Frame()
	if r.tr.offset.Y < 40 {
		t.Fatalf("card did not move: %+v", r.tr.offset)
	}
}
