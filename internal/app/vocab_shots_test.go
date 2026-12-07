//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/termbase"
	"gotero/internal/vocab"
)

func vocabShotsDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func vocabShotWrite(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	tt.Frame()
	writeShot(t, tt, filepath.Join(vocabShotsDir(t), name))
}

func TestVocabScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_VOCAB_SHOTS") == "" {
		t.Skip("set GOTERO_VOCAB_SHOTS=1 to write screenshots")
	}
	a := testApp(t)
	item := a.vocabItemForAttachment("ATTAAAAA", 1)
	now := time.Now()
	seed := []vocab.Entry{
		{Term: "realismo mágico", Context: "Hablábamos del realismo mágico como si fuera una receta.", Translation: "魔幻现实主义", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:12", PosLabel: "第 13 页", Added: vocab.Stamp(now), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 2},
		{Term: "hablábamos", Lemma: "hablar", Context: "Hablábamos del mar hasta que se hizo de noche.", Translation: "我们当时在说海", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:3", PosLabel: "第 4 页", Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryNew, Step: -1},
		{Term: "El Dorado", Context: "Buscaban El Dorado en cada mapa viejo.", Translation: "黄金国", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:21", PosLabel: "第 22 页", Added: vocab.Stamp(now.Add(-2 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryKnown, Step: 4},
		{Term: "el coronel", Context: "El coronel esperaba la carta cada viernes.", Translation: "上校", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:7", PosLabel: "第 8 页", Added: vocab.Stamp(now.Add(-3 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 0},
		{Term: "la lluvia", Context: "La lluvia duró cuarenta años y once días.", Translation: "雨", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:1", PosLabel: "第 2 页", Added: vocab.Stamp(now.Add(-4 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryNew, Step: -1},
	}
	for _, e := range seed {
		if _, err := a.st.AddVocab(e); err != nil {
			t.Fatal(err)
		}
	}
	a.vocabReload()
	tt := ui.NewTester(a.vocabView, 1040, 720)
	tt.Frame()
	for _, want := range []string{"生词本", "realismo mágico", "魔幻现实主义", "hablábamos", "El Dorado", "第 13 页"} {
		if !tt.HasText(want) {
			t.Fatalf("列表缺少 %q", want)
		}
	}
	vocabShotWrite(t, tt, "vocab-list.png")

	a.vocab.tab = 1
	a.vocabStartReview()
	tt.Frame()
	if _, ok := tt.Find("显示答案"); !ok {
		t.Fatalf("复习卡片没有按钮：%v", tt.Texts())
	}
	a.vocab.back = true
	vocabShotWrite(t, tt, "vocab-review.png")

	a2 := termTestApp(t)
	if _, err := a2.st.AddTerm(termbase.Term{Src: "el coronel", Dst: "上校", Pair: "es→zh", Note: "人物称呼"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a2.st.AddTerm(termbase.Term{Src: "la lluvia", Dst: "雨", Pair: "es→zh"}); err != nil {
		t.Fatal(err)
	}
	a2.reloadTerms()
	a2.set.pane = paneTerms
	st := ui.NewTester(a2.settingsView, 940, 780)
	st.Frame()
	vocabShotWrite(t, st, "vocab-termbase.png")

	data := buildFlowEPUB(t, []flowTestChapter{{title: "El realismo", body: "<p>Hablábamos del realismo mágico en clase.</p>"}})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.App = a2
		o.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
			return trResult{Text: "我们在课上讲魔幻现实主义。", Detected: "es", Service: "微软翻译"}, nil
		}
	})
	ft := ui.NewTester(fr.view, 1000, 760)
	flowSettle(ft, 10)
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
	for _, want := range []string{"加入生词本", "魔幻现实主义"} {
		if !ft.HasText(want) {
			t.Fatalf("卡片缺少 %q：%v", want, ft.Texts())
		}
	}
	vocabShotWrite(t, ft, "vocab-card.png")

	for _, name := range []string{"vocab-list.png", "vocab-review.png", "vocab-termbase.png", "vocab-card.png"} {
		p := filepath.Join(vocabShotsDir(t), name)
		fi, err := os.Stat(p)
		if err != nil || fi.Size() < 2000 {
			t.Fatalf("截图 %s 没写出来：%v %v", name, fi, err)
		}
	}
}
