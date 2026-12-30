package app

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

type colFocusState struct {
	active       bool
	page         int
	colIdx       int
	cols         []pdfapi.Rect
	savedZoom    float32
	savedFit     bool
	savedFitMode string
	hoverPage    int
	hoverIdx     int
	hoverOn      bool

	down  bool
	downX float32
	downY float32
	cache map[int][]pdfapi.Rect
}

func (r *nativeReader) clickZoomsColumn() bool {
	return prefFuncFeatureOn(r.opts.Pref, prefClickZoomColumn, false)
}

func (r *nativeReader) selectToolButton() {
	sg := r.sig()
	on := func() bool { return sg.tool.Get() == toolSelect && !sg.hand.Get() }
	ui.ButtonBase().Key("reader-tool-select").
		Style(s.Width(28), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), readerHoverBg, s.When(on, readerActiveBg)).
		Label(tr("选字")).Tooltip(tr("选字模式：选择文本或点击批注（Esc）")).
		Children(func() {
			ui.Icon(icons.Get("text-select")).Style(s.FontSize(15), activeTint(on))
		}).
		OnClick(r.do(func() {
			r.tool = toolSelect
			r.setHand(false)
			r.clearHoverCursors()
		}))
}

func (r *nativeReader) colFocusChipLabel() string {
	if len(r.colFocus.cols) == 2 {
		if r.colFocus.colIdx == 0 {
			return tr("聚焦左栏 · Esc 还原")
		}
		return tr("聚焦右栏 · Esc 还原")
	}
	return trf("聚焦第 %d 栏 · Esc 还原", r.colFocus.colIdx+1)
}

func (r *nativeReader) colFocusChip() {
	sg := r.sig()
	ui.Show(func() bool {
		sg.rev.Get()
		return r.colFocus.active
	}, func() {
		ui.ButtonBase().Key("reader-col-focus-chip").
			Style(
				s.Height(24), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Radius(6),
				s.Background(s.Palette.Accent.Alpha(0.13)),
				s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.32)),
				s.Align(s.Center), s.Justify(s.Center),
				hoverFade(s.Background(s.Palette.Accent.Alpha(0.20))),
			).
			Label(tr("退出分栏聚焦")).
			Tooltip(tr("点击退出分栏聚焦并恢复原缩放（Esc）")).
			OnClick(r.do(r.exitColFocus)).
			Children(func() {
				ui.Icon(icons.Get("columns-2")).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
				ui.Text(func() string {
					sg.rev.Get()
					return r.colFocusChipLabel()
				}).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.Accent), s.SingleLine(true))
				ui.Icon(icons.Get("x")).Style(s.FontSize(11), s.TextColor(s.Palette.Accent))
			})
	})
}

func (r *nativeReader) detectPageColumns(page int) []pdfapi.Rect {
	if r.doc == nil || page < 0 || page >= r.pages {
		return nil
	}
	if cols, ok := r.colFocus.cache[page]; ok {
		return cols
	}
	var cols []pdfapi.Rect
	if r.tl != nil {
		cols = r.tl.Columns(context.Background(), page)
	} else {
		quads, err := r.doc.Text(context.Background(), page)
		if err != nil {
			return nil
		}
		cols = nreader.DetectPageColumns(quads)
	}
	if r.colFocus.cache == nil {
		r.colFocus.cache = map[int][]pdfapi.Rect{}
	} else if len(r.colFocus.cache) >= 32 {
		clear(r.colFocus.cache)
	}
	r.colFocus.cache[page] = cols
	return cols
}

func (r *nativeReader) hoverPageColumns(page int) []pdfapi.Rect {
	if _, known := r.colFocus.cache[page]; !known && r.tl != nil && r.hoverText(page) == nil {
		return nil
	}
	return r.detectPageColumns(page)
}

func colHitIndex(cols []pdfapi.Rect, pt nreader.Point) int {
	if len(cols) < 2 {
		return -1
	}
	const pad = float32(6)
	for i, c := range cols {
		left := c.X0 - pad
		if i > 0 {
			mid := (cols[i-1].X1 + c.X0) / 2
			if left < mid {
				left = mid + 1
			}
		}
		right := c.X1 + pad
		if i+1 < len(cols) {
			mid := (c.X1 + cols[i+1].X0) / 2
			if right > mid {
				right = mid - 1
			}
		}
		if pt.X >= left && pt.X <= right && pt.Y >= c.Y0-pad && pt.Y <= c.Y1+pad {
			return i
		}
	}
	return -1
}

