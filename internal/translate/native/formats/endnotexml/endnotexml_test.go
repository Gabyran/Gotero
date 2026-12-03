package endnotexml

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "Endnote_XML")
}

func TestExportGolden(t *testing.T) {
	nativetest.RunExportGolden(t, "Endnote_XML")
}

func childAndNoteItems(fileData bool) []translate.Item {
	attachment := map[string]any{
		"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "parentItem": "PARENT01",
		"title": "PDF", "mimeType": "application/pdf",
		"localPath": "/library/storage/ATTACH01/study.pdf",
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
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(true), Options: map[string]any{"exportNotes": true, "exportFileData": true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"internal-pdf://ATTACH01/study.pdf", "child note"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "standalone note") {
		t.Errorf("standalone note exported:\n%s", out)
	}

	out, err = exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(false), Options: map[string]any{"exportNotes": false, "exportFileData": false}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `/library/storage/ATTACH01/study.pdf`) {
		t.Errorf("local path missing:\n%s", out)
	}
	if strings.Contains(out, "child note") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
}
