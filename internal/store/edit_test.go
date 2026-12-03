package store

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/sync"
	"gotero/model"
)

func seedEditItem(t *testing.T, st *Store) int64 {
	t.Helper()
	ctx := context.Background()
	coll := map[string]any{"key": "COLL0001", "name": "Poesía", "version": 3}
	if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{Key: "COLL0001", Version: 3, Synced: true, Data: coll}); err != nil {
		t.Fatal(err)
	}
	data := map[string]any{
		"itemType": "book", "title": "Geografía de la niebla", "date": "May 1992", "publisher": "Vallmar", "numPages": "120",
		"creators": []any{
			map[string]any{"creatorType": "author", "lastName": "Elguera", "firstName": "Tomás"},
			map[string]any{"creatorType": "editor", "name": "Marta Ondarre"},
		},
		"tags":        []any{map[string]any{"tag": "poesía", "type": 1}, map[string]any{"tag": "frío"}},
		"collections": []any{"COLL0001"},
		"dateAdded":   "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
	}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "BOOK0001", Version: 7, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(userLib, "BOOK0001")
	if err != nil || id == 0 {
		t.Fatalf("item id %d %v", id, err)
	}
	return id
}

func reopen(t *testing.T, st *Store) *Store {
	t.Helper()
	path := filepath.Join(st.dir, "gotero.db")
	st.Close()
	out, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { out.Close() })
	return out
}

