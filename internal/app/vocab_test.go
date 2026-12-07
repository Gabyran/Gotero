package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/vocab"
)

func vocabTestApp(t *testing.T) (*App, int64) {
	t.Helper()
	a := testApp(t)
	item := a.vocabItemForAttachment("ATTAAAAA", 1)
	if item == 0 {
		t.Fatal("找不到测速用的条目")
	}
	now := time.Now()
	for _, e := range []vocab.Entry{
		{Term: "hablábamos", Context: "Hablábamos del mar.", Translation: "我们当时在说海", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:2", PosLabel: "第 3 页", Added: vocab.Stamp(now), Due: vocab.Today(now), Step: -1},
		{Term: "realismo mágico", Context: "El realismo mágico.", Translation: "魔幻现实主义", Item: item, AttachmentKey: "ATTAAAAA", Pos: "page:5", PosLabel: "第 6 页", Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 1},
	} {
		if _, err := a.st.AddVocab(e); err != nil {
			t.Fatal(err)
		}
	}
	a.vocabReload()
	return a, item
}

func TestVocabPaneListsAndSearches(t *testing.T) {
	a, _ := vocabTestApp(t)
	tt := newV1Tester(t, a.vocabView, 980, 680)
	tt.Frame()
	for _, want := range []string{"生词本", "hablábamos", "realismo mágico", "我们当时在说海", "魔幻现实主义", "第 3 页"} {
		if !tt.HasText(want) {
			t.Fatalf("缺少 %q：%v", want, tt.Texts())
		}
	}
	if err := tt.Click("搜索生词"); err != nil {
		t.Fatal(err)
	}
	tt.Type("realismo")
	tt.Frame()
	if !tt.HasText("realismo mágico") || tt.HasText("hablábamos") {
		t.Fatalf("搜索没生效：%v", tt.Texts())
	}
	if a.vocabSig().query.Peek() != "realismo" {
		t.Fatalf("搜索词 %q", a.vocabSig().query.Peek())
	}
}

func TestVocabEditTranslation(t *testing.T) {
	a, _ := vocabTestApp(t)
	tt := newV1Tester(t, a.vocabView, 980, 680)
	tt.Frame()
	if err := tt.Click("编辑「hablábamos」的译文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.vocabSig().editing.Peek() {
		t.Fatal("编辑框没打开")
	}
	if err := tt.Click("译文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("我们那时在讲海")
	tt.Frame()
	if err := tt.Click("保存译文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vocabSig().editing.Peek() {
		t.Fatal("编辑框没关")
	}
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1, Query: "hablábamos"})
	if err != nil || len(list) != 1 {
		t.Fatalf("读取 %+v %v", list, err)
	}
	if list[0].Translation != "我们那时在讲海" {
		t.Fatalf("译文 %q", list[0].Translation)
	}
	if !tt.HasText("我们那时在讲海") {
		t.Fatalf("列表没刷新：%v", tt.Texts())
	}
}

