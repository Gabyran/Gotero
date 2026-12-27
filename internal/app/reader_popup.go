package app

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	popupDefaultW      = 416
	popupDefaultH      = 74
	annotPopupDefaultW = 300
	annotPopupDefaultH = 74
	annotPopupRoomH    = 216
	commentSaveDelay   = 600 * time.Millisecond
)

const (
	popCommentNone = iota
	popCommentEdit
	popCommentShow
)

var popupShadowCol = s.LightDark(s.RGBA(0, 0, 0, 0.12), s.RGBA(0, 0, 0, 0.36))

func (r *nativeReader) popupBounds() (float32, float32) {
	st := sidebarUI(r)
	if st == nil {
		return popupDefaultW, popupDefaultH
	}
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
	if r.panes[0] != nil {
		return r.panes[0]
	}
	return r.mainPane()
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
		dr := wp3bPaneRect(pane.layout, box, dst, rr)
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
	x := wp3bClampF(at.X+at.W/2-pw/2, 6, max(6, pane.viewW-pw-6))
	y := at.Y + at.H + 8
	if y+ph > pane.viewH-6 {
		y = max(6, at.Y-ph-8)
	}
	return ui.Rect{X: x, Y: y, W: pw, H: ph}, true
}

func (r *nativeReader) overPopup(x, y float32) bool {
	if r.selectionPane() != r.mainPane() {
		return false
	}
	p, ok := r.popupRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func popupTextBtn(key, label, tip string, active, disabled bool, icon func(s.Color), onClick func()) {
	var look s.Attr
	fg := s.Palette.Text
	ic := s.Palette.TextMuted
	switch {
	case disabled:
		fg = s.Palette.TextMuted.Alpha(0.55)
		ic = s.Palette.TextMuted.Alpha(0.45)
	case active:
		look = s.Background(marginStyle.Margin)
	default:
		look = hoverFade(s.Background(s.Palette.SurfaceHover))
	}
	b := ui.ButtonBase().Key(key).Label(label).Disabled(disabled)
	if tip != "" {
		b.Tooltip(tip)
	}
	if !disabled && onClick != nil {
		b.OnClick(onClick)
	}
	b.Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Radius(6), s.Align(s.Center), look)
	b.Children(func() {
		if icon != nil {
			icon(ic)
		}
		ui.Text(label).Style(s.FontSize(12), s.TextColor(fg), s.SingleLine(true))
	})
}

