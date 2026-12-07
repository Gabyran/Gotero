//go:build mygo_v0_pending

package app

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const (
	graphMaxNodes     = 500
	graphMaxEdges     = 1200
	graphNodeRadius   = 7
	graphMinZoom      = 0.25
	graphMaxZoom      = 2.6
	graphLabelMax     = 18
	graphDefaultDepth = 2
)

type graphNode struct {
	ID    int64
	Title string
	Type  string
	Year  string
	Who   string
	Depth int
	Deg   int
	Root  bool
	X     float32
	Y     float32
}

type graphEdge struct {
	A    int
	B    int
	Weak bool
	Kind string
}

type graphState struct {
	open        bool
	root        int64
	depth       int
	weakTags    bool
	weakAuthors bool
	nodes       []graphNode
	edges       []graphEdge
	zoom        float32
	panX        float32
	panY        float32
	sel         int64
	hover       int
	drag        bool
	downX       float32
	downY       float32
	lastX       float32
	lastY       float32
	drawn       ui.Rect
	fitted      bool
}

func (a *App) openGraph(id int64) {
	if id == 0 {
		id = a.detailID()
	}
	if id == 0 {
		a.setStatus("先选一条条目")
		return
	}
	a.graph = graphState{
		open:        true,
		root:        id,
		depth:       graphDefaultDepth,
		weakTags:    true,
		weakAuthors: true,
		zoom:        1,
		sel:         id,
		hover:       -1,
	}
	a.buildGraph()
	a.invalidate()
}

func (a *App) detailID() int64 {
	if a.detail != nil {
		return a.detail.ID
	}
	return 0
}

func (a *App) closeGraph() {
	a.graph.open = false
	a.invalidate()
}

func (a *App) graphIndex(id int64) int {
	for i := range a.graph.nodes {
		if a.graph.nodes[i].ID == id {
			return i
		}
	}
	return -1
}

func (a *App) buildGraph() {
	g := &a.graph
	g.nodes = nil
	g.edges = nil
	g.hover = -1
	g.fitted = false
	root := g.root
	if root == 0 {
		return
	}
	depth := g.depth
	if depth < 1 {
		depth = 1
	}
	if depth > 2 {
		depth = 2
	}
	ids := []int64{root}
	seen := map[int64]bool{root: true}
	frontier := []int64{root}
	for d := 1; d <= depth && len(frontier) > 0 && len(ids) < graphMaxNodes; d++ {
		var next []int64
		for _, id := range frontier {
			rel, err := a.st.RelatedItems(id)
			if err != nil {
				continue
			}
			sort.Slice(rel, func(i, j int) bool { return rel[i] < rel[j] })
			for _, n := range rel {
				if seen[n] || len(ids) >= graphMaxNodes {
					continue
				}
				seen[n] = true
				ids = append(ids, n)
				next = append(next, n)
			}
		}
		frontier = next
	}
	list := make([]string, 0, len(ids))
	for _, id := range ids {
		list = append(list, fmt.Sprint(id))
	}
	rows, err := a.st.Query(`SELECT id, type, title, date, creators_sort FROM items WHERE listable=1 AND id IN (` + strings.Join(list, ",") + `) ORDER BY title`)
	if err != nil {
		a.setStatus(err.Error())
	}
	byID := make(map[int64]graphNode, len(ids))
	if err == nil {
		for rows.Next() {
			n := graphNode{ID: rows.Int("id"), Type: rows.Str("type"), Title: rows.Str("title"), Year: displayYear(rows.Str("date")), Who: rows.Str("creators_sort")}
			byID[n.ID] = n
		}
	}
	depthOf := map[int64]int{root: 0}
	{
		cur := []int64{root}
		for d := 1; d <= depth && len(cur) > 0; d++ {
			var next []int64
			for _, id := range cur {
				rel, rerr := a.st.RelatedItems(id)
				if rerr != nil {
					continue
				}
				for _, n := range rel {
					if _, ok := depthOf[n]; ok {
						continue
					}
					depthOf[n] = d
					next = append(next, n)
				}
			}
			cur = next
		}
	}
	index := make(map[int64]int, len(ids))
	for _, id := range ids {
		n := byID[id]
		n.ID = id
		if strings.TrimSpace(n.Title) == "" {
			n.Title = "(无标题)"
		}
		n.Depth = depthOf[id]
		n.Root = id == root
		index[id] = len(g.nodes)
		g.nodes = append(g.nodes, n)
	}
	strong := map[int64]bool{}
	addEdge := func(a1, b1 int, weak bool, kind string) {
		if a1 < 0 || b1 < 0 || a1 == b1 || a1 >= len(g.nodes) || b1 >= len(g.nodes) {
			return
		}
		if len(g.edges) >= graphMaxEdges {
			return
		}
		lo, hi := a1, b1
		if lo > hi {
			lo, hi = hi, lo
		}
		key := int64(lo)<<32 | int64(hi)
		if weak && strong[key] {
			return
		}
		if !weak {
			if strong[key] {
				return
			}
			strong[key] = true
		}
		g.nodes[a1].Deg++
		g.nodes[b1].Deg++
		g.edges = append(g.edges, graphEdge{A: a1, B: b1, Weak: weak, Kind: kind})
	}
	for i, n := range g.nodes {
		rel, err := a.st.RelatedItems(n.ID)
		if err != nil {
			continue
		}
		for _, other := range rel {
			j, ok := index[other]
			if !ok {
				continue
			}
			addEdge(i, j, false, "")
		}
	}
	a.graphWeakEdges(ids, index, addEdge)
	links := make([]graphLink, 0, len(g.edges))
	for _, e := range g.edges {
		links = append(links, graphLink{A: e.A, B: e.B})
	}
	pts := graphLayout(len(g.nodes), links)
	if r := index[root]; r >= 0 && r < len(pts) {
		ox, oy := pts[r].X, pts[r].Y
		for i := range pts {
			pts[i].X -= ox
			pts[i].Y -= oy
		}
	}
	for i := range g.nodes {
		g.nodes[i].X = pts[i].X
		g.nodes[i].Y = pts[i].Y
	}
	g.zoom = 1
	g.panX, g.panY = 0, 0
}

