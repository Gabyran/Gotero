package bibo

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "Bibliontology_RDF")
}

func TestExportGolden(t *testing.T) {
	nativetest.RunExportGolden(t, "Bibliontology_RDF")
}

func TestRoundtrip(t *testing.T) {
	items := []translate.Item{
		{
			"key":              "AAAABBBB",
			"itemType":         "journalArticle",
			"title":            "Sample Article",
			"creators":         []any{map[string]any{"creatorType": "author", "firstName": "Ann", "lastName": "Author"}},
			"tags":             []any{map[string]any{"tag": "kw1", "type": 1}},
			"publicationTitle": "Journal of Tests",
			"volume":           "12",
			"issue":            "3",
			"pages":            "1-9",
			"date":             "2020",
			"DOI":              "10.1000/xyz",
		},
		{
			"key":         "CCCCDDDD",
			"itemType":    "book",
			"title":       "A Book",
			"publisher":   "Pub",
			"date":        "1999",
			"creators":    []any{map[string]any{"creatorType": "author", "name": "Org Corp"}},
			"collections": []any{},
		},
	}
	data, err := exportData(context.Background(), native.ExportInput{Items: items, Options: map[string]any{"exportNotes": true}})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	out, err := importData(context.Background(), native.ImportInput{Text: data})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(out.Items) != len(items) {
		t.Fatalf("item count: got %d want %d", len(out.Items), len(items))
	}
	for i, want := range items {
		got := out.Items[i]
		if got["itemType"] != want["itemType"] {
			t.Fatalf("item %d type: got %v want %v", i, got["itemType"], want["itemType"])
		}
		if got["title"] != want["title"] {
			t.Fatalf("item %d title: got %v want %v", i, got["title"], want["title"])
		}
		creators, _ := got["creators"].([]any)
		if len(creators) != 1 {
			t.Fatalf("item %d creators: got %v", i, creators)
		}
	}
	article := out.Items[0]
	if article["publicationTitle"] != "Journal of Tests" || article["volume"] != "12" || article["issue"] != "3" {
		t.Fatalf("container mapping: got %v", article)
	}
}

func childAndNoteItems() []translate.Item {
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
			"date": "2020", "publicationTitle": "Journal of Testing",
			"creators": []any{map[string]any{"creatorType": "author", "lastName": "Doe", "firstName": "Jane"}},
			"attachments": []any{map[string]any{
				"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "parentItem": "PARENT01",
				"title": "PDF", "mimeType": "application/pdf",
				"localPath": "/library/storage/ATTACH01/study.pdf", "defaultPath": "files/ATTACH01/study.pdf",
			}},
			"notes": []any{map[string]any{
				"itemID": "3", "itemType": "note", "parentItem": "PARENT01", "note": "<p>child note</p>",
			}},
		},
		{"key": "NOTE0001", "itemID": "4", "itemType": "note", "note": "<p>standalone note</p>"},
	}
}

func TestExportAttachmentsAndNotes(t *testing.T) {
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": true}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "A Study of Things") {
		t.Errorf("item missing:\n%s", out)
	}
	for _, name := range []string{"child note", "standalone note", "study.pdf"} {
		if strings.Contains(out, name) {
			t.Errorf("notes or attachments exported (%q) although the translator never did:\n%s", name, out)
		}
	}
}

func TestExportStandaloneAttachment(t *testing.T) {
	out, err := exportData(context.Background(), native.ExportInput{Items: []translate.Item{{
		"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "title": "PDF", "mimeType": "application/pdf",
		"localPath": "/library/storage/ATTACH01/study.pdf", "path": "/library/storage/ATTACH01/study.pdf",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<z:Attachment><dcterms:title>PDF</dcterms:title></z:Attachment>") {
		t.Errorf("standalone attachment missing:\n%s", out)
	}
}
