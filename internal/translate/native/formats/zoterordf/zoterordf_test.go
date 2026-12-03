package zoterordf

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestExportContentMatchesGolden(t *testing.T) {
	var golden struct {
		Data string `json:"data"`
	}
	raw, err := os.ReadFile(filepath.Join(nativetest.TestdataDir(), "golden", "export", "Zotero_RDF.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	items := nativetest.ExportItems(t)
	got, err := export(context.Background(), native.ExportInput{
		Items:   items,
		Options: map[string]any{"exportNotes": true, "exportFileData": false},
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	gotLines := strings.Split(got, "\n")
	wantLines := strings.Split(golden.Data, "\n")
	sort.Strings(gotLines)
	sort.Strings(wantLines)
	if !reflect.DeepEqual(gotLines, wantLines) {
		t.Fatalf("exported lines differ from the golden as a multiset")
	}
	if got == golden.Data {
		t.Fatalf("export is byte-identical to the golden; the strict golden test should be used instead")
	}
}

func childAndNoteItems(fileData bool) []translate.Item {
	attachment := map[string]any{
		"key": "ATTACH01", "itemID": "2", "itemType": "attachment", "parentItem": "PARENT01",
		"title": "PDF", "mimeType": "application/pdf",
		"localPath": "/library/storage/ATTACH01/study.pdf", "path": "/library/storage/ATTACH01/study.pdf",
	}
	if fileData {
		attachment["defaultPath"] = "files/ATTACH01/study.pdf"
	}
	return []translate.Item{
		{
			"key": "PARENT01", "itemID": "1", "itemType": "journalArticle", "title": "A Study of Things",
			"date": "2020", "publicationTitle": "Journal of Testing",
			"uri":         "http://zotero.org/users/local/gotero/items/PARENT01",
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
	out, err := export(context.Background(), native.ExportInput{
		Items:   childAndNoteItems(true),
		Options: map[string]any{"exportNotes": true, "exportFileData": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<link:link rdf:resource="#item_2"/>`,
		`<z:Attachment rdf:about="#item_2">`,
		`<z:path rdf:resource="files/ATTACH01/study.pdf"/>`,
		`<dc:title>PDF</dc:title>`,
		`<dcterms:isReferencedBy rdf:resource="#item_3"/>`,
		`<bib:Memo rdf:about="#item_3">`,
		`<rdf:value>&lt;p&gt;child note&lt;/p&gt;</rdf:value>`,
		`<bib:Memo rdf:about="#item_4">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}

	out, err = export(context.Background(), native.ExportInput{
		Items:   childAndNoteItems(false),
		Options: map[string]any{"exportNotes": false, "exportFileData": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "child note") || strings.Contains(out, "standalone note") {
		t.Errorf("notes exported with exportNotes off:\n%s", out)
	}
	if !strings.Contains(out, `<z:path rdf:resource="/library/storage/ATTACH01/study.pdf"/>`) {
		t.Errorf("absolute path missing:\n%s", out)
	}
}
