package csv

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const headerRow = `"Key","Item Type","Publication Year","Author","Title","Publication Title","ISBN","ISSN","DOI","Url","Abstract Note","Date","Date Added","Date Modified","Access Date","Pages","Num Pages","Issue","Volume","Number Of Volumes","Journal Abbreviation","Short Title","Series","Series Number","Series Text","Series Title","Publisher","Place","Language","Rights","Type","Archive","Archive Location","Library Catalog","Call Number","Extra","Notes","File Attachments","Link Attachments","Manual Tags","Automatic Tags","Editor","Series Editor","Translator","Contributor","Attorney Agent","Book Author","Cast Member","Commenter","Composer","Cosponsor","Counsel","Interviewer","Producer","Recipient","Reviewed Author","Scriptwriter","Words By","Guest","Number","Edition","Running Time","Scale","Medium","Artwork Size","Filing Date","Application Number","Assignee","Issuing Authority","Country","Meeting Name","Conference Name","Court","References","Reporter","Legal Status","Priority Numbers","Programming Language","Version","System","Code","Code Number","Section","Session","Committee","History","Legislative Body"`

const dataRow = `"ABCD1234","book","2001","Adams, K; Anon","Say ""hi"" now","","","","","","","2001","","","","","","","","","","","","","","","Dover","","","","","","","","","first line second line","","","","manual","auto","Ed, E","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","","",""`

func testItems() []translate.Item {
	return []translate.Item{
		{
			"key":       "ABCD1234",
			"itemType":  "book",
			"date":      "2001",
			"title":     `Say "hi" now`,
			"publisher": "Dover",
			"extra":     "first line\nsecond line",
			"creators": []any{
				map[string]any{"lastName": "Adams", "firstName": "K", "creatorType": "author"},
				map[string]any{"lastName": "Anon", "creatorType": "author"},
				map[string]any{"lastName": "Ed", "firstName": "E", "creatorType": "editor"},
			},
			"tags": []any{
				map[string]any{"tag": "manual", "type": 0},
				map[string]any{"tag": "auto", "type": 1},
			},
		},
		{
			"itemType":   "note",
			"parentItem": "ABCD1234",
			"note":       "<p>child note</p>",
		},
	}
}

func TestExport(t *testing.T) {
	format, ok := native.FormatByID(id)
	if !ok {
		t.Fatal("CSV is not registered")
	}
	out, err := format.Export(context.Background(), native.ExportInput{
		Items:   testItems(),
		Options: map[string]any{"exportNotes": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "\uFEFF") {
		t.Fatalf("export must start with a byte order mark: %q", out[:4])
	}
	lines := strings.Split(strings.TrimPrefix(out, "\uFEFF"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want header and one data row, got %d lines", len(lines))
	}
	if lines[0] != headerRow {
		t.Fatalf("header mismatch\n got: %s\nwant: %s", lines[0], headerRow)
	}
	if lines[1] != dataRow {
		t.Fatalf("row mismatch\n got: %s\nwant: %s", lines[1], dataRow)
	}
}

func TestExportNotes(t *testing.T) {
	format, _ := native.FormatByID(id)
	out, err := format.Export(context.Background(), native.ExportInput{
		Items:   testItems()[:1],
		Options: map[string]any{"exportNotes": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"","","","","","","first line second line"`) {
		t.Fatalf("newlines in extra must become spaces: %s", out)
	}
}

func TestExportEmpty(t *testing.T) {
	format, _ := native.FormatByID(id)
	out, err := format.Export(context.Background(), native.ExportInput{Items: []translate.Item{}})
	if err != nil {
		t.Fatal(err)
	}
	if out != "\uFEFF"+headerRow {
		t.Fatalf("with no items only the header is written: %q", out)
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
				"localPath": "/library/storage/ATTACH01/study.pdf",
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
	rows := strings.Split(out, recordDelimiter)
	if len(rows) != 2 {
		t.Fatalf("want header and one row, got %d rows:\n%s", len(rows), out)
	}
	row := rows[1]
	for _, want := range []string{`"<p>child note</p>"`, `"/library/storage/ATTACH01/study.pdf"`} {
		if !strings.Contains(row, want) {
			t.Errorf("missing %q:\n%s", want, row)
		}
	}
	if strings.Contains(out, "standalone note") || strings.Contains(row, "NOTE0001") {
		t.Errorf("standalone note exported:\n%s", out)
	}

	out, err = exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: map[string]any{"exportNotes": false}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "child note") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
	if !strings.Contains(out, "/library/storage/ATTACH01/study.pdf") {
		t.Errorf("attachments depend on the notes option:\n%s", out)
	}
}
