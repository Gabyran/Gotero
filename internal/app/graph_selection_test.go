package app

import (
	"context"
	"fmt"
	"slices"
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

func graphCrowd(t *testing.T, f *libFixture, prefix string, n int, tags ...string) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := range n {
		ids = append(ids, putGraphItem(t, f, fmt.Sprintf("%s%04d", prefix, i), fmt.Sprintf("%s %03d", prefix, i), fmt.Sprintf("Autor%s%03d", prefix, i), tags...))
	}
	return ids
}

func setGraphAuthors(t *testing.T, f *libFixture, id int64, people ...model.Creator) {
	t.Helper()
	if err := f.a.st.SetCreators(id, people); err != nil {
		t.Fatal(err)
	}
}

func lonelyNodes(f *libFixture) []string {
	g := &f.a.graph
	linked := map[int]bool{}
	for _, e := range g.edges {
		linked[e.A], linked[e.B] = true, true
	}
	var out []string
	for i, n := range g.nodes {
		if !linked[i] {
			out = append(out, n.Title)
		}
	}
	return out
}

func TestGraphLinksEveryItemEvenWhenLinesRunOut(t *testing.T) {
	f := newLibFixture(t)
	first := graphCrowd(t, f, "AAAA", 80, "alfa")
	second := graphCrowd(t, f, "BBBB", 40, "beta")
	f.a.openGraph(append(slices.Clone(first[:40]), second[:20]...)...)
	f.tt.Frame()
	f.tt.Frame()
	if lonely := lonelyNodes(f); len(lonely) > 0 {
		t.Errorf("%d items that share a tag have no line: %v", len(lonely), lonely)
	}
	if got := len(f.a.graph.edges); got != 1200 {
		t.Errorf("%d lines, want the full 1200", got)
	}
	if !f.tt.HasText("110 个条目 · 1200 条连线（太多，没画全）") {
		t.Errorf("nothing says lines are missing: %v", f.tt.Texts())
	}
}

func TestGraphChainsALargeChosenCrowd(t *testing.T) {
	f := newLibFixture(t)
	ids := graphCrowd(t, f, "AAAA", 25, "alfa")
	f.a.openGraph(ids...)
	f.tt.Frame()
	f.tt.Frame()
	if got := len(f.a.graph.edges); got != 24 {
		t.Errorf("%d lines between 25 items sharing one tag, want a chain of 24", got)
	}
	if lonely := lonelyNodes(f); len(lonely) > 0 {
		t.Errorf("no line to %v", lonely)
	}
	if !f.tt.HasText("25 个条目 · 24 条连线（太多，没画全）") {
		t.Errorf("nothing says lines are missing: %v", f.tt.Texts())
	}
}

func TestGraphLeavesOutChosenItemsInTheTrash(t *testing.T) {
	f, ids := openSelectionGraph(t)
	if err := f.a.st.TrashItems([]int64{ids["b"]}); err != nil {
		t.Fatal(err)
	}
	f.click("只看选中的")
	f.tt.Frame()
	if f.a.graph.has(ids["b"]) || f.tt.HasText("选中的 2 篇") {
		t.Errorf("a chosen item in the trash is still counted: %v", f.tt.Texts())
	}
	if !f.a.graph.has(ids["a"]) {
		t.Error("the other chosen item went missing")
	}
	f.a.closeGraph()
	f.a.openGraph(ids["b"])
	if f.a.graph.open {
		t.Error("a graph opened for an item in the trash")
	}
	if got := f.a.status; got != "选中的条目在回收站里，没有图谱可画" {
		t.Errorf("status %q", got)
	}
}

func TestGraphPutsManualLinksFirst(t *testing.T) {
	f := newLibFixture(t)
	root := graphCrowd(t, f, "ROOT", 1, "alfa", "beta")[0]
	graphCrowd(t, f, "AAAA", 60, "alfa", "beta")
	hand := graphCrowd(t, f, "HAND", 1, "otra")[0]
	if err := f.a.st.AddRelated(root, hand); err != nil {
		t.Fatal(err)
	}
	f.a.openGraph(root)
	if got := len(f.a.graph.nodes); got != 51 {
		t.Errorf("%d nodes, want the item and 50 more", got)
	}
	if kind, ok := pairKind(f, root, hand); !ok || kind != "" {
		t.Errorf("line to the hand-linked item is %q (%v)", kind, ok)
	}
	for _, e := range f.a.graph.edges {
		if e.Kind == "" && e.Weak {
			t.Error("the hand-made link is drawn as a weak one")
		}
	}
}

