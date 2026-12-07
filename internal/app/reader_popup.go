package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
)

const (
	popupDefaultW      = 416
	popupDefaultH      = 74
	annotPopupDefaultW = 280
	annotPopupDefaultH = 74
)

var iconCommentPlus = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/><path d="M12 7v6"/><path d="M9 10h6"/></svg>`))

func (r *nativeReader) popupBounds() (float32, float32) {
	st := sidebarUI(r)
	w, h := st.popupW, st.popupH
	if w <= 0 {
		w = popupDefaultW
	}
	if h <= 0 {
		h = popupDefaultH
	}
	return w, h
}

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
	pw, ph := r.popupBounds()
	x := clampF(at.X+at.W/2-pw/2, 6, max(6, pane.viewW-pw-6))
	y := at.Y + at.H + 8
	if y+ph > pane.viewH-6 {
		y = max(6, at.Y-ph-8)
	}
	return ui.Rect{X: x, Y: y, W: pw, H: ph}, true
}

func (r *nativeReader) overPopup(x, y float32) bool {
	if r.selectionPane() != r.readerPane {
		return false
	}
	p, ok := r.popupRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func popupTextBtn(c *ui.Context, key, label string, active, disabled bool, icon func(ui.Color)) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(5, 8).Gap(5).Radius(6).AlignItems(ui.Center).Label(label).Disabled(disabled)
	switch {
	case disabled:
	case active:
		b.Background(marginColor(t))
	case b.Hovered():
		b.Background(t.SurfaceHover)
	}
	fg := t.Text
	ic := t.TextMuted
	if disabled {
		fg = t.TextMuted.Alpha(0.55)
		ic = t.TextMuted.Alpha(0.45)
	}
	b.Children(func() {
		if icon != nil {
			icon(ic)
		}
		ui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
	})
	return b
}

func (r *nativeReader) selectionPopup(c *ui.Context) {
	r.trAutoTick(c)
	rect, ok := r.popupRect()
	if !ok {
		return
	}
	t := c.Theme()
	shadow := ui.RGBA(0, 0, 0, 0.12)
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.36)
	}
	pop := ui.Column(c).Absolute().Left(rect.X).Top(rect.Y).
		Radius(10).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 4, 16, 0, shadow).Label(tr("选区工具"))
	pop.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		st := sidebarUI(r)
		st.popupW, st.popupH = bounds.W, bounds.H
	})
	pop.Children(func() {
		palette := r.annotColors()
		curHex := annotColorHexOf(palette, r.pen)
		mode := r.textSelectionAnnotationType()
		ui.Row(c).Padding(5, 6).Gap(2).AlignItems(ui.Center).Children(func() {
			if popupTextBtn(c, "pop-highlight", tr("高亮"), mode == nreader.TypeHighlight, false, func(_ ui.Color) {
				ui.Box(c).Size(12, 12).Radius(6).Background(ui.Hex(curHex)).Border(1, t.Text.Alpha(0.15))
			}).Clicked() {
				r.setTextSelectionAnnotationType(nreader.TypeHighlight)
				r.annotateSelection(nreader.TypeHighlight)
			}
			if popupTextBtn(c, "pop-underline", tr("下划线"), mode == nreader.TypeUnderline, false, func(ic ui.Color) {
				ui.Icon(c, icons.Get("underline")).FontSize(13).TextColor(ic)
			}).Clicked() {
				r.setTextSelectionAnnotationType(nreader.TypeUnderline)
				r.annotateSelection(nreader.TypeUnderline)
			}
			commentDisabled := r.opts.ReadOnly || r.opts.Store == nil
			if popupTextBtn(c, "pop-comment", tr("评论"), false, commentDisabled, func(ic ui.Color) {
				ui.Icon(c, iconCommentPlus).FontSize(13).TextColor(ic)
			}).Clicked() {
				if r.addAnnotationComment(mode, "") {
					r.sel = nreader.Selection{}
					r.sideOpen = true
					r.sideTab = 2
					sidebarUI(r).commentFocusKey = r.active
				}
			}
			ui.Box(c).Size(1, 16).Background(t.Border).Margin(0, 3)
			if popupTextBtn(c, "pop-copy", tr("复制"), false, false, func(ic ui.Color) {
				ui.Icon(c, icons.Get("copy")).FontSize(13).TextColor(ic)
			}).Clicked() {
				c.WriteClipboard(r.sel.Text)
				r.status = trf("已复制 %d 字", len([]rune(r.sel.Text)))
				r.sel = nreader.Selection{}
			}
			if prefFuncFeatureOn(r.opts.Pref, prefTranslateOn, true) {
				if popupTextBtn(c, "pop-translate", tr("翻译"), false, !r.trEnabled(), func(ic ui.Color) {
					ui.Icon(c, icons.Get("languages")).FontSize(13).TextColor(ic)
				}).Clicked() {
					r.translateSelection()
				}
			}
			if r.aiEnabled() {
				if popupTextBtn(c, "pop-ask", tr("问问"), false, false, func(ic ui.Color) {
					ui.Icon(c, icons.Get("message-square-text")).FontSize(13).TextColor(ic)
				}).Clicked() {
					r.notes.open = true
					r.setContextTab(paneAIChat)
					r.aiState().noSel = ""
				}
			}
			ui.Box(c).Size(1, 16).Background(t.Border).Margin(0, 3)
			more := ui.ButtonBase(c.Key("pop-more")).Padding(5, 7).Radius(6).
				AlignItems(ui.Center).Justify(ui.Center).Label(tr("更多操作")).Tooltip(tr("更多操作"))
			hovered := more.Hovered()
			if hovered {
				more.Background(t.SurfaceHover)
			}
			hoverFade(more, hovered)
			more.Children(func() {
				ui.Icon(c, icons.Get("ellipsis")).FontSize(14).TextColor(t.TextMuted)
			})
			more.PopoverMenuButton(func(m *ui.Menu) {
				if r.vocabEnabled() {
					if m.Item(tr("加入生词本")).Disabled(r.opts.App == nil).Chosen() {
						r.addToVocab()
					}
				}
				if m.Item(tr("添加至笔记")).Disabled(r.ned == nil || r.ned.note.ReadOnly).Chosen() {
					r.addSelectionToNote()
				}
			})
		})
		ui.Divider(c)
		ui.Row(c).Padding(6, 10).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("颜色")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			for _, col := range palette {
				selected := curHex == col.Value
				dot := ui.ButtonBase(c.Key("pop-color-"+col.Value)).Size(20, 20).Radius(10).
					AlignItems(ui.Center).Justify(ui.Center).
					Label(tr("选区颜色") + " " + col.Value).Tooltip(annotColorShown(col.Name))
				if selected {
					dot.Border(1.5, t.Text)
				}
				dot.Children(func() {
					sz := float32(16)
					if selected {
						sz = 13
					}
					inner := ui.Box(c).Size(sz, sz).Radius(sz / 2).Background(ui.Hex(col.Value))
					if !selected {
						inner.Border(1, t.Text.Alpha(0.16))
					}
				})
				if dot.Clicked() {
					r.pickPen(col.Value)
					r.annotateSelection(mode)
				}
			}
		})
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

func (r *nativeReader) markupAt(page int, pt nreader.Point) (nreader.Annotation, bool) {
	for i := len(r.annots) - 1; i >= 0; i-- {
		a := r.annots[i]
		if a.Page != page || (a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline) {
			continue
		}
		for _, rr := range nreader.MergeLineRects(a.Rects) {
			if pt.X >= rr.X0-1 && pt.X <= rr.X1+1 && pt.Y >= rr.Y0-2 && pt.Y <= rr.Y1+2 {
				return a, true
			}
		}
	}
	return nreader.Annotation{}, false
}

func (r *nativeReader) annotPopupBounds() (float32, float32) {
	st := sidebarUI(r)
	w, h := st.annotPopupW, st.annotPopupH
	if w <= 0 {
		w = annotPopupDefaultW
	}
	if h <= 0 {
		h = annotPopupDefaultH
	}
	return w, h
}

func (r *nativeReader) annotPopupTarget() (nreader.Annotation, ui.Rect, bool) {
	if r.annotPopupKey == "" || r.annotPopupKey != r.active || !r.sel.Empty() || r.drag ||
		r.textEditKey != "" || r.textDrag.active || r.noteDrag.active || r.imgResize.active || r.layout == nil {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	a, ok := r.annotationByKey(r.annotPopupKey)
	if !ok || (a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline) {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	if a.Page < 0 || a.Page >= len(r.layout.Pages) || len(a.Rects) == 0 {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	box := r.layout.Pages[a.Page]
	dst := ui.Rect{X: box.X - r.scrollX, Y: box.Y - r.scroll, W: box.W, H: box.H}
	var out ui.Rect
	for i, rr := range nreader.MergeLineRects(a.Rects) {
		dr := r.uiRect(box, dst, rr)
		if i == 0 {
			out = dr
			continue
		}
		x0, y0 := min(out.X, dr.X), min(out.Y, dr.Y)
		x1, y1 := max(out.X+out.W, dr.X+dr.W), max(out.Y+out.H, dr.Y+dr.H)
		out = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	if out.Y+out.H < 0 || out.Y > r.viewH {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	return a, out, true
}

func (r *nativeReader) annotPopupRect() (ui.Rect, bool) {
	_, at, ok := r.annotPopupTarget()
	if !ok {
		return ui.Rect{}, false
	}
	pw, ph := r.annotPopupBounds()
	x := clampF(at.X+at.W/2-pw/2, 6, max(6, r.viewW-pw-6))
	y := at.Y + at.H + 8
	if y+ph > r.viewH-6 {
		y = max(6, at.Y-ph-8)
	}
	return ui.Rect{X: x, Y: y, W: pw, H: ph}, true
}

func (r *nativeReader) overAnnotPopup(x, y float32) bool {
	p, ok := r.annotPopupRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func (r *nativeReader) annotPopup(c *ui.Context) {
	a, _, ok := r.annotPopupTarget()
	if !ok {
		return
	}
	rect, ok := r.annotPopupRect()
	if !ok {
		return
	}
	t := c.Theme()
	shadow := ui.RGBA(0, 0, 0, 0.12)
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.36)
	}
	canEdit := r.editable(a)
	pop := ui.Column(c).Absolute().Left(rect.X).Top(rect.Y).
		Radius(10).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 4, 16, 0, shadow).Label(tr("批注快捷操作"))
	pop.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		st := sidebarUI(r)
		st.annotPopupW, st.annotPopupH = bounds.W, bounds.H
	})
	pop.Children(func() {
		palette := r.annotColors()
		curHex := annotColorHexOf(palette, a.Color)
		ui.Row(c).Padding(5, 6).Gap(2).AlignItems(ui.Center).Children(func() {
			if a.Type == nreader.TypeHighlight {
				if popupTextBtn(c, "apop-to-underline", tr("转为下划线"), false, !canEdit, func(ic ui.Color) {
					ui.Icon(c, icons.Get("underline")).FontSize(13).TextColor(ic)
				}).Clicked() {
					r.convertAnnotation(a.Key, nreader.TypeUnderline)
				}
			} else {
				if popupTextBtn(c, "apop-to-highlight", tr("转为高亮"), false, !canEdit, func(ic ui.Color) {
					ui.Icon(c, icons.Get("highlighter")).FontSize(13).TextColor(ic)
				}).Clicked() {
					r.convertAnnotation(a.Key, nreader.TypeHighlight)
				}
			}
			if popupTextBtn(c, "apop-comment", tr("评论"), false, !canEdit, func(ic ui.Color) {
				ui.Icon(c, iconCommentPlus).FontSize(13).TextColor(ic)
			}).Clicked() {
				r.sideOpen = true
				r.sideTab = 2
				sidebarUI(r).commentFocusKey = a.Key
				r.annotPopupKey = ""
			}
			if a.Text != "" {
				if popupTextBtn(c, "apop-copy", tr("复制"), false, false, func(ic ui.Color) {
					ui.Icon(c, icons.Get("copy")).FontSize(13).TextColor(ic)
				}).Clicked() {
					c.WriteClipboard(a.Text)
					r.status = trf("已复制 %d 字", len([]rune(a.Text)))
					r.annotPopupKey = ""
				}
			}
			ui.Box(c).Size(1, 16).Background(t.Border).Margin(0, 3)
			del := ui.ButtonBase(c.Key("apop-delete")).Padding(5, 8).Gap(5).Radius(6).
				AlignItems(ui.Center).Label(tr("删除批注")).Tooltip(tr("删除批注")).Disabled(!canEdit)
			if !canEdit {
			} else if del.Hovered() {
				del.Background(t.Danger.Alpha(0.12))
			}
			fg := t.Danger
			if !canEdit {
				fg = t.TextMuted.Alpha(0.55)
			}
			del.Children(func() {
				ui.Icon(c, icons.Get("trash-2")).FontSize(13).TextColor(fg)
				ui.Text(c, tr("删除")).FontSize(12).TextColor(fg).SingleLine()
			})
			if del.Clicked() {
				r.annotPopupKey = ""
				r.deleteAnnotation(a.Key)
			}
		})
		ui.Divider(c)
		ui.Row(c).Padding(6, 10).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("颜色")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			for _, col := range palette {
				selected := curHex == col.Value
				dot := ui.ButtonBase(c.Key("apop-color-"+col.Value)).Size(20, 20).Radius(10).
					AlignItems(ui.Center).Justify(ui.Center).Disabled(!canEdit).
					Label(tr("批注颜色") + " " + col.Value).Tooltip(annotColorShown(col.Name))
				if selected {
					dot.Border(1.5, t.Text)
				}
				dot.Children(func() {
					sz := float32(16)
					if selected {
						sz = 13
					}
					inner := ui.Box(c).Size(sz, sz).Radius(sz / 2).Background(ui.Hex(col.Value))
					if !selected {
						inner.Border(1, t.Text.Alpha(0.16))
					}
				})
				if dot.Clicked() {
					r.setColor(a.Key, col.Value)
					r.pickPen(col.Value)
				}
			}
		})
	})
}
