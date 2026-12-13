package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/bilingual"
	"gotero/internal/nreader"
	"gotero/internal/plugin"
)

var biCacheTestLines = []string{
	"Attention and Translation",
	"",
	"The dominant sequence transduction models are based on",
	"complex recurrent or convolu-",
	"tional neural networks for each language pair.",
	"",
	"We propose a new simple network architecture based solely",
	"on attention mechanisms across the whole training process.",
}

func biRealTabApp(t *testing.T, lines []string) (*App, int64, string) {
	t.Helper()
	dir := t.TempDir()
	st := fixtureStore(t, filepath.Join(dir, "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	pdfDir := filepath.Join(dir, "storage", "ATT00001")
	if err := os.MkdirAll(pdfDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdfDir, "libro1.pdf"), buildSpanishPDF(t, lines), 0o644); err != nil {
		t.Fatal(err)
	}
	host, err := plugin.NewHost(filepath.Join(dir, "plugins.toml"), filepath.Join(dir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	a.load()
	t.Cleanup(a.closeAllTabs)
	return a, itemID(t, st, "ATT00001"), "ATT00001"
}

func selectPDFTextRange(t *testing.T, r *nativeReader, startNeedle, endNeedle string) {
	t.Helper()
	ctx := context.Background()
	p, err := r.tl.Page(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	for _, c := range p.Chars {
		raw.WriteRune(c.R)
	}
	full := raw.String()
	si := strings.Index(full, startNeedle)
	if si < 0 {
		t.Fatalf("start needle %q not found in page chars:\n%q", startNeedle, full)
	}
	ei := strings.Index(full[si:], endNeedle)
	if ei < 0 {
		t.Fatalf("end needle %q not found after %q in page chars:\n%q", endNeedle, startNeedle, full)
	}
	startOff := len([]rune(full[:si]))
	endOff := len([]rune(full[:si+ei+len(endNeedle)]))
	sel, err := r.tl.Select(ctx, nreader.Locator{Page: 0, Offset: startOff}, nreader.Locator{Page: 0, Offset: endOff})
	if err != nil {
		t.Fatal(err)
	}
	r.sel = sel
	r.wp3bBump()
}

func waitReaderTrResult(t *testing.T, a *App, tt *ui.Tester, k *trCard, want string) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(a)
		tt.Frame()
		if k.text() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	st, _ := k.snap()
	t.Fatalf("translation card text = %q (err=%q), want %q", st.Dst, st.ErrText, want)
}

func TestNormalPDFReaderReusesBilingualCacheAndEdits(t *testing.T) {
	a, attID, key := biRealTabApp(t, biCacheTestLines)
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		switch {
		case strings.HasPrefix(u.Text, "The dominant"):
			return "主流序列转导模型基于复杂的循环或卷积神经网络。", nil
		case strings.HasPrefix(u.Text, "We propose"):
			return "我们提出了一种完全基于注意力机制的简洁网络架构。", nil
		default:
			return "注意力与翻译", nil
		}
	}
	t.Cleanup(func() { biTranslateHook = nil })

	var apiCalls atomic.Int32
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		apiCalls.Add(1)
		if next {
			return trResult{Text: "换服务后的新译文", Detected: "en", Service: "备用服务"}, nil
		}
		return trResult{Text: "在线翻译结果", Detected: "en", Service: "在线服务"}, nil
	})

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("expected active PDF tab")
	}

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual translations", func() bool {
		return tt.HasText("主流序列转导模型基于复杂的循环或卷积神经网络。") &&
			tt.HasText("我们提出了一种完全基于注意力机制的简洁网络架构。")
	})

	var secondKey string
	for _, u := range tab.bi.units {
		if strings.HasPrefix(u.unit.Text, "We propose") {
			secondKey = u.unit.Key
		}
	}
	if secondKey == "" {
		t.Fatalf("missing second paragraph unit: %+v", tab.bi.units)
	}
	tab.bi.job.Edit(secondKey, "人工修订后的第二段译文")
	tab.bi.sync()
	tt.Frame()

	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)

	selectPDFTextRange(t, tab.r, "The dominant sequence", "for each language pair.")
	wp3bSettle(tt, 2)
	tab.r.translateSelection()
	waitReaderTrResult(t, a, tt, &tab.r.tr, "主流序列转导模型基于复杂的循环或卷积神经网络。")
	if got := apiCalls.Load(); got != 0 {
		t.Fatalf("expected 0 online translation calls on bilingual cache hit, got %d", got)
	}

	selectPDFTextRange(t, tab.r, "We propose a new simple", "whole training process.")
	wp3bSettle(tt, 2)
	tab.r.translateSelection()
	waitReaderTrResult(t, a, tt, &tab.r.tr, "人工修订后的第二段译文")
	if got := apiCalls.Load(); got != 0 {
		t.Fatalf("expected 0 online translation calls for edited bilingual cache hit, got %d", got)
	}

	if !tab.r.saveTranslatedComment(tab.r.tr.text()) {
		t.Fatal("failed to save cached translation as annotation comment")
	}
	annots, err := a.st.Annotations(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	foundAnnot := false
	for _, an := range annots {
		if an.Data.AnnotationComment == "人工修订后的第二段译文" {
			foundAnnot = true
		}
	}
	if !foundAnnot {
		t.Fatalf("cached translation not saved in annotation comment: %+v", annots)
	}

	tab.r.tr.start(tab.r.sel.Text, true, tab.r.opts.Translate, tab.r.opts.Wake)
	waitReaderTrResult(t, a, tt, &tab.r.tr, "换服务后的新译文")
	if got := apiCalls.Load(); got != 1 {
		t.Fatalf("next=true should bypass cache and call service once, got %d", got)
	}
}

