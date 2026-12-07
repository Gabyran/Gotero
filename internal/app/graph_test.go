package app

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/model"
)

func graphTestLinks(n int) []graphLink {
	links := make([]graphLink, 0, n*2)
	for i := 1; i < n; i++ {
		links = append(links, graphLink{A: i / 2, B: i})
	}
	for i := 0; i+3 < n; i += 3 {
		links = append(links, graphLink{A: i, B: i + 3})
	}
	return links
}

func TestGraphLayoutDeterministic(t *testing.T) {
	links := graphTestLinks(120)
	first := graphLayout(120, links)
	second := graphLayout(120, links)
	if len(first) != len(second) {
		t.Fatalf("sizes %d and %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("point %d differs: %+v and %+v", i, first[i], second[i])
		}
	}
	if len(graphLayout(0, nil)) != 0 {
		t.Fatal("no nodes should lay out to nothing")
	}
	if one := graphLayout(1, nil); len(one) != 1 || one[0] != (graphPoint{}) {
		t.Fatalf("one node at %+v", one)
	}
}

func TestGraphLayoutNoOverlap(t *testing.T) {
	for _, n := range []int{2, 30, 120, 500} {
		pts := graphLayout(n, graphTestLinks(n))
		if len(pts) != n {
			t.Fatalf("%d nodes: got %d", n, len(pts))
		}
		closest := math.MaxFloat64
		for i := 0; i < len(pts); i++ {
			for j := i + 1; j < len(pts); j++ {
				d := math.Hypot(float64(pts[i].X-pts[j].X), float64(pts[i].Y-pts[j].Y))
				if d < closest {
					closest = d
				}
			}
		}
		if closest < float64(graphLayoutMinGap)-0.5 {
			t.Fatalf("%d nodes: closest pair %.2f, want at least %d", n, closest, graphLayoutMinGap)
		}
	}
}

func TestGraphLayoutNoOverlapWide(t *testing.T) {
	pts := graphLayout(200, nil)
	closest := math.MaxFloat64
	for i := 0; i < len(pts); i++ {
		for j := i + 1; j < len(pts); j++ {
			d := math.Hypot(float64(pts[i].X-pts[j].X), float64(pts[i].Y-pts[j].Y))
			if d < closest {
				closest = d
			}
		}
	}
	if closest < float64(graphLayoutMinGap)-0.5 {
		t.Fatalf("closest pair %.2f, want at least %d", closest, graphLayoutMinGap)
	}
}

