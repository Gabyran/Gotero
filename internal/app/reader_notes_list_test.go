//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func noteHTMLText(s string) string {
	return `<div data-schema-version="9"><p>` + s + `</p>` + "\n" + `</div>`
}

func addLibraryNote(t *testing.T, st *store.Store, parent int64, text string) int64 {
	t.Helper()
	id, err := st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNote(id, noteHTMLText(text)); err != nil {
		t.Fatal(err)
	}
	return id
}

func notesFixture(t *testing.T) (*App, *nativeReader, *store.Store) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 2)
	t.Cleanup(func() { st.Close() })
	first := itemIDByKey(t, &App{st: st}, "ITEM0001")
	other := itemIDByKey(t, &App{st: st}, "ITEM0002")
	for i := 0; i < 22; i++ {
		id := addLibraryNote(t, st, 0, fmt.Sprintf("填充笔记 %d", i))
		if err := st.Exec(`UPDATE items SET modified='2021-01-01 00:00:00' WHERE id=?`, id); err != nil {
			t.Fatal(err)
		}
	}
	addLibraryNote(t, st, first, "条目一")
	addLibraryNote(t, st, first, "条目二")
	addLibraryNote(t, st, other, "别处的笔记 murmullo")
	addLibraryNote(t, st, 0, "独立笔记")
	a := &App{st: st}
	r := demoReaderFor(t, st, "ATT00001", 4, nil)
	r.opts.NoteDB = st
	r.opts.NoteHub = a.noteHub()
	r.opts.OnNoteSaved = a.noteSaved
	t.Cleanup(r.close)
	r.toggleNotes()
	return a, r, st
}

func TestNotesPaneSearchFiltersBothGroups(t *testing.T) {
	_, r, _ := notesFixture(t)
	tt := ui.NewTester(r.view, 1400, 1500)
	settle(tt, 4)
	if err := tt.Click("搜索笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 1)
	tt.Type("murmullo")
	settle(tt, 1)
	tt.Advance(notesQueryDelay)
	settle(tt, 2)
	if len(r.notes.all) != 1 || r.notes.all[0].Title != "别处的笔记 murmullo" {
		t.Fatalf("all after search: %+v", r.notes.all)
	}
	if _, ok := tt.Find("条目一"); ok {
		t.Fatal("item notes not filtered")
	}
	if _, ok := tt.Find("别处的笔记 murmullo"); !ok {
		t.Fatal("matching note missing")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 1)
	tt.Advance(notesQueryDelay)
	settle(tt, 2)
	if r.notes.query != "" || len(r.notes.all) != 26 {
		t.Fatalf("cleared %q, all %d", r.notes.query, len(r.notes.all))
	}
	if _, ok := tt.Find("条目一"); !ok {
		t.Fatal("item notes not restored")
	}
}

func TestNotesPaneAddsStandaloneNote(t *testing.T) {
	_, r, st := notesFixture(t)
	tt := ui.NewTester(r.view, 1400, 900)
	settle(tt, 4)
	before := len(r.notes.all)
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("添加独立笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.ned == nil || r.notes.current == "" {
		t.Fatalf("standalone note not opened: %+v", r.ned)
	}
	if len(r.notes.all) != before+1 {
		t.Fatalf("all notes %d, before %d", len(r.notes.all), before)
	}
	row, err := st.Query(`SELECT n.parent FROM notes n WHERE n.item=?`, r.ned.id)
	if err != nil || !row.Next() {
		t.Fatal(err)
	}
	if row.Int("parent") != 0 {
		t.Errorf("parent %d, want standalone", row.Int("parent"))
	}
	kids, err := st.Children(context.Background(), 1, "ITEM0001")
	if err != nil || len(kids) != 3 {
		t.Errorf("children of the item %d %v", len(kids), err)
	}
}
