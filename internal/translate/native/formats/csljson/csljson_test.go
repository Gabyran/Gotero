package csljson

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImport(t *testing.T) {
	nativetest.RunImportGolden(t, "CSL_JSON")
}

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "CSL_JSON")
}

func childAndNoteItems() []translate.Item {
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "uri": "http://zotero.org/users/local/gotero/items/PARENT01",
			"itemType": "journalArticle", "title": "A Study of Things",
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
		{
			"key": "NOTE0001", "itemID": "4", "uri": "http://zotero.org/users/local/gotero/items/NOTE0001",
			"itemType": "note", "note": "<p>standalone note</p>",
		},
	}
}

func TestExportAttachmentsAndNotes(t *testing.T) {
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems()})
	if err != nil {
		t.Fatal(err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if len(items) != 2 {
		t.Fatalf("want the item and the standalone note, got %d:\n%s", len(items), out)
	}
	note, _ := items[1]["title"].(string)
	if items[1]["type"] != "document" || note != "standalone note" {
		t.Errorf("standalone note exported as %v", items[1])
	}
	if noteValue, ok := items[0]["note"]; ok {
		t.Errorf("child note exported as a note field: %v", noteValue)
	}
	for _, name := range []string{"child note", "study.pdf", "PDF"} {
		if strings.Contains(out, name) {
			t.Errorf("nested note or attachment exported (%q):\n%s", name, out)
		}
	}
}

func TestExportStandaloneAttachment(t *testing.T) {
	out, err := exportData(context.Background(), native.ExportInput{Items: []translate.Item{{
		"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "title": "PDF", "mimeType": "application/pdf",
		"uri": "http://zotero.org/users/local/gotero/items/ATTACH01",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"type": "document"`) || !strings.Contains(out, `"title": "PDF"`) {
		t.Errorf("standalone attachment exported as:\n%s", out)
	}
}
