package wordint

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type noteDocOp struct {
	kind string
	text string
}

type noteTestDoc struct {
	*cmdDocument

	opsMu sync.Mutex
	ops   []noteDocOp
}

func newNoteTestDoc() *noteTestDoc {
	return &noteTestDoc{cmdDocument: CmdFakeDoc()}
}

func (d *noteTestDoc) InsertText(html string) error {
	d.opsMu.Lock()
	d.ops = append(d.ops, noteDocOp{kind: "text", text: html})
	d.opsMu.Unlock()
	return nil
}

func (d *noteTestDoc) InsertField(fieldType string, noteType int) (Field, error) {
	f, err := d.cmdDocument.InsertField(fieldType, noteType)
	if err != nil {
		return nil, err
	}
	d.opsMu.Lock()
	d.ops = append(d.ops, noteDocOp{kind: "field"})
	d.opsMu.Unlock()
	return f, nil
}

func (d *noteTestDoc) recordedOps() []noteDocOp {
	d.opsMu.Lock()
	defer d.opsMu.Unlock()
	return append([]noteDocOp(nil), d.ops...)
}

func noteTestSpan(rawJSON, preview string) string {
	return `<span class="citation" data-citation="` + url.PathEscape(rawJSON) + `">(<span class="citation-item">` + preview + `</span>)</span>`
}

func TestParseNoteSegmentsMultiParagraphAndCitations(t *testing.T) {
	c1 := `{"citationItems":[{"uris":["http://zotero.org/users/1/items/AAA"],"locator":"12","label":"page"}],"properties":{}}`
	c2 := `{"citationItems":[{"uris":["http://zotero.org/users/1/items/BBB"],"suppress-author":true}],"properties":{}}`
	html := `<div data-schema-version="9"><p>First paragraph cites ` +
		noteTestSpan(c1, "Author A, 2020, p. 12") +
		` in context.</p><p>Second paragraph cites <strong>` +
		noteTestSpan(c2, "2021") +
		`</strong> at the end.</p></div>`

	segs := ParseNoteSegments(html)
	if len(segs) != 5 {
		t.Fatalf("segments = %d, want 5: %+v", len(segs), segs)
	}
	if segs[0].Citation != nil || segs[0].Text != "First paragraph cites " {
		t.Fatalf("seg[0] = %+v", segs[0])
	}
	if segs[1].Citation == nil || len(segs[1].Citation.CitationItems) != 1 {
		t.Fatalf("seg[1] = %+v", segs[1])
	}
	if segs[1].Citation.CitationItems[0].URIs[0] != "http://zotero.org/users/1/items/AAA" ||
		segs[1].Citation.CitationItems[0].Locator != "12" ||
		segs[1].Citation.CitationItems[0].Label != "page" {
		t.Fatalf("seg[1] item = %+v", segs[1].Citation.CitationItems[0])
	}
	if segs[2].Citation != nil || segs[2].Text != " in context.\nSecond paragraph cites " {
		t.Fatalf("seg[2] = %+v", segs[2])
	}
	if segs[3].Citation == nil || len(segs[3].Citation.CitationItems) != 1 {
		t.Fatalf("seg[3] = %+v", segs[3])
	}
	if segs[3].Citation.CitationItems[0].URIs[0] != "http://zotero.org/users/1/items/BBB" ||
		!segs[3].Citation.CitationItems[0].SuppressAuthor {
		t.Fatalf("seg[3] item = %+v", segs[3].Citation.CitationItems[0])
	}
	if segs[4].Citation != nil || segs[4].Text != " at the end." {
		t.Fatalf("seg[4] = %+v", segs[4])
	}
}

func TestParseNoteSegmentsPlainTextAndEmpty(t *testing.T) {
	if got := ParseNoteSegments(""); len(got) != 0 {
		t.Fatalf("empty html produced %+v", got)
	}
	if got := ParseNoteSegments(`<div data-schema-version="9"><p></p></div>`); len(got) != 0 {
		t.Fatalf("blank html produced %+v", got)
	}
	plain := ParseNoteSegments(`<div data-schema-version="9"><p>First line</p><p>Second line</p></div>`)
	if len(plain) != 1 || plain[0].Citation != nil || plain[0].Text != "First line\nSecond line" {
		t.Fatalf("plain = %+v", plain)
	}
}

