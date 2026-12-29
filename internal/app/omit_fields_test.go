package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/translate/native"
	"gotero/internal/wordint"
)

func omitFieldsApp(t *testing.T) (*App, []int64, string) {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle",
		Title:    "Deep learning",
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Yann", LastName: "LeCun"}},
		Extra: map[string]any{
			"date": "2015", "publicationTitle": "Nature", "volume": "521", "pages": "436-444", "language": "en",
			"DOI": "10.1038/nature14539", "abstractNote": "Resumen", "citationKey": "lecun2015",
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	style := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	if err := a.st.SetPref("cite.style", style); err != nil {
		t.Fatal(err)
	}
	return a, []int64{savedItemID(t, a, saved[0].Key)}, style
}

func TestCreateBibHidesDOIForTheChosenStyleEverywhere(t *testing.T) {
	const withDOI = "[1] LECUN Y. Deep learning[J/OL]. Nature, 2015, 521: 436-444. DOI:10.1038/nature14539."
	const withoutDOI = "[1] LECUN Y. Deep learning[J]. Nature, 2015, 521: 436-444."
	a, ids, style := omitFieldsApp(t)
	ctx := context.Background()
	if err := a.setQuickCopyFormat(quickCopyFormat{style: style, locale: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	a.openCreateBib(ids)
	a.settle()
	tt := newV1Tester(t, a.createBibView, 720, 600)
	tt.SetScale(2)
	tt.Frame()
	if err := tt.Click("参考文献表"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	tt.Frame()
	if !tt.HasText("显示字段") || !tt.HasText(withDOI) {
		t.Fatalf("DOI should be shown by default: %v", tt.Texts())
	}
	if err := tt.Click("DOI"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	tt.Frame()
	if !tt.HasText(withoutDOI) {
		t.Fatalf("preview kept the DOI: %v", tt.Texts())
	}
	saveTestShot(t, tt, "omit-create-bib.png")

	copied, err := a.copyContent(ctx, ids, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(copied.Text) != withoutDOI {
		t.Fatalf("quick copy kept the DOI: %q", copied.Text)
	}

	word, err := (&wordRenderer{a: a}).Render(ctx, wordint.RenderRequest{
		StyleID: style, Locale: "zh-CN", Format: "text", Bibliography: true,
		Items:    []map[string]any{{"id": "1", "type": "article-journal", "language": "en", "title": "Deep learning", "DOI": "10.1038/nature14539"}},
		Clusters: []wordint.RenderCluster{{ID: "c1", Items: []wordint.RenderItem{{ID: "1"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(word.Bibliography.Entries) != 1 || strings.Contains(word.Bibliography.Entries[0].Text, "10.1038") {
		t.Fatalf("Word bibliography kept the DOI: %+v", word.Bibliography.Entries)
	}

	apa := bundledStyleID(t, a, "/apa")
	other, err := a.createBibContent(ctx, ids, apa, "en-US", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(other.Text, "10.1038/nature14539") {
		t.Fatalf("another style lost its DOI: %q", other.Text)
	}

	a.openCreateBib(ids)
	a.settle()
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleCheckBox, "DOI"); !ok || info.Checked {
		t.Fatalf("the choice was not remembered: %+v %v", info, ok)
	}
	if err := tt.Click("DOI"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	restored, err := a.copyContent(ctx, ids, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(restored.Text) != withDOI {
		t.Fatalf("turning DOI back on did not restore it: %q", restored.Text)
	}
}

func omitFieldsExport(t *testing.T, a *App, ids []int64) string {
	t.Helper()
	d := a.imp.exp
	f := d.format()
	path := filepath.Join(t.TempDir(), "refs.bib")
	if _, err := a.runExportWith(context.Background(), ids, nil, f, d.displayOptions(f), path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestExportDialogChoosesBibFields(t *testing.T) {
	a, ids, _ := omitFieldsApp(t)
	a.st.SetPref("export.translator", "9cb70025-a888-4a29-a210-93ec52da40d4")
	a.exportScope(ids, "refs", 0, false)
	tt := newV1Tester(t, a.exportView, 480, 900)
	tt.SetScale(2)
	tt.Frame()
	if !tt.HasText("导出字段") || !tt.HasText("全部字段") {
		t.Fatalf("fields row missing: %v", tt.Texts())
	}
	if out := omitFieldsExport(t, a, ids); !strings.Contains(out, "10.1038/nature14539") || !strings.Contains(out, "Resumen") {
		t.Fatalf("default export lost fields:\n%s", out)
	}
	pick := func(label string) {
		t.Helper()
		if err := clickPopUp(tt, "导出字段"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	pick("仅核心字段")
	if out := omitFieldsExport(t, a, ids); strings.Contains(out, "10.1038") || strings.Contains(out, "Resumen") || strings.Contains(out, "language") || !strings.Contains(out, "@article{lecun2015,") || !strings.Contains(out, "volume = {521}") {
		t.Fatalf("core fields export:\n%s", out)
	}
	pick("自定义")
	if err := tt.Click("摘要"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if out := omitFieldsExport(t, a, ids); strings.Contains(out, "10.1038") || !strings.Contains(out, "Resumen") {
		t.Fatalf("custom fields export:\n%s", out)
	}
	saveTestShot(t, tt, "omit-export.png")

	d := a.imp.exp
	a.saveExportSettings(d.displayOptions(d.format()))
	a.exportScope(ids, "refs", 0, false)
	tt.Frame()
	if !tt.HasText("自定义") {
		t.Fatalf("custom choice was not remembered: %v", tt.Texts())
	}
	if out := omitFieldsExport(t, a, ids); strings.Contains(out, "10.1038") || !strings.Contains(out, "Resumen") {
		t.Fatalf("remembered export:\n%s", out)
	}
	pick("全部字段")
	if out := omitFieldsExport(t, a, ids); !strings.Contains(out, "10.1038/nature14539") {
		t.Fatalf("all fields export:\n%s", out)
	}
	if err := tt.Click("RIS"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("导出字段") {
		t.Fatalf("RIS has no field choice: %v", tt.Texts())
	}
}

func TestExportSettingsRememberBibFieldsAcrossFormats(t *testing.T) {
	a, _, _ := omitFieldsApp(t)
	a.saveExportSettings(map[string]any{"omitFields": "doi"})
	a.saveExportSettings(map[string]any{"exportNotes": true})
	if got := a.exportSettings()["omitFields"]; got != "doi" {
		t.Fatalf("omitFields = %v", got)
	}
	a.saveExportSettings(map[string]any{"omitFields": ""})
	if got := a.exportSettings()["omitFields"]; got != "" {
		t.Fatalf("omitFields = %v", got)
	}
}

func TestAutobibDialogChoosesBibFields(t *testing.T) {
	a, _, _ := omitFieldsApp(t)
	keep := autobibState.targets
	t.Cleanup(func() { autobibState.targets = keep })
	autobibState.targets = nil
	d := a.newAutobibDialog(0)
	tt := newV1Tester(t, func() { a.useTheme(); d.view() }, autobibDialogWidth, autobibDialogHeight)
	tt.SetScale(2)
	tt.Frame()
	d.path.Set(filepath.Join(t.TempDir(), "auto.bib"))
	if err := clickPopUp(tt, "导出字段"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.Click("自定义"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("DOI"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	saveTestShot(t, tt, "omit-autobib.png")
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	list, err := autobib.Load(a.st)
	if err != nil || len(list) != 1 || list[0].Omit != "doi" {
		t.Fatalf("saved target: %+v %v", list, err)
	}
}

func TestFieldChoicesHaveEnglishLabels(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	for zh, en := range map[string]string{
		"显示字段": "Show", "随当前样式保存": "Saved with this style", "导出字段": "Fields",
		"全部字段": "All fields", "仅核心字段": "Core fields only", "自定义": "Custom",
	} {
		if got := tr(zh); got != en {
			t.Errorf("tr(%q) = %q, want %q", zh, got, en)
		}
	}
}
