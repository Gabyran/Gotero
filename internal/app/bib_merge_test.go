package app

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/translate/native"
)

const tunedMergeBib = `@inproceedings{he2016,
  title = {Deep residual learning for image recognition},
  author = {He, Kaiming},
  booktitle = {Proceedings of the IEEE Conference on Computer Vision and Pattern Recognition},
  eventtitle = {CVPR 2016},
  venue = {Las Vegas, NV, USA},
  eventdate = {2016-06-27},
  year = {2016}
}
@inproceedings{devlin,
  title = {BERT: Pre-training of deep bidirectional transformers for language understanding},
  doi = {10.18653/v1/N19-1423},
  pages = {4171--4186},
  address = {Minneapolis, Minnesota}
}
@inproceedings{same2020,
  title = {A paper that is identical on both sides},
  year = {2020}
}
@article{fresh2024,
  title = {A brand new paper},
  note = {Read this first},
  year = {2024}
}
`

func mergeTestApp(t *testing.T) *App {
	t.Helper()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(i18n.DefaultLocale) })
	a := importTestApp(t, native.NewService(nil))
	if _, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "conferencePaper", Title: "Deep residual learning for image recognition",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Kaiming", LastName: "He"}},
			Extra:    map[string]any{"citationKey": "he2016", "proceedingsTitle": "CVPR", "date": "2016"}},
		{ItemType: "conferencePaper", Title: "BERT: Pre-training of deep bidirectional transformers for language understanding",
			Extra: map[string]any{"citationKey": "bert", "DOI": "10.18653/v1/N19-1423"}},
		{ItemType: "conferencePaper", Title: "A paper that is identical on both sides",
			Extra: map[string]any{"citationKey": "same2020", "date": "2020"}},
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

func startMerge(t *testing.T, a *App, bib string) *ui.Tester {
	t.Helper()
	a.importPaths([]string{tempImportFile(t, t.TempDir(), "refs.bib", bib)})
	settleApp(a)
	if a.imp.merge == nil {
		t.Fatalf("no merge window; status %q", a.status)
	}
	tt := newV1Tester(t, a.bibMergeView, 820, 620)
	frames(tt, 3)
	return tt
}

func libraryFields(t *testing.T, a *App) map[string]map[string]string {
	t.Helper()
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]string{}
	for _, it := range items {
		if it.Data.ParentItem != "" {
			continue
		}
		fields := map[string]string{}
		for name := range it.Data.Extra {
			fields[name] = it.Data.Field(name)
		}
		key := fields["citationKey"]
		delete(fields, "citationKey")
		out[key] = fields
	}
	return out
}

func requireLibrary(t *testing.T, a *App, want map[string]map[string]string) {
	t.Helper()
	got := libraryFields(t, a)
	for key, fields := range want {
		if !maps.Equal(got[key], fields) {
			t.Errorf("%s = %v, want %v", key, got[key], fields)
		}
	}
	if len(got) != len(want) {
		t.Errorf("library has %d items, want %d: %v", len(got), len(want), got)
	}
}

func untouchedMergeLibrary() map[string]map[string]string {
	return map[string]map[string]string{
		"he2016":   {"proceedingsTitle": "CVPR", "date": "2016"},
		"bert":     {"DOI": "10.18653/v1/N19-1423"},
		"same2020": {"date": "2020"},
	}
}

func mustClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts %v)", label, err, tt.Texts())
	}
	frames(tt, 2)
}

func requireTexts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, text := range want {
		if !testerHasExact(tt, text) {
			t.Errorf("missing %q in %v", text, tt.Texts())
		}
	}
}

func TestImportBibWithKnownItemsAsksBeforeWriting(t *testing.T) {
	a := mergeTestApp(t)
	tt := startMerge(t, a, tunedMergeBib)
	requireTexts(t, tt, "合并 refs.bib", "2 个条目有更新 · 1 个新条目 · 1 个无变化",
		"引用键匹配", "DOI 匹配", "CVPR", "CVPR 2016", "Las Vegas, NV, USA", "event-date: 2016-06-27",
		"会议论文集标题", "会议名称", "会议地点", "其他", "页码", "地点", "合并并导入",
		"已有引用键保持不变，合并后可撤销")
	saveTestShot(t, tt, "bib-merge-review.png")
	requireLibrary(t, a, untouchedMergeLibrary())

	mustClick(t, tt, "取消")
	settleApp(a)
	if a.imp.merge != nil {
		t.Error("merge still open after cancel")
	}
	requireLibrary(t, a, untouchedMergeLibrary())
}

func TestBibMergeFillsEmptyFieldsByDefaultAndUndoes(t *testing.T) {
	a := mergeTestApp(t)
	tt := startMerge(t, a, tunedMergeBib)
	mustClick(t, tt, "合并并导入")
	settleApp(a)
	frames(tt, 3)
	requireTexts(t, tt, "合并完成", "已更新 2 个条目，新增 1 个条目", "撤销合并", "完成", "Las Vegas, NV, USA")
	saveTestShot(t, tt, "bib-merge-done.png")
	requireLibrary(t, a, map[string]map[string]string{
		"he2016": {"proceedingsTitle": "CVPR", "date": "2016", "conferenceName": "CVPR 2016",
			"eventPlace": "Las Vegas, NV, USA", "extra": "event-date: 2016-06-27"},
		"bert":      {"DOI": "10.18653/v1/N19-1423", "pages": "4171–4186", "place": "Minneapolis, Minnesota"},
		"same2020":  {"date": "2020"},
		"fresh2024": {"date": "2024"},
	})
	if collectionIDByName(t, a, "refs") == 0 {
		t.Error("new items were not filed under refs")
	}

	mustClick(t, tt, "撤销合并")
	settleApp(a)
	frames(tt, 3)
	requireTexts(t, tt, "已撤销合并", "文库已恢复到合并前；1 个新条目已移到回收站")
	requireLibrary(t, a, untouchedMergeLibrary())
	if collectionIDByName(t, a, "refs") != 0 {
		t.Error("the refs collection survived the undo")
	}
}

