//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/translate/native"
)

func exportOptionFixture(t *testing.T) (*App, connector.Item, int64) {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.st.SetPref("autoRenameFiles", "false")
	cid := addColl(t, a, "COLL0001", "Poesía")
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle", Title: "A Study of Things", Collections: []string{"COLL0001"},
		Tags:  []connector.Tag{{Tag: "poesía"}},
		Extra: map[string]any{"date": "2020", "publicationTitle": "Journal of Testing"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "note", ParentItem: saved[0].Key, Note: "<p>Nota con acentos: poesía</p>",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: saved[0].Key}, copyFixture(t, "plain.pdf", "study.pdf"), false); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return a, saved[0], cid
}

func exportOptionDialog(a *App, choice string) *exportDialog {
	d := &exportDialog{name: "Poesía", formats: a.exportFormats(), choice: choice, saved: map[string]any{}}
	for _, f := range d.formats {
		d.labels = append(d.labels, f.label)
	}
	a.imp.exp = d
	return d
}

func TestExportOptionsChangeOutput(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	bib := exportFormatByLabel(t, a, "BibTeX")
	ctx := context.Background()
	notesOff := map[string]any{optExportNotes: false, optExportFileData: false, optExportCharset: "UTF-8"}
	noNotes := filepath.Join(t.TempDir(), "sin-notas.bib")
	if _, err := a.runExportWith(ctx, ids, nil, bib, notesOff, noNotes); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(noNotes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Nota con acentos") {
		t.Fatalf("notes exported with the option off:\n%s", data)
	}
	notesOn := map[string]any{optExportNotes: true, optExportFileData: false, optExportCharset: "UTF-8"}
	withNotes := filepath.Join(t.TempDir(), "con-notas.bib")
	if _, err := a.runExportWith(ctx, ids, nil, bib, notesOn, withNotes); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(withNotes)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Nota con acentos") {
		t.Fatalf("notes missing with the option on:\n%s", data)
	}
}

func TestExportCharsetOption(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	ctx := context.Background()
	ris := exportFormatByLabel(t, a, "RIS")
	cases := []struct {
		charset string
		prefix  []byte
		keyword []byte
	}{
		{"UTF-8", nil, []byte("KW  - poesía")},
		{"UTF-8xBOM", nil, []byte("KW  - poesía")},
		{"windows-1252", nil, []byte("KW  - poes\xeda")},
	}
	for _, tc := range cases {
		out := filepath.Join(t.TempDir(), "refs.ris")
		opts := map[string]any{optExportNotes: true, optExportFileData: false, optExportCharset: tc.charset}
		if _, err := a.runExportWith(ctx, ids, nil, ris, opts, out); err != nil {
			t.Fatalf("%s: %v", tc.charset, err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if tc.prefix != nil && !bytes.HasPrefix(data, tc.prefix) {
			t.Fatalf("%s: no BOM: %q", tc.charset, data[:8])
		}
		if !bytes.Contains(data, tc.keyword) {
			t.Fatalf("%s: %q missing from:\n%q", tc.charset, tc.keyword, data)
		}
	}
	bib := exportFormatByLabel(t, a, "BibTeX")
	escaped := filepath.Join(t.TempDir(), "latin.bib")
	opts := map[string]any{optExportNotes: false, optExportFileData: false, optExportCharset: "windows-1252"}
	if _, err := a.runExportWith(ctx, ids, nil, bib, opts, escaped); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(escaped)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`poes{\'i}a`)) {
		t.Fatalf("BibTeX did not see windows-1252:\n%s", data)
	}
}
