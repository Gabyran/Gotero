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
