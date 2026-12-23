package app

import (
	"fmt"
	"math"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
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

type graphSignals struct {
	rev         *ui.Signal[int]
	depth       *ui.Signal[int]
	weakTags    *ui.Signal[bool]
	weakAuthors *ui.Signal[bool]
	hover       *ui.Signal[int]
	canvas      ui.Element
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
	sigs        *graphSignals
}

func (g *graphState) sig() *graphSignals {
	if g.sigs == nil {
		d := g.depth - 1
		if d < 0 {
			d = 0
		}
		g.sigs = &graphSignals{
			rev:         ui.NewSignal(0),
			depth:       ui.NewSignal(d),
			weakTags:    ui.NewSignal(g.weakTags),
			weakAuthors: ui.NewSignal(g.weakAuthors),
			hover:       ui.NewSignal(g.hover),
		}
	}
	return g.sigs
}

func (g *graphState) syncSignals() {
	if g.sigs == nil {
		return
	}
	d := g.depth - 1
	if d < 0 {
		d = 0
	}
	g.sigs.depth.Set(d)
	g.sigs.weakTags.Set(g.weakTags)
	g.sigs.weakAuthors.Set(g.weakAuthors)
	g.sigs.hover.Set(g.hover)
	bumpRev(g.sigs.rev)
	g.repaint()
}

func (g *graphState) repaint() {
	if g.sigs != nil && g.sigs.canvas.Valid() {
		g.sigs.canvas.Repaint()
	}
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
	a.refreshMain()
}

func (a *App) detailID() int64 {
	if d := a.sig().detail.Peek(); d != nil {
		return d.ID
	}
	return 0
}

func (a *App) closeGraph() {
	a.graph.open = false
	a.refreshMain()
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
		g.syncSignals()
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
	g.syncSignals()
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
			prev := -1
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
			prev := -1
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
	g.repaint()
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
	g.repaint()
}

func (a *App) graphPointer(ev ui.PointerEvent) {
	g := &a.graph
	if !g.open {
		return
	}
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button != 0 {
			return
		}
		g.drag = true
		g.downX, g.downY = ev.X, ev.Y
		g.lastX, g.lastY = ev.X, ev.Y
	case ui.PointerMove:
		if g.drag {
			dx, dy := ev.X-g.lastX, ev.Y-g.lastY
			g.lastX, g.lastY = ev.X, ev.Y
			g.panX -= dx / g.zoom
			g.panY -= dy / g.zoom
			g.repaint()
		}
	case ui.PointerCancel:
		g.drag = false
	case ui.PointerRelease:
		if !g.drag {
			return
		}
		g.drag = false
		dx, dy := ev.X-g.downX, ev.Y-g.downY
		if dx*dx+dy*dy > gestureSlopPx*gestureSlopPx {
			return
		}
		hit := a.graphNodeAt(ev.X, ev.Y)
		if hit < 0 {
			return
		}
		id := g.nodes[hit].ID
		g.sel = id
		g.repaint()
		if ev.Clicks >= 2 {
			a.afterBuild(func() { a.openFile(id) })
			return
		}
		a.afterBuild(func() {
			if idx, ok := a.index[id]; ok {
				a.selectItem(idx)
				a.selDirty = true
			}
			a.revealItem(id)
		})
	}
}

func (a *App) graphHoverAt(x, y float32) {
	g := &a.graph
	if !g.open || g.drag {
		return
	}
	if h := a.graphNodeAt(x, y); h != g.hover {
		g.hover = h
		g.sig().hover.Set(h)
		g.repaint()
	}
}

