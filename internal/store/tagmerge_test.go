package store

import (
	"slices"
	"testing"
)

func TestMergeTagRewritesAndRecordsSync(t *testing.T) {
	st, ids := findFixture(t)
	if err := st.SetTagColors([]TagColor{{"novela", "#FF6666"}, {"poesía", "#5FB236"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.RenameTag("novela", "narrativa"); err != nil {
		t.Fatal(err)
	}
	n, err := st.MergeTagAll("narrativa", "poesía")
	if err != nil || n != 2 {
		t.Fatalf("merged %d %v", n, err)
	}
	st = reopen(t, st)
	tags := tagMap(t, st)
	for _, k := range []string{"ITEMBBBB", "ITEMCCCC"} {
		if _, ok := tags[ids[k]]["poesía"]; !ok {
			t.Fatalf("%s lost the merged tag: %v", k, tags[ids[k]])
		}
		if _, ok := tags[ids[k]]["narrativa"]; ok {
			t.Fatalf("%s kept the merged tag: %v", k, tags[ids[k]])
		}
	}
	if typ, ok := tags[ids["ITEMAAAA"]]["poesía"]; !ok || typ != 0 {
		t.Fatalf("existing tag changed: %v", tags[ids["ITEMAAAA"]])
	}
	if got := colorNames(t, st); !slices.Equal(got, []string{"poesía=#5FB236"}) {
		t.Fatalf("merged color: %v", got)
	}
	if got := pending(t, st); !slices.Contains(got, "ITEMBBBB") || !slices.Contains(got, "ITEMCCCC") {
		t.Fatalf("merged items not pending sync: %v", got)
	}
	if res, _ := st.Find([]Condition{{"tag", "is", "narrativa"}}, FindOptions{}); len(res.Top) != 0 {
		t.Fatalf("search still finds the merged tag: %v", res.Top)
	}
	if res, _ := st.Find([]Condition{{"tag", "is", "poesía"}}, FindOptions{}); len(res.Top) != 3 {
		t.Fatalf("search lost merged items: %v", res.Top)
	}
}

func TestMergeTagKeepsAutomaticType(t *testing.T) {
	st, ids := findFixture(t)
	if _, err := st.ToggleTag([]int64{ids["ITEMBBBB"]}, "invierno"); err != nil {
		t.Fatal(err)
	}
	if err := st.MergeTag("poesía", "invierno"); err != nil {
		t.Fatal(err)
	}
	st = reopen(t, st)
	tags := tagMap(t, st)
	if len(tags[ids["ITEMAAAA"]]) != 1 {
		t.Fatalf("duplicate merge: %v", tags[ids["ITEMAAAA"]])
	}
	for id, m := range tags {
		if _, ok := m["poesía"]; ok {
			t.Fatalf("item %d kept the old tag: %v", id, m)
		}
	}
	if typ, ok := tags[ids["ITEMAAAA"]]["invierno"]; !ok || typ != 1 {
		t.Fatalf("automatic tag should stay automatic: %v", tags[ids["ITEMAAAA"]])
	}
	if typ, ok := tags[ids["ITEMBBBB"]]["invierno"]; !ok || typ != 0 {
		t.Fatalf("manual tag should stay manual: %v", tags[ids["ITEMBBBB"]])
	}
	if got := pending(t, st); !slices.Contains(got, "ITEMAAAA") || !slices.Contains(got, "ITEMBBBB") {
		t.Fatalf("merged items not pending sync: %v", got)
	}
	if slices.Contains(pending(t, st), "ITEMCCCC") {
		t.Fatal("item without the merged tag marked unsynced")
	}
	if err := st.MergeTag("novela", "poesía"); err != nil {
		t.Fatal(err)
	}
	tags = tagMap(t, st)
	for _, k := range []string{"ITEMBBBB", "ITEMCCCC"} {
		if typ, ok := tags[ids[k]]["poesía"]; !ok || typ != 0 {
			t.Fatalf("%s lost the merged manual tag: %v", k, tags[ids[k]])
		}
		if _, ok := tags[ids[k]]["novela"]; ok {
			t.Fatalf("%s kept novela: %v", k, tags[ids[k]])
		}
	}
}

func TestMergeTagRejectsEmptyTarget(t *testing.T) {
	st, _ := findFixture(t)
	if err := st.MergeTag("poesía", "  "); err == nil {
		t.Fatal("empty target accepted")
	}
	if err := st.MergeTag("poesía", "poesía"); err != nil {
		t.Fatalf("merging into itself: %v", err)
	}
	if tags := tagMap(t, st); len(tags) == 0 {
		t.Fatal("self merge dropped tags")
	}
}
