package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	return st
}

var userLib = sync.Library{Type: sync.UserLibrary, ID: 1}

func TestConnectorStoreSaveAndRead(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	libs, err := st.Libraries(ctx)
	if err != nil || len(libs) != 1 || !libs[0].Editable || !libs[0].FilesEditable {
		t.Fatalf("libraries: %+v %v", libs, err)
	}
	cols, err := st.Collections(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 0 {
		t.Fatalf("collections: %+v", cols)
	}
	if err := st.Exec(`INSERT INTO collections(key, library, name) VALUES('COLL0001', 1, 'Inbox')`); err != nil {
		t.Fatal(err)
	}
	target, err := st.ResolveTarget(ctx, "C1")
	if err != nil || target.Collection == nil || target.Collection.Name != "Inbox" {
		t.Fatalf("target: %+v %v", target, err)
	}
	saved, err := st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType:    "journalArticle",
		Title:       "El aire de Elguera",
		Collections: []string{"COLL0001"},
		Creators:    []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: "Elguera"}},
		Tags:        []connector.Tag{{Tag: "poesía"}},
	}})
	if err != nil || len(saved) != 1 {
		t.Fatalf("save: %+v %v", saved, err)
	}
	key := saved[0].Key
	if key == "" || saved[0].Version != 1 {
		t.Fatalf("saved item: %+v", saved[0])
	}
	got, err := st.Item(ctx, 1, key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data.ItemType != "journalArticle" || got.Data.Title != "El aire de Elguera" {
		t.Fatalf("item data: %+v", got.Data)
	}
	if v := got.Data.Field("publicationTitle"); v != "" {
		t.Fatalf("unexpected field %q", v)
	}
	if len(got.Data.Collections) != 1 || len(got.Data.Tags) != 1 {
		t.Fatalf("collections/tags: %+v %+v", got.Data.Collections, got.Data.Tags)
	}
	if items, err := st.Items(ctx, 1); err != nil || len(items) != 1 {
		t.Fatalf("items: %v %v", len(items), err)
	}
	if err := st.DeleteItem(ctx, 1, key); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Item(ctx, 1, key); err == nil {
		t.Fatal("item still readable after delete")
	}
	if d, _ := st.DeletedKeys(ctx, userLib, sync.TypeItem); len(d) != 1 {
		t.Fatalf("delete log: %v", d)
	}
}

func TestReaderStores(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	parent := map[string]any{"itemType": "book", "title": "Libro"}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "ITEM0001", Version: 1, Data: parent}); err != nil {
		t.Fatal(err)
	}
	att := map[string]any{"itemType": "attachment", "parentItem": "ITEM0001", "linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"}
	if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: "ATT00001", Version: 1, Data: att}); err != nil {
		t.Fatal(err)
	}
	a, err := st.Attachment(ctx, "ATT00001")
	if err != nil || a.Filename != "a.pdf" || a.LibraryID != 1 {
		t.Fatalf("attachment: %+v %v", a, err)
	}
	pos := `{"pageIndex":0,"rects":[[1,2,3,4]]}`
	if err := st.SaveAnnotation(ctx, reader.Annotation{
		Key: "ANN00001",
		Data: reader.AnnotationData{
			ParentItem: "ATT00001", AnnotationType: "highlight", AnnotationText: "aire",
			AnnotationComment: "nota", AnnotationColor: "#ffd400", AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000100|00000", AnnotationPosition: pos,
			DateAdded: "2024-01-01T00:00:00Z", DateModified: "2024-01-01T00:00:00Z",
			Tags: []reader.Tag{{Tag: "aire"}},
		},
		Version: 1,
	}); err != nil {
		t.Fatal(err)
	}
	list, err := st.Annotations(ctx, "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations: %+v %v", list, err)
	}
	if list[0].Data.AnnotationPosition != pos || list[0].Data.AnnotationComment != "nota" || len(list[0].Data.Tags) != 1 {
		t.Fatalf("annotation data: %+v", list[0].Data)
	}
	if err := st.SaveAnnotationImage(ctx, "ANN00001", []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if png, err := st.AnnotationImage(ctx, "ANN00001"); err != nil || len(png) != 3 {
		t.Fatalf("image: %v %v", png, err)
	}
	state := json.RawMessage(`{"page":7}`)
	if err := st.SaveViewState(ctx, "ATT00001", state); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ViewState(ctx, "ATT00001"); err != nil || string(got) != string(state) {
		t.Fatalf("view state: %q %v", got, err)
	}
	if err := st.DeleteAnnotation(ctx, "ANN00001"); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.Annotations(ctx, "ATT00001"); len(list) != 0 {
		t.Fatalf("annotation survived delete: %+v", list)
	}
}

