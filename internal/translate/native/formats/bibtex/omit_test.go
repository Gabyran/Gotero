package bibtex

import (
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func TestExportOmitsChosenFields(t *testing.T) {
	items := []translate.Item{{
		"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
		"publicationTitle": "Journal of Testing", "citationKey": "doe2020", "url": "https://example.org/study",
		"accessDate": "2020-06-01 12:00:00", "ISSN": "1234-5678", "extra": "DOI: 10.1000/study",
	}}
	render := func(options map[string]any) string {
		out, err := ExportFormat(native.ExportInput{Items: items, Options: options})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	complete := render(nil)
	for _, want := range []string{"doi = {10.1000/study}", "url = {https://example.org/study}", "urldate = {2020-06-01", "issn = {1234-5678}"} {
		if !strings.Contains(complete, want) {
			t.Fatalf("missing %q without a choice:\n%s", want, complete)
		}
	}
	trimmed := render(map[string]any{"omitFields": "DOI, url"})
	for _, gone := range []string{"10.1000/study", "example.org", "urldate"} {
		if strings.Contains(trimmed, gone) {
			t.Errorf("still contains %q:\n%s", gone, trimmed)
		}
	}
	for _, kept := range []string{"doe2020", "title = {A ", "issn = {1234-5678}"} {
		if !strings.Contains(trimmed, kept) {
			t.Errorf("lost %q:\n%s", kept, trimmed)
		}
	}
}

func TestExportKeepsTheAddressOfWebPages(t *testing.T) {
	items := []translate.Item{
		{"key": "PAGE0001", "itemID": "1", "itemType": "webpage", "title": "A Page", "citationKey": "page", "url": "https://example.org/page", "accessDate": "2020-06-01 12:00:00"},
		{"key": "PARENT01", "itemID": "2", "itemType": "journalArticle", "title": "A Study", "citationKey": "study", "url": "https://example.org/study", "accessDate": "2021-06-01 12:00:00"},
	}
	out, err := ExportFormat(native.ExportInput{Items: items, Options: map[string]any{"omitFields": "url"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"url = {https://example.org/page}", "urldate = {2020-06-01"} {
		if !strings.Contains(out, kept) {
			t.Errorf("lost %q:\n%s", kept, out)
		}
	}
	for _, gone := range []string{"example.org/study", "2021-06-01"} {
		if strings.Contains(out, gone) {
			t.Errorf("still contains %q:\n%s", gone, out)
		}
	}
}
