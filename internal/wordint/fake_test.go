package wordint

import (
	"context"
	"strings"
)

type fakeField struct {
	doc       *fakeDocument
	fieldType string
	code      string
	text      string
	noteIndex int

	deleted     bool
	removedCode bool
	selected    bool

	setTextCalls int
	setCodeCalls int
	richFlags    []bool
}

func FakeDocNew() *fakeDocument {
	return &fakeDocument{}
}

func FakeDocAddField(doc *fakeDocument, fieldType, code, text string) *fakeField {
	f := &fakeField{doc: doc, fieldType: fieldType, code: code, text: text}
	if f.fieldType == "" {
		f.fieldType = FieldTypeField
	}
	doc.fields = append(doc.fields, f)
	return f
}

func (f *fakeField) Delete() error {
	f.deleted = true
	return nil
}

func (f *fakeField) RemoveCode() error {
	f.removedCode = true
	f.code = ""
	return nil
}

func (f *fakeField) Select() error {
	f.selected = true
	return nil
}

func (f *fakeField) SetText(text string, isRich bool) error {
	f.setTextCalls++
	f.richFlags = append(f.richFlags, isRich)
	f.text = text
	return nil
}

func (f *fakeField) Text() (string, error) { return f.text, nil }

func (f *fakeField) SetCode(code string) error {
	f.setCodeCalls++
	f.code = code
	return nil
}

func (f *fakeField) Code() (string, error) { return f.code, nil }

func (f *fakeField) NoteIndex() (int, error) { return f.noteIndex, nil }

func (f *fakeField) IsAdjacentToNext() (bool, error) { return false, nil }

func (f *fakeField) Equals(other Field) (bool, error) {
	o, ok := other.(*fakeField)
	return ok && o == f, nil
}

func (f *fakeField) Close() {}

type fakeAlert struct {
	text    string
	icon    int
	buttons int
}

type fakeConvert struct {
	fields    []Field
	fieldType string
	noteTypes []int
}

type fakeDocument struct {
	fields []*fakeField
	data   string

	alerts     []fakeAlert
	answers    []int
	bibStyles  []BibStyle
	converts   []fakeConvert
	dataWrites []string
}

func (d *fakeDocument) Activate() error { return nil }

func (d *fakeDocument) DisplayAlert(text string, icon, buttons int) (int, error) {
	d.alerts = append(d.alerts, fakeAlert{text: text, icon: icon, buttons: buttons})
	if len(d.answers) == 0 {
		return 0, nil
	}
	a := d.answers[0]
	d.answers = d.answers[1:]
	return a, nil
}

func (d *fakeDocument) CanInsertField(fieldType string) (bool, error) { return true, nil }

func (d *fakeDocument) CursorInField(fieldType string) (Field, error) { return nil, nil }

func (d *fakeDocument) DocumentData() (string, error) { return d.data, nil }

func (d *fakeDocument) SetDocumentData(data string) error {
	d.data = data
	d.dataWrites = append(d.dataWrites, data)
	return nil
}

func (d *fakeDocument) InsertField(fieldType string, noteType int) (Field, error) {
	return FakeDocAddField(d, fieldType, "TEMP", ""), nil
}

