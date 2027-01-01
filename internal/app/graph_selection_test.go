package app

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
	"gotero/model"
)

func graphPairs(f *libFixture) map[[2]int64]string {
	out := map[[2]int64]string{}
	g := &f.a.graph
	for _, e := range g.edges {
		x, y := g.nodes[e.A].ID, g.nodes[e.B].ID
		if x > y {
			x, y = y, x
		}
		out[[2]int64{x, y}] = e.Kind
	}
	return out
}

func pairKind(f *libFixture, x, y int64) (string, bool) {
	if x > y {
		x, y = y, x
	}
	kind, ok := graphPairs(f)[[2]int64{x, y}]
	return kind, ok
}

func putGraphItem(t *testing.T, f *libFixture, key, title, author string, tags ...string) int64 {
	t.Helper()
	list := make([]any, 0, len(tags))
	for _, tag := range tags {
		list = append(list, map[string]any{"tag": tag})
	}
	data := map[string]any{"itemType": "journalArticle", "title": title, "date": "2001", "tags": list,
		"creators":    []any{map[string]any{"creatorType": "author", "lastName": author, "firstName": "Q"}},
		"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
	if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	return savedItemID(t, f.a, key)
}

func (f *libFixture) graphOfFirstTwo() {
	f.t.Helper()
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	f.rightClick("Bajo la niebla")
	if !f.tt.HasText("查看关系图谱") {
		f.t.Fatalf("no graph for several items: %v", f.tt.Texts())
	}
	f.click("查看关系图谱")
	drainV1UI(f.a)
	f.tt.Frame()
	f.tt.Frame()
}

func openSelectionGraph(t *testing.T) (*libFixture, map[string]int64) {
	t.Helper()
	f := newLibFixture(t)
	a, b := f.item["ITEMAAAA"], f.item["ITEMBBBB"]
	for id, tags := range map[int64][]string{a: {"historia"}, b: {"memoria"}} {
		if err := f.a.st.SetTags(id, tags); err != nil {
			t.Fatal(err)
		}
		if err := f.a.st.SetCreators(id, []model.Creator{{Last: "Molina", First: "Ana", Role: "author"}}); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]int64{"a": a, "b": b,
		"both": putGraphItem(t, f, "GRAPH001", "Comparte dos etiquetas", "Uno", "historia", "memoria"),
		"one":  putGraphItem(t, f, "GRAPH002", "Comparte una etiqueta", "Dos", "historia"),
		"none": putGraphItem(t, f, "GRAPH003", "No comparte nada", "Tres", "otra"),
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()
	f.graphOfFirstTwo()
	return f, ids
}

func TestGraphOfSeveralItemsAddsRelatedOnes(t *testing.T) {
	f, ids := openSelectionGraph(t)
	for _, name := range []string{"a", "b", "both", "one"} {
		if !f.a.graph.has(ids[name]) {
			t.Errorf("graph lacks %q", name)
		}
	}
	if f.a.graph.has(ids["none"]) {
		t.Error("an item sharing nothing came along")
	}
	for _, n := range f.a.graph.nodes {
		if want := n.ID == ids["a"] || n.ID == ids["b"]; n.Root != want {
			t.Errorf("%q marked chosen=%v, want %v", n.Title, n.Root, want)
		}
	}
	for _, c := range []struct{ x, y, kind string }{
		{"a", "b", "author"}, {"a", "both", "tag"}, {"b", "both", "tag"}, {"a", "one", "tag"},
	} {
		if kind, ok := pairKind(f, ids[c.x], ids[c.y]); !ok || kind != c.kind {
			t.Errorf("%s–%s is %q (%v), want %q", c.x, c.y, kind, ok, c.kind)
		}
	}
	if _, ok := pairKind(f, ids["both"], ids["one"]); ok {
		t.Error("two related items are linked to each other")
	}
	for _, text := range []string{"选中的 2 篇", "4 个条目 · 4 条连线", "加上相关文献", "只看选中的"} {
		if !f.tt.HasText(text) {
			t.Errorf("missing %q in %v", text, f.tt.Texts())
		}
	}
	saveTestShot(t, f.tt, "graph-selection-related.png")
}

func TestGraphCanKeepToTheChosenItems(t *testing.T) {
	f, ids := openSelectionGraph(t)
	f.click("只看选中的")
	f.tt.Frame()
	if len(f.a.graph.nodes) != 2 || !f.a.graph.has(ids["a"]) || !f.a.graph.has(ids["b"]) {
		t.Fatalf("nodes %+v, want the two chosen", f.a.graph.nodes)
	}
	if !f.tt.HasText("2 个条目 · 1 条连线") {
		t.Errorf("texts %v", f.tt.Texts())
	}
	saveTestShot(t, f.tt, "graph-selection-only.png")
	f.click("加上相关文献")
	f.tt.Frame()
	if len(f.a.graph.nodes) != 4 {
		t.Errorf("%d nodes after going back, want 4", len(f.a.graph.nodes))
	}
}

func TestGraphSwitchingAKindOffDropsItsItems(t *testing.T) {
	f, ids := openSelectionGraph(t)
	f.click("共同标签")
	f.tt.Frame()
	if len(f.a.graph.nodes) != 2 {
		t.Fatalf("nodes %+v, want only the chosen without tags", f.a.graph.nodes)
	}
	if kind, _ := pairKind(f, ids["a"], ids["b"]); kind != "author" {
		t.Errorf("shared author link is %q", kind)
	}
}

func TestGraphKeepsTheFiftyClosestRelatedItems(t *testing.T) {
	f := newLibFixture(t)
	a := f.item["ITEMAAAA"]
	if err := f.a.st.SetTags(a, []string{"historia", "memoria"}); err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		putGraphItem(t, f, fmt.Sprintf("FAR%05d", i), fmt.Sprintf("Zona %02d", i), fmt.Sprintf("Autor%02d", i), "historia")
	}
	near := putGraphItem(t, f, "NEAR0001", "Zeta cercana", "Cercana", "historia", "memoria")
	f.a.refreshLibrary(0)
	f.tt.Frame()
	f.graphOfFirstTwo()
	if got := len(f.a.graph.nodes); got != 52 {
		t.Errorf("%d nodes, want 2 chosen and 50 related", got)
	}
	if !f.a.graph.has(near) {
		t.Error("the item sharing most was left out")
	}
}

func TestGraphLeavesOutTrashedItems(t *testing.T) {
	f, ids := openSelectionGraph(t)
	if err := f.a.st.TrashItems([]int64{ids["one"]}); err != nil {
		t.Fatal(err)
	}
	f.a.buildGraph()
	if f.a.graph.has(ids["one"]) {
		t.Error("a trashed item is still shown")
	}
}
