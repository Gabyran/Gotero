package store

import (
	"context"
	"sort"
	"testing"

	"gotero/internal/sync"
)

func dupFixture(t *testing.T) (*Store, map[string]int64) {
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
	author := func(first, last string) []any {
		return []any{map[string]any{"creatorType": "author", "firstName": first, "lastName": last}}
	}
	put("ITEMISBN1", map[string]any{"itemType": "book", "title": "Libro Uno", "ISBN": "0-306-40615-2"})
	put("ITEMISBN2", map[string]any{"itemType": "book", "title": "Libro Dos", "ISBN": "978-0-306-40615-7"})
	put("ITEMDOI01", map[string]any{"itemType": "journalArticle", "title": "Papel Uno", "DOI": "https://doi.org/10.1000/ABC"})
	put("ITEMDOI02", map[string]any{"itemType": "journalArticle", "title": "Papel Dos", "DOI": "  10.1000/abc "})
	put("ITEMTTL01", map[string]any{"itemType": "book", "title": "El río interminable", "date": "2001",
		"creators": author("T.", "Elguera")})
	put("ITEMTTL02", map[string]any{"itemType": "book", "title": "EL RIO INTERMINABLE.", "date": "2002",
		"creators": author("Teresa", "Elguera")})
	put("ITEMYR001", map[string]any{"itemType": "book", "title": "Historia de un reino", "date": "1990",
		"creators": author("Pilar", "Queralt")})
	put("ITEMYR002", map[string]any{"itemType": "book", "title": "historia de un reino", "date": "2005",
		"creators": author("Pilar", "Queralt")})
	put("ITEMAU001", map[string]any{"itemType": "book", "title": "Poética reunida",
		"creators": author("Pilar", "Queralt")})
	put("ITEMAU002", map[string]any{"itemType": "book", "title": "poetica reunida",
		"creators": author("Iván", "Peñalba")})
	put("ITEMDEL01", map[string]any{"itemType": "book", "title": "Libro Borrado", "ISBN": "9780306406157", "deleted": true})
	put("ITEMNOTE1", map[string]any{"itemType": "note", "title": "El río interminable", "note": "<p>nota</p>"})
	put("ITEMGRP01", map[string]any{"itemType": "journalArticle", "title": "Otro Trabajo", "DOI": "10.5555/x"})
	put("ITEMGRP02", map[string]any{"itemType": "journalArticle", "title": "Trabajo Compartido", "DOI": "https://doi.org/10.5555/x"})
	put("ITEMGRP03", map[string]any{"itemType": "journalArticle", "title": "trabajo compartido"})
	ids := map[string]int64{}
	for _, k := range []string{"ITEMISBN1", "ITEMISBN2", "ITEMDOI01", "ITEMDOI02", "ITEMTTL01", "ITEMTTL02",
		"ITEMYR001", "ITEMYR002", "ITEMAU001", "ITEMAU002", "ITEMDEL01", "ITEMNOTE1",
		"ITEMGRP01", "ITEMGRP02", "ITEMGRP03"} {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	return st, ids
}

func TestFindDuplicates(t *testing.T) {
	st, ids := dupFixture(t)
	groups, err := st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	keyOf := map[int64]string{}
	for k, id := range ids {
		keyOf[id] = k
	}
	var got [][]string
	for _, g := range groups {
		var keys []string
		for _, id := range g {
			if keyOf[id] == "" {
				t.Fatalf("unknown id %d in %v", id, g)
			}
			keys = append(keys, keyOf[id])
		}
		sort.Strings(keys)
		got = append(got, keys)
	}
	want := [][2]string{{"ITEMISBN1", "ITEMISBN2"}, {"ITEMDOI01", "ITEMDOI02"}, {"ITEMTTL01", "ITEMTTL02"}}
	if len(got) != 4 {
		t.Fatalf("groups %v", got)
	}
	for i, w := range want {
		if len(got[i]) != 2 || got[i][0] != w[0] || got[i][1] != w[1] {
			t.Fatalf("group %d: got %v want %v", i, got[i], w)
		}
	}
	if len(got[3]) != 3 || got[3][0] != "ITEMGRP01" || got[3][1] != "ITEMGRP02" || got[3][2] != "ITEMGRP03" {
		t.Fatalf("chained group %v", got[3])
	}
}

func dupAdd(t *testing.T, st *Store, key string, data map[string]any) {
	t.Helper()
	data["key"] = key
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
}

func TestDuplicatesTitleNeedsMatchingIDs(t *testing.T) {
	st := openTestStore(t)
	dupAdd(t, st, "ITEMDOIA1", map[string]any{"itemType": "book", "title": "Obra Completa", "DOI": "10.1000/uno"})
	dupAdd(t, st, "ITEMDOIA2", map[string]any{"itemType": "book", "title": "obra completa", "DOI": "10.1000/dos"})
	dupAdd(t, st, "ITEMISBA1", map[string]any{"itemType": "book", "title": "Libro Raro", "ISBN": "9780306406157"})
	dupAdd(t, st, "ITEMISBA2", map[string]any{"itemType": "book", "title": "libro raro", "ISBN": "978-3-16-148410-0"})
	groups, err := st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("conflicting DOI/ISBN merged: %v", groups)
	}
	dupAdd(t, st, "ITEMDOIB1", map[string]any{"itemType": "book", "title": "Misma Obra", "DOI": "10.1000/tres"})
	dupAdd(t, st, "ITEMDOIB2", map[string]any{"itemType": "book", "title": "misma obra", "DOI": "https://doi.org/10.1000/TRES"})
	groups, err = st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0]) != 2 {
		t.Fatalf("shared DOI should merge: %v", groups)
	}
}

func TestDuplicatesTitleNeedsSameType(t *testing.T) {
	st := openTestStore(t)
	dupAdd(t, st, "ITEMTYP01", map[string]any{"itemType": "book", "title": "Historia General"})
	dupAdd(t, st, "ITEMTYP02", map[string]any{"itemType": "journalArticle", "title": "historia general"})
	groups, err := st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("different types merged: %v", groups)
	}
	dupAdd(t, st, "ITEMTYP03", map[string]any{"itemType": "journalArticle", "title": "Historia general"})
	groups, err = st.FindDuplicates(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0]) != 2 {
		t.Fatalf("same type should merge by title: %v", groups)
	}
}
