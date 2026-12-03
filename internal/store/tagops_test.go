package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/sync"
)

func tagMap(t *testing.T, st *Store) map[int64]map[string]int {
	t.Helper()
	tags, err := st.ItemTags()
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]map[string]int{}
	for _, tg := range tags {
		if out[tg.Item] == nil {
			out[tg.Item] = map[string]int{}
		}
		out[tg.Item][tg.Name] = tg.Type
	}
	return out
}

func colorNames(t *testing.T, st *Store) []string {
	t.Helper()
	cs, err := st.TagColors()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cs {
		out = append(out, c.Name+"="+c.Color)
	}
	return out
}

func TestRenameAndDeleteTags(t *testing.T) {
	st, ids := findFixture(t)
	ctx := context.Background()
	if err := st.SetTagColors([]TagColor{{"novela", "#FF6666"}, {"poesía", "#5FB236"}}); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"ITEMAAAA", "ITEMBBBB", "ITEMCCCC"} {
		st.MarkSynced(ctx, userLib, sync.TypeItem, k, 1)
	}
	if err := st.RenameTag("novela", "narrativa"); err != nil {
		t.Fatal(err)
	}
	if err := st.RenameTag("invierno", "estación"); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	tags := tagMap(t, st)
	for _, k := range []string{"ITEMBBBB", "ITEMCCCC"} {
		if _, ok := tags[ids[k]]["narrativa"]; !ok || len(tags[ids[k]]) != 1 {
			t.Fatalf("%s tags %v", k, tags[ids[k]])
		}
	}
	if typ, ok := tags[ids["ITEMAAAA"]]["estación"]; !ok || typ != 1 {
		t.Fatalf("automatic type lost on rename: %v", tags[ids["ITEMAAAA"]])
	}
	if got := colorNames(t, st); !slices.Equal(got, []string{"narrativa=#FF6666", "poesía=#5FB236"}) {
		t.Fatalf("color not renamed: %v", got)
	}
	if got := pending(t, st); !slices.Contains(got, "ITEMBBBB") || !slices.Contains(got, "ITEMCCCC") || !slices.Contains(got, "ITEMAAAA") {
		t.Fatalf("renamed items not pending: %v", got)
	}
	if err := st.RenameTag("narrativa", "poesía"); err != nil {
		t.Fatal(err)
	}
	if got := colorNames(t, st); !slices.Equal(got, []string{"poesía=#5FB236"}) {
		t.Fatalf("merge rename colors: %v", got)
	}
	tags = tagMap(t, st)
	if len(tags[ids["ITEMCCCC"]]) != 1 {
		t.Fatalf("merge rename tags: %v", tags[ids["ITEMCCCC"]])
	}
	if err := st.DeleteTags([]string{"poesía"}); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	tags = tagMap(t, st)
	for id, m := range tags {
		if _, ok := m["poesía"]; ok {
			t.Fatalf("tag left on %d", id)
		}
	}
	if got := colorNames(t, st); len(got) != 0 {
		t.Fatalf("deleted tag keeps color: %v", got)
	}
	if res, _ := st.Find([]Condition{{"tag", "is", "poesía"}}, FindOptions{}); len(res.Top) != 0 {
		t.Fatalf("search still finds deleted tag: %v", res.Top)
	}
}

func TestDeleteAutomaticTags(t *testing.T) {
	st, ids := findFixture(t)
	if _, err := st.ToggleTag([]int64{ids["ITEMBBBB"]}, "manual"); err != nil {
		t.Fatal(err)
	}
	names, err := st.AutomaticTags()
	if err != nil || !slices.Equal(names, []string{"invierno"}) {
		t.Fatalf("automatic %v %v", names, err)
	}
	if err := st.SetTagColor("invierno", "#FF6666", 0); err != nil {
		t.Fatal(err)
	}
	n, err := st.DeleteAutomaticTags()
	if err != nil || n != 1 {
		t.Fatalf("deleted %d %v", n, err)
	}
	st = reopen(t, st)
	tags := tagMap(t, st)
	if _, ok := tags[ids["ITEMAAAA"]]["invierno"]; ok {
		t.Fatal("automatic tag left")
	}
	if _, ok := tags[ids["ITEMAAAA"]]["poesía"]; !ok {
		t.Fatal("manual tag removed")
	}
	if got := colorNames(t, st); len(got) != 0 {
		t.Fatalf("color of removed automatic tag kept: %v", got)
	}
	if !slices.Contains(pending(t, st), "ITEMAAAA") {
		t.Fatal("item not pending sync")
	}
}
