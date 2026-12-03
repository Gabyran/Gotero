package wordint

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func SessionTestDeps(doc *fakeDocument, lib *fakeLibrary, rend *fakeRenderer, dlgs *fakeDialogs) Deps {
	return Deps{
		Library:      lib,
		Renderer:     rend,
		Dialogs:      dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
	}
}

func SessionTestDocData(t *testing.T, styleID string, noteType int) string {
	t.Helper()
	d := &DocumentData{
		Prefs:   DocPrefs{StyleID: styleID, Locale: "zh-CN", FieldType: FieldTypeField, NoteType: noteType},
		HasBib:  true,
		Version: 4,
	}
	out, err := d.Serialize()
	if err != nil {
		t.Fatalf("Serialize: %v", err)
	}
	return out
}

func SessionTestCitationCode(t *testing.T, d *CitationData) string {
	t.Helper()
	code, err := EncodeCitation(d)
	if err != nil {
		t.Fatalf("EncodeCitation: %v", err)
	}
	return code
}

func SessionTestBibCode(t *testing.T, d *BibliographyData) string {
	t.Helper()
	code, err := EncodeBibliography(d)
	if err != nil {
		t.Fatalf("EncodeBibliography: %v", err)
	}
	return code
}

func SessionTestItemData(uris []string) CitationItemData {
	return CitationItemData{URIs: uris}
}

func SessionTestCitationData(id, formatted, plain string, items ...CitationItemData) *CitationData {
	d := &CitationData{CitationID: id, CitationItems: items}
	d.Properties.FormattedCitation = formatted
	d.Properties.PlainCitation = plain
	return d
}

func TestSessionInitNewDocumentShowsDocPrefs(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	lib := &fakeLibrary{}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{
		prefs:   DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField},
		prefsOK: true,
	}
	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")

	ok, err := s.Init(ctx, false, false)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if !ok {
		t.Fatal("Init returned false")
	}
	if dlgs.prefsCalls != 1 {
		t.Fatalf("DocPrefs calls = %d, want 1", dlgs.prefsCalls)
	}
	if !dlgs.prefsFirst[0] {
		t.Fatal("DocPrefs first = false, want true")
	}
	if dlgs.prefsCur[0].StyleID != "s1" {
		t.Fatalf("DocPrefs cur style = %q, want s1", dlgs.prefsCur[0].StyleID)
	}
	if s.Data.Prefs.StyleID != "s1" {
		t.Fatalf("session style = %q, want s1", s.Data.Prefs.StyleID)
	}
	if !s.StyleHasBibliography() {
		t.Fatal("StyleHasBibliography = false, want true")
	}
	if s.IsNoteStyle() {
		t.Fatal("IsNoteStyle = true, want false")
	}
	if doc.dataWrites != nil {
		t.Fatal("Init wrote document data")
	}
}

func TestSessionInitRequireNeedsFields(t *testing.T) {
	doc := FakeDocNew()
	rend := &fakeRenderer{}
	dlgs := &fakeDialogs{prefsOK: true}
	s := NewSession(SessionTestDeps(doc, &fakeLibrary{}, rend, dlgs), doc, "fake")

	ok, err := s.Init(context.Background(), true, true)
	if ok {
		t.Fatal("Init returned true")
	}
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("Init error = %v, want *UserError", err)
	}
	if ue.Text == "" {
		t.Fatal("UserError has empty text")
	}
	if dlgs.prefsCalls != 0 {
		t.Fatalf("DocPrefs calls = %d, want 0", dlgs.prefsCalls)
	}
}

func TestSessionRenderRequestKeepsDocumentOrder(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{
		FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA"),
		FakeLibItem(22, "BBB", "http://zotero.org/users/1/items/BBB"),
	}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	first := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	second := SessionTestCitationData("c2", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/BBB"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, first), "")
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, second), "")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	if len(rend.requests) != 1 {
		t.Fatalf("render requests = %d, want 1", len(rend.requests))
	}
	req := rend.requests[0]
	if len(req.Clusters) != 2 {
		t.Fatalf("clusters = %d, want 2", len(req.Clusters))
	}
	if req.Clusters[0].ID != "c1" || req.Clusters[1].ID != "c2" {
		t.Fatalf("cluster order = %q,%q", req.Clusters[0].ID, req.Clusters[1].ID)
	}
	if req.Clusters[0].Items[0].ID != "11" || req.Clusters[1].Items[0].ID != "22" {
		t.Fatalf("render item ids = %q,%q, want 11,22", req.Clusters[0].Items[0].ID, req.Clusters[1].Items[0].ID)
	}
	if len(req.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(req.Items))
	}
	if sessionIDString(req.Items[0]["id"]) != "11" {
		t.Fatalf("item 0 id = %v, want 11", req.Items[0]["id"])
	}
	if req.Format != FormatRTF {
		t.Fatalf("format = %q, want %q", req.Format, FormatRTF)
	}
}