func TestConnectorStoreCollectionsHierarchy(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	stmts := []string{
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(10, 'ESPLIT01', 1, '01 西班牙文学', 0, '', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(11, 'LATLIT02', 1, '02 拉美文学', 0, '', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(12, 'SERRAN01', 1, '01 Serranilla', 10, '', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(13, 'ESP20C01', 1, '20 世纪', 10, '', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(14, 'CIEN0001', 1, '01 Cien años de soledad', 0, 'LATLIT02', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(15, 'LAT20C01', 1, '20 世纪', 11, '', 1)`,
		`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(16, 'MAGICO01', 1, '魔幻现实主义', 14, '', 1)`,
	}
	for _, q := range stmts {
		if err := st.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	cols, err := st.Collections(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	type wantRow struct {
		key       string
		parentKey string
		level     int
	}
	want := []wantRow{
		{"ESPLIT01", "", 1},
		{"SERRAN01", "ESPLIT01", 2},
		{"ESP20C01", "ESPLIT01", 2},
		{"LATLIT02", "", 1},
		{"CIEN0001", "LATLIT02", 2},
		{"MAGICO01", "CIEN0001", 3},
		{"LAT20C01", "LATLIT02", 2},
	}
	if len(cols) != len(want) {
		t.Fatalf("len(cols) = %d, want %d: %+v", len(cols), len(want), cols)
	}
	for i, w := range want {
		c := cols[i]
		if c.Key != w.key || c.ParentKey != w.parentKey || c.Level != w.level {
			t.Fatalf("cols[%d] = {Key:%q ParentKey:%q Level:%d}, want %+v", i, c.Key, c.ParentKey, c.Level, w)
		}
	}

	resolved, err := st.ResolveTarget(ctx, "C12")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Collection == nil || resolved.Collection.ParentKey != "ESPLIT01" {
		t.Fatalf("resolved C12 = %+v, want ParentKey=ESPLIT01", resolved.Collection)
	}

	if err := st.Exec(`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(20, 'CYCA0001', 1, 'Cycle A', 21, '', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO collections(id, key, library, name, parent, parent_key, version) VALUES(21, 'CYCB0001', 1, 'Cycle B', 20, '', 1)`); err != nil {
		t.Fatal(err)
	}
	withCycle, err := st.Collections(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(withCycle) != len(want)+2 {
		t.Fatalf("withCycle len = %d, want %d", len(withCycle), len(want)+2)
	}
}

func TestResolveTargetEmptyLibrariesFallback(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()

	libs, err := st.Libraries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) != 1 || libs[0].ID != 1 || libs[0].Type != connector.LibraryTypeUser || libs[0].TreeViewID() != "L1" {
		t.Fatalf("empty libraries fallback = %+v", libs)
	}

	target, err := st.ResolveTarget(ctx, "L1")
	if err != nil {
		t.Fatalf("ResolveTarget(L1) on fresh store = %v, want nil", err)
	}
	if target.Library.ID != 1 || target.Library.Type != connector.LibraryTypeUser || target.Library.Name != "My Library" || !target.Editable || target.Collection != nil {
		t.Fatalf("ResolveTarget(L1) = %+v", target)
	}

	collID, err := st.CreateCollection("Papers", 0)
	if err != nil {
		t.Fatal(err)
	}
	collTarget, err := st.ResolveTarget(ctx, fmt.Sprintf("C%d", collID))
	if err != nil {
		t.Fatalf("ResolveTarget(C%d) on fresh store = %v, want nil", collID, err)
	}
	if collTarget.Library.ID != 1 || collTarget.Collection == nil || collTarget.Collection.ID != int(collID) || collTarget.Collection.Name != "Papers" || !collTarget.Editable {
		t.Fatalf("ResolveTarget(C%d) = %+v", collID, collTarget)
	}

	for _, id := range []string{"L2", "L0", "C999"} {
		if _, err := st.ResolveTarget(ctx, id); !errors.Is(err, connector.ErrNotFound) {
			t.Fatalf("ResolveTarget(%q) err = %v, want ErrNotFound", id, err)
		}
	}
	for _, id := range []string{"", "X1", "L1abc", "C1abc"} {
		if _, err := st.ResolveTarget(ctx, id); !errors.Is(err, connector.ErrBadTarget) {
			t.Fatalf("ResolveTarget(%q) err = %v, want ErrBadTarget", id, err)
		}
	}

	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	groupTarget, err := st.ResolveTarget(ctx, "L2")
	if err != nil {
		t.Fatalf("ResolveTarget(L2) = %v, want nil", err)
	}
	if groupTarget.Library.ID != 2 || groupTarget.Library.Type != connector.LibraryTypeGroup {
		t.Fatalf("ResolveTarget(L2) = %+v", groupTarget)
	}
	if _, err := st.ResolveTarget(ctx, "L1"); !errors.Is(err, connector.ErrNotFound) {
		t.Fatalf("ResolveTarget(L1) with non-empty group-only libraries = %v, want ErrNotFound", err)
	}
}