func TestReflowReadModeReusesBilingualCache(t *testing.T) {
	a, attID, _ := biRealTabApp(t, biCacheTestLines)
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		if strings.HasPrefix(u.Text, "We propose") {
			return "重排模式复用的第二段译文。", nil
		}
		return "译文：" + strings.Fields(u.Text)[0], nil
	}
	t.Cleanup(func() { biTranslateHook = nil })

	var apiCalls atomic.Int32
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		apiCalls.Add(1)
		return trResult{Text: "在线译文", Service: "在线服务"}, nil
	})

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "dual done", func() bool {
		return tt.HasText("重排模式复用的第二段译文。")
	})

	if err := tt.Click("重排阅读"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)

	para := "We propose a new simple network architecture based solely on attention mechanisms across the whole training process."
	res, err := tab.bi.flow.opts.Translate(context.Background(), para, false)
	if err != nil {
		t.Fatalf("flow translate error: %v", err)
	}
	if res.Text != "重排模式复用的第二段译文。" {
		t.Fatalf("flow translate = %q, want cached bilingual translation", res.Text)
	}
	if got := apiCalls.Load(); got != 0 {
		t.Fatalf("expected 0 online translation calls in reflow read mode, got %d", got)
	}
}

func TestNormalReaderReusesLegacyBilingualStoreWithoutEnteringDualMode(t *testing.T) {
	a, attID, key := biRealTabApp(t, biCacheTestLines)
	u := bilingual.NewUnit(bilingual.UnitText, "The dominant sequence transduction models are based on complex recurrent or convolutional neural networks for each language pair.")
	if err := a.biStore().Save(key, "zh-CN", "libro1.pdf", map[string]bilingual.Entry{
		u.Key: {Text: "来自旧版双语存储的缓存译文。", At: 100},
	}); err != nil {
		t.Fatal(err)
	}

	var apiCalls atomic.Int32
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		apiCalls.Add(1)
		return trResult{Text: "online:" + a.trTarget(), Service: "在线服务"}, nil
	})

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	rawSel := "The dominant sequence transduction models are based on\ncomplex recurrent or convolu-\ntional neural networks for each language pair."
	res, err := tab.r.opts.Translate(context.Background(), rawSel, false)
	if err != nil {
		t.Fatalf("Translate failed: %v", err)
	}
	if res.Text != "来自旧版双语存储的缓存译文。" {
		t.Fatalf("got %q, want legacy bilingual store translation", res.Text)
	}
	if got := apiCalls.Load(); got != 0 {
		t.Fatalf("expected 0 online calls on legacy store hit, got %d", got)
	}

	if err := a.st.SetPref(prefTrTo, "en"); err != nil {
		t.Fatal(err)
	}
	resEn, err := tab.r.opts.Translate(context.Background(), rawSel, false)
	if err != nil {
		t.Fatalf("Translate en failed: %v", err)
	}
	if resEn.Text != "online:en" || apiCalls.Load() != 1 {
		t.Fatalf("different target language must not reuse zh-CN cache: res=%+v calls=%d", resEn, apiCalls.Load())
	}
}