func TestBibMergeChoices(t *testing.T) {
	a := mergeTestApp(t)
	tt := startMerge(t, a, tunedMergeBib)
	mustClick(t, tt, "全部采用 .bib")
	mustClick(t, tt, "会议名称")
	mustClick(t, tt, "合并并导入")
	settleApp(a)
	got := libraryFields(t, a)["he2016"]
	want := map[string]string{"proceedingsTitle": "Proceedings of the IEEE Conference on Computer Vision and Pattern Recognition",
		"date": "2016", "eventPlace": "Las Vegas, NV, USA", "extra": "event-date: 2016-06-27"}
	if !maps.Equal(got, want) {
		t.Errorf("he2016 = %v, want %v", got, want)
	}
}

func TestBibMergeKeepingTheLibraryStillImportsNewItems(t *testing.T) {
	a := mergeTestApp(t)
	tt := startMerge(t, a, tunedMergeBib)
	mustClick(t, tt, "全部保留文库")
	mustClick(t, tt, "合并并导入")
	settleApp(a)
	want := untouchedMergeLibrary()
	want["fresh2024"] = map[string]string{"date": "2024"}
	requireLibrary(t, a, want)
}

func TestBibMergeUndoKeepsLaterEdits(t *testing.T) {
	a := mergeTestApp(t)
	tt := startMerge(t, a, tunedMergeBib)
	mustClick(t, tt, "合并并导入")
	settleApp(a)
	frames(tt, 3)
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Field("citationKey") == "bert" {
			id, _ := a.st.ItemIDByKey(1, it.Key)
			if err := a.st.SetField(id, "place", "Minneapolis"); err != nil {
				t.Fatal(err)
			}
		}
	}
	mustClick(t, tt, "撤销合并")
	settleApp(a)
	frames(tt, 3)
	want := untouchedMergeLibrary()
	want["bert"]["place"] = "Minneapolis"
	requireLibrary(t, a, want)
	if !tt.HasText("文库已恢复到合并前；1 个新条目已移到回收站；1 处在合并后又有修改，已保留") {
		t.Errorf("undo summary missing: %v", tt.Texts())
	}
}

func TestDroppedBibAlsoAsksBeforeWriting(t *testing.T) {
	a := mergeTestApp(t)
	path := tempImportFile(t, t.TempDir(), "dropped.bib", tunedMergeBib)
	a.dropFiles(dropTarget{lib: 1}, []string{path})
	settleApp(a)
	if a.imp.merge == nil || a.imp.merge.job.name != "dropped.bib" {
		t.Fatalf("no merge for the dropped file; status %q", a.status)
	}
	requireLibrary(t, a, untouchedMergeLibrary())
}

func TestSeveralBibFilesAreMergedOneAfterAnother(t *testing.T) {
	a := mergeTestApp(t)
	dir := t.TempDir()
	first := tempImportFile(t, dir, "first.bib", tunedMergeBib)
	second := tempImportFile(t, dir, "second.bib", tunedMergeBib)
	plain := tempImportFile(t, dir, "plain.bib", "@book{plain, title = {Nothing in common with the others}}")
	a.importPaths([]string{first, second, plain})
	settleApp(a)
	if !strings.Contains(a.status, "已导入 1 个条目") || !strings.Contains(a.status, "2 个文件中有条目已在文库") {
		t.Errorf("status %q", a.status)
	}
	if a.imp.merge.job.name != "first.bib" {
		t.Fatalf("merging %s first", a.imp.merge.job.name)
	}
	a.applyBibMerge(a.imp.merge)
	settleApp(a)
	a.closeBibMerge()
	settleApp(a)
	m := a.imp.merge
	if m == nil || m.job.name != "second.bib" {
		t.Fatal("the second file did not follow")
	}
	if m.plan.NewTop != 0 || m.plan.Same != 3 || len(m.plan.Updates) != 1 {
		t.Errorf("second plan ignores the first merge: new %d same %d updates %d", m.plan.NewTop, m.plan.Same, len(m.plan.Updates))
	}
}

func TestBibMergeWindowInEnglish(t *testing.T) {
	a := mergeTestApp(t)
	i18n.SetLocale(i18n.EnUS)
	tt := startMerge(t, a, tunedMergeBib)
	requireTexts(t, tt, "Merge refs.bib", "2 with updates · 1 new · 1 unchanged", "Matched by DOI", "Merge and Import", "Keep All in Library")
	for _, text := range tt.Texts() {
		if strings.ContainsAny(text, "条目合并文库") {
			t.Errorf("untranslated text %q", text)
		}
	}
	saveTestShot(t, tt, "bib-merge-review-en.png")
}