func displayYear(date string) string {
	d := strings.TrimSpace(date)
	if len(d) >= 4 {
		return d[:4]
	}
	return ""
}

func (a *App) graphWeakEdges(ids []int64, index map[int64]int, add func(int, int, bool, string)) {
	if !a.graph.weakTags && !a.graph.weakAuthors {
		return
	}
	list := make([]string, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			list = append(list, fmt.Sprint(id))
		}
	}
	if len(list) == 0 {
		return
	}
	in := strings.Join(list, ",")
	if a.graph.weakTags {
		r, err := a.st.Query(`SELECT item, name FROM tags WHERE item IN (` + in + `) ORDER BY name, item`)
		if err == nil {
			var last string
			var prev int = -1
			for r.Next() {
				name := r.Str("name")
				i, ok := index[r.Int("item")]
				if !ok {
					continue
				}
				if name != last {
					last, prev = name, -1
				}
				if prev >= 0 {
					add(prev, i, true, "tag")
				}
				prev = i
			}
		}
	}
	if a.graph.weakAuthors {
		r, err := a.st.Query(`SELECT item, last AS last, first AS first FROM creators WHERE item IN (` + in + `) AND role='author' ORDER BY last, first, item`)
		if err == nil {
			var last string
			var prev int = -1
			for r.Next() {
				name := store.Fold(r.Str("last") + "|" + r.Str("first"))
				i, ok := index[r.Int("item")]
				if !ok {
					continue
				}
				if name != last {
					last, prev = name, -1
				}
				if prev >= 0 {
					add(prev, i, true, "author")
				}
				prev = i
			}
		}
	}
}

func (a *App) graphScreen(n graphNode) (float32, float32) {
	r := a.graph.drawn
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	return cx + (n.X-a.graph.panX)*a.graph.zoom, cy + (n.Y-a.graph.panY)*a.graph.zoom
}

func (a *App) graphScaleX(x float32) float32 {
	return a.graph.drawn.X + a.graph.drawn.W/2 + (x-a.graph.panX)*a.graph.zoom
}

func (a *App) graphScaleY(y float32) float32 {
	return a.graph.drawn.Y + a.graph.drawn.H/2 + (y-a.graph.panY)*a.graph.zoom
}

