package wordint

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const CodecCitationSample = `ZOTERO_ITEM CSL_CITATION {"citationID":"a1b2c3d4","properties":{"formattedCitation":"(张, 2020)","plainCitation":"(张, 2020)","noteIndex":0,"custom":"my-custom","unsorted":true},"citationItems":[{"id":1000000,"uris":["http://zotero.org/users/1/items/ABCD2345"],"itemData":{"id":"http://zotero.org/users/1/items/ABCD2345","type":"book","title":"中文书名","author":[{"family":"张","given":"三"}],"issued":{"date-parts":[[2020]]}},"locator":"12-14","label":"page","suppress-author":true,"prefix":"见 ","suffix":"，尤其是第三章","ignoreRetraction":true}],"schema":"https://github.com/citation-style-language/schema/raw/master/csl-citation.json","unknownTop":1}`

const CodecBibliographySample = `ZOTERO_BIBL {"uncited":[["http://zotero.org/users/1/items/AAAA1111"]],"omitted":[["http://zotero.org/users/1/items/BBBB2222"]],"custom":[[["http://zotero.org/users/1/items/CCCC3333"],"自定义条目 & <text>"]],"unknownBibl":true} CSL_BIBLIOGRAPHY`

const CodecDocumentDataSample = `{"style":{"styleID":"http://www.zotero.org/styles/apa","locale":"zh-CN","hasBibliography":true,"bibliographyStyleHasBeenSet":true},"prefs":{"fieldType":"Field","noteType":0,"automaticJournalAbbreviations":true,"delayCitationUpdates":false,"dontAskDelayCitationUpdates":true},"sessionID":"AbCdEfGh","zoteroVersion":"7.0.0","dataVersion":4}`

func CodecDecodeField(t *testing.T, code string) FieldCode {
	t.Helper()
	fc, err := DecodeFieldCode(code)
	if err != nil {
		t.Fatalf("DecodeFieldCode(%q): %v", code, err)
	}
	return fc
}

func CodecEncodeCitationField(t *testing.T, d *CitationData) string {
	t.Helper()
	code, err := EncodeCitation(d)
	if err != nil {
		t.Fatalf("EncodeCitation: %v", err)
	}
	return code
}

func CodecEncodeBibliographyField(t *testing.T, d *BibliographyData) string {
	t.Helper()
	code, err := EncodeBibliography(d)
	if err != nil {
		t.Fatalf("EncodeBibliography: %v", err)
	}
	return code
}

func CodecParseDoc(t *testing.T, s string) *DocumentData {
	t.Helper()
	d, err := ParseDocumentData(s)
	if err != nil {
		t.Fatalf("ParseDocumentData(%q): %v", s, err)
	}
	return d
}

func CodecSerializeDoc(t *testing.T, d *DocumentData) string {
	t.Helper()
	s, err := d.Serialize()
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	return s
}

func CodecJSONText(t *testing.T, code string) string {
	t.Helper()
	start := strings.IndexByte(code, '{')
	end := strings.LastIndexByte(code, '}')
	if start < 0 || end < start {
		t.Fatalf("no json body in %q", code)
	}
	return code[start : end+1]
}

