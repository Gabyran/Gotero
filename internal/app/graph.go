package app

import (
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	graphMaxChosen  = 450
	graphMaxEdges   = 1200
	graphNodeRadius = 7
	graphMinZoom    = 0.25
	graphMaxZoom    = 2.6
	graphLabelMax   = 18
)

type graphNode struct {
	ID    int64
	Title string
	Type  string
	Year  string
	Who   string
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
	scope       *ui.Signal[int]
	weakTags    *ui.Signal[bool]
	weakAuthors *ui.Signal[bool]
	hover       *ui.Signal[int]
	canvas      ui.Element
}

type graphState struct {
	open        bool
	root        int64
	roots       []int64
	partial     bool
	onlyChosen  bool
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
		g.sigs = &graphSignals{
			rev:         ui.NewSignal(0),
			scope:       ui.NewSignal(g.scopeIndex()),
			weakTags:    ui.NewSignal(g.weakTags),
			weakAuthors: ui.NewSignal(g.weakAuthors),
			hover:       ui.NewSignal(g.hover),
		}
	}
	return g.sigs
}

func (g *graphState) scopeIndex() int {
	if g.onlyChosen {
		return 1
	}
	return 0
}

func (g *graphState) syncSignals() {
	if g.sigs == nil {
		return
	}
	g.sigs.scope.Set(g.scopeIndex())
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

func (a *App) openGraph(ids ...int64) {
	roots := uniqueTopIDs(ids)
	if id := a.detailID(); len(roots) == 0 && id != 0 {
		roots = []int64{id}
	}
	if len(roots) == 0 {
		a.setStatus("先选一条条目")
		return
	}
	roots = a.graphDrawable(roots)
	if len(roots) == 0 {
		a.setStatus(tr("选中的条目在回收站里，没有图谱可画"))
		return
	}
	if len(roots) > graphMaxChosen {
		roots = roots[:graphMaxChosen]
		a.setStatus(trf("选得太多，图谱只画前 %d 篇", graphMaxChosen))
	}
	sel := int64(0)
	if len(roots) == 1 {
		sel = roots[0]
	}
	a.graph = graphState{
		open:        true,
		root:        roots[0],
		roots:       roots,
		weakTags:    true,
		weakAuthors: true,
		zoom:        1,
		sel:         sel,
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
	g.partial = false
	g.hover = -1
	g.fitted = false
	g.roots = a.graphDrawable(g.roots)
	if len(g.roots) == 0 {
		a.setStatus(tr("选中的条目在回收站里，没有图谱可画"))
		g.syncSignals()
		return
	}
	if !slices.Contains(g.roots, g.root) {
		g.root = g.roots[0]
	}
	root := g.root
	manual, shared := a.graphManualLinks(g.roots), a.graphSharedGroups(g.roots)
	ids := slices.Clone(g.roots)
	if !g.onlyChosen {
		ids = append(ids, graphClosest(g.roots, manual, shared)...)
	}
	byID := a.graphItems(ids)
	index := make(map[int64]int, len(ids))
	for _, id := range ids {
		n := byID[id]
		if strings.TrimSpace(n.Title) == "" {
			n.Title = "(无标题)"
		}
		n.Root = len(g.nodes) < len(g.roots)
		index[id] = len(g.nodes)
		g.nodes = append(g.nodes, n)
	}
	var lines []graphEdge
	paired := map[[2]int]bool{}
	link := func(x, y int, kind string) {
		pair := [2]int{min(x, y), max(x, y)}
		if x == y || paired[pair] {
			return
		}
		paired[pair] = true
		lines = append(lines, graphEdge{A: x, B: y, Weak: kind != graphKindRelated, Kind: kind})
	}
	for i, id := range g.roots {
		for _, other := range manual[id] {
			if j, ok := index[other]; ok {
				link(i, j, graphKindRelated)
			}
		}
	}
	for _, group := range shared {
		if !graphSharedPairs(group, index, len(g.roots), link) {
			g.partial = true
		}
	}
	g.partial = g.partial || len(lines) > graphMaxEdges
	g.edges = graphKeepLines(lines, len(g.nodes))
	for _, e := range g.edges {
		g.nodes[e.A].Deg++
		g.nodes[e.B].Deg++
	}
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
			ui.Text(tr("关系图谱")).Style(s.FontWeight(s.Bold), s.FontSize(13))
			ui.Text(func() string {
				gs.rev.Get()
				if len(g.roots) > 1 {
					return trf("选中的 %d 篇", len(g.roots))
				}
				if i := a.graphIndex(g.root); i >= 0 {
					return g.nodes[i].Title
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
			ui.Spacer()
			ui.Text(func() string {
				gs.rev.Get()
				if g.partial {
					return trf("%d 个条目 · %d 条连线（太多，没画全）", len(g.nodes), len(g.edges))
				}
				return trf("%d 个条目 · %d 条连线", len(g.nodes), len(g.edges))
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Show(func() bool {
				gs.rev.Get()
				return len(g.roots) > 1
			}, func() {
				ui.Segmented(gs.scope, tr("加上相关文献"), tr("只看选中的")).Style(s.FontSize(11)).OnChange(func() {
					g.onlyChosen = gs.scope.Peek() == 1
					a.buildGraph()
				})
			})
			graphKindToggle(gs.weakAuthors, tr("共同作者"), graphKindAuthor, func() {
				g.weakAuthors = gs.weakAuthors.Peek()
				a.buildGraph()
			})
			graphKindToggle(gs.weakTags, tr("共同标签"), graphKindTag, func() {
				g.weakTags = gs.weakTags.Peek()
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

func (g *graphState) labelled(i int) bool {
	n := g.nodes[i]
	return len(g.nodes) <= 60 || g.zoom > 1.25 || n.Root && len(g.roots) == 1 || n.ID == g.sel || i == g.hover
}

func (a *App) drawGraph(p *ui.Painter, rect ui.Rect, t *ui.Theme) {
	g := &a.graph
	cx, cy := rect.X+rect.W/2, rect.Y+rect.H/2
	toX := func(x float32) float32 { return cx + (x-g.panX)*g.zoom }
	toY := func(y float32) float32 { return cy + (y-g.panY)*g.zoom }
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
		if e.Kind == graphKindTag {
			path.Dash(0, 4, 3)
		}
		p.StrokePath(path, graphLineWidth(e.Kind), t.Resolve(graphLineColor(e.Kind)))
	}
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
		case n.Root:
			fill, stroke = accentCol, accentCol
		case n.ID == g.sel:
			fill, stroke, width = surfaceHoverCol, accentCol, 2
		case i == g.hover:
			fill, stroke = surfaceHoverCol, accentCol
		}
		circle := (&ui.Path{}).Circle(x, y, r*g.zoom)
		p.FillPath(circle, fill)
		p.StrokePath(circle, width, stroke)
		if n.Root && n.ID == g.sel && len(g.roots) > 1 {
			p.StrokePath((&ui.Path{}).Circle(x, y, r*g.zoom+3), 1.2, accentCol)
		}
		if g.labelled(i) {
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
