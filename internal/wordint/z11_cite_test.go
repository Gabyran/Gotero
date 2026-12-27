package wordint

import (
	"context"
	"errors"
	"testing"
)

func TestZ11UpdateDocumentRemovesBibliographyWhenLastCitationDeleted(t *testing.T) {
	t.Run("refresh-with-zero-citations", func(t *testing.T) {
		doc := CmdFakeDoc()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "条目11")
		env := CmdEnv(t, doc)
		env.rend.fn = func(req RenderRequest) (*RenderResult, error) {
			if len(req.Clusters) == 0 {
				return nil, errors.New("render should not run when no citations remain")
			}
			return &RenderResult{Clusters: map[string]string{}}, nil
		}

		env.exec("refresh")
		env.waitCloses(t, 1)

		if !bib.deleted {
			t.Fatal("expected bibliography field to be deleted when 0 citations remain")
		}
		fields, err := doc.Fields(FieldTypeField)
		if err != nil {
			t.Fatal(err)
		}
		if len(fields) != 0 {
			t.Fatalf("remaining fields = %d, want 0", len(fields))
		}
		if len(env.rend.requests) != 0 {
			t.Fatalf("render requests = %d, want 0", len(env.rend.requests))
		}
		if len(doc.alerts) != 0 || len(env.errs.snapshot()) != 0 {
			t.Fatalf("unexpected errors: alerts=%+v errs=%+v", doc.alerts, env.errs.snapshot())
		}
	})

	t.Run("session-update-clears-bib-state", func(t *testing.T) {
		ctx := context.Background()
		doc := FakeDocNew()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		bib := FakeDocAddField(doc, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), sessionEmptyBibText)
		rend := &fakeRenderer{
			info: StyleInfo{Class: "in-text", HasBibliography: true},
			fn: func(req RenderRequest) (*RenderResult, error) {
				if len(req.Clusters) == 0 {
					return nil, errors.New("render should not run when no citations remain")
				}
				return &RenderResult{Clusters: map[string]string{}}, nil
			},
		}
		dlgs := &fakeDialogs{prefsOK: true}
		s := NewSession(SessionTestDeps(doc, &fakeLibrary{}, rend, dlgs), doc, "fake")
		s.Data = &DocumentData{
			Prefs:   DocPrefs{StyleID: "s1", Locale: "zh-CN", FieldType: FieldTypeField},
			HasBib:  true,
			BibSet:  true,
			Version: 4,
		}
		if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
			t.Fatalf("UpdateFromDocument: %v", err)
		}
		if err := s.UpdateDocument(ctx, ForceCitationsFalse, false, false); err != nil {
			t.Fatalf("UpdateDocument: %v", err)
		}
		if !bib.deleted {
			t.Fatal("expected bibliography field to be deleted")
		}
		if len(s.Bibliographies()) != 0 {
			t.Fatalf("session bibliographies = %d, want 0", len(s.Bibliographies()))
		}
		if s.Data.BibSet {
			t.Fatal("expected BibSet to be reset after removing bibliography")
		}
	})

	t.Run("edit-last-citation-emptied-removes-bib", func(t *testing.T) {
		uri := "http://zotero.org/users/1/items/AAA"
		doc := CmdFakeDoc()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
		citeField := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")
		bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "条目11")
		doc.cursor = citeField

		env := CmdEnv(t, doc)
		env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
		env.dlgs.citationFn = func(_ context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
			return nil, true, nil
		}

		env.exec("editCitation")
		env.waitCloses(t, 1)

		if !citeField.deleted {
			t.Fatal("expected emptied citation field to be deleted")
		}
		if !bib.deleted {
			t.Fatal("expected bibliography field to be deleted when last citation is emptied")
		}
		fields, err := doc.Fields(FieldTypeField)
		if err != nil {
			t.Fatal(err)
		}
		if len(fields) != 0 {
			t.Fatalf("remaining fields = %d, want 0", len(fields))
		}
	})

	t.Run("edit-last-citation-cancelled-keeps-bib", func(t *testing.T) {
		uri := "http://zotero.org/users/1/items/AAA"
		doc := CmdFakeDoc()
		doc.data = SessionTestDocData(t, "s1", NoteNone)
		cd := SessionTestCitationData("c1", "(11)", "(11)", SessionTestItemData([]string{uri}))
		citeField := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestCitationCode(t, cd), "(11)")
		bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "条目11")
		doc.cursor = citeField

		env := CmdEnv(t, doc)
		env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
		env.dlgs.citationFn = func(_ context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
			return nil, false, nil
		}

		env.exec("editCitation")
		env.waitCloses(t, 1)

		if citeField.deleted || bib.deleted {
			t.Fatalf("cancelled edit should keep fields: citeDeleted=%v bibDeleted=%v", citeField.deleted, bib.deleted)
		}
	})
}