func TestCodecDecodeCitation(t *testing.T) {
	fc := CodecDecodeField(t, CodecCitationSample)
	if fc.Kind != FieldCitation || fc.Citation == nil {
		t.Fatalf("kind = %v, citation = %v", fc.Kind, fc.Citation)
	}
	d := fc.Citation
	if d.CitationID != "a1b2c3d4" {
		t.Errorf("citationID = %q", d.CitationID)
	}
	if d.Properties.FormattedCitation != "(张, 2020)" || d.Properties.PlainCitation != "(张, 2020)" {
		t.Errorf("properties = %+v", d.Properties)
	}
	if d.Properties.Custom != "my-custom" {
		t.Errorf("custom = %q", d.Properties.Custom)
	}
	if unsorted, ok := d.Properties.Extra["unsorted"].(bool); !ok || !unsorted {
		t.Errorf("properties extra = %v", d.Properties.Extra)
	}
	if len(d.CitationItems) != 1 {
		t.Fatalf("items = %d", len(d.CitationItems))
	}
	it := d.CitationItems[0]
	if _, ok := it.ID.(json.Number); !ok {
		t.Errorf("id type = %T", it.ID)
	}
	if it.Locator != "12-14" || it.Label != "page" {
		t.Errorf("locator = %q label = %q", it.Locator, it.Label)
	}
	if !it.SuppressAuthor || it.AuthorOnly {
		t.Errorf("suppress-author = %v author-only = %v", it.SuppressAuthor, it.AuthorOnly)
	}
	if it.Prefix != "见 " || it.Suffix != "，尤其是第三章" {
		t.Errorf("prefix = %q suffix = %q", it.Prefix, it.Suffix)
	}
	if title, _ := it.ItemData["title"].(string); title != "中文书名" {
		t.Errorf("itemData title = %v", it.ItemData["title"])
	}
	if keep, ok := it.Extra["ignoreRetraction"].(bool); !ok || !keep {
		t.Errorf("item extra = %v", it.Extra)
	}
	if v, ok := d.Extra["unknownTop"].(json.Number); !ok || v.String() != "1" {
		t.Errorf("citation extra = %v", d.Extra)
	}
}

func TestCodecCitationRoundTrip(t *testing.T) {
	fc := CodecDecodeField(t, CodecCitationSample)
	code := CodecEncodeCitationField(t, fc.Citation)
	if !strings.HasPrefix(code, "ITEM CSL_CITATION {") {
		t.Fatalf("code = %q", code)
	}
	for _, want := range []string{
		`"citationID":"a1b2c3d4"`,
		`"id":1000000`,
		`"title":"中文书名"`,
		`[[2020]]`,
		`"suppress-author":true`,
		`"ignoreRetraction":true`,
		`"unknownTop":1`,
		`"unsorted":true`,
		`"schema":"https://github.com/citation-style-language/schema/raw/master/csl-citation.json"`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("code missing %s: %s", want, code)
		}
	}
	if strings.Contains(code, "1e+06") || strings.Contains(code, "1e+6") {
		t.Errorf("id encoded in exponent form: %s", code)
	}
	if !json.Valid([]byte(CodecJSONText(t, code))) {
		t.Errorf("code json invalid: %s", code)
	}
	again := CodecDecodeField(t, code)
	if !reflect.DeepEqual(fc.Citation, again.Citation) {
		t.Errorf("round trip mismatch\nfirst: %+v\nsecond: %+v", fc.Citation, again.Citation)
	}
}

func TestCodecCitationPrefixes(t *testing.T) {
	body := `{"citationID":"p1","properties":{},"citationItems":[{"id":7}]}`
	codes := []string{
		"ZOTERO_ITEM CSL_CITATION " + body,
		"ADDIN ZOTERO_ITEM CSL_CITATION " + body,
		" ADDIN ZOTERO_ITEM CSL_CITATION " + body,
		"ITEM CSL_CITATION " + body,
		"CITATION " + body,
		"CSL_CITATION " + body,
		"ZOTERO_ITEM CSL_CITATION\t" + body,
	}
	for _, code := range codes {
		fc := CodecDecodeField(t, code)
		if fc.Kind != FieldCitation || fc.Citation == nil {
			t.Fatalf("%q: kind = %v", code, fc.Kind)
		}
		if fc.Citation.CitationID != "p1" || len(fc.Citation.CitationItems) != 1 {
			t.Errorf("%q: %+v", code, fc.Citation)
		}
		if got := fc.Citation.CitationItems[0].ID; got != json.Number("7") {
			t.Errorf("%q: id = %v (%T)", code, got, got)
		}
	}
}

