//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/translate/native"
)

func TestZoteroRDFBundleRoundTrip(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	src := itemByTitle(t, a.st, "A Study of Things")
	base := t.TempDir()
	out := filepath.Join(base, "Poesía.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	if _, err := a.runExport(context.Background(), ids, nil, f, true, false, true, out); err != nil {
		t.Fatal(err)
	}
	dir, _ := exportBundle(out)
	bundle := filepath.Join(dir, "Poesía.rdf")
	if _, err := os.Stat(bundle); err != nil {
		t.Fatal(err)
	}

	b, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	result, err := b.importOneFile(bundle, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.items != 2 || result.attach.Files != 1 {
		t.Fatalf("import outcome %+v", result)
	}
	st := reopen(t, b)
	parent := itemByTitle(t, st, "A Study of Things")
	if parent.Data.ItemType != "journalArticle" || parent.Data.ParentItem != "" {
		t.Fatalf("imported parent %+v", parent.Data)
	}
	kids, err := st.Children(context.Background(), 1, parent.Key)
	if err != nil {
		t.Fatal(err)
	}
	var notes []connector.Item
	for _, k := range kids {
		if k.Data.ItemType == "note" {
			notes = append(notes, k)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0].Data.Note, "Nota con acentos") {
		t.Fatalf("imported notes %+v", notes)
	}
	atts := childAttachments(t, st, parent)
	if len(atts) != 1 {
		t.Fatalf("imported %d attachments, want 1", len(atts))
	}
	att := atts[0]
	if att.Data.Title != "PDF" || att.Data.ContentType != "application/pdf" || att.Data.LinkMode != "imported_file" {
		t.Fatalf("imported attachment %+v", att.Data)
	}
	path := st.StoragePath(att.Key, att.Data.Filename)
	srcAtts := childAttachments(t, a.st, src)
	if len(srcAtts) != 1 {
		t.Fatalf("export fixture attachments %+v", srcAtts)
	}
	if got, want := fileHash(t, path), fileHash(t, a.st.StoragePath(srcAtts[0].Key, srcAtts[0].Data.Filename)); got != want {
		t.Fatalf("attachment content %s, want %s", got, want)
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatal("left a half copied file")
	}
}
