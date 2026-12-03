package store

import (
	"context"
	"slices"
	"strings"
	"testing"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

func mergeFixture(t *testing.T) (*Store, map[string]int64) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	prefix, err := st.ItemURIPrefix()
	if err != nil {
		t.Fatal(err)
	}
	uri := func(key string) string { return prefix + "items/" + key }
	put(sync.TypeItem, "MASTER01", map[string]any{"itemType": "journalArticle", "title": "Obra A", "date": "2001",
		"creators":  []any{map[string]any{"creatorType": "author", "firstName": "Pilar", "lastName": "Queralt"}},
		"relations": map[string]any{"dc:relation": uri("RELATED2")}})
	put(sync.TypeItem, "OTHER001", map[string]any{"itemType": "journalArticle", "title": "Obra B", "date": "2002",
		"relations": map[string]any{"dc:relation": uri("RELATED1")}})
	put(sync.TypeItem, "RELATED1", map[string]any{"itemType": "book", "title": "Relacionado",
		"relations": map[string]any{"dc:relation": uri("OTHER001")}})
	put(sync.TypeItem, "RELATED2", map[string]any{"itemType": "book", "title": "Otro relacionado"})
	put(sync.TypeItem, "NOTEKID1", map[string]any{"itemType": "note", "parentItem": "MASTER01", "note": "<p>nota uno</p>"})
	put(sync.TypeItem, "NOTEKID2", map[string]any{"itemType": "note", "parentItem": "OTHER001", "note": "<p>nota dos</p>"})
	c1, err := st.CreateCollection("Uno", 0)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := st.CreateCollection("Dos", 0)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, k := range []string{"MASTER01", "OTHER001", "RELATED1", "RELATED2", "NOTEKID1", "NOTEKID2"} {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	if _, err := st.AddToCollection(c1, []int64{ids["MASTER01"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToCollection(c2, []int64{ids["OTHER001"]}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTags(ids["MASTER01"], []string{"poesía"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTags(ids["OTHER001"], []string{"poesía", "invierno"}); err != nil {
		t.Fatal(err)
	}
	ids["coll1"], ids["coll2"] = c1, c2
	return st, ids
}

func TestMergeItems(t *testing.T) {
	st, ids := mergeFixture(t)
	master, other := ids["MASTER01"], ids["OTHER001"]
	prefix, err := st.ItemURIPrefix()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MergeItems(master, []int64{other}, map[string]string{"title": "Título Elegido"}); err != nil {
		t.Fatal(err)
	}
	kids, err := st.childIDs([]int64{master})
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 2 {
		t.Fatalf("children %v", kids)
	}
	colls, err := st.ItemCollections(master)
	if err != nil {
		t.Fatal(err)
	}
	if len(colls) != 2 {
		t.Fatalf("collections %v", colls)
	}
	md, err := st.ItemData(master)
	if err != nil {
		t.Fatal(err)
	}
	if itemdata.String(md["title"]) != "Título Elegido" {
		t.Fatalf("title %q", itemdata.String(md["title"]))
	}
	var tags []string
	for _, tg := range anyList(md["tags"]) {
		if m, ok := tg.(map[string]any); ok {
			tags = append(tags, itemdata.String(m["tag"]))
		}
	}
	if len(tags) != 2 || !contains(tags, "poesía") || !contains(tags, "invierno") {
		t.Fatalf("tags %v", tags)
	}
	rel := mergeRelationMap(md["relations"])
	if len(rel["dc:relation"]) != 2 || !slices.Contains(rel["dc:relation"], prefix+"items/RELATED1") ||
		!slices.Contains(rel["dc:relation"], prefix+"items/RELATED2") {
		t.Fatalf("master relations %v", rel)
	}
	if len(rel["dc:replaces"]) != 1 || rel["dc:replaces"][0] != prefix+"items/OTHER001" {
		t.Fatalf("dc:replaces %v", rel)
	}
	rd, err := st.ItemData(ids["RELATED1"])
	if err != nil {
		t.Fatal(err)
	}
	if got := mergeRelationMap(rd["relations"])["dc:relation"]; len(got) != 1 || got[0] != prefix+"items/MASTER01" {
		t.Fatalf("related points back to %v", got)
	}
	tr, err := st.Query(`SELECT deleted AS d FROM items WHERE id=?`, other)
	if err != nil || !tr.Next() || tr.Int("d") == 0 {
		t.Fatalf("other not trashed")
	}
	for _, id := range []int64{master, other, ids["RELATED1"], ids["NOTEKID2"]} {
		sr, err := st.Query(`SELECT synced AS s FROM items WHERE id=?`, id)
		if err != nil || !sr.Next() || sr.Int("s") != 0 {
			t.Fatalf("item %d not marked for sync", id)
		}
	}
	if err := st.MergeItems(ids["RELATED1"], []int64{master}, nil); err == nil {
		t.Fatal("merging different types should fail")
	}
	if err := st.MergeItems(master, []int64{master}, nil); err == nil {
		t.Fatal("merging into itself should fail")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}
	return false
}
