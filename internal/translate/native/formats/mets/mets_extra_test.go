package mets

import (
	"testing"
)

const marcSample = `<mets:mets xmlns:mets="http://www.loc.gov/METS/" xmlns:xlink="http://www.w3.org/1999/xlink">
  <mets:dmdSec ID="DM1">
    <mets:mdWrap MDTYPE="MARC">
      <mets:xmlData>
        <marc:record xmlns:marc="http://www.loc.gov/MARC21/slim">
          <marc:leader>00000nam a2200000   4500</marc:leader>
          <marc:datafield tag="245" ind1="1" ind2="0">
            <marc:subfield code="a">Ein Testtitel</marc:subfield>
          </marc:datafield>
          <marc:datafield tag="260" ind1=" " ind2=" ">
            <marc:subfield code="a">Berlin</marc:subfield>
            <marc:subfield code="c">1999</marc:subfield>
          </marc:datafield>
        </marc:record>
      </mets:xmlData>
    </mets:mdWrap>
  </mets:dmdSec>
  <mets:fileSec>
    <mets:fileGrp>
      <mets:file MIMETYPE="application/pdf">
        <mets:FLocat LOCTYPE="URL" xlink:href="https://example.org/file.pdf"/>
      </mets:file>
    </mets:fileGrp>
  </mets:fileSec>
</mets:mets>`

func TestDetectMETS(t *testing.T) {
	if !detect(marcSample) {
		t.Fatal("detect returned false")
	}
	if detect("kein mets hier") {
		t.Fatal("detect returned true for unrelated text")
	}
}

func TestImportMARCInsideMETS(t *testing.T) {
	items := importMARC(`<marc:record xmlns:marc="http://www.loc.gov/MARC21/slim">
  <marc:leader>00000nam a2200000   4500</marc:leader>
  <marc:datafield tag="245" ind1="1" ind2="0">
    <marc:subfield code="a">Ein Testtitel</marc:subfield>
  </marc:datafield>
</marc:record>`)
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0]["title"] != "Ein Testtitel" {
		t.Errorf("title = %v", items[0]["title"])
	}
}

func TestCreateAttachments(t *testing.T) {
	doc, err := parseXML(marcSample)
	if err != nil {
		t.Fatal(err)
	}
	metsNodes := doc.descendantsLocal("mets")
	if len(metsNodes) != 1 {
		t.Fatalf("got %d mets nodes, want 1", len(metsNodes))
	}
	attachments := createAttachments(metsNodes[0])
	if len(attachments) != 1 {
		t.Fatalf("got %d attachments, want 1", len(attachments))
	}
	if attachments[0].url != "https://example.org/file.pdf" || attachments[0].title != "PDF" {
		t.Errorf("attachment = %+v", attachments[0])
	}
}
