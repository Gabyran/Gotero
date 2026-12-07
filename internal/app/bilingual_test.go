//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/bilingual"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/reader"
)

var biTestLines = []string{
	"Attention and Translation",
	"",
	"The dominant sequence transduction models are based on",
	"complex recurrent or convolutional neural networks that",
	"include an encoder and a decoder for each language pair.",
	"",
	"We propose a new simple network architecture based solely",
	"on attention mechanisms, dispensing with recurrence and",
	"convolutions entirely across the whole training process.",
	"",
	"Experiments on two machine translation tasks show these",
	"models to be superior in quality while being more parallel.",
}

var errStatus429 error = &aichat.Error{Kind: aichat.ErrStatus, Status: 429}

func biTestTab(t *testing.T, a *App) *readerTab {
	t.Helper()
	data := buildSpanishPDF(t, biTestLines)
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	tab := &readerTab{key: "BITEST01", title: "Attention.pdf"}
	r := newNativeReader(doc, nativeOptions{
		Key:          tab.key,
		Title:        tab.title,
		Store:        st,
		ViewState:    st,
		LibraryID:    1,
		LibraryType:  "user",
		ToolbarExtra: func(c *ui.Context) { a.biSegment(c, tab) },
	})
	tab.r = r
	t.Cleanup(tab.closeReader)
	return tab
}

func biFakeTranslator(t *testing.T) {
	t.Helper()
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		return "译文：" + strings.Fields(u.Text)[0], nil
	}
	t.Cleanup(func() { biTranslateHook = nil })
}

func biWait(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts = %q", what, tt.Texts())
}

func TestBilingualSegmentHidesDualWhenOff(t *testing.T) {
	a := prefsTestApp(t)
	tab := &readerTab{key: "SEG", title: "x.pdf"}
	tt := ui.NewTester(func(c *ui.Context) { a.biSegment(c, tab) }, 400, 60)
	tt.Frame()
	for _, s := range []string{"原版", "阅读", "双语"} {
		if !tt.HasText(s) {
			t.Fatalf("segment missing %q: %q", s, tt.Texts())
		}
	}
	_ = a.st.SetPref(prefBiOn, "0")
	tt.Frame()
	if tt.HasText("双语") || !tt.HasText("原版") || !tt.HasText("阅读") {
		t.Fatalf("with bilingual off the segment should only show 原版/阅读: %q", tt.Texts())
	}
}

func TestBilingualNativeToolbarShowsSegment(t *testing.T) {
	a := prefsTestApp(t)
	tab := biTestTab(t, a)
	tt := ui.NewTester(tab.r.view, 1100, 760)
	tt.Frame()
	for _, s := range []string{"原版", "阅读", "双语"} {
		if !tt.HasText(s) {
			t.Fatalf("native toolbar missing %q", s)
		}
	}
}

