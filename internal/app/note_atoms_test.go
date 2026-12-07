package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func notesWithCitations(t *testing.T) (*App, int64, string) {
	t.Helper()
	a, ids := annotationsFixture(t)
	parent := ids[0]
	a.addNoteFromAnnotations(parent)
	parentKey, err := a.st.ItemKey(parent)
	if err != nil {
		t.Fatal(err)
	}
	kids, err := a.st.Children(context.Background(), 1, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kids {
		if k.Data.ItemType != "note" {
			continue
		}
		id, err := a.st.ItemIDByKey(1, k.Key)
		if err != nil || id == 0 {
			t.Fatal(err)
		}
		n, err := a.st.Note(id)
		if err != nil {
			t.Fatal(err)
		}
		return a, id, n.HTML
	}
	t.Fatal("no note made from the annotations")
	return nil, 0, ""
}

func openNoteForTest(t *testing.T, a *App, parent, id int64) *ui.Tester {
	t.Helper()
	a.expandItem(parent)
	a.openChildNote(id)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 860)
	frames(tt, 2)
	if a.ned == nil || a.ned.id != id {
		t.Fatalf("editor %+v, want note %d", a.ned, id)
	}
	a.ned.focusEditor()
	frames(tt, 3)
	return tt
}

func citationIndex(t *testing.T, doc *richtext.Document) int {
	t.Helper()
	for i, r := range []rune(doc.Text().String()) {
		if r == richtext.ObjectReplacement {
			return i
		}
	}
	t.Fatal("no citation atom in the note")
	return -1
}

func citationAttachments(t *testing.T, e *noteEditor) []*richtext.Attachment {
	t.Helper()
	var out []*richtext.Attachment
	for _, p := range e.note.Text.Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomCitation {
				out = append(out, r.Attributes.Attachment)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no citation atoms")
	}
	return out
}

func TestCitationAtomRoundTripsThroughSaving(t *testing.T) {
	if newNoteHTML("<p>x</p>", nil) == "" {
		t.Skip("WP-3b: reader_notehtml/reader_annot_merge 还没迁")
	}
	a, id, html := notesWithCitations(t)
	tt := openNoteForTest(t, a, a.kid[id].Parent, id)
	text := a.ned.doc.Text()
	i := citationIndex(t, a.ned.doc)
	a.ned.doc.SetSelection(i+2, i+2)
	tt.Frame()
	tt.Type("x")
	tt.Frame()
	a.ned.doc.SetSelection(i+3, i+3)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if got := a.ned.doc.Text().String(); got != text.String() {
		t.Fatalf("typing beside the citation changed the note: %q", got)
	}
	if got := a.ned.note.HTML(a.ned.doc.Text()); got != html {
		t.Fatalf("saved note differs:\n got %s\nwant %s", got, html)
	}
	if err := a.ned.save(a.st, a.noteHub()); err != nil {
		t.Fatal(err)
	}
	n, err := a.st.Note(id)
	if err != nil {
		t.Fatal(err)
	}
	if n.HTML != html {
		t.Fatalf("stored note differs:\n got %s\nwant %s", n.HTML, html)
	}
}

func imageAtom(t *testing.T, e *noteEditor) *richtext.Attachment {
	t.Helper()
	for _, p := range e.note.Text.Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomImage {
				return r.Attributes.Attachment
			}
		}
	}
	t.Fatal("no image atom")
	return nil
}

func TestImageAtomPaintsFromStorage(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	if err := st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{
		Key: "ITEM0001", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "book", "title": "Book", "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"},
	}); err != nil {
		t.Fatal(err)
	}
	parent := itemIDByKey(t, &App{st: st}, "ITEM0001")
	id, err := st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	html := `<div data-schema-version="9"><p><img data-attachment-key="IMGKEY01" width="40" height="30"></p></div>`
	if err := st.SaveNote(id, html); err != nil {
		t.Fatal(err)
	}
	e := loadNoteEditor(st, &noteHub{}, id)
	at := imageAtom(t, e)
	if at.Image != nil || at.Name != "图片" || at.Width != 40 || at.Height != 30 {
		t.Fatalf("missing image: image %v name %q %vx%v", at.Image != nil, at.Name, at.Width, at.Height)
	}

	err = st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: "IMGKEY01", Version: 1, Synced: true, Data: map[string]any{
		"itemType": "attachment", "parentItem": "ITEM0001", "linkMode": "imported_image", "contentType": "image/png", "filename": "pic.png",
	}})
	if err != nil {
		t.Fatal(err)
	}
	pic := filepath.Join(dir, "storage", "IMGKEY01", "pic.png")
	if err := os.MkdirAll(filepath.Dir(pic), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pic, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	e = loadNoteEditor(st, &noteHub{}, id)
	if at := imageAtom(t, e); at.Image == nil {
		t.Fatal("image not loaded from storage")
	}
}