func pending(t *testing.T, st *Store) []string {
	t.Helper()
	keys, err := st.UnsyncedKeys(context.Background(), userLib, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	return keys
}

func TestEditFieldPersistsAndMarksUnsynced(t *testing.T) {
	st := openTestStore(t)
	id := seedEditItem(t, st)
	if len(pending(t, st)) != 0 {
		t.Fatal("seed is not synced")
	}
	if err := st.SetField(id, "title", "Geografía de la niebla (1992)"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(id, "date", "3 March 1999"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetField(id, "publisher", ""); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Geografía de la niebla (1992)" || d.Date != "1999-03-03 3 March 1999" {
		t.Fatalf("row = %+v", d.Row)
	}
	if v := fieldValue(d.Fields, "date"); v != "3 March 1999" {
		t.Fatalf("date field = %q", v)
	}
	if v := fieldValue(d.Fields, "publisher"); v != "" {
		t.Fatalf("publisher = %q", v)
	}
	if keys := pending(t, st); len(keys) != 1 || keys[0] != "BOOK0001" {
		t.Fatalf("unsynced = %v", keys)
	}
	obj, _, err := st.GetObject(context.Background(), userLib, sync.TypeItem, "BOOK0001")
	if err != nil {
		t.Fatal(err)
	}
	if obj.Version != 7 || obj.Data["date"] != "3 March 1999" || obj.Data["publisher"] != "" {
		t.Fatalf("object = %+v", obj)
	}
	if m, _ := obj.Data["dateModified"].(string); m == "" || m == "2024-01-02T00:00:00Z" {
		t.Fatalf("dateModified = %q", m)
	}
	_, mod, _ := st.ItemTimes(id)
	if mod <= "2024-01-02 00:00:00" {
		t.Fatalf("modified column = %q", mod)
	}
	if cl, _ := obj.Data["collections"].([]any); len(cl) != 1 {
		t.Fatalf("collections = %v", obj.Data["collections"])
	}
	tags, _ := obj.Data["tags"].([]any)
	if len(tags) != 2 {
		t.Fatalf("tags = %v", tags)
	}
}

func TestEditCreatorsKeepsModeAndOrder(t *testing.T) {
	st := openTestStore(t)
	id := seedEditItem(t, st)
	cs := []model.Creator{
		{Last: "Ondarre", Mode: 1, Role: "editor"},
		{Last: "", First: "", Role: "author"},
		{Last: "Elguera", First: "", Role: "translator"},
	}
	if err := st.SetCreators(id, cs); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	d, err := st.Detail(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Creators) != 2 {
		t.Fatalf("creators = %+v", d.Creators)
	}
	if c := d.Creators[0]; c.Last != "Ondarre" || c.Mode != 1 || c.Role != "editor" {
		t.Fatalf("first = %+v", c)
	}
	if c := d.Creators[1]; c.Last != "Elguera" || c.Mode != 0 || c.Role != "translator" {
		t.Fatalf("second = %+v", c)
	}
	if d.Creators[0].Display()+"; "+d.Creators[1].Display() != d.Row.Creators {
		t.Fatalf("creators_sort = %q", d.Row.Creators)
	}
}

func TestEditTagsKeepsTypes(t *testing.T) {
	st := openTestStore(t)
	id := seedEditItem(t, st)
	if err := st.SetTags(id, []string{"poesía", "nieve", " ", "nieve"}); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	d, _ := st.Detail(id)
	if len(d.Tags) != 2 || d.Tags[0] != "nieve" || d.Tags[1] != "poesía" {
		t.Fatalf("tags = %v", d.Tags)
	}
	obj, _, _ := st.GetObject(context.Background(), userLib, sync.TypeItem, "BOOK0001")
	for _, x := range obj.Data["tags"].([]any) {
		m := x.(map[string]any)
		if m["tag"] == "poesía" && m["type"] != float64(1) {
			t.Fatalf("type lost: %v", m)
		}
	}
	all, _ := st.ListTags()
	for _, tag := range all {
		if tag == "frío" {
			t.Fatal("removed tag still listed")
		}
	}
}

func TestEditItemTypeMapsFields(t *testing.T) {
	st := openTestStore(t)
	id := seedEditItem(t, st)
	lost, err := st.TypeChangeLoss(id, "case")
	if err != nil {
		t.Fatal(err)
	}
	if len(lost) != 2 || lost[0] != "publisher" || lost[1] != "numPages" {
		t.Fatalf("lost = %v", lost)
	}
	if err := st.SetItemType(id, "case"); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	d, _ := st.Detail(id)
	if d.Type != "case" || d.Title != "Geografía de la niebla" || d.Date != "1992-05-00 May 1992" {
		t.Fatalf("row = %+v", d.Row)
	}
	if fieldValue(d.Fields, "caseName") != "Geografía de la niebla" || fieldValue(d.Fields, "dateDecided") != "May 1992" || fieldValue(d.Fields, "publisher") != "" {
		t.Fatalf("fields = %+v", d.Fields)
	}
	if d.Creators[1].Role != "author" {
		t.Fatalf("editor not remapped: %+v", d.Creators)
	}
	obj, _, _ := st.GetObject(context.Background(), userLib, sync.TypeItem, "BOOK0001")
	if _, ok := obj.Data["title"]; ok {
		t.Fatalf("title kept on case: %v", obj.Data)
	}
	if err := sync.MustSchema().ValidateItem(obj.Data); err != nil {
		t.Fatal(err)
	}
}

func TestEditImportedMultipartDate(t *testing.T) {
	st := openTestStore(t)
	if err := st.Exec(`INSERT INTO items(id, key, library, type, added, modified, title, date) VALUES(50,'IMPORT01',1,'book','2020-01-01 00:00:00','2020-01-01 00:00:00','Viejo','2015-11-00 11/2015')`); err != nil {
		t.Fatal(err)
	}
	for _, f := range [][2]string{{"title", "Viejo"}, {"date", "2015-11-00 11/2015"}} {
		if err := st.Exec(`INSERT INTO fields(item, name, val) VALUES(50,?,?)`, f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetField(50, "place", "Madrid"); err != nil {
		t.Fatal(err)
	}
	obj, _, _ := st.GetObject(context.Background(), userLib, sync.TypeItem, "IMPORT01")
	if obj.Data["date"] != "11/2015" || obj.Data["place"] != "Madrid" || obj.Synced {
		t.Fatalf("object = %+v", obj)
	}
	d, _ := st.Detail(50)
	if d.Date != "2015-11-00 11/2015" || d.Title != "Viejo" {
		t.Fatalf("row = %+v", d.Row)
	}
}
