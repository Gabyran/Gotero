package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func (r *nativeReader) shortcuts() {
	on := func(mods ui.Modifiers, key ui.Key, fn func()) {
		ui.Shortcut(mods, key, func() {
			fn()
			r.changed()
		})
	}
	on(ui.Cmd, ui.KeyEqual, r.zoomIn)
	on(ui.Cmd|ui.Shift, ui.KeyEqual, r.zoomIn)
	on(ui.Cmd, ui.KeyMinus, r.zoomOut)
	on(ui.Cmd, ui.Key0, r.zoomReset)
	on(ui.Cmd, ui.KeyF, r.findInDocument)
	on(ui.Cmd, ui.KeyG, func() { r.stepHit(1) })
	on(ui.Cmd|ui.Shift, ui.KeyG, func() { r.stepHit(-1) })
	on(ui.Cmd|ui.Alt, ui.KeyG, r.focusPageBox)
	on(ui.Cmd, ui.KeyBracketLeft, r.navigateBack)
	on(ui.Cmd, ui.KeyBracketRight, r.navigateForward)
	on(ui.Cmd, ui.KeyZ, r.undoAnnotationChange)
	on(ui.Cmd|ui.Shift, ui.KeyZ, r.redoAnnotationChange)
}

func (r *nativeReader) focusPageBox() { r.pageBoxFocus = true }

func (r *nativeReader) zoomIn()  { r.zoomBy(1.1, r.viewW/2, r.viewH/2) }
func (r *nativeReader) zoomOut() { r.zoomBy(1/1.1, r.viewW/2, r.viewH/2) }

func (r *nativeReader) zoomReset() {
	r.clearColFocus()
	switch r.opts.DefaultZoom {
	case scalePageWidth:
		r.setScale(scalePageWidth)
	case zoom100:
		r.fit, r.fitMode = false, ""
		r.zoom = 1
		r.relayout(r.viewW)
	default:
		r.setScale(scalePageFit)
	}
}

func (r *nativeReader) findInDocument() { r.setFindOpen(true) }

func (r *nativeReader) scrollBy(dy float32) {
	if r.layout == nil {
		return
	}
	r.scroll = clampF(r.scroll+dy, 0, r.layout.MaxScroll(r.viewH))
}

func (r *nativeReader) turnPage(dir int) {
	page := r.currentPage()
	switch {
	case r.layout == nil:
		page += dir
	case r.scrollMode == nreader.ScrollHorizontal:
		page += dir
	default:
		page = r.layout.NextRowPage(page, dir)
	}
	r.jumpTo(clampInt(page, 0, max(0, r.pages-1)))
}

func (r *nativeReader) toggleHand() { r.setHand(!r.hand) }

func (r *nativeReader) setHand(on bool) {
	r.hand = on
	r.handDrag = false
	if on {
		r.tool = toolSelect
		r.drag = false
		r.sel = nreader.Selection{}
	}
	if r.opts.App != nil {
		r.opts.App.syncHandMenuItem()
	}
}

func (r *nativeReader) setScroll(mode int) {
	switch mode {
	case nreader.ScrollHorizontal, nreader.ScrollWrapped:
	default:
		mode = nreader.ScrollVertical
	}
	if r.scrollMode == mode {
		return
	}
	r.scrollMode = mode
	if mode == nreader.ScrollWrapped {
		r.spread = nreader.SpreadNone
	}
	r.relayout(r.viewW)
}

func (r *nativeReader) setSpread(mode int) {
	switch mode {
	case nreader.SpreadOdd, nreader.SpreadEven:
	default:
		mode = nreader.SpreadNone
	}
	if r.spread == mode {
		return
	}
	r.spread = mode
	r.relayout(r.viewW)
}

func (r *nativeReader) cancelAction() bool {
	busy := !r.sel.Empty() || r.tool != toolSelect || len(r.selectedKeys()) > 0 || r.annotPopupKey != "" || r.dragInk || r.imgSel || r.drag ||
		r.erase.active || r.textCreate.active || r.textDrag.active || r.noteDrag.active || r.imgResize.active || r.markupResize.active
	r.tool = toolSelect
	r.clearAnnotSelection()
	r.annotPopupKey = ""
	r.clearHoverCursors()
	r.cancelGesture()
	return busy
}

