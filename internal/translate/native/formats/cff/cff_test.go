package cff

import (
	"context"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/nativetest"
)

func TestExport(t *testing.T) {
	nativetest.RunExportGolden(t, "CFF")
}

func TestReferences(t *testing.T) {
	nativetest.RunExportGolden(t, "CFF_References")
}

func TestReferencesOutput(t *testing.T) {
	format, ok := native.FormatByID(referencesID)
	if !ok {
		t.Fatal("CFF References is not registered")
	}
	items := []translate.Item{
		{
			"itemType": "journalArticle",
			"title":    "T",
			"date":     "2001",
			"creators": []any{
				map[string]any{"lastName": "Adams", "firstName": "Nancy K", "creatorType": "author"},
				map[string]any{"lastName": "Org", "name": "Org", "creatorType": "editor"},
			},
			"tags": []any{map[string]any{"tag": "x"}},
		},
	}
	out, err := format.Export(context.Background(), native.ExportInput{Items: items})
	if err != nil {
		t.Fatal(err)
	}
	want := "# This CITATION.cff reference content was generated from Zotero.\n" +
		"references:\n" +
		"  - title: >-\n" +
		"      T\n" +
		"    type: journalArticle\n" +
		"    keywords: \n" +
		"      - x\n" +
		"    authors: \n" +
		"      - family-names: Adams\n" +
		"        given-names: Nancy K\n" +
		"      - family-names: Org\n" +
		"    editors: \n" +
		"      - family-names: Adams\n" +
		"        given-names: Nancy K\n" +
		"      - family-names: Org\n" +
		"    recipients: \n" +
		"      - family-names: Adams\n" +
		"        given-names: Nancy K\n" +
		"      - family-names: Org\n" +
		"    translators: \n" +
		"      - family-names: Adams\n" +
		"        given-names: Nancy K\n" +
		"      - family-names: Org\n" +
		"    date-published: 2001\n"
	if out != want {
		t.Fatalf("unexpected output\n got:\n%s\nwant:\n%s", out, want)
	}
}
