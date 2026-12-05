package wordint

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	codecCitationPrefix     = "ITEM CSL_CITATION"
	codecBibliographyPrefix = "BIBL"
	codecBibliographySuffix = "CSL_BIBLIOGRAPHY"
	codecSchemaURL          = "https://github.com/citation-style-language/schema/raw/master/csl-citation.json"
)

func DecodeFieldCode(code string) (FieldCode, error) {
	head := codecHead(code)
	switch {
	case head == "":
		return FieldCode{}, nil
	case head == "TEMP":
		return FieldCode{Kind: FieldTemp}, nil
	case strings.HasPrefix(head, "ITEM"),
		strings.HasPrefix(head, "CITATION"),
		strings.HasPrefix(head, "CSL_CITATION"):
		body, ok := codecJSONBody(code)
		if !ok {
			return FieldCode{}, fmt.Errorf("wordint: citation field: missing json")
		}
		var d CitationData
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			return FieldCode{}, fmt.Errorf("wordint: citation field: %w", err)
		}
		return FieldCode{Kind: FieldCitation, Citation: &d}, nil
	case strings.HasPrefix(head, "BIBL"),
		strings.HasPrefix(head, "CSL_BIBLIOGRAPHY"):
		body, ok := codecJSONBody(code)
		if !ok {
			return FieldCode{}, fmt.Errorf("wordint: bibliography field: missing json")
		}
		var d BibliographyData
		if err := json.Unmarshal([]byte(body), &d); err != nil {
			return FieldCode{}, fmt.Errorf("wordint: bibliography field: %w", err)
		}
		return FieldCode{Kind: FieldBibliography, Bibliography: &d}, nil
	}
	return FieldCode{}, nil
}