func (d *fakeDocument) Fields(fieldType string) ([]Field, error) {
	if fieldType == "" {
		fieldType = FieldTypeField
	}
	out := make([]Field, 0, len(d.fields))
	for _, f := range d.fields {
		if f.deleted || f.fieldType != fieldType {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

func (d *fakeDocument) Convert(fields []Field, toFieldType string, noteTypes []int) error {
	d.converts = append(d.converts, fakeConvert{
		fields:    append([]Field(nil), fields...),
		fieldType: toFieldType,
		noteTypes: append([]int(nil), noteTypes...),
	})
	for _, f := range fields {
		if ff, ok := f.(*fakeField); ok {
			ff.fieldType = toFieldType
		}
	}
	return nil
}

func (d *fakeDocument) SetBibliographyStyle(style BibStyle) error {
	d.bibStyles = append(d.bibStyles, style)
	return nil
}

func (d *fakeDocument) InsertText(html string) error { return nil }

func (d *fakeDocument) ConvertPlaceholdersToFields(placeholders []string, noteType int, fieldType string) ([]Field, error) {
	return nil, nil
}

func (d *fakeDocument) ExportDocument(fieldType, importInstructions string) error { return nil }

func (d *fakeDocument) ImportDocument(fieldType string) (bool, error) { return false, nil }

func (d *fakeDocument) Cleanup() error { return nil }

func (d *fakeDocument) Complete() error { return nil }

func (d *fakeDocument) Close() {}

type fakeLibrary struct {
	items []*Item
}

func FakeLibItem(id int64, key string, uris ...string) *Item {
	return &Item{ID: id, Key: key, URIs: uris, CSL: map[string]any{"id": id, "type": "book", "title": key}}
}

func (l *fakeLibrary) ItemByID(ctx context.Context, id int64) (*Item, error) {
	for _, it := range l.items {
		if it.ID == id {
			return it, nil
		}
	}
	return nil, nil
}

func (l *fakeLibrary) ItemByURIs(ctx context.Context, uris []string) (*Item, error) {
	for _, it := range l.items {
		for _, u := range it.URIs {
			for _, want := range uris {
				if u == want {
					return it, nil
				}
			}
		}
	}
	return nil, nil
}

type fakeRenderer struct {
	info     StyleInfo
	infoErr  error
	requests []RenderRequest
	fn       func(RenderRequest) (*RenderResult, error)
}

func (r *fakeRenderer) Render(ctx context.Context, req RenderRequest) (*RenderResult, error) {
	r.requests = append(r.requests, req)
	if r.fn != nil {
		return r.fn(req)
	}
	res := &RenderResult{Clusters: map[string]string{}}
	for _, c := range req.Clusters {
		ids := make([]string, 0, len(c.Items))
		for _, it := range c.Items {
			ids = append(ids, it.ID)
		}
		res.Clusters[c.ID] = "(" + strings.Join(ids, "; ") + ")"
	}
	if req.Bibliography {
		bib := &RenderedBibliography{Params: map[string]any{
			"bibstart": "", "bibend": "", "entryspacing": 1, "linespacing": 1,
			"maxoffset": 36, "second-field-align": "flush",
		}}
		for _, item := range req.Items {
			id := sessionIDString(item["id"])
			bib.Entries = append(bib.Entries, RenderedEntry{ID: id, Text: "条目" + id})
		}
		for _, id := range req.Uncited {
			bib.Entries = append(bib.Entries, RenderedEntry{ID: id, Text: "条目" + id})
		}
		res.Bibliography = bib
	}
	return res, nil
}

func (r *fakeRenderer) StyleInfo(ctx context.Context, styleID, locale string) (StyleInfo, error) {
	return r.info, r.infoErr
}

type fakeDialogs struct {
	prefs      DocPrefs
	prefsOK    bool
	prefsCalls int
	prefsFirst []bool
	prefsCur   []DocPrefs

	editResult []BibEditEntry
	editOK     bool
	editCalls  int
}

func (d *fakeDialogs) Citation(ctx context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
	return nil, false, nil
}

func (d *fakeDialogs) DocPrefs(ctx context.Context, cur DocPrefs, first bool) (DocPrefs, bool, error) {
	d.prefsCalls++
	d.prefsFirst = append(d.prefsFirst, first)
	d.prefsCur = append(d.prefsCur, cur)
	return d.prefs, d.prefsOK, nil
}

func (d *fakeDialogs) EditBibliography(ctx context.Context, entries []BibEditEntry) ([]BibEditEntry, bool, error) {
	d.editCalls++
	return d.editResult, d.editOK, nil
}