func (r *nativeReader) handleKey(ev ui.KeyEvent) bool {
	if !r.isReaderTyping() && r.handleReaderKeybinding(ev) {
		return true
	}
	if r.layout == nil || r.popupTyping() {
		return false
	}
	page := r.viewH * 0.9
	switch ev.Key {
	case ui.KeySpace:
		if ev.Mods&ui.Shift != 0 {
			r.scrollBy(-page)
		} else {
			r.scrollBy(page)
		}
		return true
	case ui.KeyPageDown:
		r.scrollBy(page)
		return true
	case ui.KeyPageUp:
		r.scrollBy(-page)
		return true
	case ui.KeyDown:
		r.scrollBy(40)
		return true
	case ui.KeyUp:
		r.scrollBy(-40)
		return true
	case ui.KeyHome:
		r.scroll = 0
		return true
	case ui.KeyEnd:
		r.scroll = r.layout.MaxScroll(r.viewH)
		return true
	case ui.KeyLeft, ui.KeyRight:
		dir := 1
		if ev.Key == ui.KeyLeft {
			dir = -1
		}
		if r.colFocus.active && r.textEditKey == "" && !r.pageEditing {
			r.stepColFocus(dir)
			return true
		}
		if r.layout.Width > r.viewW+1 && r.scaleMode() != scalePageFit {
			r.scrollX = clampF(r.scrollX+float32(dir)*40, 0, max(0, r.layout.Width-r.viewW))
			return true
		}
		r.turnPage(dir)
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		return r.deleteActiveAnnotation()
	case ui.KeyEscape:
		if r.noteDrag.active {
			r.cancelNoteDrag()
			return true
		}
		if r.textDrag.active {
			r.cancelTextDrag()
			return true
		}
		if r.imgResize.active {
			r.cancelImageResize()
			return true
		}
		if r.markupResize.active {
			r.cancelMarkupResize()
			return true
		}
		if r.colFocus.active {
			r.exitColFocus()
			return true
		}
		return r.cancelAction()
	}
	return false
}

func (r *nativeReader) pageLabel(page int) string {
	if page >= 0 && page < len(r.labels) && strings.TrimSpace(r.labels[page]) != "" {
		return strings.TrimSpace(r.labels[page])
	}
	return fmt.Sprint(page + 1)
}

var pageBoxStyle = s.Of(
	s.Width(40), s.Height(24), s.Radius(5), s.Background(s.Palette.Surface),
	s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.FontSize(12),
	s.TextColor(s.Palette.Text), s.Justify(s.Center),
)

func (r *nativeReader) pageBox() {
	c := ui.Current()
	sg := r.sig()
	in := ui.TextInputBase(sg.pageDraft)
	in.OnChange(func() { r.pageDraft = sg.pageDraft.Peek() })
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEscape {
			return false
		}
		label := r.pageLabel(r.currentPage())
		k.SetText(label)
		r.pageDraft = label
		r.pageEditing = false
		r.focusCanvas = true
		r.changed()
		return true
	})
	in.OnSubmit(func() {
		r.pageDraft = sg.pageDraft.Peek()
		r.goToPageLabel(strings.TrimSpace(r.pageDraft))
		r.changed()
	})
	box := in.Style(pageBoxStyle).Label("页码").Tooltip("页码")
	box.OnFocus(func(on bool) {
		r.pageEditing = on
		if on {
			c.Post(func() { in.SetTextSelection(0, len([]rune(sg.pageDraft.Peek()))) })
			return
		}
		r.changed()
	})
	r.pageBoxEl = box
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(box)
	}
	ui.Text(func() string {
		sg.rev.Get()
		return "/ " + fmt.Sprint(r.pages)
	}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
}

func (r *nativeReader) applyFocus() {
	st := sidebarUI(r)
	if st.popFocusKey != "" && st.popCommentEl.Valid() {
		st.popFocusKey = ""
		st.popCommentEl.Focus()
	}
	if st.tagFocusKey != "" && st.tagFocusKey == r.tagKey && st.tagEl.Valid() {
		st.tagFocusKey = ""
		st.tagEl.Focus()
	}
	if r.pageBoxFocus && r.pageBoxEl.Valid() {
		r.pageBoxFocus = false
		r.pageBoxEl.Focus()
	}
	if r.focusSearch && r.searchEl.Valid() {
		r.focusSearch = false
		r.searchEl.Focus()
	}
	if r.focusCanvas {
		idx := r.activeIndex()
		if !r.canvasEls[idx].Valid() {
			idx = 0
		}
		if r.canvasEls[idx].Valid() {
			r.focusCanvas = false
			r.canvasEls[idx].Focus()
		}
	}
}

func (r *nativeReader) goToPageLabel(text string) {
	if text == "" {
		r.pageDraft = r.pageLabel(r.currentPage())
		return
	}
	for i := range r.labels {
		if strings.TrimSpace(r.labels[i]) == text {
			r.jumpToRecorded(i)
			r.pageDraft = r.pageLabel(i)
			return
		}
	}
	if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= r.pages {
		r.jumpToRecorded(n - 1)
		r.pageDraft = r.pageLabel(n - 1)
		return
	}
	r.pageDraft = r.pageLabel(r.currentPage())
}