func (r *nativeReader) selectionPopup() {
	c := ui.Current()
	r.trAutoTick()
	sg := r.wp3bSigs()
	scrollRev := r.sig().scrollRev
	ui.Show(func() bool {
		sg.rev.Get()
		scrollRev.Get()
		_, ok := r.popupRect()
		return ok
	}, func() {
		pop := ui.Column().Label(tr("选区工具")).Style(
			s.Position(s.Absolute),
			s.Dynamic(func() s.Attr {
				sg.rev.Get()
				scrollRev.Get()
				rect, ok := r.popupRect()
				if !ok {
					return s.Attr{}
				}
				return s.Of(s.Left(rect.X), s.Top(rect.Y))
			}),
			s.Radius(10), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: popupShadowCol}),
		)
		pop.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
			if st := sidebarUI(r); st != nil {
				st.popupW, st.popupH = bounds.W, bounds.H
			}
		})
		pop.Children(func() {
			type popKey struct {
				curHex      string
				mode        string
				readOnly    bool
				vocabOn     bool
				aiOn        bool
				translateOn bool
				trEn        bool
				paletteLen  int
			}
			keyFn := func() popKey {
				sg.rev.Get()
				palette := r.annotColors()
				mode := r.textSelectionAnnotationType()
				if mode == "" {
					mode = nreader.TypeHighlight
				}
				return popKey{
					curHex:      annotColorHexOf(palette, r.pen),
					mode:        mode,
					readOnly:    r.opts.ReadOnly || r.opts.Store == nil,
					vocabOn:     r.vocabEnabled(),
					aiOn:        r.aiEnabled(),
					translateOn: prefFuncFeatureOn(r.opts.Pref, prefTranslateOn, true),
					trEn:        r.trEnabled(),
					paletteLen:  len(palette),
				}
			}
			ui.DynamicOn(keyFn, func(pk popKey) {
				palette := r.annotColors()
				curHex := pk.curHex
				mode := pk.mode
				ui.Row().Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					popupTextBtn("pop-highlight", tr("高亮"), tr("高亮选中文字"), mode == nreader.TypeHighlight, false, func(_ s.Color) {
						ui.Box().Style(
							s.Width(12), s.Height(12), s.Radius(6),
							s.Background(s.Hex(curHex)),
							s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.15)),
						)
					}, func() {
						r.setTextSelectionAnnotationType(nreader.TypeHighlight)
						r.annotateSelection(nreader.TypeHighlight)
					})
					popupTextBtn("pop-underline", tr("下划线"), tr("为选中文字加下划线"), mode == nreader.TypeUnderline, false, func(ic s.Color) {
						ui.Icon(icons.Get("underline")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						r.setTextSelectionAnnotationType(nreader.TypeUnderline)
						r.annotateSelection(nreader.TypeUnderline)
					})
					commentDisabled := r.opts.ReadOnly || r.opts.Store == nil
					commentTip := tr("高亮并添加评论")
					if commentDisabled {
						commentTip = tr("当前文档为只读，无法添加评论")
					}
					popupTextBtn("pop-comment", tr("评论"), commentTip, false, commentDisabled, func(ic s.Color) {
						ui.Icon(icons.Get("message-square-plus")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						if r.addAnnotationComment(mode, "") {
							r.sel = nreader.Selection{}
							r.beginComment(r.active)
							r.wp3bBump()
						}
					})
					ui.Box().Style(s.Width(1), s.Height(16), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
					popupTextBtn("pop-copy", tr("复制"), tr("复制选中文字"), false, false, func(ic s.Color) {
						ui.Icon(icons.Get("copy")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						c.Clipboard().SetText(r.sel.Text)
						r.status = trf("已复制 %d 字", len([]rune(r.sel.Text)))
						r.sel = nreader.Selection{}
						r.wp3bBump()
					})
					if prefFuncFeatureOn(r.opts.Pref, prefTranslateOn, true) {
						trTip := tr("翻译选中文字")
						if !r.trEnabled() {
							trTip = tr("请先在「设置 › 插件 › 翻译」配置翻译服务")
						}
						popupTextBtn("pop-translate", tr("翻译"), trTip, false, !r.trEnabled(), func(ic s.Color) {
							ui.Icon(icons.Get("languages")).Style(s.FontSize(13), s.TextColor(ic))
						}, func() {
							r.translateSelection()
							r.wp3bBump()
						})
					}
					if r.aiEnabled() {
						popupTextBtn("pop-ask", tr("AI 问答"), tr("把选中文字发给 AI 问答"), false, false, func(ic s.Color) {
							ui.Icon(icons.Get("message-square-text")).Style(s.FontSize(13), s.TextColor(ic))
						}, func() {
							r.notesPtr().open = true
							r.setContextTab(paneAIChat)
							r.aiState().noSel = ""
							r.aiState().bump()
							r.wp3bBump()
						})
					}
					ui.Box().Style(s.Width(1), s.Height(16), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
					more := ui.ButtonBase().Key("pop-more").Label(tr("更多操作")).Tooltip(tr("更多操作")).Style(
						s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
						hoverFade(s.Background(s.Palette.SurfaceHover)),
					)
					more.Children(func() {
						ui.Icon(icons.Get("ellipsis")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
					})
					more.PopoverMenuButton(func(m *ui.Menu) {
						if r.vocabEnabled() {
							m.Item(tr("加入生词本")).Disabled(r.opts.App == nil).OnClick(func() {
								r.addToVocab()
								r.wp3bBump()
							})
						}
						ned := *r.nedPtr()
						noteDisabled := ned == nil || ned.note.ReadOnly
						addNote := m.Item(tr("添加至笔记")).Disabled(noteDisabled)
						if noteDisabled {
							addNote.Subtitle(tr("请先在右侧窗格打开一条可编辑笔记"))
						}
						addNote.OnClick(func() {
							r.addSelectionToNote()
						})
						if r.trEnabled() && (r.canSetTrAuto() || r.opts.App != nil) {
							m.Separator()
							if r.canSetTrAuto() {
								m.Item(tr("选中文字后自动翻译")).Checked(r.trAutoPref()).OnClick(func() {
									next := !r.trAutoPref()
									r.setTrAutoPref(next)
									if next {
										r.translateSelection()
									}
									r.wp3bBump()
								})
							}
							if r.opts.App != nil {
								m.Item(tr("翻译设置…")).OnClick(r.opts.App.openTranslateSettings)
							}
						}
					})
				})
				ui.Divider()
				ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(tr("颜色")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					for _, col := range palette {
						col := col
						selected := curHex == col.Value
						var bd s.Attr
						if selected {
							bd = s.Of(s.BorderWidth(1.5), s.BorderColor(s.Palette.Text))
						}
						dot := ui.ButtonBase().Key("pop-color-" + col.Value).
							Label(tr("选区颜色") + " " + col.Value).
							Tooltip(annotColorShown(col.Name)).
							OnClick(func() {
								r.pickPen(col.Value)
								r.annotateSelection(mode)
							}).
							Style(s.Width(20), s.Height(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), bd)
						dot.Children(func() {
							sz := float32(16)
							var innerBd s.Attr
							if selected {
								sz = 13
							} else {
								innerBd = s.Of(s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.16)))
							}
							ui.Box().Style(s.Width(sz), s.Height(sz), s.Radius(sz/2), s.Background(s.Hex(col.Value)), innerBd)
						})
					}
				})
			})
		})
	})
}