func (r *nativeReader) focusColumn(page, colIdx int, cols []pdfapi.Rect, anchorScreenY float32, hasAnchorPt bool, anchorPt nreader.Point) {
	if r.layout == nil || page < 0 || page >= len(r.layout.Pages) || colIdx < 0 || colIdx >= len(cols) || r.viewW <= 0 {
		return
	}
	if !r.colFocus.active {
		r.colFocus.savedZoom = r.zoom
		r.colFocus.savedFit = r.fit
		r.colFocus.savedFitMode = r.fitMode
	}
	box := r.layout.Pages[page]
	colRect := cols[colIdx]
	curDR := r.layout.DisplayRect(box, colRect)
	oldZoom := r.layout.Zoom
	if oldZoom <= 0 {
		oldZoom = 1
	}
	baseW := curDR.W() / oldZoom
	if baseW <= 0 {
		return
	}
	targetZoom := clampF((r.viewW*0.80)/baseW, nreader.MinZoom, nreader.MaxZoom)

	r.colFocus.active = true
	r.colFocus.page = page
	r.colFocus.colIdx = colIdx
	r.colFocus.cols = append([]pdfapi.Rect(nil), cols...)
	r.clearColFocusHover()

	r.fit = false
	r.fitMode = ""
	r.zoom = targetZoom
	r.anchored = false
	r.relayout(r.viewW)

	if r.layout == nil || page >= len(r.layout.Pages) {
		return
	}
	newBox := r.layout.Pages[page]
	newDR := r.layout.DisplayRect(newBox, colRect)
	colCenterX := newBox.X + (newDR.X0+newDR.X1)/2
	r.scrollX = colCenterX - r.viewW/2
	if hasAnchorPt {
		_, dy := r.layout.DisplayPoint(newBox, anchorPt.X, anchorPt.Y)
		targetY := clampF(anchorScreenY, min(80, r.viewH*0.25), max(80, r.viewH*0.75))
		r.scroll = newBox.Y + dy - targetY
	}
	r.clampScroll()
}

func (r *nativeReader) stepColFocus(dir int) {
	if !r.colFocus.active {
		return
	}
	page := r.colFocus.page
	cols := r.colFocus.cols
	if cur := r.currentPage(); cur != page {
		if curCols := r.detectPageColumns(cur); len(curCols) >= 2 {
			page = cur
			cols = curCols
			if r.colFocus.colIdx >= len(cols) {
				r.colFocus.colIdx = len(cols) - 1
			}
		}
	}
	if len(cols) < 2 || r.layout == nil || page < 0 || page >= len(r.layout.Pages) {
		return
	}
	nextIdx := clampInt(r.colFocus.colIdx+dir, 0, len(cols)-1)
	if nextIdx == r.colFocus.colIdx && page == r.colFocus.page {
		return
	}
	box := r.layout.Pages[page]
	cx, cy := r.viewW/2, r.viewH/2
	px, py := r.layout.PagePoint(box, r.scrollX+cx-box.X, r.scroll+cy-box.Y)
	r.focusColumn(page, nextIdx, cols, cy, true, nreader.Point{X: px, Y: py})
}

func (r *nativeReader) exitColFocus() {
	if !r.colFocus.active {
		return
	}
	savedZoom := r.colFocus.savedZoom
	savedFit := r.colFocus.savedFit
	savedFitMode := r.colFocus.savedFitMode
	r.clearColFocus()
	r.fit = savedFit
	r.fitMode = savedFitMode
	if !savedFit && savedZoom > 0 {
		r.zoom = clampF(savedZoom, nreader.MinZoom, nreader.MaxZoom)
	}
	r.anchored = false
	r.relayout(r.viewW)
	r.clampScroll()
}

func (r *nativeReader) clearColFocus() {
	r.colFocus.active = false
	r.colFocus.page = 0
	r.colFocus.colIdx = 0
	r.colFocus.cols = nil
	r.colFocus.savedZoom = 0
	r.colFocus.savedFit = false
	r.colFocus.savedFitMode = ""
	r.colFocus.down = false
	r.clearColFocusHover()
}

func (r *nativeReader) handleColFocusClick(x, y float32) bool {
	if r.layout == nil || len(r.layout.Pages) == 0 || r.tool != toolSelect || r.hand {
		return false
	}
	page, pt, ok := r.pagePoint(x, y)
	if !ok || page < 0 || page >= len(r.layout.Pages) {
		if r.colFocus.active {
			r.exitColFocus()
			return true
		}
		return false
	}
	box := r.layout.Pages[page]
	onPage := pt.X >= 0 && pt.X <= box.Points.W && pt.Y >= 0 && pt.Y <= box.Points.H
	if !onPage {
		if r.colFocus.active {
			r.exitColFocus()
			return true
		}
		return false
	}
	cols := r.detectPageColumns(page)
	idx := colHitIndex(cols, pt)
	if idx < 0 {
		if r.colFocus.active {
			r.exitColFocus()
			return true
		}
		return false
	}
	if r.colFocus.active && r.colFocus.page == page && r.colFocus.colIdx == idx {
		return false
	}
	r.focusColumn(page, idx, cols, y, true, pt)
	return true
}

func (r *nativeReader) clearColFocusHover() {
	r.colFocus.hoverOn = false
	r.colFocus.hoverPage = -1
	r.colFocus.hoverIdx = -1
}

