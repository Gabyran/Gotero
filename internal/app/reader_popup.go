package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const (
	popupW = 352
	popupH = 34
)

func (r *nativeReader) selectionPane() *readerPane {
	if r.selView == 1 && r.splitType != splitNone && r.panes[1] != nil {
		return r.panes[1]
	}
	return r.panes[0]
}

func (r *nativeReader) selectionAnchor() (ui.Rect, bool) {
	pane := r.selectionPane()
	if r.sel.Empty() || r.drag || r.tool != toolSelect || pane == nil || pane.layout == nil {
		return ui.Rect{}, false
	}
	last := -1
	for page, rects := range r.sel.Rects {
		if len(rects) > 0 && page > last {
			last = page
		}
	}
	if last < 0 || last >= len(pane.layout.Pages) {
		return ui.Rect{}, false
	}
	box := pane.layout.Pages[last]
	dst := ui.Rect{X: box.X - pane.scrollX, Y: box.Y - pane.scroll, W: box.W, H: box.H}
	var out ui.Rect
	for i, rr := range r.sel.Rects[last] {
		dr := paneRect(pane.layout, box, dst, rr)
		if i == 0 {
			out = dr
			continue
		}
		x0, y0 := min(out.X, dr.X), min(out.Y, dr.Y)
		x1, y1 := max(out.X+out.W, dr.X+dr.W), max(out.Y+out.H, dr.Y+dr.H)
		out = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	if out.Y+out.H < 0 || out.Y > pane.viewH {
		return ui.Rect{}, false
	}
	return out, true
}

func (r *nativeReader) popupRect() (ui.Rect, bool) {
	pane := r.selectionPane()
	at, ok := r.selectionAnchor()
	if !ok || pane == nil {
		return ui.Rect{}, false
	}
	x := clampF(at.X+at.W/2-popupW/2, 6, max(6, pane.viewW-popupW-6))
	y := at.Y + at.H + 8
	if y+popupH > pane.viewH-6 {
		y = max(6, at.Y-popupH-8)
	}
	return ui.Rect{X: x, Y: y, W: popupW, H: popupH}, true
}

func (r *nativeReader) overPopup(x, y float32) bool {
	if r.selectionPane() != r.readerPane {
		return false
	}
	p, ok := r.popupRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func (r *nativeReader) selectionPopup(c *ui.Context) {
	r.trAutoTick(c)
	rect, ok := r.popupRect()
	if !ok {
		return
	}
	t := c.Theme()
	x, y := rect.X, rect.Y
	pop := ui.Row(c).Absolute().Left(x).Top(y).Width(popupW).Height(popupH).Padding(0, 8).Gap(6).AlignItems(ui.Center).
		Radius(8).Background(t.Surface).Border(1, t.Border).Label(tr("选区工具"))
	pop.Children(func() {
		annotColorDots(c, r.annotColors(), r.pen, 16, tr("选区颜色"), true, r.opts.EditColors, func(hex string) {
			r.pickPen(hex)
			r.annotateSelection(r.textSelectionAnnotationType())
		})
		ui.Box(c).Size(1, 18).Background(t.Border)
		if flatIcon(c, "highlighter", tr("高亮文本")).Clicked() {
			r.setTextSelectionAnnotationType(nreader.TypeHighlight)
			r.annotateSelection(nreader.TypeHighlight)
		}
		if flatIcon(c, "underline", tr("下划线文本")).Clicked() {
			r.setTextSelectionAnnotationType(nreader.TypeUnderline)
			r.annotateSelection(nreader.TypeUnderline)
		}
		if r.ned != nil && !r.ned.note.ReadOnly && flatIcon(c, "notebook-pen", tr("添加至笔记")).Clicked() {
			r.addSelectionToNote()
		}
		if flatIcon(c, "copy", tr("复制")).Clicked() {
			c.WriteClipboard(r.sel.Text)
			r.status = trf("已复制 %d 字", len([]rune(r.sel.Text)))
			r.sel = nreader.Selection{}
		}
		if r.trEnabled() {
			ui.Box(c).Size(1, 18).Background(t.Border)
			if trButton(c).Clicked() {
				r.translateSelection()
			}
		}
		if r.opts.App != nil && flatIcon(c, "book", tr("加入生词本")).Clicked() {
			r.addToVocab()
		}
	})
}

func (r *nativeReader) addSelectionToNote() {
	page, rects, text, _ := r.selectionTarget()
	if page < 0 {
		r.status = "先在页面上拖选文字"
		return
	}
	cit, err := r.noteCitation()
	if err != nil {
		r.status = "添加至笔记失败：" + err.Error()
		return
	}
	na := r.noteAnnotation(nreader.Annotation{
		Type:      nreader.TypeHighlight,
		Text:      text,
		Color:     r.pen,
		Page:      page,
		PageLabel: r.labels[page],
		Rects:     rects,
	})
	item := ""
	if cit != nil {
		item = citationItemJSON(*cit)
	}
	if !r.insertNoteParagraphs(annotationParagraph(na, cit), item) {
		r.status = "无法插入到当前笔记"
		return
	}
	r.sel = nreader.Selection{}
	r.status = "已添加至笔记"
}

func (r *nativeReader) annotateSelection(kind string) {
	r.addAnnotation(kind)
	r.sel = nreader.Selection{}
}
