package biblatex

import (
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "BibLaTeX")
}

func childItems() []translate.Item {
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
	out := export(native.ExportInput{Items: childItems(), Options: map[string]any{"exportNotes": true}})
	for _, want := range []string{
		"annotation = {child note}",
		"file = {PDF:/library/storage/ATTACH01/study.pdf:application/pdf}",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "standalone note") {
		t.Errorf("standalone note exported:\n%s", out)
	}

	out = export(native.ExportInput{Items: childItems(), Options: map[string]any{"exportNotes": false, "exportFileData": true}})
	if strings.Contains(out, "annotation = ") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
	if !strings.Contains(out, "file = {PDF:files/ATTACH01/study.pdf:application/pdf}") {
		t.Errorf("exportFileData path:\n%s", out)
	}
}