func TestCodecCitationOldKeys(t *testing.T) {
	code := `ITEM CSL_CITATION {"citationItems":[{"id":5,"uri":"http://zotero.org/users/1/items/OLD11111","locatorType":"page","locator":"3","suppressAuthor":true}],"properties":{},"schema":"https://github.com/citation-style-language/schema/raw/master/csl-citation.json"}`
	fc := CodecDecodeField(t, code)
	if fc.Kind != FieldCitation {
		t.Fatalf("kind = %v", fc.Kind)
	}
	it := fc.Citation.CitationItems[0]
	if len(it.URIs) != 1 || it.URIs[0] != "http://zotero.org/users/1/items/OLD11111" {
		t.Errorf("uris = %v", it.URIs)
	}
	if it.Label != "page" || it.Locator != "3" || !it.SuppressAuthor {
		t.Errorf("item = %+v", it)
	}
	enc := CodecEncodeCitationField(t, fc.Citation)
	again := CodecDecodeField(t, enc)
	if !reflect.DeepEqual(fc.Citation, again.Citation) {
		t.Errorf("round trip mismatch: %s", enc)
	}
	if strings.Contains(enc, "locatorType") || strings.Contains(enc, "suppressAuthor") {
		t.Errorf("old keys written back: %s", enc)
	}
}

func TestCodecCitationStringID(t *testing.T) {
	code := `ZOTERO_ITEM CSL_CITATION {"citationID":"s1","properties":{},"citationItems":[{"id":"ABCD/SESSION1","uris":["http://zotero.org/users/1/items/ABCD2345"],"itemData":{"title":"Embedded","volume":12,"custom":{"ratio":0.5}}}],"schema":"https://github.com/citation-style-language/schema/raw/master/csl-citation.json"}`
	fc := CodecDecodeField(t, code)
	it := fc.Citation.CitationItems[0]
	if it.ID != "ABCD/SESSION1" {
		t.Errorf("id = %v (%T)", it.ID, it.ID)
	}
	enc := CodecEncodeCitationField(t, fc.Citation)
	for _, want := range []string{`"id":"ABCD/SESSION1"`, `"volume":12`, `"ratio":0.5`, `"schema":`} {
		if !strings.Contains(enc, want) {
			t.Errorf("code missing %s: %s", want, enc)
		}
	}
	again := CodecDecodeField(t, enc)
	if !reflect.DeepEqual(fc.Citation, again.Citation) {
		t.Errorf("round trip mismatch: %s", enc)
	}
}

func TestCodecCitationEmpty(t *testing.T) {
	code := CodecEncodeCitationField(t, &CitationData{})
	if code != `ITEM CSL_CITATION {"properties":{"noteIndex":0},"citationItems":[],"schema":"https://github.com/citation-style-language/schema/raw/master/csl-citation.json"}` {
		t.Errorf("code = %s", code)
	}
	fc := CodecDecodeField(t, code)
	if fc.Kind != FieldCitation || fc.Citation == nil {
		t.Fatalf("kind = %v", fc.Kind)
	}
	if len(fc.Citation.CitationItems) != 0 {
		t.Errorf("items = %v", fc.Citation.CitationItems)
	}
}

func TestCodecBibliography(t *testing.T) {
	fc := CodecDecodeField(t, CodecBibliographySample)
	if fc.Kind != FieldBibliography || fc.Bibliography == nil {
		t.Fatalf("kind = %v", fc.Kind)
	}
	b := fc.Bibliography
	if len(b.Uncited) != 1 || b.Uncited[0][0] != "http://zotero.org/users/1/items/AAAA1111" {
		t.Errorf("uncited = %v", b.Uncited)
	}
	if len(b.Omitted) != 1 || b.Omitted[0][0] != "http://zotero.org/users/1/items/BBBB2222" {
		t.Errorf("omitted = %v", b.Omitted)
	}
	if len(b.Custom) != 1 || len(b.Custom[0]) != 2 {
		t.Fatalf("custom = %v", b.Custom)
	}
	if text, _ := b.Custom[0][1].(string); text != "自定义条目 & <text>" {
		t.Errorf("custom text = %v", b.Custom[0][1])
	}
	if keep, ok := b.Extra["unknownBibl"].(bool); !ok || !keep {
		t.Errorf("extra = %v", b.Extra)
	}
	code := CodecEncodeBibliographyField(t, b)
	if !strings.HasPrefix(code, "BIBL {") || !strings.HasSuffix(code, " CSL_BIBLIOGRAPHY") {
		t.Fatalf("code = %q", code)
	}
	if !strings.Contains(code, `"unknownBibl":true`) {
		t.Errorf("unknown field lost: %s", code)
	}
	again := CodecDecodeField(t, code)
	if !reflect.DeepEqual(fc.Bibliography, again.Bibliography) {
		t.Errorf("round trip mismatch: %s", code)
	}
}

