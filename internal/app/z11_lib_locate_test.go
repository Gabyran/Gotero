package app

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/sync"
)

func z11LibPutLocateArticle(t *testing.T, f *wp2bLibFixture, key, title, extra string) {
	t.Helper()
	data := map[string]any{
		"key":              key,
		"itemType":         "journalArticle",
		"title":            title,
		"publicationTitle": "Journal of Tests",
		"date":             "2024",
		"extra":            extra,
	}
	if err := f.a.st.PutObject(context.Background(), wp2bTestLib, sync.TypeItem, &sync.Object{
		Key:     key,
		Version: 1,
		Synced:  true,
		Data:    data,
	}); err != nil {
		t.Fatal(err)
	}
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()
}

func TestZ11LibLocateMenuPubMedAndPMCID(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})

	f := newWP2BLibFixture(t)
	var opened []string
	f.a.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}

	z11LibPutLocateArticle(t, f, "PMBOTH01", "PubMed Standard Article", "PMID: 12345678\nPMCID: PMC1234567")
	z11LibPutLocateArticle(t, f, "PMLOW001", "PubMed Lowercase Article", "pmid: 87654321\nPMC7654321")
	z11LibPutLocateArticle(t, f, "PMNUM001", "PMCID Numeric Article", "pmcid: 9988776")
	z11LibPutLocateArticle(t, f, "PMNONE01", "Plain Journal Article", "arXiv:2401.00001")

	f.click("PubMed Standard Article")
	f.click("在线定位")
	f.tt.Frame()
	texts := f.tt.Texts()
	for _, want := range []string{"在 PubMed 中查看", "在 PubMed Central 中查看"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("locate menu missing %q: %v", want, texts)
		}
	}
	if err := f.tt.Click("在 PubMed 中查看"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()

	f.click("在线定位")
	f.tt.Frame()
	if err := f.tt.Click("在 PubMed Central 中查看"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()

	wantStd := []string{
		"https://pubmed.ncbi.nlm.nih.gov/12345678/",
		"https://pmc.ncbi.nlm.nih.gov/articles/PMC1234567/",
	}
	if !slices.Equal(opened, wantStd) {
		t.Fatalf("opened standard URLs = %v, want %v", opened, wantStd)
	}

	opened = nil
	f.click("PubMed Lowercase Article")
	f.click("在线定位")
	f.tt.Frame()
	if err := f.tt.Click("在 PubMed 中查看"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	f.click("在线定位")
	f.tt.Frame()
	if err := f.tt.Click("在 PubMed Central 中查看"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	wantLow := []string{
		"https://pubmed.ncbi.nlm.nih.gov/87654321/",
		"https://pmc.ncbi.nlm.nih.gov/articles/PMC7654321/",
	}
	if !slices.Equal(opened, wantLow) {
		t.Fatalf("opened lowercase/bare URLs = %v, want %v", opened, wantLow)
	}

	opened = nil
	f.click("PMCID Numeric Article")
	f.click("在线定位")
	f.tt.Frame()
	if slices.Contains(f.tt.Texts(), "在 PubMed 中查看") {
		t.Fatalf("unexpected PubMed entry without PMID: %v", f.tt.Texts())
	}
	if err := f.tt.Click("在 PubMed Central 中查看"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	wantNum := []string{"https://pmc.ncbi.nlm.nih.gov/articles/PMC9988776/"}
	if !slices.Equal(opened, wantNum) {
		t.Fatalf("opened numeric PMCID URLs = %v, want %v", opened, wantNum)
	}

	f.click("Plain Journal Article")
	f.click("在线定位")
	f.tt.Frame()
	for _, banned := range []string{"在 PubMed 中查看", "在 PubMed Central 中查看"} {
		if slices.Contains(f.tt.Texts(), banned) {
			t.Fatalf("plain item should not show %q: %v", banned, f.tt.Texts())
		}
	}
	f.tt.CloseMenu()
	f.tt.Frame()

	f.a.setUILanguage(i18n.EnUS)
	f.tt.Frame()
	f.click("PubMed Standard Article")
	f.click("Locate Online")
	f.tt.Frame()
	enTexts := f.tt.Texts()
	for _, want := range []string{"View on PubMed", "View on PubMed Central"} {
		if !slices.Contains(enTexts, want) {
			t.Fatalf("English locate menu missing %q: %v", want, enTexts)
		}
	}
}
