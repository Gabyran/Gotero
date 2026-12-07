package nreader

import (
	"math"

	"gotero/internal/pdfapi"
)

type LayoutOptions struct {
	Zoom   float32
	Width  float32
	Rotate int
	Gap    float32
	Margin float32
	Spread int
	Scroll int
}

const (
	SpreadNone = iota
	SpreadOdd
	SpreadEven
)

const (
	ScrollVertical = iota
	ScrollHorizontal
	ScrollWrapped
)

type rowSpan struct {
	top   float32
	first int
	last  int
}

type PageBox struct {
	Index  int
	X      float32
	Y      float32
	W      float32
	H      float32
	Points pdfapi.Size
	Rotate int
}

type Layout struct {
	Pages  []PageBox
	Width  float32
	Height float32
	Zoom   float32
	Gap    float32
	Rotate int
	Shown  pdfapi.Size
	Spread int
	Scroll int
	RowW   float32
	TotalW float32

	rows []rowSpan
}

const (
	MinZoom = 0.1
	MaxZoom = 8
)

func FitZoom(doc pdfapi.Document, width, margin float32, rotate int) (float32, error) {
	if doc == nil {
		return 1, nil
	}
	avail := width - 2*margin
	if avail < 32 {
		avail = 32
	}
	widest := float32(0)
	n := doc.PageCount()
	if n > 64 {
		n = 64
	}
	for i := 0; i < n; i++ {
		s, err := doc.Size(i)
		if err != nil {
			return 1, err
		}
		cs := pdfapi.ContentSize(s, rotate)
		if cs.W > widest {
			widest = cs.W
		}
	}
	if widest <= 0 {
		return 1, nil
	}
	return clampZoom(avail / widest), nil
}

func clampZoom(z float32) float32 {
	if z < MinZoom || math.IsNaN(float64(z)) {
		return MinZoom
	}
	if z > MaxZoom {
		return MaxZoom
	}
	return z
}

func BuildLayout(doc pdfapi.Document, opts LayoutOptions) (*Layout, error) {
	if doc == nil {
		return nil, pdfapi.ErrNoEngine
	}
	gap := opts.Gap
	if gap <= 0 {
		gap = 16
	}
	margin := opts.Margin
	if margin <= 0 {
		margin = 16
	}
	rotate := pdfapi.NormalizeRotate(opts.Rotate)
	zoom := clampZoom(opts.Zoom)
	width := opts.Width
	if width <= 0 {
		width = 800
	}
	scroll := opts.Scroll
	if scroll != ScrollHorizontal && scroll != ScrollWrapped {
		scroll = ScrollVertical
	}
	spread := opts.Spread
	if spread != SpreadOdd && spread != SpreadEven || scroll == ScrollWrapped {
		spread = SpreadNone
	}
	n := doc.PageCount()
	points := make([]pdfapi.Size, n)
	for i := range points {
		s, err := doc.Size(i)
		if err != nil {
			return nil, err
		}
		points[i] = s
	}
	l := &Layout{Zoom: zoom, Gap: gap, Width: width, Rotate: rotate, Spread: spread, Scroll: scroll}
	l.Pages = make([]PageBox, n)
	rows := layoutRows(points, spread, scroll, rotate, zoom, width, margin, gap)
	y := margin
	for _, row := range rows {
		var rowH, total float32
		for k, idx := range row {
			cs := pdfapi.ContentSize(points[idx], rotate)
			w, h := cs.W*zoom, cs.H*zoom
			rowH = max(rowH, h)
			if k > 0 {
				total += gap
			}
			total += w
			if cs.W > l.Shown.W {
				l.Shown.W = cs.W
			}
			if cs.H > l.Shown.H {
				l.Shown.H = cs.H
			}
		}
		l.RowW = max(l.RowW, total)
		var x float32
		if scroll == ScrollHorizontal || scroll == ScrollWrapped {
			x = max(margin, (width-total)/2)
		} else {
			x = (width - total) / 2
		}
		for _, idx := range row {
			cs := pdfapi.ContentSize(points[idx], rotate)
			w, h := cs.W*zoom, cs.H*zoom
			l.Pages[idx] = PageBox{
				Index:  idx,
				X:      x,
				Y:      y + (rowH-h)/2,
				W:      w,
				H:      h,
				Points: points[idx],
				Rotate: rotate,
			}
			x += w + gap
		}
		l.rows = append(l.rows, rowSpan{top: y, first: row[0], last: row[len(row)-1]})
		y += rowH + gap
	}
	l.Height = y - gap + margin
	l.TotalW = l.RowW + 2*margin
	if len(l.Pages) == 0 {
		l.Height = margin * 2
		l.TotalW = margin * 2
	}
	return l, nil
}

