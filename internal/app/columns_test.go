//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func rowTitles(a *App) []string {
	out := make([]string, len(a.items))
	for i, r := range a.items {
		out[i] = r.Title
	}
	return out
}

func sameTitles(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestColumnSortCollation(t *testing.T) {
	f := newLibFixture(t)
	put := func(key, title string) {
		t.Helper()
		data := map[string]any{"itemType": "book", "title": title, "key": key}
		if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("COL00001", "Zeta")
	put("COL00002", "Árbol")
	put("COL00003", "Alfa")
	put("COL00004", "anís")
	put("COL00005", "北京")
	put("COL00006", "中国")
	f.a.refreshLibrary(0)
	f.a.sort, f.a.desc = "title", false
	f.a.reload()
	f.tt.Frame()
	got := rowTitles(f.a)
	var mine []string
	for _, ti := range got {
		switch ti {
		case "Alfa", "anís", "Árbol", "Zeta", "北京", "中国":
			mine = append(mine, ti)
		}
	}
	want := []string{"Alfa", "anís", "Árbol", "Zeta", "北京", "中国"}
	if !sameTitles(mine, want) {
		t.Fatalf("collation order %v want %v", mine, want)
	}
	if !sameTitles(got, []string{"Alfa", "anís", "Árbol", "Arco de la niebla", "Bajo la niebla", "Cantos de la orilla", "Discurso de la lluvia", "Zeta", "北京", "中国"}) {
		t.Fatalf("full order %v", got)
	}
}
