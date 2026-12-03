package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"gotero/internal/sync"
)

func dupItemFixture(t *testing.T) (*Store, int64, int64) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("BOOK0001", map[string]any{
		"itemType": "book", "title": "Geografía de la niebla", "publisher": "Vallmar", "place": "Soria", "date": "1992",
		"creators": []any{
			map[string]any{"creatorType": "author", "firstName": "Tomás", "lastName": "Elguera"},
			map[string]any{"creatorType": "editor", "firstName": "Marta", "lastName": "Ondarre"},
		},
		"tags":         []any{map[string]any{"tag": "poesía"}, map[string]any{"tag": "frío"}},
		"dateAdded":    "2024-01-01 00:00:00",
		"dateModified": "2024-01-02 00:00:00",
	})
	put("NOTE0001", map[string]any{"itemType": "note", "parentItem": "BOOK0001", "note": "<p>una nota</p>"})
	put("ATT00001", map[string]any{"itemType": "attachment", "parentItem": "BOOK0001", "linkMode": "linked_file",
		"path": "/tmp/x.pdf", "contentType": "application/pdf", "title": "x.pdf"})
	put("OTH00001", map[string]any{"itemType": "book", "title": "Otro"})
	item := itemIDByKey(t, st, "BOOK0001")
	other := itemIDByKey(t, st, "OTH00001")
	coll, err := st.CreateCollection("Poesía", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddRelated(item, other); err != nil {
		t.Fatal(err)
	}
	return st, item, coll
}

func itemIDByKey(t *testing.T, st *Store, key string) int64 {
	t.Helper()
	id, err := st.itemID(userLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s: %v", key, err)
	}
	return id
}