func layoutRows(points []pdfapi.Size, spread, scroll int, rotate int, zoom, width, margin, gap float32) [][]int {
	n := len(points)
	if n == 0 {
		return nil
	}
	if scroll == ScrollHorizontal {
		row := make([]int, n)
		for i := range row {
			row[i] = i
		}
		return [][]int{row}
	}
	var rows [][]int
	avail := width - 2*margin
	for i := 0; i < n; {
		if scroll == ScrollWrapped {
			row := []int{i}
			cs := pdfapi.ContentSize(points[i], rotate)
			w := cs.W * zoom
			for j := i + 1; j < n; j++ {
				wj := pdfapi.ContentSize(points[j], rotate).W * zoom
				if w+gap+wj > avail {
					break
				}
				w += gap + wj
				row = append(row, j)
			}
			rows = append(rows, row)
			i += len(row)
			continue
		}
		count := 1
		switch spread {
		case SpreadOdd:
			if i > 0 && i+1 < n {
				count = 2
			}
		case SpreadEven:
			if i+1 < n {
				count = 2
			}
		}
		row := make([]int, count)
		for k := range row {
			row[k] = i + k
		}
		rows = append(rows, row)
		i += count
	}
	return rows
}

func (l *Layout) rowAt(y float32) int {
	rows := l.rows
	lo, hi := 0, len(rows)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if rows[mid].top <= y {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

func (l *Layout) rowOf(page int) int {
	rows := l.rows
	lo, hi := 0, len(rows)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if rows[mid].first <= page {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

// RowRange returns the first and last page of the row holding page.
func (l *Layout) RowRange(page int) (int, int) {
	if len(l.rows) == 0 {
		return page, page
	}
	page = max(0, min(page, len(l.Pages)-1))
	row := l.rows[l.rowOf(page)]
	return row.first, row.last
}

// NextRowPage returns the first page of the row dir rows from the one holding
// page, clamped to the pages there are.
func (l *Layout) NextRowPage(page, dir int) int {
	if len(l.rows) == 0 {
		return page
	}
	row := l.rowOf(max(0, min(page, len(l.Pages)-1))) + dir
	row = max(0, min(row, len(l.rows)-1))
	return l.rows[row].first
}

func (l *Layout) rowBottom(row rowSpan) float32 {
	bottom := row.top
	for i := row.first; i <= row.last; i++ {
		bottom = max(bottom, l.Pages[i].Y+l.Pages[i].H)
	}
	return bottom
}

func (l *Layout) PageAt(y float32) int {
	if len(l.Pages) == 0 || len(l.rows) == 0 {
		return 0
	}
	return l.rows[l.rowAt(y)].first
}

func (l *Layout) PageAtPoint(x, y float32) int {
	if len(l.Pages) == 0 || len(l.rows) == 0 {
		return 0
	}
	row := l.rows[l.rowAt(y)]
	best, bestDist := row.first, float32(0)
	for i := row.first; i <= row.last; i++ {
		b := l.Pages[i]
		if x >= b.X && x <= b.X+b.W {
			return i
		}
		var d float32
		if x < b.X {
			d = b.X - x
		} else {
			d = x - (b.X + b.W)
		}
		if i == row.first || d < bestDist {
			best, bestDist = i, d
		}
	}
	return best
}

func (l *Layout) Visible(scrollY, viewH, before, after float32) []int {
	if len(l.Pages) == 0 {
		return nil
	}
	if viewH <= 0 {
		viewH = 1
	}
	top := scrollY - before*viewH
	bottom := scrollY + viewH + after*viewH
	start := l.rowAt(top)
	if l.rows[start].top > top {
		if start > 0 {
			start--
		}
	}
	out := make([]int, 0, 8)
	for r := start; r < len(l.rows); r++ {
		row := l.rows[r]
		if row.top > bottom {
			break
		}
		if l.rowBottom(row) < top {
			continue
		}
		for i := row.first; i <= row.last; i++ {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		out = append(out, max(0, min(l.rows[start].first, len(l.Pages)-1)))
	}
	return out
}

func (l *Layout) MaxScroll(viewH float32) float32 {
	m := l.Height - viewH
	if m < 0 {
		return 0
	}
	return m
}

func (l *Layout) ScrollForPage(page int, viewH float32) float32 {
	if page < 0 || page >= len(l.Pages) || l.Scroll == ScrollHorizontal {
		return 0
	}
	top := l.rows[l.rowOf(page)].top
	if top <= 0 {
		return 0
	}
	return max(0, top-8)
}

// ScrollXForPage returns where to scroll sideways to show page.
func (l *Layout) ScrollXForPage(page int) float32 {
	if page < 0 || page >= len(l.Pages) {
		return 0
	}
	return max(0, l.Pages[page].X-8)
}

func (l *Layout) PagePoint(box PageBox, dx, dy float32) (float32, float32) {
	z := l.Zoom
	if z <= 0 {
		z = 1
	}
	x := dx / z
	y := dy / z
	switch box.Rotate {
	case 90:
		return y, box.Points.H - x
	case 180:
		return box.Points.W - x, box.Points.H - y
	case 270:
		return box.Points.W - y, x
	}
	return x, y
}

func (l *Layout) DisplayRect(box PageBox, r pdfapi.Rect) pdfapi.Rect {
	x0, y0 := l.DisplayPoint(box, r.X0, r.Y0)
	x1, y1 := l.DisplayPoint(box, r.X1, r.Y1)
	return pdfapi.Rect{X0: min(x0, x1), Y0: min(y0, y1), X1: max(x0, x1), Y1: max(y0, y1)}
}

func (l *Layout) DisplayPoint(box PageBox, x, y float32) (float32, float32) {
	z := l.Zoom
	if z <= 0 {
		z = 1
	}
	switch box.Rotate {
	case 90:
		return (box.Points.H - y) * z, x * z
	case 180:
		return (box.Points.W - x) * z, (box.Points.H - y) * z
	case 270:
		return y * z, (box.Points.W - x) * z
	}
	return x * z, y * z
}

func (l *Layout) Buffer(box PageBox, ratio float32) (int, int) {
	if ratio <= 0 {
		ratio = 1
	}
	pw := int(pdfapi.ContentSize(box.Points, box.Rotate).W*l.Zoom*ratio + 0.5)
	ph := int(pdfapi.ContentSize(box.Points, box.Rotate).H*l.Zoom*ratio + 0.5)
	if pw < 1 {
		pw = 1
	}
	if ph < 1 {
		ph = 1
	}
	return pw, ph
}

// VisibleX returns the pages of a row that scrollX, with viewW, shows, from
// the first to the last, those partly in view included.
func (l *Layout) VisibleX(scrollX, viewW, before, after float32) []int {
	if len(l.Pages) == 0 {
		return nil
	}
	if viewW <= 0 {
		viewW = 1
	}
	left := scrollX - before*viewW
	right := scrollX + viewW + after*viewW
	out := make([]int, 0, 8)
	for i, p := range l.Pages {
		if p.X > right {
			break
		}
		if p.X+p.W < left {
			continue
		}
		out = append(out, i)
	}
	if len(out) == 0 {
		out = append(out, l.PageAtPoint(left, l.Pages[0].Y))
	}
	return out
}