func TestSessionOnlyChangedFieldsGetText(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	item := SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"})
	same := SessionTestCitationData("c1", "(11)", "(11)", item)
	changed := SessionTestCitationData("c2", "(旧)", "(旧)", item)
	stable := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, same), "(11)")
	stale := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, changed), "(旧)")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	if stable.setTextCalls != 0 {
		t.Fatalf("unchanged field SetText calls = %d, want 0", stable.setTextCalls)
	}
	if stale.setTextCalls != 1 {
		t.Fatalf("changed field SetText calls = %d, want 1", stale.setTextCalls)
	}
	if stale.text != "(11)" {
		t.Fatalf("changed field text = %q, want (11)", stale.text)
	}
	if len(doc.alerts) != 0 {
		t.Fatalf("alerts = %d, want 0", len(doc.alerts))
	}
}

func TestSessionManualEditPrompts(t *testing.T) {
	ctx := context.Background()
	run := func(t *testing.T, answer int) (*fakeField, *fakeDocument, *Session) {
		doc := FakeDocNew()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		doc.answers = []int{answer}
		lib := &fakeLibrary{items: []*Item{FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}}
		rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
		dlgs := &fakeDialogs{prefsOK: true}
		cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
		field := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "手改过的文字")
		s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
		if _, err := s.Init(ctx, false, true); err != nil {
			t.Fatalf("Init: %v", err)
		}
		if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
			t.Fatalf("UpdateFromDocument: %v", err)
		}
		if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
			t.Fatalf("UpdateDocument: %v", err)
		}
		return field, doc, s
	}

	keep, doc, s := run(t, 0)
	if len(doc.alerts) != 1 {
		t.Fatalf("alerts = %d, want 1", len(doc.alerts))
	}
	if doc.alerts[0].icon != DialogIconCaution {
		t.Fatalf("alert icon = %d, want caution", doc.alerts[0].icon)
	}
	if doc.alerts[0].buttons != DialogButtonsYesNo {
		t.Fatalf("alert buttons = %d, want yes/no", doc.alerts[0].buttons)
	}
	if keep.setTextCalls != 0 {
		t.Fatalf("SetText calls = %d, want 0", keep.setTextCalls)
	}
	if keep.text != "手改过的文字" {
		t.Fatalf("text = %q, want untouched", keep.text)
	}
	if !s.Citations()[0].Data.Properties.DontUpdate {
		t.Fatal("dontUpdate = false, want true")
	}
	if !keep.selected {
		t.Fatal("field was not selected before prompting")
	}

	drop, _, _ := run(t, 1)
	if drop.setTextCalls != 1 {
		t.Fatalf("SetText calls = %d, want 1", drop.setTextCalls)
	}
	if drop.text != "(11)" {
		t.Fatalf("text = %q, want (11)", drop.text)
	}
}

func TestSessionDuplicateCitationIDRegenerated(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{
		FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA"),
		FakeLibItem(22, "BBB", "http://zotero.org/users/1/items/BBB"),
	}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	one := SessionTestCitationData("dup", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	two := SessionTestCitationData("dup", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/BBB"}))
	first := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, one), "")
	second := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, two), "")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	cits := s.Citations()
	if len(cits) != 2 {
		t.Fatalf("citations = %d, want 2", len(cits))
	}
	if cits[0].Data.CitationID == cits[1].Data.CitationID {
		t.Fatalf("citation ids both %q", cits[0].Data.CitationID)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	firstCode, _ := first.Code()
	secondCode, _ := second.Code()
	if !strings.Contains(firstCode, cits[0].Data.CitationID) {
		t.Fatalf("first code %q missing id %q", firstCode, cits[0].Data.CitationID)
	}
	if !strings.Contains(secondCode, cits[1].Data.CitationID) {
		t.Fatalf("second code %q missing id %q", secondCode, cits[1].Data.CitationID)
	}
}