func TestDuplicateItem(t *testing.T) {
	st, item, coll := dupItemFixture(t)
	orig, err := st.Detail(item)
	if err != nil {
		t.Fatal(err)
	}
	dup, err := st.DuplicateItem(item, 0)
	if err != nil {
		t.Fatal(err)
	}
	if dup == item {
		t.Fatal("duplicated onto itself")
	}
	d, err := st.Detail(dup)
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != "book" || d.Title != "Geografía de la niebla" {
		t.Fatalf("duplicate %s %q", d.Type, d.Title)
	}
	if got, want := dupField(d, "publisher"), dupField(orig, "publisher"); got != want {
		t.Fatalf("publisher %q, want %q", got, want)
	}
	if got, want := dupField(d, "place"), "Soria"; got != want {
		t.Fatalf("place %q", got)
	}
	if len(d.Creators) != 2 {
		t.Fatalf("creators %+v", d.Creators)
	}
	for i, c := range orig.Creators {
		if d.Creators[i] != c {
			t.Fatalf("creator %d %+v, want %+v", i, d.Creators[i], c)
		}
	}
	if got := d.Creators[1].Role; got != "editor" {
		t.Fatalf("role %q", got)
	}
	if !slices.Equal(d.Tags, orig.Tags) || len(d.Tags) != 2 {
		t.Fatalf("tags %v, want %v", d.Tags, orig.Tags)
	}
	if len(d.Attachments) != 0 || len(d.Notes) != 0 {
		t.Fatalf("children copied: %d attachments %d notes", len(d.Attachments), len(d.Notes))
	}
	if n := countChildren(t, st, dup); n != 0 {
		t.Fatalf("%d child rows", n)
	}
	if ids, _ := st.ItemCollections(dup); len(ids) != 0 {
		t.Fatalf("collections %v", ids)
	}
	r, err := st.Query(`SELECT added, modified FROM items WHERE id=?`, dup)
	if err != nil || !r.Next() {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	if got := r.Str("added"); len(got) < 10 || got[:10] != today {
		t.Fatalf("dateAdded %q", got)
	}
	if rel, err := st.RelatedItems(dup); err != nil || len(rel) != 1 {
		t.Fatalf("related %v %v", rel, err)
	}
	if back, err := st.RelatedItems(itemIDByKey(t, st, "OTH00001")); err != nil || len(back) != 2 {
		t.Fatalf("reverse related %v %v", back, err)
	}

	in, err := st.DuplicateItem(item, coll)
	if err != nil {
		t.Fatal(err)
	}
	if ids, _ := st.ItemCollections(in); !slices.Equal(ids, []int64{coll}) {
		t.Fatalf("duplicate collections %v", ids)
	}
	keys, err := st.UnsyncedKeys(context.Background(), userLib, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) < 1 {
		t.Fatalf("duplicate not pending sync")
	}
}

func dupField(d *Detail, name string) string {
	for _, f := range d.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func countChildren(t *testing.T, st *Store, id int64) int {
	t.Helper()
	r, err := st.Query(`SELECT count(*) AS n FROM items WHERE parent=?`, id)
	if err != nil || !r.Next() {
		t.Fatalf("children: %v", err)
	}
	return int(r.Int("n"))
}

func TestDuplicateItemRejectsChildrenAndTrash(t *testing.T) {
	st, item, _ := dupItemFixture(t)
	att := itemIDByKey(t, st, "ATT00001")
	if _, err := st.DuplicateItem(att, 0); err == nil {
		t.Fatal("duplicated an attachment")
	}
	note := itemIDByKey(t, st, "NOTE0001")
	if _, err := st.DuplicateItem(note, 0); err == nil {
		t.Fatal("duplicated a note")
	}
	if err := st.TrashItems([]int64{item}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DuplicateItem(item, 0); err == nil {
		t.Fatal("duplicated a trashed item")
	}
}

func TestDuplicateAndConvertBookToSection(t *testing.T) {
	st, book, _ := dupItemFixture(t)
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "CHAP0001", Version: 1, Synced: true, Data: map[string]any{
		"itemType": "bookSection", "title": "Capítulo uno", "bookTitle": "Geografía de la niebla",
		"creators": []any{map[string]any{"creatorType": "author", "lastName": "Otro"}},
	}}); err != nil {
		t.Fatal(err)
	}
	chapter := itemIDByKey(t, st, "CHAP0001")
	if err := st.AddRelated(book, chapter); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(book, "abstractNote", "resumen inventado"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(book, "numPages", "120"); err != nil {
		t.Fatal(err)
	}

	section, err := st.DuplicateAndConvert(book, 0)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.Detail(section)
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != "bookSection" {
		t.Fatalf("type %q", d.Type)
	}
	if got := dupField(d, "bookTitle"); got != "Geografía de la niebla" {
		t.Fatalf("bookTitle %q", got)
	}
	if got := dupField(d, "title"); got != "" {
		t.Fatalf("title %q", got)
	}
	if got := dupField(d, "numPages"); got != "" {
		t.Fatalf("numPages kept %q", got)
	}
	if got := dupField(d, "publisher"); got != "Vallmar" {
		t.Fatalf("publisher %q", got)
	}
	if got := dupField(d, "abstractNote"); got != "" {
		t.Fatalf("abstractNote %q", got)
	}
	if len(d.Creators) != 2 || d.Creators[0].Role != "bookAuthor" || d.Creators[1].Role != "editor" {
		t.Fatalf("creators %+v", d.Creators)
	}
	if !slices.Equal(d.Tags, []string{"frío", "poesía"}) {
		t.Fatalf("tags %v", d.Tags)
	}
	related, err := st.RelatedItems(section)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(related, book) {
		t.Fatalf("section not related to the book: %v", related)
	}
	if slices.Contains(related, chapter) {
		t.Fatalf("section still related to the sibling chapter: %v", related)
	}
	if back, _ := st.RelatedItems(book); !slices.Contains(back, section) {
		t.Fatalf("book not related to the section: %v", back)
	}
	if sib, _ := st.RelatedItems(chapter); slices.Contains(sib, section) {
		t.Fatalf("section still related to the sibling chapter: %v", sib)
	}
}

func TestDuplicateAndConvertSectionToBook(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "SECT0001", Version: 1, Synced: true, Data: map[string]any{
		"itemType": "bookSection", "title": "Capítulo dos", "bookTitle": "Libro mayor",
		"abstractNote": "resumen del capítulo", "DOI": "10.1000/x",
		"creators": []any{
			map[string]any{"creatorType": "author", "firstName": "Marta", "lastName": "Fraguas"},
			map[string]any{"creatorType": "bookAuthor", "firstName": "Luis", "lastName": "Paz"},
			map[string]any{"creatorType": "editor", "firstName": "Eva", "lastName": "Sanz"},
		},
		"tags": []any{map[string]any{"tag": "capítulo"}},
	}}); err != nil {
		t.Fatal(err)
	}
	section := itemIDByKey(t, st, "SECT0001")
	book, err := st.DuplicateAndConvert(section, 0)
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.Detail(book)
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != "book" {
		t.Fatalf("type %q", d.Type)
	}
	if d.Title != "Libro mayor" {
		t.Fatalf("title %q", d.Title)
	}
	if got := dupField(d, "bookTitle"); got != "" {
		t.Fatalf("bookTitle kept %q", got)
	}
	if got := dupField(d, "abstractNote"); got != "" {
		t.Fatalf("abstractNote %q", got)
	}
	if len(d.Creators) != 2 {
		t.Fatalf("creators %+v", d.Creators)
	}
	if d.Creators[0].Last != "Paz" || d.Creators[0].Role != "author" {
		t.Fatalf("first creator %+v", d.Creators[0])
	}
	if d.Creators[1].Last != "Sanz" || d.Creators[1].Role != "editor" {
		t.Fatalf("second creator %+v", d.Creators[1])
	}
	if !slices.Equal(d.Tags, []string{"capítulo"}) {
		t.Fatalf("tags %v", d.Tags)
	}
	related, _ := st.RelatedItems(book)
	if !slices.Equal(related, []int64{section}) {
		t.Fatalf("related %v", related)
	}
	if back, _ := st.RelatedItems(section); !slices.Contains(back, book) {
		t.Fatalf("section not related back: %v", back)
	}
}
