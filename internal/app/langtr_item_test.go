package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSetExtraValueKeepsOtherLines(t *testing.T) {
	in := "PMID: 12345\nfoo: bar"
	got := setExtraValue(in, extraTitleTr, "雾中的拱门")
	want := "PMID: 12345\nfoo: bar\ntitleTranslation: 雾中的拱门"
	if got != want {
		t.Fatalf("extra = %q, want %q", got, want)
	}
	got = setExtraValue(got, extraAbsTr, "这是一段摘要")
	if !strings.Contains(got, "PMID: 12345") || !strings.Contains(got, "foo: bar") {
		t.Fatalf("other lines lost: %q", got)
	}
	if titleTranslation(got) != "雾中的拱门" || abstractTranslation(got) != "这是一段摘要" {
		t.Fatalf("values not readable: %q", got)
	}
}

func TestSetExtraValueReplacesInsteadOfAppending(t *testing.T) {
	in := "titleTranslation: 旧译文\nPMID: 1"
	got := setExtraValue(in, extraTitleTr, "新译文")
	if strings.Count(got, "titleTranslation:") != 1 {
		t.Fatalf("duplicate lines: %q", got)
	}
	if titleTranslation(got) != "新译文" {
		t.Fatalf("value = %q", got)
	}
	if !strings.Contains(got, "PMID: 1") {
		t.Fatalf("other line lost: %q", got)
	}
}

func TestSetExtraValueCollapsesMultilineAndRemovesEmpty(t *testing.T) {
	got := setExtraValue("", extraAbsTr, "第一行\n第二行")
	if got != "abstractTranslation: 第一行 第二行" {
		t.Fatalf("extra = %q", got)
	}
	if out := setExtraValue(got, extraAbsTr, ""); out != "" {
		t.Fatalf("removing left %q", out)
	}
}

func TestExtraValueReadsPluginFormat(t *testing.T) {
	extra := "titleTranslation: El arte de la traducción\nabstractTranslation: 摘要译文\n\nPMID: 9"
	if got := extraValue(extra, "TitleTranslation"); got != "El arte de la traducción" {
		t.Fatalf("title = %q", got)
	}
	if got := abstractTranslation(extra); got != "摘要译文" {
		t.Fatalf("abstract = %q", got)
	}
}

func TestTrMenuLabelMentionsBatch(t *testing.T) {
	a := testApp(t)
	ids := []int64{a.all[0].ID, a.all[1].ID}
	if got := a.trMenuLabel(ids, false); !strings.Contains(got, "批量") {
		t.Fatalf("label = %q", got)
	}
	if got := a.trMenuLabel(ids, true); !strings.Contains(got, "摘要") {
		t.Fatalf("label = %q", got)
	}
}

func TestTrTranslateItemWritesExtraAndSkipsSecondTime(t *testing.T) {
	a := testApp(t)
	id := a.all[0].ID
	calls := 0
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		calls++
		return trResult{Text: "译文" + text, Detected: "es", Service: "假服务"}, nil
	})
	a.trTranslateItemField(id, "title")
	a.settle()
	d, err := a.st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	if got := titleTranslation(fieldValue(d.Fields, "extra")); got != "译文"+a.all[0].Title {
		t.Fatalf("stored title translation = %q", got)
	}
	if calls != 1 {
		t.Fatalf("calls = %d", calls)
	}
	a.trTranslateItemField(id, "title")
	a.settle()
	if calls != 1 {
		t.Fatalf("second click translated again: %d calls", calls)
	}
}

func TestTrBatchSkipsItemsWithTranslation(t *testing.T) {
	a := testApp(t)
	ids := []int64{a.all[0].ID, a.all[1].ID}
	if err := a.saveItemExtra(ids[0], extraTitleTr, "已有译文"); err != nil {
		t.Fatal(err)
	}
	var got []string
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		got = append(got, text)
		return trResult{Text: "译:" + text}, nil
	})
	a.trTranslateItems(ids, false)
	a.settle()
	if len(got) != 1 {
		t.Fatalf("translated %d texts: %v", len(got), got)
	}
	d0, _ := a.st.Detail(ids[0])
	if titleTranslation(fieldValue(d0.Fields, "extra")) != "已有译文" {
		t.Fatal("existing translation was overwritten")
	}
	d1, _ := a.st.Detail(ids[1])
	if titleTranslation(fieldValue(d1.Fields, "extra")) == "" {
		t.Fatal("missing translation was not stored")
	}
}

func TestTrBatchCancelStopsEarly(t *testing.T) {
	a := testApp(t)
	ids := []int64{a.all[0].ID, a.all[1].ID, a.all[2].ID}
	calls := 0
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		calls++
		a.trCancelBatch()
		return trResult{Text: "译"}, nil
	})
	a.trTranslateItems(ids, false)
	a.settle()
	if calls != 1 {
		t.Fatalf("calls = %d, want the batch to stop after cancel", calls)
	}
	if done, total, running := a.trBatchRunning(); running {
		t.Fatalf("batch still running %d/%d", done, total)
	}
}