func TestCodecBibliographyPrefixes(t *testing.T) {
	body := `{"uncited":[["http://zotero.org/users/1/items/AAAA1111"]],"omitted":[],"custom":[]}`
	codes := []string{
		"ZOTERO_BIBL " + body + " CSL_BIBLIOGRAPHY",
		"ADDIN ZOTERO_BIBL " + body + " CSL_BIBLIOGRAPHY",
		"BIBL " + body + " CSL_BIBLIOGRAPHY",
		"CSL_BIBLIOGRAPHY " + body,
	}
	for _, code := range codes {
		fc := CodecDecodeField(t, code)
		if fc.Kind != FieldBibliography || fc.Bibliography == nil {
			t.Fatalf("%q: kind = %v", code, fc.Kind)
		}
		if len(fc.Bibliography.Uncited) != 1 {
			t.Errorf("%q: uncited = %v", code, fc.Bibliography.Uncited)
		}
	}
}

func TestCodecUnknownAndTemp(t *testing.T) {
	cases := []struct {
		code string
		kind FieldKind
	}{
		{"TEMP", FieldTemp},
		{"ADDIN ZOTERO_TEMP", FieldTemp},
		{"temp", FieldTemp},
		{"", FieldUnknown},
		{"PAGE 12", FieldUnknown},
		{`HYPERLINK "https://www.zotero.org/"`, FieldUnknown},
		{"ADDIN ZOTERO_BREF_ZOTERO_ITEM CSL_CITATION {}", FieldUnknown},
		{`{"citationItems":[]}`, FieldUnknown},
	}
	for _, c := range cases {
		fc, err := DecodeFieldCode(c.code)
		if err != nil {
			t.Fatalf("%q: %v", c.code, err)
		}
		if fc.Kind != c.kind {
			t.Errorf("%q: kind = %v, want %v", c.code, fc.Kind, c.kind)
		}
		if fc.Citation != nil || fc.Bibliography != nil {
			t.Errorf("%q: unexpected data %+v", c.code, fc)
		}
	}
}

func TestCodecBadJSON(t *testing.T) {
	codes := []string{
		"ZOTERO_ITEM CSL_CITATION {broken}",
		`ZOTERO_ITEM CSL_CITATION {"citationItems": }`,
		`ZOTERO_ITEM CSL_CITATION {"citationID":"x"`,
		"ZOTERO_ITEM CSL_CITATION",
		"ZOTERO_BIBL {oops} CSL_BIBLIOGRAPHY",
		`ZOTERO_BIBL ["uncited"] CSL_BIBLIOGRAPHY`,
	}
	for _, code := range codes {
		if _, err := DecodeFieldCode(code); err == nil {
			t.Errorf("%q: expected error", code)
		}
	}
}