func (r *nativeReader) updateColFocusHover(x, y float32) bool {
	prevOn, prevPage, prevIdx := r.colFocus.hoverOn, r.colFocus.hoverPage, r.colFocus.hoverIdx
	if r.colFocus.active || !r.clickZoomsColumn() || r.layout == nil || r.hand || r.tool != toolSelect || r.textEditKey != "" || r.drag || r.handDrag || r.barDrag != barAxisNone {
		r.clearColFocusHover()
		return prevOn != r.colFocus.hoverOn || prevPage != r.colFocus.hoverPage || prevIdx != r.colFocus.hoverIdx
	}
	if axis, _ := r.scrollbarAxisAt(x, y); axis != barAxisNone || r.overPopup(x, y) || r.overAnnotPopup(x, y) || r.overSizeOverlay(x, y) {
		r.clearColFocusHover()
		return prevOn != r.colFocus.hoverOn || prevPage != r.colFocus.hoverPage || prevIdx != r.colFocus.hoverIdx
	}
	page, pt, ok := r.pagePoint(x, y)
	if !ok || page < 0 || page >= len(r.layout.Pages) {
		r.clearColFocusHover()
		return prevOn != r.colFocus.hoverOn || prevPage != r.colFocus.hoverPage || prevIdx != r.colFocus.hoverIdx
	}
	box := r.layout.Pages[page]
	if pt.X < 0 || pt.X > box.Points.W || pt.Y < 0 || pt.Y > box.Points.H {
		r.clearColFocusHover()
		return prevOn != r.colFocus.hoverOn || prevPage != r.colFocus.hoverPage || prevIdx != r.colFocus.hoverIdx
	}
	cols := r.hoverPageColumns(page)
	idx := colHitIndex(cols, pt)
	if idx < 0 {
		r.clearColFocusHover()
	} else {
		r.colFocus.hoverOn = true
		r.colFocus.hoverPage = page
		r.colFocus.hoverIdx = idx
	}
	return prevOn != r.colFocus.hoverOn || prevPage != r.colFocus.hoverPage || prevIdx != r.colFocus.hoverIdx
}

func clampedColScreenRect(r *nativeReader, box nreader.PageBox, dst ui.Rect, col pdfapi.Rect, padPx float32) ui.Rect {
	dr := r.uiRect(box, dst, col)
	x0 := max(dst.X, dr.X-padPx)
	y0 := max(dst.Y, dr.Y-padPx)
	x1 := min(dst.X+dst.W, dr.X+dr.W+padPx)
	y1 := min(dst.Y+dst.H, dr.Y+dr.H+padPx)
	return ui.Rect{X: x0, Y: y0, W: max(0, x1-x0), H: max(0, y1-y0)}
}

func (r *nativeReader) drawColFocusOverlay(p *ui.Painter, page int, dst ui.Rect, box nreader.PageBox) {
	if r.colFocus.active {
		if r.colFocus.page != page || r.colFocus.colIdx < 0 || r.colFocus.colIdx >= len(r.colFocus.cols) {
			return
		}
		focusRect := clampedColScreenRect(r, box, dst, r.colFocus.cols[r.colFocus.colIdx], 8)
		veil := s.RGBA(15, 23, 42, 0.055)
		if r.darkPage() {
			veil = s.RGBA(0, 0, 0, 0.22)
		}
		dstR := dst.X + dst.W
		dstB := dst.Y + dst.H
		focR := focusRect.X + focusRect.W
		focB := focusRect.Y + focusRect.H
		if focusRect.Y > dst.Y {
			p.Fill(ui.Rect{X: dst.X, Y: dst.Y, W: dst.W, H: focusRect.Y - dst.Y}, veil, 0)
		}
		if dstB > focB {
			p.Fill(ui.Rect{X: dst.X, Y: focB, W: dst.W, H: dstB - focB}, veil, 0)
		}
		if focusRect.X > dst.X && focusRect.H > 0 {
			p.Fill(ui.Rect{X: dst.X, Y: focusRect.Y, W: focusRect.X - dst.X, H: focusRect.H}, veil, 0)
		}
		if dstR > focR && focusRect.H > 0 {
			p.Fill(ui.Rect{X: focR, Y: focusRect.Y, W: dstR - focR, H: focusRect.H}, veil, 0)
		}
		p.Border(focusRect, p.Theme().Accent.Alpha(0.24), 1, 2)
		return
	}
	if !r.colFocus.hoverOn || r.colFocus.hoverPage != page || r.tool != toolSelect || r.hand || r.drag || r.linkHover || r.markupHover {
		return
	}
	cols := r.hoverPageColumns(page)
	if r.colFocus.hoverIdx < 0 || r.colFocus.hoverIdx >= len(cols) {
		return
	}
	if r.toolCur.on && r.toolCur.page == page && r.toolCur.overText {
		return
	}
	hoverRect := clampedColScreenRect(r, box, dst, cols[r.colFocus.hoverIdx], 6)
	r.drawDashedRect(p, hoverRect, p.Theme().Accent.Alpha(0.18), 1)
}