func graphFixture(t *testing.T) (*libFixture, int64, int64, int64, int64) {
	t.Helper()
	f := newLibFixture(t)
	a, b, c, d := f.item["ITEMAAAA"], f.item["ITEMBBBB"], f.item["ITEMCCCC"], f.item["ITEMDDDD"]
	if a == 0 || b == 0 || c == 0 || d == 0 {
		t.Fatalf("fixture items %v", f.item)
	}
	if err := f.a.st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.AddRelated(b, c); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.AddRelated(b, d); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.SetTags(a, []string{"historia"}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.SetTags(d, []string{"historia"}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.SetCreators(a, []model.Creator{{Last: "Molina", First: "Ana", Mode: 1, Role: "author"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.SetCreators(c, []model.Creator{{Last: "Molina", First: "Ana", Mode: 1, Role: "author"}}); err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()
	return f, a, b, c, d
}

func TestGraphBuildDepth(t *testing.T) {
	f, a, b, c, _ := graphFixture(t)
	f.a.openGraph(a)
	if !f.a.graph.open || f.a.graph.root != a {
		t.Fatalf("graph not open: %+v", f.a.graph)
	}
	ids := map[int64]bool{}
	for _, n := range f.a.graph.nodes {
		ids[n.ID] = true
	}
	if !ids[a] || !ids[b] || !ids[c] {
		t.Fatalf("two layers should hold %d, %d, %d: %v", a, b, c, ids)
	}
	f.a.graph.depth = 1
	f.a.buildGraph()
	ids = map[int64]bool{}
	for _, n := range f.a.graph.nodes {
		ids[n.ID] = true
	}
	if !ids[a] || !ids[b] || ids[c] {
		t.Fatalf("one layer should hold %d and %d only: %v", a, b, ids)
	}
}

func TestGraphWeakEdges(t *testing.T) {
	f, a, _, c, d := graphFixture(t)
	f.a.openGraph(a)
	var tagEdge, authorEdge bool
	for _, e := range f.a.graph.edges {
		if !e.Weak {
			continue
		}
		x, y := f.a.graph.nodes[e.A].ID, f.a.graph.nodes[e.B].ID
		if (x == a && y == d) || (x == d && y == a) {
			if e.Kind != "tag" {
				t.Fatalf("tag edge kind %q", e.Kind)
			}
			tagEdge = true
		}
		if (x == a && y == c) || (x == c && y == a) {
			if e.Kind != "author" {
				t.Fatalf("author edge kind %q", e.Kind)
			}
			authorEdge = true
		}
	}
	if !tagEdge {
		t.Fatalf("no tag edge between %d and %d: %+v", a, d, f.a.graph.edges)
	}
	if !authorEdge {
		t.Fatalf("no author edge between %d and %d: %+v", a, c, f.a.graph.edges)
	}
	f.a.graph.weakTags, f.a.graph.weakAuthors = false, false
	f.a.buildGraph()
	for _, e := range f.a.graph.edges {
		if e.Weak {
			t.Fatalf("weak edge with both off: %+v", e)
		}
	}
}

func TestGraphOpenFromMenuAndPalette(t *testing.T) {
	f, a, _, _, _ := graphFixture(t)
	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	if !f.tt.HasText("查看关系图谱") {
		t.Fatalf("menu lacks the graph item: %v", f.tt.Menu())
	}
	f.click("查看关系图谱")
	drainV1UI(f.a)
	f.tt.Frame()
	if !f.a.graph.open {
		t.Fatal("graph did not open")
	}
	if !f.tt.HasText("关系图谱") || !f.tt.HasText("共同标签") || !f.tt.HasText("共同作者") {
		t.Fatalf("graph view texts %v", f.tt.Texts())
	}
	if !f.a.graph.has(a) {
		t.Fatal("root missing from the graph")
	}
	f.click("关闭关系图谱")
	f.tt.Frame()
	if f.a.graph.open {
		t.Fatal("graph still open")
	}

	var cmd *command
	all := f.a.commands()
	for i := range all {
		if all[i].ID == "graph" {
			cmd = &all[i]
		}
	}
	if cmd == nil {
		t.Fatal("no graph command")
	}
	f.a.sig().detail.Set(nil)
	f.a.selectItem(f.a.index[a])
	cmd.Run()
	if !f.a.graph.open || f.a.graph.root != a {
		t.Fatalf("command opened %+v", f.a.graph)
	}
}

func (g *graphState) has(id int64) bool {
	for _, n := range g.nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}

func TestGraphClickSelectsNode(t *testing.T) {
	f, a, b, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	f.tt.Frame()
	if f.a.graph.drawn.W <= 0 {
		t.Fatal("the graph never drew")
	}
	i := f.a.graphIndex(b)
	if i < 0 {
		t.Fatalf("no node %d", b)
	}
	x, y := f.a.graphScreen(f.a.graph.nodes[i])
	f.tt.ClickAt(ui.Point{X: x, Y: y})
	drainV1UI(f.a)
	f.tt.Frame()
	if f.a.graph.sel != b {
		t.Fatalf("selected %d, want %d", f.a.graph.sel, b)
	}
	if f.a.sig().selID.Peek() != b {
		t.Fatalf("library selected %d, want %d", f.a.sig().selID.Peek(), b)
	}
}

func TestGraphPointerCancelDoesNotSelectNode(t *testing.T) {
	f, a, b, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	f.tt.Frame()
	i := f.a.graphIndex(b)
	if i < 0 {
		t.Fatalf("no node %d", b)
	}
	x, y := f.a.graphScreen(f.a.graph.nodes[i])
	f.tt.Press(ui.Point{X: x, Y: y}, 0)
	f.tt.CancelPress()
	drainV1UI(f.a)
	f.tt.Frame()
	if f.a.graph.sel != a {
		t.Fatalf("PointerCancel selected %d, want %d", f.a.graph.sel, a)
	}
}

func TestGraphWheelZoomsAndDragPans(t *testing.T) {
	f, a, _, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	f.tt.Frame()
	r := f.a.graph.drawn
	if r.W <= 0 {
		t.Fatal("the graph never drew")
	}
	zoom := f.a.graph.zoom
	f.tt.Wheel(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, 120, false, 0)
	f.tt.Frame()
	if f.a.graph.zoom >= zoom {
		t.Fatalf("wheel did not zoom: %.3f -> %.3f", zoom, f.a.graph.zoom)
	}
	if f.a.graph.zoom < graphMinZoom {
		t.Fatalf("zoom ran past the low end: %.3f", f.a.graph.zoom)
	}
	panX, panY := f.a.graph.panX, f.a.graph.panY
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	f.tt.Press(ui.Point{X: cx, Y: cy}, 0)
	for i := 1; i <= 5; i++ {
		f.tt.MoveTo(ui.Point{X: cx + float32(i)*12, Y: cy + float32(i)*8})
	}
	f.tt.Release(ui.Point{X: cx + 60, Y: cy + 40})
	f.tt.Frame()
	if f.a.graph.panX == panX && f.a.graph.panY == panY {
		t.Fatalf("drag did not pan: %+.2f %+.2f", f.a.graph.panX, f.a.graph.panY)
	}
}

func TestGraphHoverShowsTitle(t *testing.T) {
	f, a, b, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	f.tt.Frame()
	i := f.a.graphIndex(b)
	x, y := f.a.graphScreen(f.a.graph.nodes[i])
	f.tt.MoveTo(ui.Point{X: x, Y: y})
	f.tt.Frame()
	if f.a.graph.hover != i {
		t.Fatalf("hover %d, want %d", f.a.graph.hover, i)
	}
}

func TestGraphInputDoubleClickOpens(t *testing.T) {
	f, a, b, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	i := f.a.graphIndex(b)
	if i < 0 {
		t.Fatalf("no node %d", b)
	}
	r := f.a.graph.drawn
	x, y := f.a.graphScreen(f.a.graph.nodes[i])
	lx, ly := x-r.X, y-r.Y
	f.a.graphPointer(ui.PointerEvent{Kind: ui.PointerPress, Button: 0, X: lx, Y: ly})
	f.a.graphPointer(ui.PointerEvent{Kind: ui.PointerRelease, Button: 0, X: lx, Y: ly, Clicks: 2})
	if f.a.graph.sel != b {
		t.Fatalf("selected %d, want %d", f.a.graph.sel, b)
	}
	if len(f.a.lib.later) == 0 {
		t.Fatal("double click queued no action")
	}
}

func TestGraphCloseReturnsToLibrary(t *testing.T) {
	f, a, _, _, _ := graphFixture(t)
	f.a.openGraph(a)
	f.tt.Frame()
	if !f.tt.HasText("关系图谱") {
		t.Fatalf("graph view not shown: %v", f.tt.Texts())
	}
	f.a.closeGraph()
	f.tt.Frame()
	if f.tt.HasText("关系图谱") {
		t.Fatalf("graph still shown: %v", f.tt.Texts())
	}
	if !f.tt.HasText("我的文库") {
		t.Fatalf("library missing: %v", f.tt.Texts())
	}
}
