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
	first := wp3bItemIDByKey(t, &App{st: st}, "ITEM0001")
	other := wp3bItemIDByKey(t, &App{st: st}, "ITEM0002")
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
	tt := newV1Tester(t, wp3bNotesViewHarness(r), 1400, 1500)
	wp3bSettle(tt, 4)
	if err := tt.Click("搜索笔记"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 1)
	tt.Type("murmullo")
	wp3bSettle(tt, 1)
	tt.Advance(notesQueryDelay)
	wp3bSettle(tt, 2)
	np := r.notesPtr()
	if len(np.all) != 1 || np.all[0].Title != "别处的笔记 murmullo" {
		t.Fatalf("all after search: %+v", np.all)
	}
	if _, ok := tt.Find("条目一"); ok {
		t.Fatal("item notes not filtered")
	}
	if _, ok := tt.Find("别处的笔记 murmullo"); !ok {
		t.Fatal("matching note missing")
	}
	tt.Key(0, ui.KeyEscape)
	wp3bSettle(tt, 1)
	tt.Advance(notesQueryDelay)
	wp3bSettle(tt, 2)
	if np.query != "" || len(np.all) != 26 {
		t.Fatalf("cleared %q, all %d", np.query, len(np.all))
	}
	if _, ok := tt.Find("条目一"); !ok {
		t.Fatal("item notes not restored")
	}
}

func TestNotesPaneAddsStandaloneNote(t *testing.T) {
	_, r, st := notesFixture(t)
	tt := newV1Tester(t, wp3bNotesViewHarness(r), 1400, 900)
	wp3bSettle(tt, 4)
	np := r.notesPtr()
	before := len(np.all)
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("添加独立笔记"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	ned := *r.nedPtr()
	if ned == nil || np.current == "" {
		t.Fatalf("standalone note not opened: %+v", ned)
	}
	if len(np.all) != before+1 {
		t.Fatalf("all notes %d, before %d", len(np.all), before)
	}
	row, err := st.Query(`SELECT n.parent FROM notes n WHERE n.item=?`, ned.id)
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