func TestBilingualReadingModeAndCards(t *testing.T) {
	a := prefsTestApp(t)
	biFakeTranslator(t)
	tab := biTestTab(t, a)
	d := a.biDocFor(tab)

	tt := ui.NewTester(func(c *ui.Context) {
		if tab.bi.mode == biModePDF {
			tab.r.view(c)
			return
		}
		tab.bi.view(c)
	}, 1000, 900)

	if err := tt.Click("阅读"); err != nil {
		t.Fatal(err)
	}
	biWait(t, tt, "reflowed text", func() bool { return tt.HasText("Attention and Translation") })
	if d.mode != biModeRead {
		t.Fatalf("mode = %v", d.mode)
	}
	if !tt.HasText("双语") || tt.HasText("译文：The") {
		t.Fatalf("reading mode should show the segment and no translations: %q", tt.Texts())
	}

	if err := tt.Click("双语"); err != nil {
		t.Fatal(err)
	}
	biWait(t, tt, "translated cards", func() bool {
		return tt.HasText("译文：The") && tt.HasText("译文：We") && tt.HasText("译文：Experiments")
	})
	if !tt.HasText("Attention and Translation") {
		t.Fatal("original text must stay visible in bilingual mode")
	}
	p := d.job.Progress()
	if p.Done == 0 || p.Done != p.Total {
		t.Fatalf("progress = %+v", p)
	}
	biWait(t, tt, "finished strip", func() bool { return tt.HasText("这本书已经译完，" + strconv.Itoa(p.Done) + " 段") })

	var key string
	for _, u := range d.units {
		if strings.HasPrefix(u.unit.Text, "We propose") {
			key = u.unit.Key
		}
	}
	if key == "" {
		t.Fatalf("no unit for second paragraph: %+v", d.units)
	}
	d.job.Edit(key, "我改过的译文")
	tt.Frame()
	if !tt.HasText("我改过的译文") {
		t.Fatal("edited translation not shown")
	}

	if err := tt.Click("阅读"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("我改过的译文") {
		t.Fatal("reading mode must hide translation cards")
	}

	e, st, _ := bilingual.NewJob(bilingual.Options{Store: a.biStore(), Doc: tab.key, Target: a.biTarget()},
		[]bilingual.Unit{bilingual.NewUnit(bilingual.UnitText, d.units[0].unit.Text)}).Get(d.units[0].unit.Key)
	if st != bilingual.StateDone || e.Text == "" {
		t.Fatalf("translation not cached on disk: %+v %v", e, st)
	}
	if stats := a.biStore().Stats(); stats.Docs != 1 {
		t.Fatalf("stats = %+v", stats)
	}

	if err := tt.Click("原版"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.mode != biModePDF {
		t.Fatalf("mode = %v", d.mode)
	}
}

func TestBilingualFailedCardsAndRetry(t *testing.T) {
	a := prefsTestApp(t)
	fail := true
	biTranslateHook = func(ctx context.Context, u bilingual.Unit) (string, error) {
		if fail {
			return "", errStatus429
		}
		return "好了", nil
	}
	t.Cleanup(func() { biTranslateHook = nil })
	tab := biTestTab(t, a)
	d := a.biDocFor(tab)
	tt := ui.NewTester(func(c *ui.Context) { tab.bi.view(c) }, 1000, 900)
	d.setMode(biModeDual)
	biWait(t, tt, "failed strip", func() bool {
		return d.job != nil && d.job.Progress().Failed > 0 && tt.HasText("重试 "+strconv.Itoa(d.job.Progress().Failed)+" 段")
	})
	if !tt.HasText("这段没翻成：Test 返回 429，请求发得太快了。") {
		t.Fatalf("failed card text missing: %q", tt.Texts())
	}
	fail = false
	if err := tt.Click("重试 " + strconv.Itoa(d.job.Progress().Failed) + " 段"); err != nil {
		t.Fatal(err)
	}
	biWait(t, tt, "retried cards", func() bool { p := d.job.Progress(); return p.Failed == 0 && p.Done == p.Total && tt.HasText("好了") })
}

func TestBilingualSettingsPaneOnOff(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneBilingual
	tt := ui.NewTester(a.settingsView, 920, 1400)
	tt.Frame()
	for _, s := range []string{"启用 双语对照", "怎么翻", "同时发几段", "跳过参考文献", "表格和目录整块翻", "进入阅读模式就开始翻", "怎么和原文区分", "朱砂留给你自己的批注，这里不提供", "翻译提示词", "已存的译文"} {
		if !tt.HasText(s) {
			t.Fatalf("bilingual pane missing %q: %q", s, tt.Texts())
		}
	}
	if !tt.HasText("去配置模型") {
		t.Fatal("without a model service the pane should offer setup")
	}
	if err := tt.Click("宽松"); err != nil {
		t.Fatal(err)
	}
	if a.biLineMode() != 2 {
		t.Fatalf("line mode = %d", a.biLineMode())
	}

	_ = a.st.SetPref(prefBiOn, "0")
	tt.Frame()
	if tt.HasText("怎么翻") || tt.HasText("译文样子") {
		t.Fatal("pane should hide the other cards when off")
	}
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "开启后，阅读器工具栏会多出「双语」") {
			found = true
		}
	}
	if !found {
		t.Fatalf("off note missing: %q", tt.Texts())
	}
}

func TestBilingualProgressiveLargePDFAndFrame1Virtualization(t *testing.T) {
	f, err := os.Open("../reader/testdata/big.pdf")
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	a := prefsTestApp(t)
	ms := reader.NewMemoryAnnotations()
	tab := &readerTab{key: "BIG100", title: "Big.pdf"}
	r := newNativeReader(doc, nativeOptions{
		Key:          tab.key,
		Title:        tab.title,
		Store:        ms,
		ViewState:    ms,
		LibraryID:    1,
		LibraryType:  "user",
		ToolbarExtra: func(c *ui.Context) { a.biSegment(c, tab) },
	})
	tab.r = r
	t.Cleanup(tab.closeReader)

	d := a.biDocFor(tab)
	d.syncPage = 50
	tt := ui.NewTester(func(c *ui.Context) { d.view(c) }, 1100, 800)

	start := time.Now()
	d.setMode(biModeRead)
	biWait(t, tt, "stage1 ready", func() bool {
		return d.flow != nil && len(d.flow.blocks()) > 0
	})
	firstScreen := time.Since(start)
	firstBuilt := d.flow.builtBlocks
	biWait(t, tt, "stage2 full doc", func() bool {
		return d.flow != nil && len(d.blockPage) > 0 && d.blockPage[len(d.blockPage)-1] >= 90
	})
	fullBlocks := len(d.flow.blocks())
	if d.flow.builtBlocks >= fullBlocks/3 {
		t.Fatalf("expected virtualized rendering, built %d of %d blocks", d.flow.builtBlocks, fullBlocks)
	}
	t.Logf("big.pdf (100p): first-screen=%v, frame1-built=%d, full-blocks=%d, full-built=%d", firstScreen, firstBuilt, fullBlocks, d.flow.builtBlocks)
}