func TestVocabBatchMasteryAndDelete(t *testing.T) {
	a, _ := vocabTestApp(t)
	tt := newV1Tester(t, a.vocabView, 980, 680)
	tt.Frame()
	if err := tt.Click("选「hablábamos」"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ids := a.vocabPickedIDs(); len(ids) != 1 {
		t.Fatalf("单条勾选 %v", ids)
	}
	if err := tt.Click("全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.vocabPickedIDs()) != 2 {
		t.Fatalf("选中 %d 条", len(a.vocabPickedIDs()))
	}
	if err := tt.Click("设为已掌握"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	list, _ := a.st.VocabList(store.VocabFilter{Mastery: vocab.MasteryKnown})
	if len(list) != 2 {
		t.Fatalf("批量改掌握程度后 %+v", list)
	}
	if err := tt.Click("删除「realismo mágico」"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.vocabSig().delAsk.Peek() {
		t.Fatal("删除确认没弹出来")
	}
	if err := tt.Click("删掉"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	all, _ := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if len(all) != 1 || all[0].Term != "hablábamos" {
		t.Fatalf("删除后 %+v", all)
	}
}

func TestVocabFilterByItemAndMastery(t *testing.T) {
	a, item := vocabTestApp(t)
	if _, err := a.st.AddVocab(vocab.Entry{Term: "otro", Item: item + 5, AttachmentKey: "OTHER001", Due: vocab.Today(time.Now())}); err != nil {
		t.Fatal(err)
	}
	a.vocabReload()
	names := a.vocabItemNames()
	if len(names) < 2 {
		t.Fatalf("条目下拉 %v", names)
	}
	g := a.vocabSig()
	g.itemChoice.Set("")
	for i, name := range names {
		if i < len(a.vocab.itemIDs) && a.vocab.itemIDs[i] == item {
			g.itemChoice.Set(name)
			break
		}
	}
	if g.itemChoice.Peek() == "" {
		t.Fatalf("条目下拉里没有这本书 %v", names)
	}
	a.vocabReload()
	if len(a.vocab.entries) != 2 {
		t.Fatalf("按条目筛出来 %d 条", len(a.vocab.entries))
	}
	g.masteryChoice.Set("学习中")
	a.vocabReload()
	if len(a.vocab.entries) != 1 || a.vocab.entries[0].Term != "realismo mágico" {
		t.Fatalf("按掌握程度筛出来 %+v", a.vocab.entries)
	}
}

func TestVocabReviewFlow(t *testing.T) {
	a, _ := vocabTestApp(t)
	a.vocabSig().tab.Set(1)
	a.vocabStartReview()
	if len(a.vocab.review) != 2 {
		t.Fatalf("复习队列 %d 条", len(a.vocab.review))
	}
	tt := newV1Tester(t, a.vocabView, 980, 680)
	tt.Frame()
	first := a.vocab.review[0]
	if !tt.HasText(first.Term) {
		t.Fatalf("卡片上没有 %q：%v", first.Term, tt.Texts())
	}
	if tt.HasText(first.Translation) {
		t.Fatalf("没点显示答案就露出了译文：%v", tt.Texts())
	}
	if err := tt.Click("显示答案"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(first.Translation) {
		t.Fatalf("答案没出来：%v", tt.Texts())
	}
	if err := tt.Click("认识"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	e, err := a.st.VocabGet(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.Step != 0 || e.Mastery != vocab.MasteryLearning {
		t.Fatalf("复习后 %+v", e)
	}
	if vocab.Due(e, time.Now()) {
		t.Fatalf("认识以后不该还是今天到期：%s", e.Due)
	}
	if a.vocabSig().reviewI.Peek() != 1 {
		t.Fatalf("复习进度 %d", a.vocabSig().reviewI.Peek())
	}
	if err := tt.Click("显示答案"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("不认识"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("这一轮复习完了") {
		t.Fatalf("结束提示没出来：%v", tt.Texts())
	}
}

func TestVocabAddFromReader(t *testing.T) {
	a := testApp(t)
	item := a.vocabItemForAttachment("ATTAAAAA", 1)
	err := a.vocabAddFromReader(vocabAdd{
		Term: "hablábamos", Context: "Hablábamos del mar.", Translation: "我们当时在说海",
		Key: "ATTAAAAA", Pos: "page:2", PosLabel: "第 3 页", LibraryID: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, _ := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if len(list) != 1 {
		t.Fatalf("生词 %d 条", len(list))
	}
	if list[0].Item != item || list[0].ItemTitle == "" {
		t.Fatalf("条目没对上 %+v", list[0])
	}
	if list[0].Mastery != vocab.MasteryNew || list[0].Step != -1 {
		t.Fatalf("新词状态 %+v", list[0])
	}
	if err := a.vocabAddFromReader(vocabAdd{Term: "HABLÁBAMOS", Key: "ATTAAAAA"}); err == nil {
		t.Fatal("同一个词应该提示已经在生词本里")
	}
}

func TestVocabJumpParsing(t *testing.T) {
	if vocabPosPage("page:7") != 7 || vocabPosPage("chapter:3") != -1 {
		t.Fatal("页位置解析错了")
	}
	if vocabPosChapter("chapter:3") != 3 || vocabPosChapter("page:2") != -1 {
		t.Fatal("章节位置解析错了")
	}
}

func TestVocabCSVAndTSVExport(t *testing.T) {
	a, _ := vocabTestApp(t)
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1})
	if err != nil {
		t.Fatal(err)
	}
	csvData := string(vocab.CSV(list))
	if !strings.Contains(csvData, "词,原形,上下文") || !strings.Contains(csvData, "魔幻现实主义") {
		t.Fatalf("CSV %q", csvData)
	}
	tsvData := string(vocab.TSV(list))
	lines := strings.Split(strings.TrimRight(tsvData, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("TSV 行数 %d：%q", len(lines), tsvData)
	}
	for _, line := range lines {
		if strings.Count(line, "\t") != 1 {
			t.Fatalf("TSV 每行应该两列：%q", line)
		}
	}
	if !strings.Contains(tsvData, "realismo mágico<br>El realismo mágico.") {
		t.Fatalf("TSV 正面不对：%q", tsvData)
	}
	out := filepath.Join(t.TempDir(), "x.csv")
	if err := os.WriteFile(out, []byte(csvData), 0o644); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(out); err != nil || fi.Size() == 0 {
		t.Fatalf("写文件 %v", err)
	}
}