func TestGraphSkipsHandLinkedNotes(t *testing.T) {
	f := newLibFixture(t)
	root := graphCrowd(t, f, "ROOT", 1, "alfa")[0]
	data := map[string]any{"itemType": "note", "note": "<p>apunte</p>", "parentItem": "ROOT0000",
		"dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
	if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: "NOTE0001", Version: 3, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.AddRelated(root, savedItemID(t, f.a, "NOTE0001")); err != nil {
		t.Fatal(err)
	}
	f.a.openGraph(root)
	if got := len(f.a.graph.nodes); got != 1 {
		t.Errorf("nodes %+v, want the item alone", f.a.graph.nodes)
	}
}

func TestGraphDrawsAtMost450ChosenItems(t *testing.T) {
	f := newLibFixture(t)
	f.a.openGraph(graphCrowd(t, f, "AAAA", 451)...)
	if got := len(f.a.graph.nodes); got != 450 {
		t.Errorf("%d nodes, want 450", got)
	}
	if got := f.a.status; got != "选得太多，图谱只画前 450 篇" {
		t.Errorf("status %q", got)
	}
}

func TestGraphCommandTakesEveryChosenItem(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	for _, cmd := range f.a.commands() {
		if cmd.ID == "graph" {
			cmd.Run()
		}
	}
	f.tt.Frame()
	if !f.a.graph.open || !f.a.graph.has(f.item["ITEMAAAA"]) || !f.a.graph.has(f.item["ITEMBBBB"]) || !f.tt.HasText("选中的 2 篇") {
		t.Errorf("command drew %+v", f.a.graph.nodes)
	}
}

func TestGraphSharedAuthorsAreTheSamePerson(t *testing.T) {
	f := newLibFixture(t)
	list := graphCrowd(t, f, "AAAA", 6)
	root, same, namesake, editor, blank, trashed := list[0], list[1], list[2], list[3], list[4], list[5]
	ana := model.Creator{Last: "Molina", First: "Ana", Role: "author"}
	setGraphAuthors(t, f, root, ana, model.Creator{Role: "author"})
	setGraphAuthors(t, f, same, ana)
	setGraphAuthors(t, f, namesake, model.Creator{Last: "Molina", First: "Luis", Role: "author"})
	setGraphAuthors(t, f, editor, model.Creator{Last: "Molina", First: "Ana", Role: "editor"})
	setGraphAuthors(t, f, blank, model.Creator{Role: "author"})
	setGraphAuthors(t, f, trashed, ana)
	if err := f.a.st.TrashItems([]int64{trashed}); err != nil {
		t.Fatal(err)
	}
	f.a.openGraph(root)
	if kind, ok := pairKind(f, root, same); !ok || kind != "author" {
		t.Errorf("same author linked as %q (%v)", kind, ok)
	}
	for name, id := range map[string]int64{"a namesake": namesake, "an editor": editor, "a nameless author": blank, "a trashed item": trashed} {
		if f.a.graph.has(id) {
			t.Errorf("%s came along", name)
		}
	}
}

func TestGraphDrawsOneLineForSeveralSharedPoints(t *testing.T) {
	f := newLibFixture(t)
	list := graphCrowd(t, f, "AAAA", 2, "alfa", "beta", "gama")
	ana := model.Creator{Last: "Molina", First: "Ana", Role: "author"}
	setGraphAuthors(t, f, list[0], ana)
	setGraphAuthors(t, f, list[1], ana)
	f.a.openGraph(list[0])
	if edges := f.a.graph.edges; len(edges) != 1 || edges[0].Kind != "author" {
		t.Errorf("lines %+v, want one for the shared author", edges)
	}
}

func TestCrowdedGraphShowsTitlesOnlyWhereAsked(t *testing.T) {
	f := newLibFixture(t)
	f.a.openGraph(graphCrowd(t, f, "AAAA", 70, "alfa")...)
	g := &f.a.graph
	g.zoom, g.hover, g.sel = 1, 3, g.nodes[5].ID
	for i, want := range map[int]bool{0: false, 3: true, 5: true, 40: false} {
		if got := g.labelled(i); got != want {
			t.Errorf("title of item %d shown = %v, want %v", i, got, want)
		}
	}
	f.a.openGraph(graphCrowd(t, f, "BBBB", 3, "beta")...)
	if !f.a.graph.labelled(0) {
		t.Error("a small graph hides its titles")
	}
}