func (r *nativeReader) addSelectionToNote() {
	page, rects, text, _ := r.selectionTarget()
	if page < 0 {
		r.status = "先在页面上拖选文字"
		r.wp3bBump()
		return
	}
	cit, err := r.noteCitation()
	if err != nil {
		r.status = "添加至笔记失败：" + err.Error()
		r.wp3bBump()
		return
	}
	na := r.noteAnnotation(nreader.Annotation{
		Type:      nreader.TypeHighlight,
		Text:      text,
		Color:     r.pen,
		Page:      page,
		PageLabel: r.pageLabelSafe(page),
		Rects:     rects,
	})
	item := ""
	if cit != nil {
		item = citationItemJSON(*cit)
	}
	if !r.insertNoteParagraphs(annotationParagraph(na, cit), item) {
		r.status = "无法插入到当前笔记"
		r.wp3bBump()
		return
	}
	r.sel = nreader.Selection{}
	r.status = "已添加至笔记"
	r.wp3bBump()
}

func (r *nativeReader) annotateSelection(kind string) {
	if r.addAnnotationComment(kind, "") {
		r.focusCanvas = true
	}
	r.sel = nreader.Selection{}
	r.wp3bBump()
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
	if r.annotPopupKey == "" || !r.annotSelected(r.annotPopupKey) || len(r.selectedKeys()) != 1 || !r.sel.Empty() || r.drag ||
		r.textEditKey != "" || r.textDrag.active || r.noteDrag.active || r.imgResize.active || r.markupResize.active || r.layout == nil {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	a, ok := r.annotationByKey(r.annotPopupKey)
	if !ok {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	rects := nreader.MergeLineRects(a.Rects)
	if a.Type == nreader.TypeInk && len(a.Paths) > 0 {
		rects = []pdfapi.Rect{a.InkBounds()}
	}
	if a.Page < 0 || a.Page >= len(r.layout.Pages) || len(rects) == 0 {
		return nreader.Annotation{}, ui.Rect{}, false
	}
	box := r.layout.Pages[a.Page]
	dst := ui.Rect{X: box.X - r.scrollX, Y: box.Y - r.scroll, W: box.W, H: box.H}
	var out ui.Rect
	for i, rr := range rects {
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

func (r *nativeReader) annotPopupPlace() (rect ui.Rect, above, ok bool) {
	hit, at, ok := r.annotPopupTarget()
	if !ok {
		return ui.Rect{}, false, false
	}
	pw, ph := r.annotPopupBounds()
	room := ph
	if a, ok := r.annotationByKey(r.cardKey(hit.Key)); ok && r.editable(a) {
		room = max(ph, annotPopupRoomH)
	}
	x := clampF(at.X+at.W/2-pw/2, 6, max(6, r.viewW-pw-6))
	y := at.Y + at.H + 8
	if y+room > r.viewH-6 && at.Y-14 > r.viewH-6-y {
		return ui.Rect{X: x, Y: max(6, at.Y-ph-8), W: pw, H: ph}, at.Y-ph-8 >= 6, true
	}
	return ui.Rect{X: x, Y: y, W: pw, H: ph}, false, true
}

func (r *nativeReader) annotPopupRect() (ui.Rect, bool) {
	rect, _, ok := r.annotPopupPlace()
	return rect, ok
}

func (r *nativeReader) overAnnotPopup(x, y float32) bool {
	p, ok := r.annotPopupRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func (r *nativeReader) cardShown(key string) bool {
	if !r.sideOpen || r.sideTab != 2 {
		return false
	}
	g, ok := r.groupFor(r.cardKey(key))
	return ok && r.groupMatches(g)
}

func (r *nativeReader) popupTyping() bool {
	if r.commentFocus && sidebarUI(r).popCommentEl.Valid() {
		return true
	}
	return r.annotMenu.textKey != "" && r.annotMenu.textShown && !r.cardShown(r.annotMenu.textKey)
}

func (r *nativeReader) openAnnotPopup(key string) {
	if r.menuHitKey != "" && r.cardKey(r.menuHitKey) == r.cardKey(key) {
		key = r.menuHitKey
	}
	r.annotPopupKey = key
}

func (r *nativeReader) beginComment(key string) {
	key = r.cardKey(key)
	if key == "" {
		return
	}
	if !r.annotSelected(key) || len(r.selectedKeys()) != 1 {
		r.selectSingleAnnot(key)
	}
	st := sidebarUI(r)
	st.popEditKey, st.popFocusKey = key, key
	r.revealAnnotCard(key, true)
	r.openAnnotPopup(key)
}

func (r *nativeReader) commentArea(key, comment string, slot *ui.Element, onFocus func(on bool, commit func(string))) (*ui.TextAreaElement, func(string)) {
	c := ui.Current()
	draft := mirrorOf(r, &r.commentDraft)
	if r.commentKey != key {
		r.commentKey, r.commentDraft = key, comment
	}
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	commit := func(text string) {
		stop()
		if r.commentKey != key {
			return
		}
		r.commentDraft = text
		r.commitComment()
	}
	area := ui.TextArea(draft).Lines(1, 6).Placeholder(tr("添加评论…"))
	var autosave func()
	autosave = func() {
		if area.Composing() {
			cancel = c.After(commentSaveDelay, autosave)
			return
		}
		commit(draft.Peek())
		r.changed()
	}
	area.OnChange(func() {
		r.commentDraft = draft.Peek()
		stop()
		cancel = c.After(commentSaveDelay, autosave)
	})
	area.OnSubmit(func() {
		commit(draft.Peek())
		r.changed()
	})
	el := area.Element
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(el)
	}
	el.OnFocus(func(on bool) {
		r.commentFocus = on
		if onFocus != nil {
			onFocus(on, commit)
			return
		}
		if !on && r.commentKey == key {
			commit(draft.Peek())
			r.changed()
		}
	})
	*slot = el
	ui.OnCleanup(func() {
		stop()
		*slot = ui.Element{}
	})
	return area, commit
}

func (r *nativeReader) popupCommentArea(key, comment string) {
	c := ui.Current()
	st := sidebarUI(r)
	draft := mirrorOf(r, &r.commentDraft)
	area, commit := r.commentArea(key, comment, &st.popCommentEl, func(on bool, commit func(string)) {
		if on {
			st.popEditKey = key
			return
		}
		commit(draft.Peek())
		if st.popEditKey == key {
			st.popEditKey = ""
		}
		r.wp3bBump()
	})
	area.OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEscape {
			return false
		}
		commit(k.Text())
		st.popEditKey = ""
		r.focusCanvas = true
		r.wp3bBump()
		return true
	})
	el := area.Element
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(el)
	}
	if st.popFocusKey == key {
		st.popFocusKey = ""
		end := len([]rune(r.commentDraft))
		el.AutoFocus()
		c.Post(func() {
			if el.Valid() {
				el.Focus()
				area.SetTextSelection(end, end)
			}
		})
	}
	el.Key("apop-comment-field").Style(s.Width(s.Fill), s.MinHeight(0), s.FontSize(13), s.LineHeight(1.46)).Label(tr("批注评论"))
}

func (r *nativeReader) annotPopup() {
	sg := r.wp3bSigs()
	type popKey struct {
		key      string
		hit      string
		kind     string
		curHex   string
		palette  string
		canEdit  bool
		hasText  bool
		textEdit bool
		comment  int
		note     string
	}
	ui.DynamicOn(func() popKey {
		sg.rev.Get()
		hit, _, ok := r.annotPopupTarget()
		if !ok {
			return popKey{}
		}
		a, ok := r.annotationByKey(r.cardKey(hit.Key))
		if !ok {
			return popKey{}
		}
		palette := r.annotColors()
		pk := popKey{
			key:     a.Key,
			hit:     hit.Key,
			kind:    hit.Type,
			curHex:  annotColorHexOf(palette, a.Color),
			palette: fmt.Sprint(palette),
			canEdit: r.editable(a),
			hasText: hit.Text != "",
		}
		switch {
		case r.annotMenu.textKey == a.Key && !r.cardShown(a.Key):
			pk.textEdit = true
		case pk.canEdit && (a.Comment == "" || sidebarUI(r).popEditKey == a.Key):
			pk.comment = popCommentEdit
		case a.Comment != "":
			pk.comment, pk.note = popCommentShow, a.Comment
		}
		return pk
	}, func(pk popKey) {
		if pk.key == "" {
			return
		}
		key := pk.key
		st := sidebarUI(r)
		markup := pk.kind == nreader.TypeHighlight || pk.kind == nreader.TypeUnderline
		pop := ui.Column().Label(tr("批注快捷操作")).Style(
			s.Position(s.Absolute),
			s.Dynamic(func() s.Attr {
				sg.rev.Get()
				r.sig().scrollRev.Get()
				rect, above, ok := r.annotPopupPlace()
				if !ok {
					return s.Attr{}
				}
				if above {
					return s.Of(s.Left(rect.X), s.Bottom(r.viewH-rect.Y-rect.H))
				}
				return s.Of(s.Left(rect.X), s.Top(rect.Y))
			}),
			s.Radius(10), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: popupShadowCol}),
			s.MinWidth(annotPopupDefaultW),
		)
		pop.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
			st.annotPopupW, st.annotPopupH = bounds.W, bounds.H
		})
		pop.Children(func() {
			ui.Row().Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				convert := func(kind string) {
					for _, k := range r.cardMemberKeys(key) {
						r.convertAnnotation(k, kind)
					}
					r.wp3bBump()
				}
				switch {
				case !markup:
				case pk.kind == nreader.TypeHighlight:
					popupTextBtn("apop-to-underline", tr("转为下划线"), "", false, !pk.canEdit, func(ic s.Color) {
						ui.Icon(icons.Get("underline")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() { convert(nreader.TypeUnderline) })
				default:
					popupTextBtn("apop-to-highlight", tr("转为高亮"), "", false, !pk.canEdit, func(ic s.Color) {
						ui.Icon(icons.Get("highlighter")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() { convert(nreader.TypeHighlight) })
				}
				if pk.hasText {
					popupTextBtn("apop-copy", tr("复制"), "", false, false, func(ic s.Color) {
						ui.Icon(icons.Get("copy")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						if a, ok := r.annotationByKey(pk.hit); ok {
							r.clipboard(a.Text)
							r.status = trf("已复制 %d 字", len([]rune(a.Text)))
						}
						r.annotPopupKey = ""
						r.wp3bBump()
					})
				}
				isImage := pk.kind == nreader.TypeImage
				if isImage {
					c := ui.Current()
					popupTextBtn("apop-copy-image", tr("复制图片"), tr("复制图片"), false, false, func(ic s.Color) {
						ui.Icon(icons.Get("copy")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						r.copyAnnotImage(c, key)
						r.wp3bBump()
					})
					popupTextBtn("apop-save-image", tr("另存为…"), tr("图片另存为…"), false, false, func(ic s.Color) {
						ui.Icon(icons.Get("download")).Style(s.FontSize(13), s.TextColor(ic))
					}, func() {
						r.saveAnnotImage(key)
						r.wp3bBump()
					})
				}
				if markup || pk.hasText || isImage {
					ui.Box().Style(s.Width(1), s.Height(16), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
				}
				fg := s.Palette.Danger
				var look s.Attr
				if pk.canEdit {
					look = hoverFade(s.Background(s.Palette.Danger.Alpha(0.12)))
				} else {
					fg = s.Palette.TextMuted.Alpha(0.55)
				}
				del := ui.ButtonBase().Key("apop-delete").Label(tr("删除批注")).Tooltip(tr("删除批注")).Disabled(!pk.canEdit).
					Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Radius(6), s.Align(s.Center), look)
				if pk.canEdit {
					del.OnClick(func() {
						r.annotPopupKey = ""
						r.deleteSelectedAnnotations()
						r.wp3bBump()
					})
				}
				del.Children(func() {
					ui.Icon(icons.Get("trash-2")).Style(s.FontSize(13), s.TextColor(fg))
					ui.Text(tr("删除")).Style(s.FontSize(12), s.TextColor(fg), s.SingleLine(true))
				})
			})
			ui.Divider()
			ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("颜色")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				for _, col := range r.annotColors() {
					selected := pk.curHex == col.Value
					var bd s.Attr
					if selected {
						bd = s.Of(s.BorderWidth(1.5), s.BorderColor(s.Palette.Text))
					}
					dot := ui.ButtonBase().Key("apop-color-"+col.Value).
						Label(tr("批注颜色")+" "+col.Value).
						Tooltip(annotColorShown(col.Name)).
						Disabled(!pk.canEdit).
						Style(s.Width(20), s.Height(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), bd)
					if pk.canEdit {
						dot.OnClick(func() {
							r.setColor(key, col.Value)
							r.pickPen(col.Value)
							r.wp3bBump()
						})
					}
					dot.Children(func() {
						sz := float32(16)
						var innerBd s.Attr
						if selected {
							sz = 13
						} else {
							innerBd = s.Of(s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.16)))
						}
						ui.Box().Style(s.Width(sz), s.Height(sz), s.Radius(sz/2), s.Background(s.Hex(col.Value)), innerBd)
					})
				}
			})
			switch {
			case pk.textEdit:
				ui.Divider()
				ui.Column().Style(s.Padding(spaceGroup, spaceGroup), s.Width(annotPopupDefaultW)).Children(func() { r.annotTextEditor() })
			case pk.comment == popCommentEdit:
				ui.Divider()
				ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Width(annotPopupDefaultW)).Children(func() {
					a, _ := r.annotationByKey(key)
					r.popupCommentArea(key, a.Comment)
				})
			case pk.comment == popCommentShow:
				ui.Divider()
				draft := mirrorOf(r, &r.commentDraft)
				note := ui.ButtonBase().Key("apop-comment-note").Label(tr("批注评论")).Disabled(!pk.canEdit).
					Style(s.Margin(spaceTight), s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Radius(6), s.Align(s.Start), s.Width(annotPopupDefaultW-8))
				if pk.canEdit {
					note.Style(hoverFade(s.Background(s.Palette.SurfaceHover)))
					note.OnClick(func() {
						st.popEditKey, st.popFocusKey = key, key
						r.wp3bBump()
					})
				}
				note.Children(func() {
					ui.Icon(icons.Get("pencil")).Style(s.FontSize(11), s.TextColor(marginStyle.Mark), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
					ui.DynamicOn(func() string {
						if d := draft.Get(); r.commentFocus && r.commentKey == key {
							return d
						}
						return pk.note
					}, func(src string) {
						renderCommentMarkdown(src, marginStyle.Mark)
					})
				})
			}
		})
	})
}
