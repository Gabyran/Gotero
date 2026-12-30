package app

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func letterAttachment(t *testing.T, a *App) string {
	t.Helper()
	id, path := linkedAttachment(t, a, "libro.pdf", "application/pdf")
	if err := os.WriteFile(path, makeLetterPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	key, err := a.st.ItemKey(id)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func openLetterReader(t *testing.T, a *App, key string) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, err := a.loadTabReader(&readerTab{key: key, title: "libro.pdf"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1280, 800)
	settle(tt, 3)
	return r, tt
}

func TestReaderRemembersLeftSidebar(t *testing.T) {
	a, _ := freshApp(t)
	key := letterAttachment(t, a)

	r, tt := openLetterReader(t, a, key)
	if !r.sideOpen {
		t.Fatal("the left sidebar starts closed on a fresh install, want open")
	}
	if err := tt.Click("侧栏"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	r, tt = openLetterReader(t, a, key)
	if r.sideOpen {
		t.Fatal("closed the left sidebar with the toolbar button, next PDF opened it again")
	}

	tt.Key(0, ui.KeyS)
	settle(tt, 2)
	if !r.sideOpen {
		t.Fatal("S did not open the left sidebar")
	}
	r, _ = openLetterReader(t, a, key)
	if !r.sideOpen {
		t.Fatal("opened the left sidebar with S, next PDF started closed")
	}
}

func TestReaderRemembersRightPane(t *testing.T) {
	a, _ := freshApp(t)
	key := letterAttachment(t, a)

	r, tt := openLetterReader(t, a, key)
	if r.notes.open {
		t.Fatal("the right pane starts open on a fresh install, want closed")
	}
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	r, tt = openLetterReader(t, a, key)
	if !r.notes.open || !r.sig().ctxOpen.Peek() {
		t.Fatal("opened the right pane, next PDF started without it")
	}

	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r, _ = openLetterReader(t, a, key); r.notes.open {
		t.Fatal("closed the right pane, next PDF opened it again")
	}
}

func TestReaderReopensRightPaneOnNotesWithItsNotes(t *testing.T) {
	a, _ := freshApp(t)
	key := letterAttachment(t, a)
	r, _ := openLetterReader(t, a, key)
	r.toggleNotes()
	if !r.notes.loaded {
		t.Fatal("notes did not load when the pane opened")
	}

	r, _ = openLetterReader(t, a, key)
	if !r.notes.open || r.contextTab() != paneNotes || !r.notes.loaded {
		t.Fatalf("reopened with open=%v tab=%q loaded=%v, want the notes tab with notes loaded", r.notes.open, r.contextTab(), r.notes.loaded)
	}
	r.toggleNotes()
	if r, _ = openLetterReader(t, a, key); r.notes.open {
		t.Fatal("closed the notes pane, next PDF opened it again")
	}
}

func TestFlowReaderSharesLeftSidebarMemory(t *testing.T) {
	store := newFlowTestStore()
	open := func() (*flowReader, *ui.Tester) {
		r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
		tt := newV1Tester(t, r.view, 1100, 800)
		settle(tt, 4)
		return r, tt
	}
	r, tt := open()
	if !r.sideOpen {
		t.Fatal("the EPUB sidebar starts closed on a fresh install, want open")
	}
	if err := tt.Click("侧栏"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if got := store.pref("reader.sidebarOpen", ""); got != "false" {
		t.Fatalf("saved sidebar state = %q, want false", got)
	}
	if r, _ = open(); r.sideOpen {
		t.Fatal("closed the EPUB sidebar, next EPUB opened it again")
	}
}
