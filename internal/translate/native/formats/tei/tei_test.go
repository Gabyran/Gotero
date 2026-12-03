package tei

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

type exportGolden struct {
	TranslatorID   string         `json:"translatorID"`
	Label          string         `json:"label"`
	DisplayOptions map[string]any `json:"displayOptions"`
	Data           string         `json:"data"`
	Error          string         `json:"error"`
}

func TestExportGolden(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/golden/export/TEI.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden exportGolden
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	format, ok := native.FormatByID(golden.TranslatorID)
	if !ok || format.Export == nil {
		t.Fatal("TEI is not registered for export")
	}
	var items []translate.Item
	for _, item := range nativetest.ExportItems(t) {
		if key, _ := item["key"].(string); key == "6YG3ZP3U" {
			items = append(items, item)
		}
	}
	if len(items) != 1 {
		t.Fatalf("expected the single sample item, got %d", len(items))
	}
	got, err := format.Export(context.Background(), native.ExportInput{Items: items, Options: golden.DisplayOptions})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if got != golden.Data {
		t.Fatalf("export differs\n got: %q\nwant: %q", got, golden.Data)
	}
}

func TestExportSeveralItems(t *testing.T) {
	items := []translate.Item{
		{
			"itemType":         "journalArticle",
			"title":            "Article Title",
			"publicationTitle": "Journal Name",
			"volume":           "12",
			"issue":            "3",
			"pages":            "10-20",
			"date":             "2001-05",
			"DOI":              "10.1000/xyz",
			"uri":              "http://zotero.org/users/1/items/AAAA1111",
			"creators": []any{
				map[string]any{"firstName": "Jane", "lastName": "Doe", "creatorType": "author"},
			},
		},
		{
			"itemType":  "book",
			"title":     "Book Title",
			"publisher": "Press",
			"place":     "Berlin",
			"edition":   "2",
			"date":      "2001",
			"uri":       "http://zotero.org/users/1/items/BBBB2222",
			"creators": []any{
				map[string]any{"lastName": "Doe", "creatorType": "author"},
			},
		},
		{
			"itemType":  "bookSection",
			"title":     "Chapter Title",
			"bookTitle": "Container Title",
			"series":    "Series Name",
			"pages":     "5-9",
			"date":      "1999",
			"uri":       "http://zotero.org/users/1/items/CCCC3333",
			"creators": []any{
				map[string]any{"firstName": "Richard", "lastName": "Roe", "creatorType": "author"},
				map[string]any{"firstName": "Mary", "lastName": "Moe", "creatorType": "editor"},
			},
		},
	}
	out, err := exportData(context.Background(), native.ExportInput{Items: items, Options: map[string]any{
		"exportNotes":        false,
		"Export Tags":        false,
		"Generate XML IDs":   true,
		"Full TEI Document":  false,
		"Export Collections": false,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<listBibl xmlns=\"http://www.tei-c.org/ns/1.0\">") {
		t.Fatalf("unexpected header: %q", out[:80])
	}
	if !strings.HasSuffix(out, "</biblStruct></listBibl>") {
		t.Fatalf("unexpected trailer: %q", out[len(out)-40:])
	}
	if count := strings.Count(out, "<biblStruct "); count != 3 {
		t.Fatalf("got %d biblStruct elements", count)
	}
	ids := regexp.MustCompile(`xml:id="([^"]+)"`).FindAllStringSubmatch(out, -1)
	want := []string{"Doe2001a", "Doe2001b", "Roe1999"}
	if len(ids) != len(want) {
		t.Fatalf("got ids %v", ids)
	}
	for i, id := range ids {
		if id[1] != want[i] {
			t.Errorf("id %d = %q want %q", i, id[1], want[i])
		}
	}

	blocks := regexp.MustCompile(`<biblStruct [^>]*>`).Split(out, -1)[1:]
	article, book, chapter := blocks[0], blocks[1], blocks[2]

	if !strings.HasPrefix(article, `<analytic><title level="a">Article Title</title>`) {
		t.Errorf("article analytic: %q", article[:120])
	}
	for _, part := range []string{
		`<title level="j">Journal Name</title>`,
		`<idno type="DOI">10.1000/xyz</idno>`,
		`<biblScope unit="volume">12</biblScope>`,
		`<biblScope unit="issue">3</biblScope>`,
		`<biblScope unit="page">10-20</biblScope>`,
		`<date>2001</date>`,
	} {
		if !strings.Contains(article, part) {
			t.Errorf("article missing %s", part)
		}
	}
	if !strings.Contains(article, `<author><forename>Jane</forename><surname>Doe</surname></author></analytic>`) {
		t.Errorf("article creator placement: %q", article)
	}
	if strings.Contains(article, "<series>") {
		t.Errorf("article should not have a series")
	}

	if !strings.HasPrefix(book, `<monogr><title level="m">Book Title</title>`) {
		t.Errorf("book monogr: %q", book[:120])
	}
	if strings.Contains(book, "<analytic>") {
		t.Errorf("book should not have an analytic section")
	}
	for _, part := range []string{
		`<name>Doe</name>`,
		`<edition>2</edition>`,
		`<pubPlace>Berlin</pubPlace>`,
		`<publisher>Press</publisher>`,
		`<date>2001</date>`,
	} {
		if !strings.Contains(book, part) {
			t.Errorf("book missing %s", part)
		}
	}

	for _, part := range []string{
		`<analytic><title level="a">Chapter Title</title>`,
		`<title level="m">Container Title</title>`,
		`<biblScope unit="page">5-9</biblScope>`,
		`<series><title level="s">Series Name</title></series>`,
		`<editor><forename>Mary</forename><surname>Moe</surname></editor>`,
	} {
		if !strings.Contains(chapter, part) {
			t.Errorf("chapter missing %s", part)
		}
	}
	if !strings.Contains(chapter, `<author><forename>Richard</forename><surname>Roe</surname></author></analytic>`) {
		t.Errorf("chapter author placement: %q", chapter)
	}
}

func childAndNoteItems() []translate.Item {
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
			"date": "2020", "publicationTitle": "Journal of Testing",
			"uri":      "http://zotero.org/users/local/gotero/items/PARENT01",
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
			"key": "NOTE0001", "itemID": "4", "itemType": "note", "note": "<p>standalone note</p>",
			"uri": "http://zotero.org/users/local/gotero/items/NOTE0001",
		},
	}
}

func TestExportAttachmentsAndNotes(t *testing.T) {
	options := map[string]any{"exportNotes": true, "Generate XML IDs": true}
	out, err := exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: options})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<note>child note</note>") {
		t.Errorf("child note missing:\n%s", out)
	}
	if count := strings.Count(out, "<biblStruct "); count != 2 {
		t.Errorf("want the item and the standalone note, got %d biblStructs:\n%s", count, out)
	}
	if strings.Contains(out, "study.pdf") {
		t.Errorf("attachment exported:\n%s", out)
	}

	options["exportNotes"] = false
	out, err = exportData(context.Background(), native.ExportInput{Items: childAndNoteItems(), Options: options})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "child note") {
		t.Errorf("note exported with exportNotes off:\n%s", out)
	}
}
