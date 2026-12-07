package app

import (
	"context"
	"fmt"
	"image"
	"slices"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
)

func navIndexOf(kids []string, k string) int {
	for i, s := range kids {
		if s == k {
			return i
		}
	}
	return -1
}

func TestDuplicatesView(t *testing.T) {
	a := testApp(t)
	groups, err := a.st.FindDuplicates(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) == 0 {
		t.Skip("no duplicates in this library")
	}
	kids := a.navKids("lib")
	di, ui_ := navIndexOf(kids, "duplicates"), navIndexOf(kids, "unfiled")
	if di < 0 || di+1 != ui_ {
		t.Fatalf("duplicates should sit before unfiled: %v", kids)
	}
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	if !tt.HasText(dupName) {
		t.Fatalf("sidebar missing %q: %v", dupName, tt.Texts())
	}
	if err := tt.Click(dupName); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var want []int64
	for _, g := range groups {
		want = append(want, g...)
	}
	var got []int64
	for _, r := range a.sig().items.Peek() {
		got = append(got, r.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("rows %v want %v", got, want)
	}
	if a.lib.chosen.Len() != len(groups[0]) || a.sig().selID.Peek() != groups[0][0] {
		t.Fatalf("first group not auto selected: chosen %d sel %d group %v", a.lib.chosen.Len(), a.sig().selID.Peek(), groups[0])
	}
	pos := map[int64]int{}
	for i, r := range a.sig().items.Peek() {
		pos[r.ID] = i
	}
	for _, g := range groups {
		for k, id := range g {
			if pos[id] != pos[g[0]]+k {
				t.Fatalf("group %v not contiguous in %v", g, got)
			}
		}
	}
	titleCount := map[string]int{}
	for _, r := range a.sig().items.Peek() {
		titleCount[r.Title]++
	}
	var clickID int64
	var clickTitle string
	for _, g := range groups {
		for _, id := range g {
			if i, ok := a.index[id]; ok && a.sig().items.Peek()[i].Title != "" && titleCount[a.sig().items.Peek()[i].Title] == 1 {
				clickID, clickTitle = id, a.sig().items.Peek()[i].Title
				break
			}
		}
		if clickID != 0 {
			break
		}
	}
	if clickID == 0 {
		t.Skip("no duplicate with a unique title to click")
	}
	if err := tt.Click(clickTitle); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var group []int64
	for _, g := range groups {
		if slices.Contains(g, clickID) {
			group = g
		}
	}
	var chosen []int64
	for _, id := range group {
		if a.lib.chosen.Has(id) {
			chosen = append(chosen, id)
		}
	}
	sort.Slice(chosen, func(i, j int) bool { return chosen[i] < chosen[j] })
	if !slices.Equal(chosen, group) || a.lib.chosen.Len() != len(group) || a.sig().selID.Peek() != clickID {
		t.Fatalf("chosen %v want %v sel %d", chosen, group, a.sig().selID.Peek())
	}
	if !tt.HasText(fmt.Sprintf("%d 个重复条目", len(group))) {
		t.Fatalf("merge pane missing for group: %v", tt.Texts())
	}
}

func TestDuplicatesViewDropsTrashedGroup(t *testing.T) {
	a, _ := searchApp(t)
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := a.st.PutObject(context.Background(), fixtureLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMDUP01", map[string]any{"itemType": "book", "title": "Obra Duplicada", "DOI": "10.9000/dup"})
	put("ITEMDUP02", map[string]any{"itemType": "book", "title": "obra duplicada"})
	a.refreshLibrary(0)
	a.goNav("duplicates")
	if len(a.sig().items.Peek()) != 2 {
		t.Fatalf("duplicate rows %d", len(a.sig().items.Peek()))
	}
	if err := a.st.TrashItems([]int64{itemID(t, a.st, "ITEMDUP02")}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	if a.sig().nav.Peek() != "duplicates" || len(a.sig().items.Peek()) != 0 {
		t.Fatalf("trashed group still shown: nav %q rows %d", a.sig().nav.Peek(), len(a.sig().items.Peek()))
	}
	if a.dupCount() != 0 {
		t.Fatalf("duplicate count %d", a.dupCount())
	}
}

func navDarkest(t *testing.T, tt *ui.Tester, img *image.RGBA, name string, x0, x1 int) uint32 {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("no row %q", name)
	}
	min := uint32(0xffffffff)
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := x0; x < x1; x++ {
			p := img.RGBAAt(x, y)
			if s := uint32(p.R) + uint32(p.G) + uint32(p.B); s < min {
				min = s
			}
		}
	}
	return min
}