func TestNormalReaderMultiParagraphSelectionReusesBilingualCache(t *testing.T) {
	a, attID, key := biRealTabApp(t, biCacheTestLines)
	u1 := bilingual.NewUnit(bilingual.UnitText, "The dominant sequence transduction models are based on complex recurrent or convolutional neural networks for each language pair.")
	u2 := bilingual.NewUnit(bilingual.UnitText, "We propose a new simple network architecture based solely on attention mechanisms across the whole training process.")
	if err := a.biStore().Save(key, "zh-CN", "libro1.pdf", map[string]bilingual.Entry{
		u1.Key: {Text: "第一段缓存译文。", At: 100},
		u2.Key: {Text: "第二段缓存译文。", At: 101},
	}); err != nil {
		t.Fatal(err)
	}

	var apiCalls atomic.Int32
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		apiCalls.Add(1)
		return trResult{Text: "在线翻译", Service: "在线服务"}, nil
	})

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	multiSel := "The dominant sequence transduction models are based on\ncomplex recurrent or convolu-\ntional neural networks for each language pair.\nWe propose a new simple network architecture based solely\non attention mechanisms across the whole training process."
	res, err := tab.r.opts.Translate(context.Background(), multiSel, false)
	if err != nil {
		t.Fatalf("multi-paragraph Translate failed: %v", err)
	}
	want := "第一段缓存译文。\n\n第二段缓存译文。"
	if res.Text != want {
		t.Fatalf("multi-paragraph = %q, want %q", res.Text, want)
	}
	if got := apiCalls.Load(); got != 0 {
		t.Fatalf("expected 0 online calls, got %d", got)
	}
}

func TestNormalReaderTranslationFeedsBackIntoBilingualMode(t *testing.T) {
	a, attID, _ := biRealTabApp(t, biCacheTestLines)
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		return trResult{Text: "正常阅读先翻好的第二段。", Detected: "en", Service: "在线服务"}, nil
	})

	var biCalledForSecond atomic.Int32
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		if strings.HasPrefix(u.Text, "We propose") {
			biCalledForSecond.Add(1)
			return "双语模型重复翻译", nil
		}
		return "双语：" + strings.Fields(u.Text)[0], nil
	}
	t.Cleanup(func() { biTranslateHook = nil })

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	para2 := "We propose a new simple network architecture based solely\non attention mechanisms across the whole training process."
	res, err := tab.r.opts.Translate(context.Background(), para2, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "正常阅读先翻好的第二段。" {
		t.Fatalf("got %q", res.Text)
	}

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual reused normal translation", func() bool {
		return tt.HasText("正常阅读先翻好的第二段。") && tt.HasText("双语：The")
	})
	if got := biCalledForSecond.Load(); got != 0 {
		t.Fatalf("bilingual mode re-translated already cached paragraph %d times", got)
	}
}

func TestClearingBilingualCacheAlsoClearsSharedTranslateCache(t *testing.T) {
	a, attID, _ := biRealTabApp(t, biCacheTestLines)
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		if strings.HasPrefix(u.Text, "We propose") {
			return "清空前的缓存译文。", nil
		}
		return "译文", nil
	}
	t.Cleanup(func() { biTranslateHook = nil })

	var apiCalls atomic.Int32
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		apiCalls.Add(1)
		return trResult{Text: "清空后重新翻的译文。", Service: "在线服务"}, nil
	})

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "cached", func() bool { return tt.HasText("清空前的缓存译文。") })
	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)

	para2 := "We propose a new simple network architecture based solely\non attention mechanisms across the whole training process."
	res1, err := tab.r.opts.Translate(context.Background(), para2, false)
	if err != nil || res1.Text != "清空前的缓存译文。" || apiCalls.Load() != 0 {
		t.Fatalf("before clear: res=%+v err=%v calls=%d", res1, err, apiCalls.Load())
	}

	a.set.pane = paneBilingual
	a.biSig().clearConfirm.Set(true)
	stt := newV1Tester(t, a.settingsView, 920, 2400)
	stt.Frame()
	if err := stt.Click("确认清空"); err != nil {
		t.Fatalf("clear confirm click: %v", err)
	}
	stt.Frame()

	res2, err := tab.r.opts.Translate(context.Background(), para2, false)
	if err != nil {
		t.Fatal(err)
	}
	if res2.Text != "清空后重新翻的译文。" || apiCalls.Load() != 1 {
		t.Fatalf("after clear should miss cache: res=%+v calls=%d", res2, apiCalls.Load())
	}
}