func TestSessionMissingItemUsesEmbeddedData(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	item := CitationItemData{
		URIs:     []string{"http://zotero.org/users/1/items/GONE"},
		ItemData: map[string]any{"type": "book", "title": "嵌入的文献"},
	}
	cd := SessionTestCitationData("c1", "", "", item)
	field := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if len(doc.alerts) != 0 {
		t.Fatalf("alerts = %d, want 0", len(doc.alerts))
	}
	cits := s.Citations()
	if got := sessionIDString(cits[0].Data.CitationItems[0].ID); got != "embedded_1" {
		t.Fatalf("citation item id = %q, want embedded_1", got)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	code, _ := field.Code()
	if !strings.Contains(code, `"id":"embedded_1"`) {
		t.Fatalf("code %q missing embedded id", code)
	}
	if !strings.Contains(code, "嵌入的文献") {
		t.Fatalf("code %q missing embedded itemData", code)
	}
	if got := rend.requests[0].Clusters[0].Items[0].ID; got != "embedded_1" {
		t.Fatalf("render item id = %q, want embedded_1", got)
	}
}

func TestSessionMissingItemWithoutDataAsksDelete(t *testing.T) {
	ctx := context.Background()
	build := func(answer int) (*fakeDocument, *fakeField, *Session) {
		doc := FakeDocNew()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		doc.answers = []int{answer}
		rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
		dlgs := &fakeDialogs{prefsOK: true}
		cd := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/GONE"}))
		field := FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")
		s := NewSession(SessionTestDeps(doc, &fakeLibrary{}, rend, dlgs), doc, "fake")
		if _, err := s.Init(ctx, false, true); err != nil {
			t.Fatalf("Init: %v", err)
		}
		return doc, field, s
	}

	doc, field, s := build(0)
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if len(doc.alerts) != 1 {
		t.Fatalf("alerts = %d, want 1", len(doc.alerts))
	}
	if !strings.Contains(doc.alerts[0].text, "找不到") {
		t.Fatalf("alert text = %q", doc.alerts[0].text)
	}
	if doc.alerts[0].buttons != DialogButtonsYesNo {
		t.Fatalf("alert buttons = %d, want yes/no", doc.alerts[0].buttons)
	}
	if len(s.Citations()) != 0 {
		t.Fatalf("citations = %d, want 0", len(s.Citations()))
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	if !field.deleted {
		t.Fatal("field was not deleted")
	}

	_, _, s2 := build(1)
	if err := s2.UpdateFromDocument(ctx, ForceCitationsFalse); !errors.Is(err, ErrUserCancelled) {
		t.Fatalf("UpdateFromDocument error = %v, want ErrUserCancelled", err)
	}
}

func TestSessionBibliographyWrittenAndStyleSetOnce(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	cd := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")
	bib := FakeDocAddField(doc, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "旧参考文献")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, true, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	if bib.setTextCalls != 1 {
		t.Fatalf("bibliography SetText calls = %d, want 1", bib.setTextCalls)
	}
	if !strings.Contains(bib.text, "条目11") {
		t.Fatalf("bibliography text = %q", bib.text)
	}
	if !bib.richFlags[0] {
		t.Fatal("bibliography text was not sent as rich text")
	}
	if len(doc.bibStyles) != 1 {
		t.Fatalf("SetBibliographyStyle calls = %d, want 1", len(doc.bibStyles))
	}
	style := doc.bibStyles[0]
	if len(style.TabStops) != 1 || style.TabStops[0] != 4344 {
		t.Fatalf("bibliography tab stops = %v, want [4344]", style.TabStops)
	}
	if style.FirstLineIndent != -4344 || style.BodyIndent != 4344 {
		t.Fatalf("bibliography indents = %d/%d, want -4320/4320", style.FirstLineIndent, style.BodyIndent)
	}
	if style.LineSpacing != 240 || style.EntrySpacing != 240 {
		t.Fatalf("bibliography spacing = %d/%d, want 240/240", style.LineSpacing, style.EntrySpacing)
	}
	if !s.Data.BibSet {
		t.Fatal("BibSet = false after writing bibliography")
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, true, false); err != nil {
		t.Fatalf("second UpdateDocument: %v", err)
	}
	if len(doc.bibStyles) != 1 {
		t.Fatalf("SetBibliographyStyle calls = %d after refresh, want 1", len(doc.bibStyles))
	}
}

func TestSessionConvertOnNoteTypeChange(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}}
	rend := &fakeRenderer{info: StyleInfo{Class: "note", HasBibliography: true}}
	dlgs := &fakeDialogs{
		prefs:   DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField, NoteType: NoteEndnote},
		prefsOK: true,
	}
	cd := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")
	FakeDocAddField(doc, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "参考文献")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	ok, err := s.SetDocPrefs(ctx)
	if err != nil {
		t.Fatalf("SetDocPrefs: %v", err)
	}
	if !ok {
		t.Fatal("SetDocPrefs returned false")
	}
	if dlgs.prefsFirst[0] {
		t.Fatal("DocPrefs first = true, want false")
	}
	if len(doc.converts) != 1 {
		t.Fatalf("Convert calls = %d, want 1", len(doc.converts))
	}
	conv := doc.converts[0]
	if conv.fieldType != FieldTypeField {
		t.Fatalf("convert field type = %q", conv.fieldType)
	}
	if len(conv.noteTypes) != 1 || conv.noteTypes[0] != NoteEndnote {
		t.Fatalf("convert note types = %v", conv.noteTypes)
	}
	if s.Data.Prefs.NoteType != NoteEndnote {
		t.Fatalf("note type = %d, want endnote", s.Data.Prefs.NoteType)
	}
	if !s.IsNoteStyle() {
		t.Fatal("IsNoteStyle = false, want true")
	}
}

