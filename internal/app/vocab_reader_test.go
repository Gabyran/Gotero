package app

import (
	"context"
	"gotero/internal/reader"
	"gotero/internal/vocab"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func TestPDFAddWordFromSelectionBar(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器划词加生词")
	a := testApp(t)
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.App = a
	dragSelectFirstLine(t, tt, r)
	want := r.sel.Text
	if err := tt.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("加入生词本"); err != nil {
		t.Fatalf("生词按钮：%v", err)
	}
	settle(tt, 2)
	if r.status != "已加入生词本" {
		t.Fatalf("状态 %q", r.status)
	}
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if err != nil || len(list) != 1 {
		t.Fatalf("生词 %+v %v", list, err)
	}
	e := list[0]
	if e.Term != strings.TrimSpace(want) {
		t.Fatalf("记下的词 %q，选中了 %q", e.Term, want)
	}
	if e.Context == "" {
		t.Fatal("没记上下文句子")
	}
	if e.Pos != "page:0" || e.PosLabel != "1" {
		t.Fatalf("位置 %q %q", e.Pos, e.PosLabel)
	}
	if e.Mastery != vocab.MasteryNew || e.Step != -1 || e.Due == "" {
		t.Fatalf("新词状态 %+v", e)
	}
}

func TestPDFCardAddWordKeepsTranslation(t *testing.T) {
	needsWP(t, "WP-3b", "原版阅读器翻译卡片加生词")
	a := testApp(t)
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.App = a
	r.opts.Translate = trFake()
	dragSelectFirstLine(t, tt, r)
	text := r.sel.Text
	if err := tt.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	trWaitText(t, tt, "译文："+text)
	if err := tt.Click("加入生词本"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	list, _ := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if len(list) != 1 {
		t.Fatalf("生词 %+v", list)
	}
	if list[0].Translation != "译文："+text {
		t.Fatalf("卡片上的译文没带上：%q", list[0].Translation)
	}
	if err := tt.Click("加入生词本"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !strings.Contains(r.status, "已经在生词本里") {
		t.Fatalf("重复加入应该提示，状态 %q", r.status)
	}
	if list, _ := a.st.VocabList(store.VocabFilter{Mastery: -1}); len(list) != 1 {
		t.Fatalf("重复加入后 %d 条", len(list))
	}
}

func flowVocabReader(t *testing.T, body string, a *App) (*flowReader, *ui.Tester) {
	t.Helper()
	data := buildFlowEPUB(t, []flowTestChapter{{title: "El realismo", body: body}})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.App = a
		o.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
			return trResult{Text: "我们在课上讲魔幻现实主义。", Detected: "es", Service: "假服务"}, nil
		}
	})
	ft := newV1Tester(t, fr.view, 1000, 760)
	flowSettle(ft, 10)
	return fr, ft
}

func TestFlowAddWordAndTermHighlight(t *testing.T) {
	a := termTestApp(t)
	fr, ft := flowVocabReader(t, "<p>Hablábamos del realismo mágico en clase.</p>", a)
	selectAllOfRow(ft, fr, 2)
	flowSettle(ft, 3)
	if err := ft.Click("翻译"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ft.Frame()
		if st, ok := fr.tr.snap(); ok && !st.Loading && st.Dst != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ft.HasText("realismo mágico → 魔幻现实主义") {
		t.Fatalf("卡片上没有术语提示：%v", ft.Texts())
	}
	if err := ft.Click("加入生词本"); err != nil {
		t.Fatal(err)
	}
	flowSettle(ft, 2)
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if err != nil || len(list) != 1 {
		t.Fatalf("生词 %+v %v", list, err)
	}
	e := list[0]
	if !strings.Contains(e.Term, "realismo mágico") {
		t.Fatalf("记下的词 %q", e.Term)
	}
	if !strings.Contains(e.Context, "Hablábamos") {
		t.Fatalf("上下文 %q", e.Context)
	}
	if e.Pos != "chapter:0" {
		t.Fatalf("位置 %q", e.Pos)
	}
	if e.Translation != "我们在课上讲魔幻现实主义。" {
		t.Fatalf("译文 %q", e.Translation)
	}
}

func TestFlowVocabEntryUsesParagraphSentence(t *testing.T) {
	a := testApp(t)
	fr, ft := flowVocabReader(t, "<p>Primera frase. Hablábamos del realismo mágico en clase.</p>", a)
	flowSettle(ft, 6)
	blocks := fr.blocks()
	if len(blocks) < 2 {
		t.Fatalf("段落 %d 个", len(blocks))
	}
	para := blockText(blocks[1])
	rs := []rune(para)
	start := strings.Index(para, "Hablábamos")
	start = len([]rune(para[:start]))
	end := start + len([]rune("Hablábamos del realismo mágico"))
	if start < 0 || end > len(rs) {
		t.Fatalf("找不到要选的句子 %q", para)
	}
	fr.selRanges = map[flowParaKey][2]int{{Block: 1}: {start, end}}
	v, ok := fr.vocabEntry()
	if !ok {
		t.Fatal("没拿到生词内容")
	}
	if !strings.Contains(v.Context, "Hablábamos") || strings.Contains(v.Context, "Primera frase") {
		t.Fatalf("上下文 %q", v.Context)
	}
	if v.PosLabel == "" {
		t.Fatal("没有位置说明")
	}
}