func TestCmdAddNoteConvertsCitationsAndRefreshesBib(t *testing.T) {
	uriA := "http://zotero.org/users/1/items/AAA"
	uriB := "http://zotero.org/users/1/items/BBB"
	doc := newNoteTestDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "{Bibliography}")

	env := CmdEnv(t, doc.cmdDocument)
	env.open = &cmdOpener{docs: []Document{doc}}
	env.lib.items = []*Item{
		CmdItem(11, "AAA", uriA),
		CmdItem(12, "BBB", uriB),
	}
	env.rend.fn = func(req RenderRequest) (*RenderResult, error) {
		res := &RenderResult{Clusters: map[string]string{}}
		for _, c := range req.Clusters {
			parts := make([]string, 0, len(c.Items))
			for _, it := range c.Items {
				p := it.ID
				if it.Locator != "" {
					p += ":" + it.Locator
				}
				parts = append(parts, p)
			}
			res.Clusters[c.ID] = "(" + strings.Join(parts, "; ") + ")"
		}
		if req.Bibliography {
			b := &RenderedBibliography{Params: map[string]any{"bibstart": "", "bibend": ""}}
			for _, item := range req.Items {
				id := sessionIDString(item["id"])
				b.Entries = append(b.Entries, RenderedEntry{ID: id, Text: "条目" + id})
			}
			res.Bibliography = b
		}
		return res, nil
	}

	c1 := `{"citationItems":[{"uris":["` + uriA + `"],"locator":"12","label":"page"}],"properties":{}}`
	c2 := `{"citationItems":[{"uris":["` + uriB + `"]}],"properties":{}}`
	noteHTML := `<div data-schema-version="9"><p>Alpha ` + noteTestSpan(c1, "AAA, p. 12") + ` middle.</p><p>Beta ` + noteTestSpan(c2, "BBB") + ` omega.</p></div>`

	var gotNoteID int64
	svc := NewService(Deps{
		Opener:       env.open,
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
		SelectNoteDialog: func(ctx context.Context) (int64, bool, error) {
			return 42, true, nil
		},
		NoteContent: func(ctx context.Context, noteID int64) (string, error) {
			gotNoteID = noteID
			return noteHTML, nil
		},
	})
	defer svc.Close()

	svc.Exec("fake", "addNote", "doc1", "0")
	env.waitCloses(t, 1)

	if gotNoteID != 42 {
		t.Fatalf("NoteContent noteID = %d, want 42", gotNoteID)
	}
	ops := doc.recordedOps()
	if len(ops) != 5 {
		t.Fatalf("ops = %+v, want 5", ops)
	}
	wantKinds := []string{"text", "field", "text", "field", "text"}
	for i, k := range wantKinds {
		if ops[i].kind != k {
			t.Fatalf("op[%d] kind = %q, want %q: %+v", i, ops[i].kind, k, ops)
		}
	}
	if ops[0].text != "Alpha " || ops[2].text != " middle.<br>Beta " || ops[4].text != " omega." {
		t.Fatalf("text ops = %q | %q | %q", ops[0].text, ops[2].text, ops[4].text)
	}

	fields, err := doc.Fields(FieldTypeField)
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 3 {
		t.Fatalf("fields = %d, want 3 (1 bib + 2 citations)", len(fields))
	}
	f1 := fields[1].(*fakeField)
	f2 := fields[2].(*fakeField)
	if f1.text != "(11:12)" || f2.text != "(12)" {
		t.Fatalf("formatted field texts = %q, %q", f1.text, f2.text)
	}
	fc1, err := DecodeFieldCode(f1.code)
	if err != nil || fc1.Kind != FieldCitation || fc1.Citation == nil || fc1.Citation.CitationID == "" {
		t.Fatalf("field 1 code = %+v, err=%v", fc1, err)
	}
	if len(fc1.Citation.CitationItems) != 1 || fc1.Citation.CitationItems[0].Locator != "12" {
		t.Fatalf("field 1 items = %+v", fc1.Citation.CitationItems)
	}
	fc2, err := DecodeFieldCode(f2.code)
	if err != nil || fc2.Kind != FieldCitation || fc2.Citation == nil || fc2.Citation.CitationID == "" {
		t.Fatalf("field 2 code = %+v, err=%v", fc2, err)
	}
	if fc1.Citation.CitationID == fc2.Citation.CitationID {
		t.Fatalf("duplicate citationID %q", fc1.Citation.CitationID)
	}
	if !strings.Contains(bib.text, "条目11") || !strings.Contains(bib.text, "条目12") {
		t.Fatalf("bibliography not refreshed: %q", bib.text)
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("unexpected errors: alerts=%+v errs=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdAddNoteCancelledLeavesDocumentUntouched(t *testing.T) {
	doc := newNoteTestDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc.cmdDocument)
	env.open = &cmdOpener{docs: []Document{doc}}
	contentCalled := false
	svc := NewService(Deps{
		Opener:       env.open,
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
		SelectNoteDialog: func(ctx context.Context) (int64, bool, error) {
			return 0, false, nil
		},
		NoteContent: func(ctx context.Context, noteID int64) (string, error) {
			contentCalled = true
			return "", nil
		},
	})
	defer svc.Close()

	svc.Exec("fake", "addNote", "doc1", "0")
	env.waitCloses(t, 1)

	if contentCalled {
		t.Fatal("NoteContent should not be called when dialog is cancelled")
	}
	if len(doc.recordedOps()) != 0 || len(doc.fields) != 0 || len(doc.dataWrites) != 0 {
		t.Fatalf("document modified on cancel: ops=%+v fields=%d writes=%d", doc.recordedOps(), len(doc.fields), len(doc.dataWrites))
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("unexpected errors: alerts=%+v errs=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestCmdAddNotePlainTextWithoutCitations(t *testing.T) {
	doc := newNoteTestDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	env := CmdEnv(t, doc.cmdDocument)
	env.open = &cmdOpener{docs: []Document{doc}}
	svc := NewService(Deps{
		Opener:       env.open,
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
		SelectNoteDialog: func(ctx context.Context) (int64, bool, error) {
			return 7, true, nil
		},
		NoteContent: func(ctx context.Context, noteID int64) (string, error) {
			return `<div data-schema-version="9"><p>First line</p><p>Second line</p></div>`, nil
		},
	})
	defer svc.Close()

	svc.Exec("fake", "addNote", "doc1", "0")
	env.waitCloses(t, 1)

	ops := doc.recordedOps()
	if len(ops) != 1 || ops[0].kind != "text" || ops[0].text != "First line<br>Second line" {
		t.Fatalf("ops = %+v", ops)
	}
	if len(doc.fields) != 0 {
		t.Fatalf("unexpected fields: %d", len(doc.fields))
	}
	if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
		t.Fatalf("unexpected errors: alerts=%+v errs=%+v", doc.alerts, env.errs.snapshot())
	}
}

func TestParseNoteSegmentsPreservesMathFormula(t *testing.T) {
	html := `<div data-schema-version="9"><p>公式 <span class="math">$E = mc^2$</span> 结束</p><pre class="math">$$\sum_{i=1}^n x_i$$</pre></div>`
	segs := ParseNoteSegments(html)
	if len(segs) != 1 || segs[0].Citation != nil {
		t.Fatalf("segments = %+v", segs)
	}
	want := "公式 E = mc² 结束\n∑ᵢ₌₁ⁿ xᵢ"
	if segs[0].Text != want {
		t.Fatalf("ParseNoteSegments math text = %q, want %q", segs[0].Text, want)
	}
}