func EncodeCitation(d *CitationData) (string, error) {
	var v CitationData
	if d != nil {
		v = *d
	}
	if v.Schema == "" {
		v.Schema = codecSchemaURL
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return codecCitationPrefix + " " + string(b), nil
}

func EncodeBibliography(d *BibliographyData) (string, error) {
	var v BibliographyData
	if d != nil {
		v = *d
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return codecBibliographyPrefix + " " + string(b) + " " + codecBibliographySuffix, nil
}

func codecHead(code string) string {
	s := strings.TrimSpace(code)
	if i := strings.IndexByte(s, '{'); i >= 0 {
		s = s[:i]
	}
	fields := strings.Fields(s)
	kept := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.EqualFold(f, "ADDIN") {
			continue
		}
		kept = append(kept, f)
	}
	return strings.TrimPrefix(strings.ToUpper(strings.Join(kept, " ")), "ZOTERO_")
}

func codecJSONBody(code string) (string, bool) {
	start := strings.IndexByte(code, '{')
	end := strings.LastIndexByte(code, '}')
	if start < 0 || end < start {
		return "", false
	}
	return code[start : end+1], true
}

type codecObj struct {
	buf   bytes.Buffer
	count int
	err   error
}

func newCodecObj() *codecObj {
	o := &codecObj{}
	o.buf.WriteByte('{')
	return o
}

func (o *codecObj) put(name string, v any) {
	if o.err != nil {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		o.err = err
		return
	}
	if o.count > 0 {
		o.buf.WriteByte(',')
	}
	o.count++
	o.buf.WriteString(strconv.Quote(name))
	o.buf.WriteByte(':')
	o.buf.Write(b)
}

func (o *codecObj) finish() ([]byte, error) {
	if o.err != nil {
		return nil, o.err
	}
	o.buf.WriteByte('}')
	return o.buf.Bytes(), nil
}

func codecDecode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

func codecFields(data []byte) (map[string]json.RawMessage, error) {
	var f map[string]json.RawMessage
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	if f == nil {
		f = map[string]json.RawMessage{}
	}
	return f, nil
}

func codecTake(f map[string]json.RawMessage, name string) json.RawMessage {
	if raw, ok := f[name]; ok {
		return raw
	}
	for k, raw := range f {
		if strings.EqualFold(k, name) {
			return raw
		}
	}
	return nil
}

func codecKnown(known map[string]bool, key string) bool {
	if known[key] {
		return true
	}
	for k := range known {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}

func codecString(raw json.RawMessage) string {
	var v any
	if codecDecode(raw, &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}

func codecInt(raw json.RawMessage) int {
	var v any
	if codecDecode(raw, &v) != nil {
		return 0
	}
	return codecValueInt(v)
}

func codecValueInt(v any) int {
	switch v := v.(type) {
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

func codecBool(raw json.RawMessage) bool {
	var v any
	if codecDecode(raw, &v) != nil {
		return false
	}
	return codecValueBool(v)
}

func codecValueBool(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case string:
		return v == "1" || strings.EqualFold(v, "true")
	case json.Number:
		n, _ := v.Int64()
		return n != 0
	case float64:
		return v != 0
	case int:
		return v != 0
	}
	return false
}

func codecCollectExtra(f map[string]json.RawMessage, known map[string]bool, extra map[string]any) (map[string]any, error) {
	for k, raw := range f {
		if codecKnown(known, k) {
			continue
		}
		var v any
		if err := codecDecode(raw, &v); err != nil {
			return nil, err
		}
		if extra == nil {
			extra = map[string]any{}
		}
		extra[k] = v
	}
	return extra, nil
}

func codecPutExtra(o *codecObj, extra map[string]any, emitted map[string]bool) {
	keys := make([]string, 0, len(extra))
	for k := range extra {
		if codecKnown(emitted, k) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		o.put(k, extra[k])
	}
}

var codecCitationItemKnown = map[string]bool{
	"id": true, "uris": true, "uri": true, "itemData": true,
	"locator": true, "label": true, "locatorType": true,
	"prefix": true, "suffix": true,
	"suppress-author": true, "suppressAuthor": true, "author-only": true,
}

func (d *CitationItemData) UnmarshalJSON(data []byte) error {
	f, err := codecFields(data)
	if err != nil {
		return err
	}
	*d = CitationItemData{}
	if raw := codecTake(f, "id"); raw != nil {
		if err := codecDecode(raw, &d.ID); err != nil {
			return err
		}
	}
	if raw := codecTake(f, "uris"); raw != nil {
		if err := codecDecode(raw, &d.URIs); err != nil {
			return err
		}
	}
	if raw := codecTake(f, "uri"); raw != nil {
		var one string
		var many []string
		if err := codecDecode(raw, &one); err == nil {
			d.URIs = codecAppendURI(d.URIs, one)
		} else if err := codecDecode(raw, &many); err == nil {
			for _, u := range many {
				d.URIs = codecAppendURI(d.URIs, u)
			}
		}
	}
	if raw := codecTake(f, "itemData"); raw != nil {
		if err := codecDecode(raw, &d.ItemData); err != nil {
			return err
		}
	}
	d.Locator = codecString(codecTake(f, "locator"))
	d.Label = codecString(codecTake(f, "label"))
	if d.Label == "" {
		d.Label = codecString(codecTake(f, "locatorType"))
	}
	d.Prefix = codecString(codecTake(f, "prefix"))
	d.Suffix = codecString(codecTake(f, "suffix"))
	d.SuppressAuthor = codecBool(codecTake(f, "suppress-author")) ||
		codecBool(codecTake(f, "suppressAuthor"))
	d.AuthorOnly = codecBool(codecTake(f, "author-only"))
	d.Extra, err = codecCollectExtra(f, codecCitationItemKnown, nil)
	return err
}

func (d CitationItemData) MarshalJSON() ([]byte, error) {
	o := newCodecObj()
	if d.ID != nil {
		o.put("id", d.ID)
	}
	if len(d.URIs) > 0 {
		o.put("uris", d.URIs)
	}
	if len(d.ItemData) > 0 {
		o.put("itemData", d.ItemData)
	}
	if d.Locator != "" {
		o.put("locator", d.Locator)
	}
	if d.Label != "" {
		o.put("label", d.Label)
	}
	if d.SuppressAuthor {
		o.put("suppress-author", true)
	}
	if d.AuthorOnly {
		o.put("author-only", true)
	}
	if d.Prefix != "" {
		o.put("prefix", d.Prefix)
	}
	if d.Suffix != "" {
		o.put("suffix", d.Suffix)
	}
	codecPutExtra(o, d.Extra, codecCitationItemKnown)
	return o.finish()
}

func codecAppendURI(uris []string, uri string) []string {
	if uri == "" {
		return uris
	}
	for _, u := range uris {
		if u == uri {
			return uris
		}
	}
	return append(uris, uri)
}

var codecCitationPropertiesKnown = map[string]bool{
	"formattedCitation": true, "plainCitation": true, "noteIndex": true,
	"custom": true, "dontUpdate": true, "field": true,
}

func (p *CitationProperties) UnmarshalJSON(data []byte) error {
	f, err := codecFields(data)
	if err != nil {
		return err
	}
	*p = CitationProperties{}
	p.FormattedCitation = codecString(codecTake(f, "formattedCitation"))
	p.PlainCitation = codecString(codecTake(f, "plainCitation"))
	p.NoteIndex = codecInt(codecTake(f, "noteIndex"))
	p.Custom = codecString(codecTake(f, "custom"))
	p.DontUpdate = codecBool(codecTake(f, "dontUpdate"))
	p.Extra, err = codecCollectExtra(f, codecCitationPropertiesKnown, nil)
	return err
}

func (p CitationProperties) MarshalJSON() ([]byte, error) {
	o := newCodecObj()
	if p.Custom != "" {
		o.put("custom", p.Custom)
	}
	codecPutExtra(o, p.Extra, codecCitationPropertiesKnown)
	if p.FormattedCitation != "" {
		o.put("formattedCitation", p.FormattedCitation)
	}
	if p.PlainCitation != "" {
		o.put("plainCitation", p.PlainCitation)
	}
	if p.DontUpdate {
		o.put("dontUpdate", true)
	}
	o.put("noteIndex", p.NoteIndex)
	return o.finish()
}

var codecCitationKnown = map[string]bool{
	"citationID": true, "properties": true, "citationItems": true, "schema": true,
}

func (d *CitationData) UnmarshalJSON(data []byte) error {
	f, err := codecFields(data)
	if err != nil {
		return err
	}
	*d = CitationData{}
	d.CitationID = codecString(codecTake(f, "citationID"))
	if raw := codecTake(f, "properties"); raw != nil {
		if err := json.Unmarshal(raw, &d.Properties); err != nil {
			return err
		}
	}
	if raw := codecTake(f, "citationItems"); raw != nil {
		if err := codecDecode(raw, &d.CitationItems); err != nil {
			return err
		}
	}
	d.Schema = codecString(codecTake(f, "schema"))
	d.Extra, err = codecCollectExtra(f, codecCitationKnown, nil)
	return err
}

func (d CitationData) MarshalJSON() ([]byte, error) {
	o := newCodecObj()
	if d.CitationID != "" {
		o.put("citationID", d.CitationID)
	}
	o.put("properties", d.Properties)
	items := d.CitationItems
	if items == nil {
		items = []CitationItemData{}
	}
	o.put("citationItems", items)
	if d.Schema != "" {
		o.put("schema", d.Schema)
	}
	codecPutExtra(o, d.Extra, codecCitationKnown)
	return o.finish()
}

var codecBibliographyKnown = map[string]bool{
	"uncited": true, "omitted": true, "custom": true,
}

func (d *BibliographyData) UnmarshalJSON(data []byte) error {
	f, err := codecFields(data)
	if err != nil {
		return err
	}
	*d = BibliographyData{}
	if raw := codecTake(f, "uncited"); raw != nil {
		if err := codecDecode(raw, &d.Uncited); err != nil {
			return err
		}
	}
	if raw := codecTake(f, "omitted"); raw != nil {
		if err := codecDecode(raw, &d.Omitted); err != nil {
			return err
		}
	}
	if raw := codecTake(f, "custom"); raw != nil {
		if err := codecDecode(raw, &d.Custom); err != nil {
			return err
		}
	}
	d.Extra, err = codecCollectExtra(f, codecBibliographyKnown, nil)
	return err
}

func (d BibliographyData) MarshalJSON() ([]byte, error) {
	o := newCodecObj()
	o.put("uncited", codecStringLists(d.Uncited))
	o.put("omitted", codecStringLists(d.Omitted))
	custom := d.Custom
	if custom == nil {
		custom = [][]any{}
	}
	o.put("custom", custom)
	codecPutExtra(o, d.Extra, codecBibliographyKnown)
	return o.finish()
}

func codecStringLists(lists [][]string) [][]string {
	if lists == nil {
		return [][]string{}
	}
	return lists
}

var codecPrefsKnown = map[string]bool{
	"fieldType": true, "noteType": true,
	"automaticJournalAbbreviations": true, "delayCitationUpdates": true,
	"bidirectionalLinks": true,
}

func ParseDocumentData(s string) (*DocumentData, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	if s == "" {
		return &DocumentData{Version: 4}, nil
	}
	if strings.HasPrefix(s, "<") {
		return codecParseDocumentDataXML(s)
	}
	return codecParseDocumentDataJSON(s)
}

func codecParseDocumentDataJSON(s string) (*DocumentData, error) {
	f, err := codecFields([]byte(s))
	if err != nil {
		return nil, fmt.Errorf("wordint: document data: %w", err)
	}
	d := &DocumentData{}
	d.SessionID = codecString(codecTake(f, "sessionID"))
	d.ZoteroVersion = codecString(codecTake(f, "zoteroVersion"))
	d.Version = codecInt(codecTake(f, "dataVersion"))
	if raw := codecTake(f, "style"); raw != nil {
		sf, err := codecFields(raw)
		if err != nil {
			return nil, fmt.Errorf("wordint: document data style: %w", err)
		}
		d.Prefs.StyleID = codecString(codecTake(sf, "styleID"))
		d.Prefs.Locale = codecString(codecTake(sf, "locale"))
		d.HasBib = codecBool(codecTake(sf, "hasBibliography"))
		d.BibSet = codecBool(codecTake(sf, "bibliographyStyleHasBeenSet"))
	}
	if raw := codecTake(f, "prefs"); raw != nil {
		pf, err := codecFields(raw)
		if err != nil {
			return nil, fmt.Errorf("wordint: document data prefs: %w", err)
		}
		d.Prefs.FieldType = codecString(codecTake(pf, "fieldType"))
		d.Prefs.NoteType = codecInt(codecTake(pf, "noteType"))
		d.Prefs.AutoAbbreviate = codecBool(codecTake(pf, "automaticJournalAbbreviations"))
		d.Prefs.DelayUpdates = codecBool(codecTake(pf, "delayCitationUpdates"))
		d.Prefs.BidirectionalLinks = codecBool(codecTake(pf, "bidirectionalLinks"))
		d.Extra, err = codecCollectExtra(pf, codecPrefsKnown, nil)
		if err != nil {
			return nil, fmt.Errorf("wordint: document data prefs: %w", err)
		}
	}
	return d, nil
}

func codecParseDocumentDataXML(s string) (*DocumentData, error) {
	var doc struct {
		DataVersion   string `xml:"data-version,attr"`
		ZoteroVersion string `xml:"zotero-version,attr"`
		Session       []struct {
			ID string `xml:"id,attr"`
		} `xml:"session"`
		Style []struct {
			ID     string `xml:"id,attr"`
			Locale string `xml:"locale,attr"`
			HasBib string `xml:"hasBibliography,attr"`
			BibSet string `xml:"bibliographyStyleHasBeenSet,attr"`
		} `xml:"style"`
		Prefs []struct {
			Pref []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:"value,attr"`
			} `xml:"pref"`
		} `xml:"prefs"`
	}
	if err := xml.Unmarshal([]byte(s), &doc); err != nil {
		return nil, fmt.Errorf("wordint: document data: %w", err)
	}
	d := &DocumentData{Version: 2, ZoteroVersion: doc.ZoteroVersion}
	if d.ZoteroVersion == "" {
		d.ZoteroVersion = "2.0"
	}
	if n, err := strconv.Atoi(strings.TrimSpace(doc.DataVersion)); err == nil {
		d.Version = n
	}
	if len(doc.Session) > 0 {
		d.SessionID = doc.Session[0].ID
	}
	if len(doc.Style) > 0 {
		d.Prefs.StyleID = doc.Style[0].ID
		d.Prefs.Locale = doc.Style[0].Locale
		d.HasBib = codecValueBool(doc.Style[0].HasBib)
		d.BibSet = codecValueBool(doc.Style[0].BibSet)
	}
	if len(doc.Prefs) > 0 {
		for _, p := range doc.Prefs[0].Pref {
			var v any
			switch p.Value {
			case "true":
				v = true
			case "false":
				v = false
			default:
				v = p.Value
			}
			switch strings.ToLower(p.Name) {
			case "fieldtype":
				d.Prefs.FieldType = p.Value
			case "notetype":
				d.Prefs.NoteType = codecValueInt(v)
			case "automaticjournalabbreviations":
				d.Prefs.AutoAbbreviate = codecValueBool(v)
			case "delaycitationupdates":
				d.Prefs.DelayUpdates = codecValueBool(v)
			case "bidirectionallinks":
				d.Prefs.BidirectionalLinks = codecValueBool(v)
			default:
				if d.Extra == nil {
					d.Extra = map[string]any{}
				}
				d.Extra[p.Name] = v
			}
		}
	}
	return d, nil
}

func (d *DocumentData) Serialize() (string, error) {
	style := newCodecObj()
	if d.Prefs.StyleID != "" {
		style.put("styleID", d.Prefs.StyleID)
	}
	if d.Prefs.Locale != "" {
		style.put("locale", d.Prefs.Locale)
	}
	style.put("hasBibliography", d.HasBib)
	style.put("bibliographyStyleHasBeenSet", d.BibSet)
	styleJSON, err := style.finish()
	if err != nil {
		return "", err
	}
	prefs := newCodecObj()
	if d.Prefs.FieldType != "" {
		prefs.put("fieldType", d.Prefs.FieldType)
	}
	prefs.put("noteType", d.Prefs.NoteType)
	prefs.put("automaticJournalAbbreviations", d.Prefs.AutoAbbreviate)
	prefs.put("delayCitationUpdates", d.Prefs.DelayUpdates)
	if d.Prefs.BidirectionalLinks {
		prefs.put("bidirectionalLinks", true)
	}
	codecPutExtra(prefs, d.Extra, codecPrefsKnown)
	prefsJSON, err := prefs.finish()
	if err != nil {
		return "", err
	}
	doc := newCodecObj()
	doc.put("style", json.RawMessage(styleJSON))
	doc.put("prefs", json.RawMessage(prefsJSON))
	doc.put("sessionID", d.SessionID)
	doc.put("zoteroVersion", d.ZoteroVersion)
	doc.put("dataVersion", 4)
	b, err := doc.finish()
	if err != nil {
		return "", err
	}
	return string(b), nil
}
