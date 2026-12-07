//go:build mygo_v0_pending

package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func readerInfoApp(t *testing.T) (*App, *nativeReader) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 2)
	t.Cleanup(func() { st.Close() })
	a := &App{st: st}
	r := demoReaderFor(t, st, "ATT00001", 4, nil)
	r.opts.NoteDB = st
	r.opts.NoteHub = a.noteHub()
	r.opts.OnNoteSaved = a.noteSaved
	t.Cleanup(r.close)
	return a, r
}

func readerInfoTabsApp(t *testing.T) (*App, []int64) {
	t.Helper()
	a, ids := tabsApp(t, 2)
	st := a.st
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		r := demoReaderFor(t, st, tab.key, 12, nil)
		r.opts.NoteDB = st
		r.opts.NoteHub = a.noteHub()
		r.opts.OnNoteSaved = a.noteSaved
		r.opts.OnShowItem = a.showItemInLibrary
		r.opts.App = a
		return r, nil
	}
	return a, ids
}

func TestReaderInfoShowsItemInLibrary(t *testing.T) {
	a, ids := readerInfoTabsApp(t)
	tt := ui.NewTester(a.rootView, 1400, 900)
	a.openTab(ids[0])
	settle(tt, 6)
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if err := tt.Click("在文库中显示"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	parent := itemIDByKey(t, a, "ITEM0001")
	if a.tabs().cur != nil {
		t.Fatal("still on the reader tab")
	}
	if a.selID != parent || a.detail == nil || a.detail.ID != parent {
		t.Fatalf("selected %d detail %+v, want %d", a.selID, a.detail, parent)
	}
	if !tt.HasText("Libro 1") {
		t.Fatalf("library view lacks the item: %v", tt.Texts())
	}
}