func (a *App) graphView() {
	c := ui.Current()
	t := themeSnap(c)
	g := &a.graph
	gs := g.sig()
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Icon(icons.Get("map")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent))
			ui.Text("关系图谱").Style(s.FontWeight(s.Bold), s.FontSize(13))
			ui.Text(func() string {
				gs.rev.Get()
				if i := a.graphIndex(g.root); i >= 0 {
					return g.nodes[i].Title
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
			ui.Spacer()
			ui.Text(func() string {
				gs.rev.Get()
				return fmt.Sprintf("%d 个条目 · %d 条连线", len(g.nodes), len(g.edges))
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Segmented(gs.depth, "1 层", "2 层").Style(s.FontSize(11)).OnChange(func() {
				g.depth = gs.depth.Peek() + 1
				a.buildGraph()
			})
			ui.Checkbox(gs.weakTags, "共同标签").Style(s.FontSize(11)).OnChange(func() {
				g.weakTags = gs.weakTags.Peek()
				a.buildGraph()
			})
			ui.Checkbox(gs.weakAuthors, "共同作者").Style(s.FontSize(11)).OnChange(func() {
				g.weakAuthors = gs.weakAuthors.Peek()
				a.buildGraph()
			})
			a.tinyButton(t, "graphfit", "scale", "显示全部节点", "居中", true).OnClick(func() {
				a.graphFit()
			})
			a.tinyButton(t, "graphclose", "x", "关闭关系图谱", "关闭", true).OnClick(a.closeGraph)
		})
		ui.Row().Style(s.Padding(spaceTight, spaceInset), s.Gap(spacePair), s.Align(s.Center)).Children(func() {
			ui.Text("拖动平移，滚轮缩放，点一下选中，双击打开").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Show(func() bool {
				gs.rev.Get()
				h := gs.hover.Get()
				return h >= 0 && h < len(g.nodes)
			}, func() {
				ui.Text(func() string {
					gs.rev.Get()
					h := gs.hover.Get()
					if h < 0 || h >= len(g.nodes) {
						return ""
					}
					n := g.nodes[h]
					if n.Who != "" {
						return n.Who + " · " + n.Year + " · " + n.Title
					}
					return n.Title
				}).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Shrink(1))
			})
		})
		box := ui.Box().Ref(&gs.canvas).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Overflow(s.Clip))
		box.Draw(func(p *ui.Painter, rect ui.Rect) {
			g.drawn = rect
			if !g.fitted {
				g.fitted = true
				a.graphFit()
			}
			a.drawGraph(p, rect, c.Theme())
		})
		box.OnScroll(func(ev ui.ScrollEvent) bool {
			if !g.open || ev.DY == 0 {
				return false
			}
			a.graphZoomAt(ev.X, ev.Y, float32(math.Pow(1.0016, float64(-ev.DY))))
			return true
		})
		box.OnPinch(func(ev ui.Pinch) {
			if !g.open {
				return
			}
			a.graphZoomAt(ev.X, ev.Y, ev.Scale)
		})
		box.OnPointerMove(a.graphHoverAt)
		box.OnHover(func(in bool) {
			if !in && g.hover >= 0 {
				g.hover = -1
				gs.hover.Set(-1)
				g.repaint()
			}
		})
		box.OnPointer(a.graphPointer)
	})
	ui.Effect(func() {
		gs.rev.Get()
		gs.hover.Get()
		if gs.canvas.Valid() {
			gs.canvas.Repaint()
		}
	})
}

func (a *App) drawGraph(p *ui.Painter, rect ui.Rect, t *ui.Theme) {
	g := &a.graph
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	toX := func(x float32) float32 { return cx + (x-g.panX)*g.zoom }
	toY := func(y float32) float32 { return cy + (y-g.panY)*g.zoom }
	textMutedCol := t.Resolve(t.TextMuted)
	accentCol := t.Resolve(t.Accent)
	borderCol := t.Resolve(t.Border)
	surfaceCol := t.Resolve(t.Surface)
	surfaceHoverCol := t.Resolve(t.SurfaceHover)
	textCol := t.Resolve(t.Text)
	bgCol := t.Resolve(t.Background)
	for _, e := range g.edges {
		na, nb := g.nodes[e.A], g.nodes[e.B]
		x0, y0 := toX(na.X), toY(na.Y)
		x1, y1 := toX(nb.X), toY(nb.Y)
		path := (&ui.Path{}).MoveTo(x0, y0).LineTo(x1, y1)
		if e.Weak {
			path.Dash(0, 4, 3)
			col := textMutedCol.Alpha(0.35)
			if e.Kind == "author" {
				col = accentCol.Alpha(0.22)
			}
			p.StrokePath(path, 1, col)
			continue
		}
		p.StrokePath(path, 1.2, borderCol)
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
		fill := surfaceCol
		stroke := borderCol
		width := float32(1.2)
		switch {
		case n.ID == g.sel:
			fill, stroke, width = accentCol, accentCol, 2
		case n.Root:
			fill, stroke, width = accentCol.Alpha(0.85), accentCol, 2
		case i == g.hover:
			fill, stroke = surfaceHoverCol, accentCol
		}
		circle := (&ui.Path{}).Circle(x, y, r*g.zoom)
		p.FillPath(circle, fill)
		p.StrokePath(circle, width, stroke)
		if showLabels || n.Root || n.ID == g.sel || i == g.hover {
			label := truncate(n.Title, graphLabelMax)
			size := float32(11) * min(max(g.zoom, 0.8), 1.3)
			l := p.ShapeText(label, s.FontSize(size), 0)
			p.Text(l, x-l.Width/2, y+r*g.zoom+4, textCol)
		}
	}
	if g.hover >= 0 && g.hover < len(g.nodes) {
		n := g.nodes[g.hover]
		line := n.Title
		sub := strings.TrimSpace(strings.Join(nonEmpty(n.Who, n.Year), " · "))
		l := p.ShapeText(line, s.FontSize(12), 0)
		tw := l.Width
		if sub != "" {
			if sl := p.ShapeText(sub, s.FontSize(10.5), 0); sl.Width > tw {
				tw = sl.Width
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
		bg, fg := t.Resolve(t.Inverse), t.Resolve(t.InverseText)
		if !bg.IsSet() {
			bg, fg = textCol, bgCol
		}
		p.Fill(ui.Rect{X: bx, Y: by, W: bw, H: 40}, bg, 6)
		p.Text(p.ShapeText(truncate(line, 46), s.FontSize(12), 0), bx+8, by+7, fg)
		if sub != "" {
			p.Text(p.ShapeText(truncate(sub, 52), s.FontSize(10.5), 0), bx+8, by+23, fg.Alpha(0.8))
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
