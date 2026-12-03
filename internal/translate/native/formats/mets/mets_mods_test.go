package mets

import (
	"context"
	"testing"

	"gotero/internal/translate/native"
)

func TestImportMODSThroughHook(t *testing.T) {
	previous := ParseMODS
	ParseMODS = func(text string) ([]map[string]any, error) {
		if text == "" {
			t.Error("MODS hook received empty metadata")
		}
		return []map[string]any{
			{"itemType": "book", "title": "Ein MODS-Titel", "callNumber": "QA 1", "language": "zxx"},
			{"itemType": "book"},
		}, nil
	}
	defer func() { ParseMODS = previous }()

	text := `<mets:mets xmlns:mets="http://www.loc.gov/METS/">
  <mets:dmdSec ID="MODS1">
    <mets:mdWrap MDTYPE="MODS">
      <mets:xmlData>
        <mods:mods xmlns:mods="http://www.loc.gov/mods/v3"><mods:titleInfo><mods:title>Ein MODS-Titel</mods:title></mods:titleInfo></mods:mods>
      </mets:xmlData>
    </mets:mdWrap>
  </mets:dmdSec>
</mets:mets>`

	out, err := importData(context.Background(), native.ImportInput{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(out.Items))
	}
	if out.Items[0]["title"] != "Ein MODS-Titel" {
		t.Errorf("title = %v", out.Items[0]["title"])
	}
	if _, ok := out.Items[0]["callNumber"]; ok {
		t.Error("callNumber should be removed for MODS items")
	}
	if _, ok := out.Items[0]["language"]; ok {
		t.Error("language zxx should be removed")
	}
}

func TestImportMODSSkippedWithoutHook(t *testing.T) {
	previous := ParseMODS
	ParseMODS = nil
	defer func() { ParseMODS = previous }()

	text := `<mets:mets xmlns:mets="http://www.loc.gov/METS/">
  <mets:dmdSec ID="MODS1">
    <mets:mdWrap MDTYPE="MODS"><mets:xmlData><mods:mods xmlns:mods="http://www.loc.gov/mods/v3"/></mets:xmlData></mets:mdWrap>
  </mets:dmdSec>
</mets:mets>`

	out, err := importData(context.Background(), native.ImportInput{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 0 {
		t.Fatalf("got %d items, want 0", len(out.Items))
	}
}
