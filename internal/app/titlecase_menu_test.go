package app

import (
	"context"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

func addTitleCaseTestItem(t *testing.T, a *App, itemType, title string, extra map[string]any) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: itemType,
		Title:    title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ada", LastName: "Lovelace"}},
		Extra:    extra,
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	id, err := a.st.ItemIDByKey(1, saved[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func detailFieldValue(t *testing.T, st *store.Store, id int64, field string) string {
	t.Helper()
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	return fieldText(d, field)
}

func TestTitleCaseContextMenuTransformsAndPersists(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, _ := freshApp(t)
	rawTitle := "a study of DNA and mRNA in COVID-19: the role of LLM"
	id := addTitleCaseTestItem(t, a, "journalArticle", rawTitle, map[string]any{
		"publicationTitle": "journal of LaTeX and pH",
		"shortTitle":       "DNA and mRNA on iOS",
		"DOI":              "10.1000/test-doi",
	})

	tt := newV1Tester(t, a.mainTestView, 1240, 1400)
	tt.Frame()
	if err := tt.Click(rawTitle); err != nil {
		t.Fatalf("select item: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()

	if err := tt.RightClick("编辑条目标题"); err != nil {
		t.Fatalf("right click header title: %v; texts %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("转换为标题大小写") || !tt.HasText("转换为句首大写") {
		t.Fatalf("missing title transform menu items: %v", tt.Texts())
	}
	if err := tt.Click("转换为标题大小写"); err != nil {
		t.Fatalf("click title case: %v", err)
	}
	tt.Frame()

	wantTitle := "A Study of DNA and mRNA in COVID-19: The Role of LLM"
	if got := detailFieldValue(t, a.st, id, "title"); got != wantTitle {
		t.Fatalf("stored title = %q, want %q", got, wantTitle)
	}
	st2 := reopen(t, a)
	if got := detailFieldValue(t, st2, id, "title"); got != wantTitle {
		t.Fatalf("reopened title = %q, want %q", got, wantTitle)
	}
	if !tt.HasText(wantTitle) {
		t.Fatalf("UI did not refresh to %q: %v", wantTitle, tt.Texts())
	}

	if err := tt.RightClick("编辑条目标题"); err != nil {
		t.Fatalf("right click header title second time: %v", err)
	}
	tt.Frame()
	if err := tt.Click("转换为句首大写"); err != nil {
		t.Fatalf("click sentence case: %v", err)
	}
	tt.Frame()

	wantSentence := "A study of DNA and mRNA in COVID-19: The role of LLM"
	if got := detailFieldValue(t, a.st, id, "title"); got != wantSentence {
		t.Fatalf("sentence title = %q, want %q", got, wantSentence)
	}
	if !tt.HasText(wantSentence) {
		t.Fatalf("UI did not refresh to %q: %v", wantSentence, tt.Texts())
	}

	if err := tt.RightClick("编辑" + fieldName("publicationTitle")); err != nil {
		t.Fatalf("right click publicationTitle: %v", err)
	}
	tt.Frame()
	if err := tt.Click("转换为标题大小写"); err != nil {
		t.Fatalf("click title case on publicationTitle: %v", err)
	}
	tt.Frame()
	if got := detailFieldValue(t, a.st, id, "publicationTitle"); got != "Journal of LaTeX and pH" {
		t.Fatalf("publicationTitle = %q, want %q", got, "Journal of LaTeX and pH")
	}

	if err := tt.RightClick("编辑" + fieldName("shortTitle")); err != nil {
		t.Fatalf("right click shortTitle: %v", err)
	}
	tt.Frame()
	if err := tt.Click("转换为句首大写"); err != nil {
		t.Fatalf("click sentence case on shortTitle: %v", err)
	}
	tt.Frame()
	if got := detailFieldValue(t, a.st, id, "shortTitle"); got != "DNA and mRNA on iOS" {
		t.Fatalf("shortTitle = %q, want %q", got, "DNA and mRNA on iOS")
	}

	if err := tt.RightClick("编辑" + fieldName("DOI")); err != nil {
		t.Fatalf("right click DOI: %v", err)
	}
	tt.Frame()
	if tt.HasText("转换为标题大小写") || tt.HasText("转换为句首大写") {
		t.Fatalf("non-title field DOI should not show transform menu: %v", tt.Texts())
	}
}

func TestTitleCaseContextMenuEnglishLocaleAndBookFields(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, _ := freshApp(t)
	_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
	bookID := addTitleCaseTestItem(t, a, "bookSection", "a chapter on macOS", map[string]any{
		"bookTitle": "proceedings of macOS and LaTeX",
	})
	confID := addTitleCaseTestItem(t, a, "conferencePaper", "neural nets for 3D", map[string]any{
		"proceedingsTitle": "advances in 3D LLM",
	})

	tt := newV1Tester(t, a.mainTestView, 1240, 1400)
	tt.Frame()

	if err := tt.Click("a chapter on macOS"); err != nil {
		t.Fatalf("select bookSection: %v", err)
	}
	tt.Frame()
	if err := tt.RightClick("编辑" + fieldName("bookTitle")); err != nil {
		t.Fatalf("right click bookTitle: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Title Case") || !tt.HasText("Sentence case") {
		t.Fatalf("missing English menu items: %v", tt.Texts())
	}
	if tt.HasText("转换为标题大小写") {
		t.Fatalf("unexpected Chinese menu item in EnUS: %v", tt.Texts())
	}
	if err := tt.Click("Title Case"); err != nil {
		t.Fatalf("click Title Case: %v", err)
	}
	tt.Frame()
	if got := detailFieldValue(t, a.st, bookID, "bookTitle"); got != "Proceedings of macOS and LaTeX" {
		t.Fatalf("bookTitle = %q, want %q", got, "Proceedings of macOS and LaTeX")
	}

	if err := tt.Click("neural nets for 3D"); err != nil {
		t.Fatalf("select conferencePaper: %v", err)
	}
	tt.Frame()
	if err := tt.RightClick("编辑" + fieldName("proceedingsTitle")); err != nil {
		t.Fatalf("right click proceedingsTitle: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Title Case"); err != nil {
		t.Fatalf("click Title Case on proceedingsTitle: %v", err)
	}
	tt.Frame()
	if got := detailFieldValue(t, a.st, confID, "proceedingsTitle"); got != "Advances in 3D LLM" {
		t.Fatalf("proceedingsTitle = %q, want %q", got, "Advances in 3D LLM")
	}
}

func TestTitleCaseContextMenuEmptyFieldDisabled(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, _ := freshApp(t)
	id := addTitleCaseTestItem(t, a, "journalArticle", "empty short title check", nil)

	tt := newV1Tester(t, a.mainTestView, 1240, 1400)
	tt.Frame()
	if err := tt.Click("empty short title check"); err != nil {
		t.Fatalf("select item: %v", err)
	}
	tt.Frame()
	if err := tt.RightClick("编辑" + fieldName("shortTitle")); err != nil {
		t.Fatalf("right click empty shortTitle: %v", err)
	}
	tt.Frame()
	if !tt.HasText("转换为标题大小写") || !tt.HasText("转换为句首大写") {
		t.Fatalf("empty transform field should show menu items: %v", tt.Texts())
	}
	_ = tt.Click("转换为标题大小写")
	tt.Frame()
	if got := detailFieldValue(t, a.st, id, "shortTitle"); got != "" {
		t.Fatalf("empty shortTitle mutated to %q", got)
	}
}
