package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/sync"
)

func noteLinksStore(t *testing.T) *Store {
	t.Helper()
	st, _ := noteStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		if key != "" {
			data["key"] = key
		}
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 2, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("BOOK0002", map[string]any{"itemType": "book", "title": "Ficciones", "dateAdded": "2024-01-02 00:00:00", "dateModified": "2024-01-02 00:00:00"})
	put("NOTE0001", map[string]any{"itemType": "note", "parentItem": "BOOK0001",
		"note":      `<div data-schema-version="9"><p>参见 <a href="gotero://item/BOOK0002">Ficciones</a> 和 <a href="zotero://select/library/items/BOOK0001">自己</a>。</p></div>`,
		"dateAdded": "2024-02-01 00:00:00", "dateModified": "2024-02-01 00:00:00"})
	return st
}

func backlinkKeys(t *testing.T, st *Store, key string) []string {
	t.Helper()
	id, err := st.ItemIDByKey(1, key)
	if err != nil {
		t.Fatal(err)
	}
	refs, err := st.Backlinks(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range refs {
		out = append(out, r.Key)
	}
	return out
}

func TestNoteLinkIndexFollowsSaves(t *testing.T) {
	st := noteLinksStore(t)
	if got := backlinkKeys(t, st, "BOOK0002"); !slices.Equal(got, []string{"NOTE0001"}) {
		t.Fatalf("BOOK0002 backlinks %v", got)
	}
	if got := backlinkKeys(t, st, "BOOK0001"); !slices.Equal(got, []string{"NOTE0001"}) {
		t.Fatalf("BOOK0001 backlinks %v", got)
	}
	noteID, err := st.ItemIDByKey(1, "NOTE0001")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNote(noteID, `<div data-schema-version="9"><p>改看 <a href="gotero:item:BOOK0001">La casa</a></p></div>`); err != nil {
		t.Fatal(err)
	}
	if got := backlinkKeys(t, st, "BOOK0002"); len(got) != 0 {
		t.Fatalf("stale backlink after save: %v", got)
	}
	if got := backlinkKeys(t, st, "BOOK0001"); !slices.Equal(got, []string{"NOTE0001"}) {
		t.Fatalf("BOOK0001 backlinks %v", got)
	}
	if err := st.SaveNote(noteID, `<div data-schema-version="9"><p>没有链接了</p></div>`); err != nil {
		t.Fatal(err)
	}
	if got := backlinkKeys(t, st, "BOOK0001"); len(got) != 0 {
		t.Fatalf("links survive plain save: %v", got)
	}
}

func TestNoteLinkIndexDropsDeletedNotes(t *testing.T) {
	st := noteLinksStore(t)
	noteID, err := st.ItemIDByKey(1, "NOTE0001")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EraseItems([]int64{noteID}); err != nil {
		t.Fatal(err)
	}
	if got := backlinkKeys(t, st, "BOOK0002"); len(got) != 0 {
		t.Fatalf("deleted note still linked: %v", got)
	}
	var n int64
	if r, err := st.Query(`SELECT count(*) AS n FROM note_links WHERE note=?`, noteID); err == nil && r.Next() {
		n = r.Int("n")
	}
	if n != 0 {
		t.Fatalf("note_links rows left: %d", n)
	}
}

func TestNoteLinkBackfill(t *testing.T) {
	st := noteLinksStore(t)
	if st.NoteLinksBackfilled() {
		t.Fatal("a written note alone must not claim a full backfill")
	}
	if err := st.Exec(`DELETE FROM note_links`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`DELETE FROM meta WHERE k=?`, noteLinksMeta); err != nil {
		t.Fatal(err)
	}
	if got := backlinkKeys(t, st, "BOOK0002"); len(got) != 0 {
		t.Fatalf("expected empty before backfill: %v", got)
	}
	if err := st.EnsureNoteLinks(); err != nil {
		t.Fatal(err)
	}
	if !st.NoteLinksBackfilled() {
		t.Fatal("backfill did not mark the index")
	}
	if got := backlinkKeys(t, st, "BOOK0002"); !slices.Equal(got, []string{"NOTE0001"}) {
		t.Fatalf("backfilled backlinks %v", got)
	}
}

func TestBacklinksCarryParentTitle(t *testing.T) {
	st := noteLinksStore(t)
	id, err := st.ItemIDByKey(1, "BOOK0002")
	if err != nil {
		t.Fatal(err)
	}
	refs, err := st.Backlinks(id)
	if err != nil || len(refs) != 1 {
		t.Fatalf("refs %+v %v", refs, err)
	}
	if refs[0].Title == "" || refs[0].ParentTitle != "La casa de los espejos" {
		t.Fatalf("ref %+v", refs[0])
	}
}

func TestNoteRefFormats(t *testing.T) {
	cases := []struct {
		href string
		key  string
		ok   bool
	}{
		{"gotero://item/ABCD1234", "ABCD1234", true},
		{"gotero:item:ABCD1234", "ABCD1234", true},
		{"gotero://item/ABCD1234#page=3", "ABCD1234", true},
		{"zotero://select/library/items/WXYZ5678", "WXYZ5678", true},
		{"zotero://select/groups/12345/items/WXYZ5678", "WXYZ5678", true},
		{"zotero://open-pdf/library/items/WXYZ5678?page=2", "WXYZ5678", true},
		{"http://zotero.org/users/1/items/WXYZ5678", "WXYZ5678", true},
		{"https://www.zotero.org/groups/9/items/WXYZ5678", "", false},
		{"https://example.org/items/ABCD1234", "", false},
		{"gotero://item/", "", false},
		{"gotero://item/ABCD-1234", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		key, ok := noteRefKey(c.href)
		if ok != c.ok || key != c.key {
			t.Errorf("noteRefKey(%q) = %q, %v; want %q, %v", c.href, key, ok, c.key, c.ok)
		}
	}
}

func TestNoteRefKeysFromHTML(t *testing.T) {
	html := `<div data-schema-version="9"><p>见 <a href="gotero://item/BOOK0001">书</a> 与 ` +
		`<a href="zotero://select/library/items/BOOK0002">另一本</a>，再看 <a href="gotero://item/BOOK0001">重复</a>。</p></div>`
	got := noteRefKeys(html)
	want := []string{"BOOK0001", "BOOK0002"}
	if !slices.Equal(got, want) {
		t.Fatalf("noteRefKeys = %v, want %v", got, want)
	}
	if len(noteRefKeys(`<p>没有链接</p>`)) != 0 {
		t.Fatal("plain html has refs")
	}
	if len(noteRefKeys("")) != 0 {
		t.Fatal("empty html has refs")
	}
}