func TestCodecDocumentDataJSON(t *testing.T) {
	d := CodecParseDoc(t, CodecDocumentDataSample)
	if d.Version != 4 {
		t.Errorf("version = %d", d.Version)
	}
	if d.SessionID != "AbCdEfGh" || d.ZoteroVersion != "7.0.0" {
		t.Errorf("session = %q version = %q", d.SessionID, d.ZoteroVersion)
	}
	if d.Prefs.StyleID != "http://www.zotero.org/styles/apa" || d.Prefs.Locale != "zh-CN" {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if !d.HasBib || !d.BibSet {
		t.Errorf("hasBib = %v bibSet = %v", d.HasBib, d.BibSet)
	}
	if d.Prefs.FieldType != "Field" || d.Prefs.NoteType != 0 {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if !d.Prefs.AutoAbbreviate || d.Prefs.DelayUpdates {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if keep, ok := d.Extra["dontAskDelayCitationUpdates"].(bool); !ok || !keep {
		t.Errorf("extra = %v", d.Extra)
	}
	out := CodecSerializeDoc(t, d)
	for _, want := range []string{
		`"dataVersion":4`,
		`"sessionID":"AbCdEfGh"`,
		`"zoteroVersion":"7.0.0"`,
		`"styleID":"http://www.zotero.org/styles/apa"`,
		`"hasBibliography":true`,
		`"bibliographyStyleHasBeenSet":true`,
		`"automaticJournalAbbreviations":true`,
		`"dontAskDelayCitationUpdates":true`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("serialized missing %s: %s", want, out)
		}
	}
	again := CodecParseDoc(t, out)
	if !reflect.DeepEqual(d, again) {
		t.Errorf("round trip mismatch\nfirst: %+v\nsecond: %+v", d, again)
	}
	if second := CodecSerializeDoc(t, again); second != out {
		t.Errorf("serialize not stable\nfirst: %s\nsecond: %s", out, second)
	}
}

func TestCodecDocumentDataOldStyleFields(t *testing.T) {
	d := CodecParseDoc(t, `{"style":{"styleID":"http://www.zotero.org/styles/chicago-note-bibliography","hasBibliography":true},"prefs":{"fieldType":"Bookmark","noteType":2},"sessionID":"s","dataVersion":4}`)
	if d.Prefs.Locale != "" {
		t.Errorf("locale = %q", d.Prefs.Locale)
	}
	if d.Prefs.FieldType != "Bookmark" || d.Prefs.NoteType != 2 {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if d.Prefs.AutoAbbreviate || d.Prefs.DelayUpdates || d.BibSet {
		t.Errorf("prefs = %+v bibSet = %v", d.Prefs, d.BibSet)
	}
	out := CodecSerializeDoc(t, d)
	if strings.Contains(out, `"locale"`) {
		t.Errorf("empty locale written: %s", out)
	}
	again := CodecParseDoc(t, out)
	if !reflect.DeepEqual(d, again) {
		t.Errorf("round trip mismatch\nfirst: %+v\nsecond: %+v", d, again)
	}
}

func TestCodecDocumentDataXML(t *testing.T) {
	xmlData := `<data data-version="3" zotero-version="5.0.93"><session id="XyZ123"/>` +
		`<style id="http://www.zotero.org/styles/apa" locale="en-US" hasBibliography="1" bibliographyStyleHasBeenSet="0"/>` +
		`<prefs><pref name="fieldType" value="Field"/><pref name="noteType" value="2"/>` +
		`<pref name="automaticJournalAbbreviations" value="true"/>` +
		`<pref name="delayCitationUpdates" value="false"/>` +
		`<pref name="somethingElse" value="42"/></prefs></data>`
	d := CodecParseDoc(t, xmlData)
	if d.Version != 3 || d.ZoteroVersion != "5.0.93" {
		t.Errorf("version = %d zoteroVersion = %q", d.Version, d.ZoteroVersion)
	}
	if d.SessionID != "XyZ123" {
		t.Errorf("session = %q", d.SessionID)
	}
	if d.Prefs.StyleID != "http://www.zotero.org/styles/apa" || d.Prefs.Locale != "en-US" {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if !d.HasBib || d.BibSet {
		t.Errorf("hasBib = %v bibSet = %v", d.HasBib, d.BibSet)
	}
	if d.Prefs.FieldType != "Field" || d.Prefs.NoteType != 2 {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if !d.Prefs.AutoAbbreviate || d.Prefs.DelayUpdates {
		t.Errorf("prefs = %+v", d.Prefs)
	}
	if v, ok := d.Extra["somethingElse"].(string); !ok || v != "42" {
		t.Errorf("extra = %v", d.Extra)
	}
	out := CodecSerializeDoc(t, d)
	if !strings.Contains(out, `"dataVersion":4`) || strings.Contains(out, `"dataVersion":3`) {
		t.Errorf("not serialized as version 4: %s", out)
	}
	again := CodecParseDoc(t, out)
	if again.Version != 4 || again.SessionID != "XyZ123" || again.Prefs.StyleID != d.Prefs.StyleID {
		t.Errorf("reparsed = %+v", again)
	}
	if !reflect.DeepEqual(d.Extra, again.Extra) {
		t.Errorf("extra mismatch\nfirst: %v\nsecond: %v", d.Extra, again.Extra)
	}
	if !again.HasBib || again.BibSet || again.Prefs.NoteType != 2 || !again.Prefs.AutoAbbreviate {
		t.Errorf("reparsed = %+v", again)
	}
}

func TestCodecDocumentDataXMLDefaults(t *testing.T) {
	d := CodecParseDoc(t, `<data><style id="http://www.zotero.org/styles/apa"/><prefs/></data>`)
	if d.Version != 2 {
		t.Errorf("version = %d", d.Version)
	}
	if d.ZoteroVersion != "2.0" {
		t.Errorf("zoteroVersion = %q", d.ZoteroVersion)
	}
	if d.HasBib || d.BibSet || d.Prefs.NoteType != 0 || d.Prefs.AutoAbbreviate {
		t.Errorf("data = %+v", d)
	}
	if out := CodecSerializeDoc(t, d); !strings.Contains(out, `"dataVersion":4`) {
		t.Errorf("out = %s", out)
	}
}

func TestCodecDocumentDataEmpty(t *testing.T) {
	for _, s := range []string{"", "   ", "\ufeff"} {
		d := CodecParseDoc(t, s)
		if d.Version != 4 {
			t.Errorf("%q: version = %d", s, d.Version)
		}
		out := CodecSerializeDoc(t, d)
		if !strings.Contains(out, `"sessionID":""`) || !strings.Contains(out, `"dataVersion":4`) {
			t.Errorf("%q: out = %s", s, out)
		}
	}
}

func TestCodecDocumentDataBad(t *testing.T) {
	for _, s := range []string{"{oops}", "<data", "[]"} {
		if d, err := ParseDocumentData(s); err == nil {
			t.Errorf("%q: expected error, got %+v", s, d)
		}
	}
}

func TestCodecDocumentDataBidirectionalLinks(t *testing.T) {
	d := CodecParseDoc(t, `{"style":{"styleID":"http://www.zotero.org/styles/apa","hasBibliography":true},"prefs":{"fieldType":"Field","noteType":0,"bidirectionalLinks":true},"sessionID":"s1","dataVersion":4}`)
	if !d.Prefs.BidirectionalLinks {
		t.Fatalf("expected BidirectionalLinks=true, got %+v", d.Prefs)
	}
	out := CodecSerializeDoc(t, d)
	if !strings.Contains(out, `"bidirectionalLinks":true`) {
		t.Fatalf("serialized missing bidirectionalLinks: %s", out)
	}
	again := CodecParseDoc(t, out)
	if !reflect.DeepEqual(d, again) {
		t.Fatalf("round trip mismatch\nfirst: %+v\nsecond: %+v", d, again)
	}
	xmlDoc := CodecParseDoc(t, `<data data-version="3"><style id="s1"/><prefs><pref name="fieldType" value="Field"/><pref name="bidirectionalLinks" value="true"/></prefs></data>`)
	if !xmlDoc.Prefs.BidirectionalLinks {
		t.Fatalf("XML parse missing BidirectionalLinks: %+v", xmlDoc.Prefs)
	}
}