func (a *App) graphNodeAt(x, y float32) int {
	r := a.graph.drawn
	if r.W <= 0 || r.H <= 0 {
		return -1
	}
	cx, cy := r.W/2, r.H/2
	wx := a.graph.panX + (x-cx)/a.graph.zoom
	wy := a.graph.panY + (y-cy)/a.graph.zoom
	best, bestD := -1, float32(math.MaxFloat32)
	limit := float32(graphNodeRadius + 6)
	for i, n := range a.graph.nodes {
		dx, dy := n.X-wx, n.Y-wy
		d := float32(math.Hypot(float64(dx), float64(dy)))
		if d <= limit && d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

func (a *App) graphFit() {
	g := &a.graph
	r := g.drawn
	if r.W <= 0 || r.H <= 0 || len(g.nodes) == 0 {
		return
	}
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := float32(-math.MaxFloat32), float32(-math.MaxFloat32)
	for _, n := range g.nodes {
		minX = min(minX, n.X)
		minY = min(minY, n.Y)
		maxX = max(maxX, n.X)
		maxY = max(maxY, n.Y)
	}
	w := max(maxX-minX, 40)
	h := max(maxY-minY, 40)
	zoom := min((r.W-80)/w, (r.H-80)/h)
	cap := float32(1.25)
	if len(g.nodes) <= 12 {
		cap = 2.4
	}
	zoom = max(graphMinZoom, min(min(zoom, graphMaxZoom), cap))
	g.zoom = zoom
	g.panX = (minX + maxX) / 2
	g.panY = (minY + maxY) / 2
}

func (a *App) graphZoomAt(x, y, factor float32) {
	g := &a.graph
	r := g.drawn
	if factor <= 0 {
		return
	}
	next := g.zoom * factor
	next = max(graphMinZoom, min(next, graphMaxZoom))
	if next == g.zoom {
		return
	}
	cx, cy := r.W/2, r.H/2
	sx, sy := x-cx, y-cy
	g.panX += sx * (1/g.zoom - 1/next)
	g.panY += sy * (1/g.zoom - 1/next)
	g.zoom = next
	a.invalidate()
}

func (a *App) graphInput(c *ui.Context) func(ev ui.InputEvent) bool {
	return func(ev ui.InputEvent) bool {
		g := &a.graph
		if !g.open {
			return false
		}
		switch ev.Kind {
		case ui.InputScroll:
			if ev.DY == 0 {
				return false
			}
			a.graphZoomAt(ev.X, ev.Y, float32(math.Pow(1.0016, float64(-ev.DY))))
			return true
		case ui.InputZoom:
			a.graphZoomAt(ev.X, ev.Y, ev.Scale)
			return true
		case ui.InputPointerDown:
			if ev.Button != 0 {
				return false
			}
			g.drag = true
			g.downX, g.downY = ev.X, ev.Y
			g.lastX, g.lastY = ev.X, ev.Y
			return true
		case ui.InputPointerMove:
			if g.drag && ev.Button == 0 {
				dx, dy := ev.X-g.lastX, ev.Y-g.lastY
				g.lastX, g.lastY = ev.X, ev.Y
				g.panX -= dx / g.zoom
				g.panY -= dy / g.zoom
				a.invalidate()
				return true
			}
			if h := a.graphNodeAt(ev.X, ev.Y); h != g.hover {
				g.hover = h
				a.invalidate()
			}
			return false
		case ui.InputPointerUp:
			if !g.drag {
				return false
			}
			g.drag = false
			if ev.Canceled {
				return true
			}
			dx, dy := ev.X-g.downX, ev.Y-g.downY
			if dx*dx+dy*dy > gestureSlopPx*gestureSlopPx {
				return true
			}
			hit := a.graphNodeAt(ev.X, ev.Y)
			if hit < 0 {
				return true
			}
			id := g.nodes[hit].ID
			g.sel = id
			if ev.Clicks >= 2 {
				a.afterBuild(func() { a.openFile(id) })
				return true
			}
			a.afterBuild(func() { a.revealItem(id) })
			return true
		}
		return false
	}
}

func (a *App) graphView(c *ui.Context) {
	t := c.Theme()
	g := &a.graph
	ui.Column(c).Grow(1).Fill().Children(func() {
		ui.Row(c).Padding(8, 14).Gap(10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Icon(c, icons.Get("map")).FontSize(14).TextColor(t.Accent)
			ui.Text(c, "关系图谱").Bold().FontSize(13)
			title := ""
			if i := a.graphIndex(g.root); i >= 0 {
				title = g.nodes[i].Title
			}
			ui.Text(c, title).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(1)
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("%d 个条目 · %d 条连线", len(g.nodes), len(g.edges))).FontSize(11).TextColor(t.TextMuted)
			depth := g.depth - 1
			if ui.Segmented(c, &depth, "1 层", "2 层").FontSize(11).Changed() {
				g.depth = depth + 1
				a.buildGraph()
			}
			tags := g.weakTags
			if ui.Checkbox(c, &tags, "共同标签").FontSize(11).Changed() {
				g.weakTags = tags
				a.buildGraph()
			}
			authors := g.weakAuthors
			if ui.Checkbox(c, &authors, "共同作者").FontSize(11).Changed() {
				g.weakAuthors = authors
				a.buildGraph()
			}
			if a.tinyButton(c, t, "graphfit", "scale", "显示全部节点", "居中", true).Clicked() {
				a.graphFit()
			}
			if a.tinyButton(c, t, "graphclose", "x", "关闭关系图谱", "关闭", true).Clicked() {
				a.closeGraph()
			}
		})
		ui.Row(c).Padding(4, 14).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "拖动平移，滚轮缩放，点一下选中，双击打开").FontSize(11).TextColor(t.TextMuted)
			if g.hover >= 0 && g.hover < len(g.nodes) {
				n := g.nodes[g.hover]
				hint := n.Title
				if n.Who != "" {
					hint = n.Who + " · " + n.Year + " · " + n.Title
				}
				ui.Text(c, hint).FontSize(11).TextColor(t.Text).SingleLine().Shrink(1)
			}
		})
		box := ui.Box(c).Grow(1).Fill().Background(t.Background).Clip()
		box.Draw(func(p *ui.Painter, rect ui.Rect) {
			g.drawn = rect
			if !g.fitted {
				g.fitted = true
				a.graphFit()
			}
			a.drawGraph(p, rect, t)
		})
		box.HandleInput(a.graphInput(c))
	})
	a.runLater(c)
}