func TestTrBatchAbstractOnlyWhenAsked(t *testing.T) {
	a := testApp(t)
	id := a.all[0].ID
	title := a.all[0].Title
	if err := a.st.SetField(id, "abstractNote", "Resumen del libro."); err != nil {
		t.Fatal(err)
	}
	var got []string
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		got = append(got, text)
		return trResult{Text: "译:" + text}, nil
	})
	a.trTranslateItems([]int64{id}, false)
	a.settle()
	if len(got) != 1 || got[0] != title {
		t.Fatalf("title-only batch translated %v", got)
	}
	a.trTranslateItems([]int64{id}, true)
	a.settle()
	if len(got) != 2 || got[1] != "Resumen del libro." {
		t.Fatalf("batch with abstract translated %v", got)
	}
	d, _ := a.st.Detail(id)
	if abstractTranslation(fieldValue(d.Fields, "extra")) == "" {
		t.Fatal("abstract translation missing")
	}
}

func TestTrColumnShowsTitleTranslationOnlyWhenEnabled(t *testing.T) {
	a := testApp(t)
	id := a.all[0].ID
	if err := a.saveItemExtra(id, extraTitleTr, "拱门在雾中"); err != nil {
		t.Fatal(err)
	}
	col, ok := a.columnByID("titleTranslation")
	if !ok {
		t.Fatal("column not registered")
	}
	if col.Title != "标题译文" {
		t.Fatalf("column title = %q", col.Title)
	}
	if a.colOn["titleTranslation"] {
		t.Fatal("column should be hidden by default")
	}
	a.colOn["titleTranslation"] = true
	if err := a.st.SetPref(colsPref, "title,creators,date,type,titleTranslation"); err != nil {
		t.Fatal(err)
	}
	a.loadColumns()
	a.loadRowExtras(a.all)
	if got := columnTitleTranslation(a.columnExtra(id).Fields["extra"]); got != "拱门在雾中" {
		t.Fatalf("cell value = %q", got)
	}
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	if !tt.HasText("拱门在雾中") {
		t.Fatal("table did not show the title translation")
	}
}

func TestDetailPaneTranslatesTitleAndAbstract(t *testing.T) {
	a := testApp(t)
	row := a.all[0]
	if err := a.st.SetField(row.ID, "abstractNote", "Resumen del libro."); err != nil {
		t.Fatal(err)
	}
	a.trSetFunc(func(ctx context.Context, text string, next bool) (trResult, error) {
		return trResult{Text: "译文：" + text, Detected: "es", Service: "假服务"}, nil
	})
	tt := newV1Tester(t, a.mainTestView, 1240, 1400)
	tt.Frame()
	if err := tt.Click(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("翻译标题"); err != nil {
		t.Fatalf("title button: %v", err)
	}
	a.settle()
	tt.Frame()
	if !tt.HasText("译文：" + row.Title) {
		t.Fatalf("title translation not shown: %v", tt.Texts())
	}
	if err := tt.Click("翻译摘要"); err != nil {
		t.Fatalf("abstract button: %v", err)
	}
	a.settle()
	tt.Frame()
	if !tt.HasText("译文：Resumen del libro.") {
		t.Fatalf("abstract translation not shown: %v", tt.Texts())
	}
	d, err := a.st.Detail(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	extra := fieldValue(d.Fields, "extra")
	if titleTranslation(extra) == "" || abstractTranslation(extra) == "" {
		t.Fatalf("extra = %q", extra)
	}
	if strings.Count(extra, "titleTranslation:") != 1 {
		t.Fatalf("title translation duplicated: %q", extra)
	}
}

func TestDetailPaneEditsAndClearsTranslation(t *testing.T) {
	a := testApp(t)
	row := a.all[0]
	if err := a.saveItemExtra(row.ID, extraTitleTr, "旧标题译文"); err != nil {
		t.Fatal(err)
	}
	tt := newV1Tester(t, func() {
		a.mainTestView()
		a.trEditDialog()
	}, 1240, 1200)
	tt.Frame()
	if err := tt.Click(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("旧标题译文") || !tt.HasText("编辑") || !tt.HasText("清除") {
		t.Fatalf("translation line = %v", tt.Texts())
	}
	if err := tt.Click("编辑"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("编辑标题译文") {
		t.Fatalf("dialog = %v", tt.Texts())
	}
	if err := tt.Click("标题译文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("新标题译文")
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d, err := a.st.Detail(row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := titleTranslation(fieldValue(d.Fields, "extra")); got != "新标题译文" {
		t.Fatalf("saved = %q", got)
	}
	a.trClearTranslation(row.ID, extraTitleTr, "标题")
	d, _ = a.st.Detail(row.ID)
	if got := titleTranslation(fieldValue(d.Fields, "extra")); got != "" {
		t.Fatalf("cleared = %q", got)
	}
}
