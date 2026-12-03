package mods

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestImportGolden(t *testing.T) {
	nativetest.RunImportGolden(t, "MODS")
}

func TestExportGolden(t *testing.T) {
	nativetest.RunExportGolden(t, "MODS")
}

func TestParse(t *testing.T) {
	items, err := Parse(`<modsCollection xmlns="http://www.loc.gov/mods/v3">
  <mods>
    <titleInfo><title>Some Title</title></titleInfo>
    <name type="personal"><namePart type="family">Doe</namePart><namePart type="given">Jane</namePart></name>
    <typeOfResource>text</typeOfResource>
    <genre>journal article</genre>
    <relatedItem type="host"><titleInfo><title>Journal</title></titleInfo></relatedItem>
    <subject><topic>Topic</topic></subject>
    <note>A note</note>
  </mods>
</modsCollection>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	item := items[0]
	if _, ok := item["key"]; ok {
		t.Error("Parse must return items before key generation")
	}
	if item["itemType"] != "journalArticle" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["title"] != "Some Title" {
		t.Errorf("title = %v", item["title"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", item["creators"])
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 1 || tags[0] != "Topic" {
		t.Errorf("tags = %v", item["tags"])
	}
	notes, _ := item["notes"].([]any)
	if len(notes) != 1 {
		t.Fatalf("notes = %v", item["notes"])
	}
	note, _ := notes[0].(map[string]any)
	if note["note"] != "A note" {
		t.Errorf("note = %v", notes[0])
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
	if !strings.Contains(out, "child note") {
		t.Errorf("child note missing:\n%s", out)
	}
	for _, name := range []string{"standalone note", "study.pdf", "PDF"} {
		if strings.Contains(out, name) {
			t.Errorf("standalone note or attachment exported (%q):\n%s", name, out)
		}
	}

	out, err = exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": false}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "child note") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
}
