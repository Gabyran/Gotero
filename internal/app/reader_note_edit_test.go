//go:build mygo_v0_pending

package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func readerNoteApp(t *testing.T) (*App, *nativeReader, *store.Store) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	a := &App{st: st}
	r := demoReaderFor(t, st, "ATT00001", 4, nil)
	r.opts.NoteDB = st
	r.opts.NoteHub = a.noteHub()
	r.opts.OnNoteSaved = a.noteSaved
	t.Cleanup(r.close)
	r.toggleNotes()
	return a, r, st
}

func TestReaderNoteEditorSavesTypedText(t *testing.T) {
	_, r, st := readerNoteApp(t)
	tt := ui.NewTester(r.view, 1400, 900)
	settle(tt, 3)
	addItemNote(t, tt)
	settle(tt, 3)
	if r.ned == nil || r.notes.current == "" {
		t.Fatalf("note not opened in the editor: %+v", r.ned)
	}
	r.ned.focus = true
	settle(tt, 3)
	tt.Type("阅读器里写的")
	settle(tt, 1)
	if n, _ := st.Note(r.ned.id); strings.Contains(n.HTML, "阅读器里写的") {
		t.Fatal("saved before the pause")
	}
	tt.Advance(1100 * time.Millisecond)
	settle(tt, 2)
	n, err := st.Note(r.ned.id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(n.HTML, "阅读器里写的") || !strings.HasPrefix(n.HTML, `<div data-schema-version="9">`) {
		t.Fatalf("saved %q", n.HTML)
	}
	keys, err := st.UnsyncedKeys(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != r.notes.current {
		t.Errorf("pending sync %v, want %s", keys, r.notes.current)
	}
}

func noteReaderWithAnnots(t *testing.T) (*App, *nativeReader, *store.Store, annotStore) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	a := &App{st: st}
	annots := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, annots)
	r.opts.NoteDB = st
	r.opts.NoteHub = a.noteHub()
	r.opts.OnNoteSaved = a.noteSaved
	t.Cleanup(r.close)
	seedNoteAnnots(t, r, annots)
	r.toggleNotes()
	return a, r, st, annots
}

func addItemNote(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("添加条目笔记"); err != nil {
		t.Fatal(err)
	}
}

func openFreshNote(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	settle(tt, 3)
	addItemNote(t, tt)
	settle(tt, 3)
	if r.ned == nil {
		t.Fatalf("note not open: %s", r.status)
	}
}

func TestAddToNoteInsertsAtCaret(t *testing.T) {
	_, r, st, _ := noteReaderWithAnnots(t)
	tt := ui.NewTester(r.view, 1400, 900)
	openFreshNote(t, r, tt)
	r.ned.focus = true
	settle(tt, 3)
	tt.Type("第一段")
	tt.Key(0, ui.KeyEnter)
	tt.Type("第二段")
	settle(tt, 2)
	if got := r.ned.doc.Text().String(); got != "第一段\n第二段" {
		t.Fatalf("typed %q", got)
	}
	r.ned.doc.SetSelection(3, 3)
	if !r.addToNote("HLT00001") {
		t.Fatalf("addToNote failed: %s", r.status)
	}
	text := r.ned.doc.Text().String()
	iA, iH, iB := strings.Index(text, "第一段"), strings.Index(text, "la luz de la tarde"), strings.Index(text, "第二段")
	if iA < 0 || iH < 0 || iB < 0 || !(iA < iH && iH < iB) {
		t.Fatalf("inserted at the wrong place: %q", text)
	}
	if strings.Count(text, "第一段") != 1 || strings.Count(text, "第二段") != 1 {
		t.Fatalf("paragraphs lost: %q", text)
	}
	settle(tt, 1)
	tt.Advance(1100 * time.Millisecond)
	settle(tt, 2)
	n, err := st.Note(r.ned.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-annotation`, `class="citation"`, `data-citation-items`} {
		if !strings.Contains(n.HTML, want) {
			t.Fatalf("saved note lacks %s:\n%s", want, n.HTML)
		}
	}
	raw, ok := uriDecode(n.HTML[strings.Index(n.HTML, `data-citation-items="`)+len(`data-citation-items="`):])
	if !ok || !strings.Contains(raw, "ITEM0001") {
		t.Fatalf("citation items %q", raw)
	}
}
