package notehtml

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "Note_HTML")
}

func childAndNoteItems() []translate.Item {
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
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
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `<div class="zotero-note"><p>standalone note</p></div>`) {
		t.Errorf("standalone note missing:\n%s", out)
	}
	for _, name := range []string{"child note", "study.pdf"} {
		if strings.Contains(out, name) {
			t.Errorf("nested note or attachment exported (%q):\n%s", name, out)
		}
	}
}
