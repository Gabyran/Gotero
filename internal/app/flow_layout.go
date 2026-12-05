package app

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"
)

type flowMeasure struct {
	key     string
	heights []float32
}

type flowLayout struct {
	key     string
	heights []float32
	tops    []float32
	total   float32
	width   float32
}

func newFlowLayout(key string, heights []float32, width float32) *flowLayout {
	l := &flowLayout{key: key, heights: append([]float32(nil), heights...), width: width}
	l.tops = make([]float32, len(heights)+1)
	for i, h := range heights {
		l.tops[i+1] = l.tops[i] + h
	}
	l.total = l.tops[len(l.tops)-1]
	return l
}

func (l *flowLayout) setHeight(i int, h float32) float32 {
	d := h - l.heights[i]
	l.heights[i] = h
	for j := i + 1; j < len(l.tops); j++ {
		l.tops[j] += d
	}
	l.total += d
	return d
}

func (r *flowReader) patchExtraHeights(first, last int) {
	if r.layout == nil {
		return
	}
	changed := false
	for i := first; i <= last && i < len(r.layout.heights); i++ {
		rect, ok := r.extraRects[i]
		if !ok || rect.H <= 0 {
			continue
		}
		old := r.layout.heights[i]
		if d := rect.H - old; d > -0.5 && d < 0.5 {
			continue
		}
		above := r.blockTop(i)+old <= r.scroll.Y
		d := r.layout.setHeight(i, rect.H)
		if above {
			r.scroll.Y = max(0, r.scroll.Y+d)
		}
		changed = true
	}
	if changed {
		r.wake()
	}
}

func (r *flowReader) relayout() {
	r.extraRects = nil
	r.changeAppearance(func() {})
}

func (r *flowReader) layoutKey(n int) string {
	just := 0
	if r.justify {
		just = 1
	}
	return fmt.Sprintf("%d|%d|%.2f|%d|%d|%.1f|%d", r.cur, int(r.fontSize), r.lineHeight(), r.lineMode, r.widthMode, r.columnWidth(), just)
}

func (r *flowReader) layoutReady() bool { return r.layout != nil }

func (r *flowReader) blockTop(i int) float32 {
	if r.layout == nil || i < 0 || i >= len(r.layout.tops)-1 {
		return flowTopInset
	}
	return flowTopInset + r.layout.tops[i]
}

func (r *flowReader) blockHeight(i int) float32 {
	if r.layout == nil || i < 0 || i >= len(r.layout.heights) {
		return 0
	}
	return r.layout.heights[i]
}

func (r *flowReader) contentHeight() float32 {
	if r.layout == nil {
		return 0
	}
	return flowTopInset + r.layout.total + flowBottomInset
}

func (r *flowReader) columnX() float32 {
	w := r.columnWidth()
	if r.listRect.W <= w {
		return r.listRect.X
	}
	return r.listRect.X + (r.listRect.W-w)/2
}

func (r *flowReader) blockRect(i int) ui.Rect {
	colW := r.columnWidth()
	return ui.Rect{
		X: r.columnX(),
		Y: r.listRect.Y + r.blockTop(i) - r.scroll.Y,
		W: colW,
		H: r.blockHeight(i),
	}
}

func (r *flowReader) window(viewTop, viewH float32) (int, int) {
	if r.layout == nil || len(r.layout.heights) == 0 {
		return 0, -1
	}
	n := len(r.layout.heights)
	top := viewTop - viewH
	bottom := viewTop + 2*viewH
	first := sort.Search(n, func(i int) bool {
		return flowTopInset+r.layout.tops[i]+r.layout.heights[i] > top
	})
	if first >= n {
		first = n - 1
	}
	last := first
	for last < n && flowTopInset+r.layout.tops[last] < bottom {
		last++
	}
	last--
	if last < first {
		last = first
	}
	if r.selDrag {
		if a := r.selectionFirstBlock(); a >= 0 && a < first && first-a < 400 {
			first = a
		}
	}
	return first, last
}

func (r *flowReader) topBlock() (int, ui.Rect, bool) {
	if r.layout == nil {
		return r.topBlockFromRects()
	}
	n := len(r.layout.heights)
	if n == 0 {
		return 0, ui.Rect{}, false
	}
	y := r.scroll.Y - flowTopInset
	i := sort.Search(n, func(i int) bool {
		return r.layout.tops[i]+r.layout.heights[i] > y
	})
	if i >= n {
		i = n - 1
	}
	return i, r.blockRect(i), true
}

func (r *flowReader) topBlockFromRects() (int, ui.Rect, bool) {
	if r.listRect.H <= 0 || len(r.blocks()) == 0 {
		return 0, ui.Rect{}, false
	}
	bestRow := -1
	var best ui.Rect
	for row, rect := range r.rowRects {
		if rect.H <= 0 || row < 1 {
			continue
		}
		if rect.Y <= r.listRect.Y+1 && rect.Y+rect.H > r.listRect.Y {
			bestRow, best = row, rect
			break
		}
		if rect.Y > r.listRect.Y && bestRow < 0 {
			bestRow, best = row, rect
		}
	}
	if bestRow < 0 {
		return 0, ui.Rect{}, false
	}
	return bestRow - 1, best, true
}

func (r *flowReader) jumpTarget(p *flowPos) (float32, bool) {
	if r.layout == nil || p.Block < 0 || p.Block >= len(r.layout.heights) {
		return 0, false
	}
	inner := float32(0)
	if total := r.blockRunes(p.Block); total > 0 && p.Offset > 0 {
		inner = clampF(float32(p.Offset)/float32(total), 0, 1) * r.blockHeight(p.Block)
	}
	return r.blockTop(p.Block) + inner, true
}
