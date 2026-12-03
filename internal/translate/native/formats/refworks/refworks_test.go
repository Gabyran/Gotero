package refworks

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "RefWorks_Tagged")
}

func TestExportGolden(t *testing.T) {
	nativetest.RunExportGolden(t, "RefWorks_Tagged")
}

func childAndNoteItems(fileData bool) []translate.Item {
	attachment := map[string]any{
		"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "parentItem": "PARENT01",
		"title": "PDF", "mimeType": "application/pdf",
		"localPath": "/library/storage/ATTACH01/study.pdf", "url": "https://example.org/study.pdf",
	}
	if fileData {
		attachment["defaultPath"] = "files/ATTACH01/study.pdf"
	}
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
			"date": "2020", "publicationTitle": "Journal of Testing",
			"creators":    []any{map[string]any{"creatorType": "author", "lastName": "Doe", "firstName": "Jane"}},
			"attachments": []any{attachment},
			"notes": []any{map[string]any{
				"itemID": "3", "itemType": "note", "parentItem": "PARENT01", "note": "<p>child note</p>",
			}},
		},
		{"key": "NOTE0001", "itemID": "4", "itemType": "note", "note": "<p>standalone note</p>"},
	}
}

func TestExportAttachmentsAndNotes(t *testing.T) {
	out, err := exportAll(context.Background(), native.ExportInput{Items: childAndNoteItems(true)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "NO <p>child note</p>") {
		t.Errorf("child note missing:\n%s", out)
	}
	if strings.Contains(out, "standalone note") {
		t.Errorf("standalone note exported:\n%s", out)
	}
	if strings.Contains(out, "LK ") {
		t.Errorf("PDF attachment exported although only other attachments are:\n%s", out)
	}

	out, err = exportAll(context.Background(), native.ExportInput{Items: childAndNoteItems(false)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "NO <p>child note</p>") {
		t.Errorf("notes depend on an option:\n%s", out)
	}
}