func (a *App) drawGraph(p *ui.Painter, rect ui.Rect, t *ui.Theme) {
	g := &a.graph
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	toX := func(x float32) float32 { return cx + (x-g.panX)*g.zoom }
	toY := func(y float32) float32 { return cy + (y-g.panY)*g.zoom }
	for _, e := range g.edges {
		na, nb := g.nodes[e.A], g.nodes[e.B]
		x0, y0 := toX(na.X), toY(na.Y)
		x1, y1 := toX(nb.X), toY(nb.Y)
		path := (&ui.Path{}).MoveTo(x0, y0).LineTo(x1, y1)
		if e.Weak {
			path.Dash(0, 4, 3)
			col := t.TextMuted.Alpha(0.35)
			if e.Kind == "author" {
				col = t.Accent.Alpha(0.22)
			}
			p.StrokePath(path, 1, col)
			continue
		}
		p.StrokePath(path, 1.2, t.Border)
	}
	showLabels := len(g.nodes) <= 60 || g.zoom > 1.25
	for i, n := range g.nodes {
		x, y := toX(n.X), toY(n.Y)
		if x < rect.X-40 || x > rect.X+rect.W+40 || y < rect.Y-40 || y > rect.Y+rect.H+40 {
			continue
		}
		r := float32(graphNodeRadius)
		if n.Root {
			r += 2
		}
		fill := t.Surface
		stroke := t.Border
		width := float32(1.2)
		switch {
		case n.ID == g.sel:
			fill, stroke, width = t.Accent, t.Accent, 2
		case n.Root:
			fill, stroke, width = t.Accent.Alpha(0.85), t.Accent, 2
		case i == g.hover:
			fill, stroke = t.SurfaceHover, t.Accent
		}
		circle := (&ui.Path{}).Circle(x, y, r*g.zoom)
		p.FillPath(circle, fill)
		p.StrokePath(circle, width, stroke)
		if showLabels || n.Root || n.ID == g.sel || i == g.hover {
			label := truncate(n.Title, graphLabelMax)
			size := float32(11) * min(max(g.zoom, 0.8), 1.3)
			w, _ := p.MeasureText(0, ui.Span{Text: label, Size: size})
			p.Text(x-w/2, y+r*g.zoom+4, label, size, t.Text)
		}
	}
	if g.hover >= 0 && g.hover < len(g.nodes) {
		n := g.nodes[g.hover]
		line := n.Title
		sub := strings.TrimSpace(strings.Join(nonEmpty(n.Who, n.Year), " · "))
		w, _ := p.MeasureText(0, ui.Span{Text: line, Size: 12})
		tw := w
		if sub != "" {
			if sw, _ := p.MeasureText(0, ui.Span{Text: sub, Size: 10.5}); sw > tw {
				tw = sw
			}
		}
		x, y := toX(n.X), toY(n.Y)
		bx := x + 12
		by := y - 30
		bw := tw + 16
		if bx+bw > rect.X+rect.W-8 {
			bx = x - bw - 12
		}
		if by < rect.Y+4 {
			by = y + 12
		}
		bg, fg := t.Inverse, t.InverseText
		if bg.A == 0 {
			bg, fg = t.Text, t.Background
		}
		p.Fill(ui.Rect{X: bx, Y: by, W: bw, H: 40}, bg, 6)
		p.Text(bx+8, by+7, truncate(line, 46), 12, fg)
		if sub != "" {
			p.Text(bx+8, by+23, truncate(sub, 52), 10.5, fg.Alpha(0.8))
		}
	}
}

func nonEmpty(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}
