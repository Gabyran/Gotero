package refer

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "Refer_BibIX")
}

func TestExportGolden(t *testing.T) {
	nativetest.RunExportGolden(t, "Refer_BibIX")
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
	out, err := exportAll(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": true}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "%T A Study of Things") {
		t.Errorf("item missing:\n%s", out)
	}
	for _, name := range []string{"child note", "standalone note", "study.pdf"} {
		if strings.Contains(out, name) {
			t.Errorf("notes or attachments exported (%q) although the translator never did:\n%s", name, out)
		}
	}
}
