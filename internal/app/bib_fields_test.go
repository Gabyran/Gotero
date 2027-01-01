package app

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/translate/native"
)

var bibFieldLine = regexp.MustCompile(`(?m)^\s+([a-z]+) = `)

func bibFieldsApp(t *testing.T) (*App, []int64) {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	people := []connector.Creator{
		{CreatorType: "author", FirstName: "Kaiming", LastName: "He"},
		{CreatorType: "editor", FirstName: "Given", LastName: "Family"},
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "conferencePaper", Title: "Residual", Creators: people, Extra: map[string]any{
			"citationKey": "he2016", "proceedingsTitle": "Computer Vision", "date": "2016-06-27", "pages": "770-778",
			"eventPlace": "Las Vegas", "publisher": "IEEE", "DOI": "10.1109/cvpr", "volume": "4",
		}},
		{ItemType: "journalArticle", Title: "Deep learning", Creators: people, Extra: map[string]any{
			"citationKey": "lecun2015", "publicationTitle": "Nature", "date": "2015-05-28", "volume": "521", "issue": "7553",
			"pages": "436-444", "DOI": "10.1038/nature14539", "ISSN": "1476-4687",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.st.SetPref("export.translator", "9cb70025-a888-4a29-a210-93ec52da40d4")
	return a, []int64{savedItemID(t, a, saved[0].Key), savedItemID(t, a, saved[1].Key)}
}

func exportedFields(t *testing.T, out, key string) []string {
	t.Helper()
	start := strings.Index(out, "{"+key+",")
	if start < 0 {
		t.Fatalf("%s is not in the export:\n%s", key, out)
	}
	entry := out[start:]
	if end := strings.Index(entry, "\n}"); end >= 0 {
		entry = entry[:end]
	}
	var names []string
	for _, match := range bibFieldLine.FindAllStringSubmatch(entry, -1) {
		names = append(names, match[1])
	}
	slices.Sort(names)
	return names
}

func wantExportedFields(t *testing.T, out, key string, want ...string) {
	t.Helper()
	if got := exportedFields(t, out, key); !slices.Equal(got, want) {
		t.Errorf("%s fields = %v, want %v", key, got, want)
	}
}

func clickAll(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
}

func pickByType(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := clickPopUp(tt, "导出字段"); err != nil {
		t.Fatal(err)
	}
	clickAll(t, tt, "按类型自定义")
}

func TestExportFollowsTheFieldsChosenForEachType(t *testing.T) {
	a, ids := bibFieldsApp(t)
	a.exportScope(ids, "refs", 0, false)
	dialog := newV1Tester(t, a.exportView, 480, 900)
	dialog.SetScale(2)
	dialog.Frame()
	if dialog.HasText("编辑…") {
		t.Fatalf("nothing to edit until fields follow the type: %v", dialog.Texts())
	}
	pickByType(t, dialog)
	if !dialog.HasText("期刊文章 7 个，会议论文 6 个") || !dialog.HasText("编辑…") {
		t.Fatalf("the row does not sum up the choice: %v", dialog.Texts())
	}
	saveTestShot(t, dialog, "bib-fields-export.png")
	out := omitFieldsExport(t, a, ids)
	wantExportedFields(t, out, "he2016", "address", "author", "booktitle", "pages", "title", "year")
	wantExportedFields(t, out, "lecun2015", "author", "journal", "number", "pages", "title", "volume", "year")

	clickAll(t, dialog, "编辑…")
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.SetScale(2)
	window.Frame()
	clickAll(t, window, "会议论文", "DOI", "页码")
	saveTestShot(t, window, "bib-fields-window.png")
	wantExportedFields(t, omitFieldsExport(t, a, ids), "he2016", "address", "author", "booktitle", "pages", "title", "year")
	clickAll(t, window, "完成")
	dialog.Frame()
	out = omitFieldsExport(t, a, ids)
	wantExportedFields(t, out, "he2016", "address", "author", "booktitle", "doi", "title", "year")
	wantExportedFields(t, out, "lecun2015", "author", "journal", "number", "pages", "title", "volume", "year")

	d := a.imp.exp
	a.saveExportSettings(d.displayOptions(d.format()))
	a.exportScope(ids, "refs", 0, false)
	dialog.Frame()
	if !dialog.HasText("按类型自定义") {
		t.Fatalf("the choice was not remembered: %v", dialog.Texts())
	}
	wantExportedFields(t, omitFieldsExport(t, a, ids), "he2016", "address", "author", "booktitle", "doi", "title", "year")
}

func TestBibFieldsWindowPreviewsTheEntryItWillWrite(t *testing.T) {
	a, _ := bibFieldsApp(t)
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.SetScale(2)
	window.Frame()
	for _, want := range []string{".bib 字段", "期刊文章", "会议论文", "图书", "图书章节", "学位论文", "报告", "其他类型", "必填", "预览"} {
		if !window.HasText(want) {
			t.Errorf("missing %q: %v", want, window.Texts())
		}
	}
	preview := func() string { return strings.Join(window.Texts(), "\n") }
	if !strings.Contains(preview(), "@article{") || strings.Contains(preview(), "doi = {") {
		t.Fatalf("the window opens on journal articles without a DOI:\n%s", preview())
	}
	clickAll(t, window, "DOI")
	if !strings.Contains(preview(), "doi = {10.1038/nature14539}") {
		t.Fatalf("the preview did not follow the DOI box:\n%s", preview())
	}
	clickAll(t, window, "会议论文")
	if !strings.Contains(preview(), "@inproceedings{") || !strings.Contains(preview(), "address = {") || strings.Contains(preview(), "doi = {") {
		t.Fatalf("conference preview:\n%s", preview())
	}
	if info, ok := window.AccessByRole(ui.RoleCheckBox, "会议地点"); !ok || !info.Checked {
		t.Fatalf("where the conference was held should be ticked: %+v %v", info, ok)
	}
	if _, ok := window.AccessByRole(ui.RoleCheckBox, "论文集"); ok {
		t.Fatal("required fields have no box to untick")
	}
	clickAll(t, window, "恢复默认", "期刊文章")
	if strings.Contains(preview(), "doi = {") {
		t.Fatalf("restoring did not untick the DOI:\n%s", preview())
	}
}

func TestBibFieldsWindowCancelKeepsTheOldChoice(t *testing.T) {
	a, ids := bibFieldsApp(t)
	a.saveExportSettings(map[string]any{"omitFields": "by-type"})
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.Frame()
	clickAll(t, window, "DOI", "取消")
	a.exportScope(ids, "refs", 0, false)
	wantExportedFields(t, omitFieldsExport(t, a, ids), "lecun2015", "author", "journal", "number", "pages", "title", "volume", "year")
}

func TestTypesWithEveryFieldTickedSayAll(t *testing.T) {
	a, ids := bibFieldsApp(t)
	a.saveExportSettings(map[string]any{"omitFields": "by-type"})
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.Frame()
	count := func(text string) int {
		n := 0
		for _, have := range window.Texts() {
			if have == text {
				n++
			}
		}
		return n
	}
	if got := count("全部"); got != 5 {
		t.Fatalf("%d types keep everything, want 5: %v", got, window.Texts())
	}
	clickAll(t, window, "会议论文", "编者", "卷", "编号", "丛书", "月份", "出版社", "DOI", "ISBN", "网址", "摘要", "关键词", "语言", "其余字段")
	if got := count("全部"); got != 6 {
		t.Fatalf("a type with every box ticked should say so: %v", window.Texts())
	}
	clickAll(t, window, "完成")
	a.exportScope(ids, "refs", 0, false)
	wantExportedFields(t, omitFieldsExport(t, a, ids), "he2016", "address", "author", "booktitle", "doi", "editor", "month", "pages", "publisher", "title", "volume", "year")
}

func TestAutobibDialogCanFollowTheFieldsOfEachType(t *testing.T) {
	a, _ := bibFieldsApp(t)
	keep := autobibState.targets
	t.Cleanup(func() { autobibState.targets = keep })
	autobibState.targets = nil
	d := a.newAutobibDialog(0)
	tt := newV1Tester(t, func() { a.useTheme(); d.view() }, autobibDialogWidth, autobibDialogHeight)
	tt.SetScale(2)
	tt.Frame()
	d.path.Set(filepath.Join(t.TempDir(), "auto.bib"))
	pickByType(t, tt)
	if !tt.HasText("编辑…") {
		t.Fatalf("no way to edit the fields: %v", tt.Texts())
	}
	saveTestShot(t, tt, "bib-fields-autobib.png")
	clickAll(t, tt, "添加")
	a.settle()
	list, err := autobib.Load(a.st)
	if err != nil || len(list) != 1 {
		t.Fatalf("saved target: %+v %v", list, err)
	}
	out, _, err := autobib.Build(context.Background(), a.st, list[0])
	if err != nil {
		t.Fatal(err)
	}
	wantExportedFields(t, string(out), "he2016", "address", "author", "booktitle", "pages", "title", "year")
}

func TestBibFieldsWindowInEnglish(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	a, _ := bibFieldsApp(t)
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.SetScale(2)
	window.Frame()
	clickAll(t, window, "Conference Paper")
	for _, text := range window.Texts() {
		if regexp.MustCompile(`\p{Han}`).MatchString(text) {
			t.Errorf("untranslated: %q", text)
		}
	}
	for _, want := range []string{"Required", "Author", "Proceedings", "Conference place", "Editor", "Series", "Month", "Restore Defaults"} {
		if !window.HasText(want) {
			t.Errorf("missing %q: %v", want, window.Texts())
		}
	}
	saveTestShot(t, window, "bib-fields-window-en.png")
}

func TestUntickingOneFieldKeepsTheUnlistedOnes(t *testing.T) {
	a, ids := bibFieldsApp(t)
	people := []connector.Creator{{CreatorType: "author", FirstName: "Mei", LastName: "Lin"}}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "book", Title: "Graphs", Creators: people, Extra: map[string]any{
			"citationKey": "lin2009", "publisher": "Springer", "date": "2009", "DOI": "10.1000/b", "ISBN": "978-0-387-84857-0",
			"shortTitle": "G", "extra": "a remark",
		}},
		{ItemType: "journalArticle", Title: "Paths", Creators: people, Extra: map[string]any{
			"citationKey": "lin2010", "publicationTitle": "Nature", "date": "2010", "volume": "4", "extra": "a remark",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ids = []int64{savedItemID(t, a, saved[0].Key), savedItemID(t, a, saved[1].Key)}
	a.saveExportSettings(map[string]any{"omitFields": "by-type"})
	edit := func(labels ...string) string {
		t.Helper()
		a.openBibFields()
		window := newV1Tester(t, a.bibFieldsView, 760, 600)
		window.Frame()
		clickAll(t, window, labels...)
		clickAll(t, window, "完成")
		a.exportScope(ids, "refs", 0, false)
		return omitFieldsExport(t, a, ids)
	}
	out := edit("图书", "DOI")
	wantExportedFields(t, out, "lin2009", "author", "isbn", "note", "publisher", "shorttitle", "title", "year")
	wantExportedFields(t, out, "lin2010", "author", "journal", "title", "volume", "year")
	out = edit("其余字段", "图书", "其余字段")
	wantExportedFields(t, out, "lin2009", "author", "isbn", "publisher", "title", "year")
	wantExportedFields(t, out, "lin2010", "author", "journal", "note", "title", "volume", "year")
}

func TestEveryFieldBoxShowsInThePreview(t *testing.T) {
	a, _ := bibFieldsApp(t)
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 900)
	window.Frame()
	preview := func() string {
		for _, text := range window.Texts() {
			if strings.HasPrefix(text, "@") {
				return text
			}
		}
		t.Fatalf("no preview: %v", window.Texts())
		return ""
	}
	for _, kind := range []string{"期刊文章", "会议论文", "图书", "图书章节", "学位论文", "报告", "其他类型"} {
		clickAll(t, window, kind)
		boxes := 0
		for _, info := range window.AccessAll() {
			if info.Role != ui.RoleCheckBox {
				continue
			}
			boxes++
			before := preview()
			clickAll(t, window, info.Name)
			if preview() == before {
				t.Errorf("%s: ticking %s changes nothing in the preview:\n%s", kind, info.Name, before)
			}
		}
		if boxes < 9 {
			t.Errorf("%s has %d boxes", kind, boxes)
		}
	}
}

func TestSummaryCountsOnlyFieldsItKnows(t *testing.T) {
	a, ids := bibFieldsApp(t)
	a.saveExportSettings(map[string]any{"omitFields": "by-type"})
	a.st.SetPref("export.bibFieldsByType", `{"journalArticle":["volume","made-up"],"conferencePaper":["address","address"]}`)
	a.exportScope(ids, "refs", 0, false)
	dialog := newV1Tester(t, a.exportView, 480, 900)
	dialog.Frame()
	if !dialog.HasText("期刊文章 5 个，会议论文 5 个") {
		t.Fatalf("summary counts fields no window lists: %v", dialog.Texts())
	}
}

func TestRequiredFieldsStayInsideTheirCard(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	a, _ := bibFieldsApp(t)
	a.openBibFields()
	window := newV1Tester(t, a.bibFieldsView, 760, 600)
	window.SetScale(2)
	window.Frame()
	clickAll(t, window, "Book Section")
	for _, label := range []string{"Author", "Title", "Book title", "Publisher", "Year"} {
		at, ok := window.Find(label)
		if !ok {
			t.Fatalf("no %q: %v", label, window.Texts())
		}
		if right := at.X + at.W; right > 700 {
			t.Errorf("%s ends at %v, past the card", label, right)
		}
	}
	saveTestShot(t, window, "bib-fields-window-en-section.png")
}

func TestAutobibTaskOpensTheFieldsItFollows(t *testing.T) {
	a, _ := bibFieldsApp(t)
	keep, loaded := autobibState.targets, autobibState.loaded
	t.Cleanup(func() { autobibState.targets, autobibState.loaded = keep, loaded })
	autobibState.loaded = true
	show := func(omit string) *ui.Tester {
		autobibState.targets = []autobib.Target{{ID: "one", Path: "/tmp/papers.bib", Format: autobib.FormatBibTeX, ScopeName: "我的文库", Omit: omit}}
		tt := newV1Tester(t, func() { a.useTheme(); a.autobibSettings() }, 760, 420)
		tt.SetScale(2)
		tt.Frame()
		return tt
	}
	if tt := show("doi"); tt.HasText("字段…") {
		t.Fatalf("this task has its own fields: %v", tt.Texts())
	}
	tt := show("by-type")
	saveTestShot(t, tt, "bib-fields-autobib-task.png")
	clickAll(t, tt, "字段…")
	if a.imp.fields == nil {
		t.Fatal("the task did not open the .bib fields")
	}
}