func TestZ11CmdAddNoteSwitchToCitationWithPageLocator(t *testing.T) {
	uri := "http://zotero.org/users/1/items/AAA"
	doc := CmdFakeDoc()
	doc.data = SessionTestDocData(t, "s1", NoteNone)
	bib := FakeDocAddField(doc.fakeDocument, FieldTypeField, SessionTestBibCode(t, &BibliographyData{}), "{Bibliography}")

	env := CmdEnv(t, doc)
	env.lib.items = []*Item{CmdItem(11, "AAA", uri)}
	env.rend.fn = func(req RenderRequest) (*RenderResult, error) {
		res := &RenderResult{Clusters: map[string]string{}}
		for _, c := range req.Clusters {
			res.Clusters[c.ID] = "(" + c.Items[0].ID + ":" + c.Items[0].Locator + ")"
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

	var gotReq CitationDialogRequest
	env.dlgs.citationFn = func(_ context.Context, req CitationDialogRequest) ([]CitationDialogItem, bool, error) {
		gotReq = req
		return req.Items, true, nil
	}

	svc := NewService(Deps{
		Opener:       env.open,
		Library:      env.lib,
		Renderer:     env.rend,
		Dialogs:      env.dlgs,
		DefaultStyle: func() (string, string) { return "s1", "zh-CN" },
		OnError:      env.errs.add,
		SelectNoteOrCite: func(ctx context.Context) (NoteDialogResult, bool, error) {
			return NoteDialogResult{
				SwitchToCite: true,
				CiteItems: []CitationDialogItem{
					{ItemID: 11, Locator: "42", Label: "page"},
				},
			}, true, nil
		},
	})
	defer svc.Close()

	svc.Exec("fake", "addNote", "doc1", "0")
	env.waitCloses(t, 1)

	if len(gotReq.Items) != 1 || gotReq.Items[0].ItemID != 11 || gotReq.Items[0].Locator != "42" || gotReq.Items[0].Label != "page" {
		t.Fatalf("citation dialog preset = %+v", gotReq.Items)
	}
	if gotReq.Items[0].Title != "书名AAA" || gotReq.Items[0].Year != "2020" {
		t.Fatalf("expected metadata hydrated for preset item: %+v", gotReq.Items[0])
	}
	fields, err := doc.Fields(FieldTypeField)
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2 (1 bib + 1 citation)", len(fields))
	}
	cf := fields[1].(*fakeField)
	if cf.text != "(11:42)" {
		t.Fatalf("citation field text = %q, want (11:42)", cf.text)
	}
	fc, err := DecodeFieldCode(cf.code)
	if err != nil || fc.Citation == nil || len(fc.Citation.CitationItems) != 1 {
		t.Fatalf("citation field code = %+v err=%v", fc, err)
	}
	if fc.Citation.CitationItems[0].Locator != "42" || fc.Citation.CitationItems[0].Label != "page" {
		t.Fatalf("citation item locator = %+v", fc.Citation.CitationItems[0])
	}
	if bib.deleted || bib.text == "{Bibliography}" {
		t.Fatalf("expected refreshed bibliography, got deleted=%v text=%q", bib.deleted, bib.text)
	}
}
