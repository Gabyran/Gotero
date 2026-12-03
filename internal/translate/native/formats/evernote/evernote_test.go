package evernote

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "Simple_Evernote_Export")
}

func childAndNoteItems() []translate.Item {
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
			"dateAdded": "2020-01-02 03:04:05", "dateModified": "2020-01-02 03:04:05",
			"attachments": []any{map[string]any{
				"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "parentItem": "PARENT01",
				"title": "PDF", "mimeType": "application/pdf",
				"localPath": "/library/storage/ATTACH01/study.pdf", "defaultPath": "files/ATTACH01/study.pdf",
			}},
			"notes": []any{map[string]any{
				"itemID": "3", "itemType": "note", "parentItem": "PARENT01", "note": "<p>child note</p>",
			}},
		},
		{
			"key": "NOTE0001", "itemID": "4", "itemType": "note", "note": "<p>standalone note</p>",
			"dateAdded": "2020-01-02 03:04:05", "dateModified": "2020-01-02 03:04:05",
		},
	}
}

func TestExportAttachmentsAndNotes(t *testing.T) {
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": true}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<div><p>child note</p><br/></div>") {
		t.Errorf("child note missing:\n%s", out)
	}
	if !strings.Contains(out, "<title>[Untitled]</title>") {
		t.Errorf("standalone note missing:\n%s", out)
	}
	if strings.Contains(out, "study.pdf") {
		t.Errorf("attachment exported:\n%s", out)
	}

	out, err = exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": false}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "child note") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
}
