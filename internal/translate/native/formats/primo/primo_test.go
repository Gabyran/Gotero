package primo

import (
	"testing"

	"gotero/internal/translate/native/nativetest"
)

func TestImportPrimoNormalizedXML(t *testing.T) {
	nativetest.RunImportGolden(t, "Primo_Normalized_XML")
}

const sample = `<record xmlns:p="http://www.exlibrisgroup.com/xsd/primo/primo_nm_bib">
  <p:display>
    <p:type>book</p:type>
    <p:title>Ein Testtitel : Untertitel</p:title>
    <p:creator>Doe, John</p:creator>
    <p:language>ger</p:language>
  </p:display>
  <p:addata>
    <p:pub>Tübingen Mohr Siebeck</p:pub>
    <p:date>19991231</p:date>
    <p:isbn>0-306-40615-2</p:isbn>
  </p:addata>
</record>`

func TestParsePrimoSample(t *testing.T) {
	if !detect(sample) {
		t.Fatalf("detect returned false")
	}
	items, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	item := items[0]
	if item["itemType"] != "book" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["title"] != "Ein Testtitel: Untertitel" {
		t.Errorf("title = %v", item["title"])
	}
	if item["publisher"] != "Tübingen Mohr Siebeck" {
		t.Errorf("publisher = %v", item["publisher"])
	}
	if item["date"] != "1999-12-31" {
		t.Errorf("date = %v", item["date"])
	}
	if item["language"] != "ger" {
		t.Errorf("language = %v", item["language"])
	}
	if item["ISBN"] != "0306406152" {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	creator, _ := creators[0].(map[string]any)
	if creator["lastName"] != "Doe" || creator["firstName"] != "John" {
		t.Errorf("creator = %v", creator)
	}
}

func TestParsePrimoWithoutType(t *testing.T) {
	_, err := Parse(`<record xmlns:p="http://www.exlibrisgroup.com/xsd/primo/primo_nm_bib"></record>`)
	if err == nil {
		t.Fatal("want an error for a record without an item type")
	}
}
