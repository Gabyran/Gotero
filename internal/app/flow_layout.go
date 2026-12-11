package app

import (
	"fmt"
	"math"
	"sort"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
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

func (r *flowReader) estimateHeights(blocks []flowdoc.Block, colW float32) []float32 {
	out := make([]float32, len(blocks))
	if colW <= 60 {
		colW = 520
	}
	baseLH := r.fontSize * r.lineHeight()
	for i, b := range blocks {
		top, _, bottom, _ := r.blockPaddingAt(i, b)
		pad := top + bottom
		var h float32
		switch {
		case b.Kind == flowdoc.KindRule:
			h = 1
		case b.Image != nil:
			w, ih := float32(b.Image.Width), float32(b.Image.Height)
			if w <= 0 || ih <= 0 {
				h = colW * 0.45
			} else {
				if w > colW {
					ih = ih * colW / w
				}
				h = ih
			}
		case b.Kind == flowdoc.KindTableRow:
			h = r.fontSize * 0.92 * 1.45
		default:
			size := r.fontSize
			lh := baseLH
			if b.Kind == flowdoc.KindHeading {
				size *= headingScale(b.Level)
				lh = size * 1.27
			}

			effChars := float32(0)
			for _, sp := range b.Spans {
				for _, rn := range sp.Text {
					if rn > 0x2E80 {
						effChars += 1.0
					} else {
						effChars += 0.52
					}
				}
			}
			if effChars < 1 {
				effChars = float32(max(utf8.RuneCountInString(b.Text()), 1)) * 0.55
			}
			w := max(colW-b.Indent*r.fontSize-float32(b.Depth)*r.fontSize, 160)
			charsPerLine := max(w/max(size, 10), 10)
			lines := float32(math.Ceil(float64(effChars / charsPerLine)))
			if lines < 1 {
				lines = 1
			}
			h = lines * lh
		}
		if h+pad < 16 {
			out[i] = 16
		} else {
			out[i] = h + pad
		}
	}
	return out
}

func (r *flowReader) patchMeasuredHeights(first, last int) {
	if r.layout == nil {
		return
	}
	n := len(r.layout.heights)
	if last >= n {
		last = n - 1
	}
	scrollY := r.scrollY()
	minChanged := n
	var scrollDelta float32
	for i := first; i <= last; i++ {
		var h float32
		if rect, ok := r.extraRects[i]; ok && rect.H > 0 {
			h = rect.H
		} else if rect, ok := r.rowRects[i+1]; ok && rect.H > 0 {
			h = rect.H
		} else {
			continue
		}
		old := r.layout.heights[i]
		d := h - old
		if d > -0.5 && d < 0.5 {
			continue
		}
		if scrollY > 0 && r.blockTop(i)+old <= scrollY {
			scrollDelta += d
		}
		r.layout.heights[i] = h
		if i < minChanged {
			minChanged = i
		}
	}
	if minChanged < n {
		for j := minChanged; j < n; j++ {
			r.layout.tops[j+1] = r.layout.tops[j] + r.layout.heights[j]
		}
		r.layout.total = r.layout.tops[n]
		if scrollDelta != 0 {
			r.scrollState().ScrollTo(0, max(0, scrollY+scrollDelta))
		}
		r.postUI(func() { bumpRev(r.sig().layoutRev) })
	}
}

func (r *flowReader) relayout() {
	if r.extraRects != nil {
		clear(r.extraRects)
	} else {
		r.extraRects = map[int]ui.Rect{}
	}
	if r.layout == nil {
		r.changeAppearance(func() {})
		return
	}
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil || len(ch.doc.Blocks) == 0 {
		return
	}
	top := r.currentPos()
	if r.jump != nil {
		top = *r.jump
	}
	colW := r.columnWidth()
	key := r.layoutKey(len(ch.doc.Blocks))
	r.layout = newFlowLayout(key, r.estimateHeights(ch.doc.Blocks, colW), colW)
	r.jump = &flowPos{Chapter: top.Chapter, Block: top.Block, Offset: top.Offset}
	if target, ok := r.jumpTarget(r.jump); ok {
		r.scrollState().ScrollTo(0, max(0, target))
	}
	if r.sigs != nil {
		bumpRev(r.sigs.layoutRev)
	}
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
		Y: r.listRect.Y + r.blockTop(i) - r.scrollY(),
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
	y := r.scrollY() - flowTopInset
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

func (r *flowReader) topBlockOffset() (block, off int, ok bool) {
	block, rect, ok := r.topBlock()
	if !ok {
		return 0, 0, false
	}
	if r.framed {
		p := r.currentPos()
		return p.Block, p.Offset, true
	}
	if r.listRect.H > 0 && rect.H > 0 {
		if intra := float64(r.listRect.Y - rect.Y); intra > 0 {
			if total := r.blockRunes(block); total > 0 {
				frac := flowClampF(float32(intra/float64(rect.H)), 0, 1)
				off = int(frac*float32(total) + 0.5)
			}
		}
	}
	return block, off, true
}

func (r *flowReader) jumpTarget(p *flowPos) (float32, bool) {
	if r.layout == nil || p.Block < 0 || p.Block >= len(r.layout.heights) {
		return 0, false
	}
	inner := float32(0)
	if total := r.blockRunes(p.Block); total > 0 && p.Offset > 0 {
		inner = flowClampF(float32(p.Offset)/float32(total), 0, 1) * r.blockHeight(p.Block)
	}
	return r.blockTop(p.Block) + inner, true
}