func TestSessionWritesDocumentDataOnce(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA")}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	cd := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("UpdateDocument: %v", err)
	}
	if len(doc.dataWrites) != 1 {
		t.Fatalf("document data writes = %d, want 1", len(doc.dataWrites))
	}
	if !strings.Contains(doc.dataWrites[0], `"sessionID":"`+s.sessionID+`"`) {
		t.Fatalf("document data = %q", doc.dataWrites[0])
	}
	if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
		t.Fatalf("second UpdateDocument: %v", err)
	}
	if len(doc.dataWrites) != 1 {
		t.Fatalf("document data writes = %d after refresh, want 1", len(doc.dataWrites))
	}
}

func TestSessionAddPendingCitationKeepsDocumentOrder(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{
		FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA"),
		FakeLibItem(22, "BBB", "http://zotero.org/users/1/items/BBB"),
	}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	one := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	two := SessionTestCitationData("c3", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/BBB"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, one), "")
	middle := FakeDocAddField(doc, FieldTypeField, "", "")
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, two), "")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	pending := &SessionCitation{
		Field: middle,
		Data:  SessionTestCitationData("new1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"})),
	}
	s.AddPendingCitation(pending)
	cits := s.Citations()
	if len(cits) != 3 {
		t.Fatalf("citations = %d, want 3", len(cits))
	}
	eq, _ := cits[1].Field.Equals(middle)
	if !eq {
		t.Fatal("pending citation was not inserted by document position")
	}
	if cits[2].Data.CitationID != "c3" {
		t.Fatalf("last citation = %q, want c3", cits[2].Data.CitationID)
	}
}

func TestSessionSetBibliographyEditAppliesChanges(t *testing.T) {
	ctx := context.Background()
	doc := FakeDocNew()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	lib := &fakeLibrary{items: []*Item{
		FakeLibItem(11, "AAA", "http://zotero.org/users/1/items/AAA"),
		FakeLibItem(22, "BBB", "http://zotero.org/users/1/items/BBB"),
	}}
	rend := &fakeRenderer{info: StyleInfo{Class: "in-text", HasBibliography: true}}
	dlgs := &fakeDialogs{prefsOK: true}

	cd := SessionTestCitationData("c1", "", "", SessionTestItemData([]string{"http://zotero.org/users/1/items/AAA"}))
	FakeDocAddField(doc, FieldTypeField, SessionTestCitationCode(t, cd), "")
	bibData := &BibliographyData{Uncited: [][]string{{"http://zotero.org/users/1/items/BBB"}}}
	bib := FakeDocAddField(doc, FieldTypeField, SessionTestBibCode(t, bibData), "参考文献")

	s := NewSession(SessionTestDeps(doc, lib, rend, dlgs), doc, "fake")
	if _, err := s.Init(ctx, false, true); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		t.Fatalf("UpdateFromDocument: %v", err)
	}
	entries, apply, err := s.SetBibliographyEdit(s.Bibliographies()[0])
	if err != nil {
		t.Fatalf("SetBibliographyEdit: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if len(s.bibUncited) != 1 || s.bibUncited[0] != "22" {
		t.Fatalf("uncited = %v, want [22]", s.bibUncited)
	}
	updated := []BibEditEntry{
		{ID: "11", Text: "条目11", Custom: "自定义条目"},
		{ID: "22", Text: "条目22"},
	}
	if err := apply(updated); err != nil {
		t.Fatalf("apply: %v", err)
	}
	bd := s.Bibliographies()[0].Data
	if len(bd.Custom) != 1 {
		t.Fatalf("custom = %v, want 1 entry", bd.Custom)
	}
	if len(bd.Omitted) != 0 {
		t.Fatalf("omitted = %v, want none", bd.Omitted)
	}
	if len(bd.Uncited) != 1 || bd.Uncited[0][0] != "http://zotero.org/users/1/items/BBB" {
		t.Fatalf("uncited = %v", bd.Uncited)
	}
	code, _ := bib.Code()
	if !strings.Contains(code, "自定义条目") {
		t.Fatalf("bibliography code = %q", code)
	}
	if err := apply([]BibEditEntry{{ID: "11", Omitted: true}}); err != nil {
		t.Fatalf("apply omitted: %v", err)
	}
	if len(bd.Omitted) != 1 || bd.Omitted[0][0] != "http://zotero.org/users/1/items/AAA" {
		t.Fatalf("omitted = %v", bd.Omitted)
	}
}
