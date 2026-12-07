package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func (r *nativeReader) shortcuts(c *ui.Context) {
	c.OnShortcut(ui.Cmd, ui.KeyEqual, r.zoomIn)
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, r.zoomIn)
	c.OnShortcut(ui.Cmd, ui.KeyMinus, r.zoomOut)
	c.OnShortcut(ui.Cmd, ui.Key0, r.zoomReset)
	c.OnShortcut(ui.Cmd, ui.KeyF, r.findInDocument)
	c.OnShortcut(ui.Cmd, ui.KeyG, func() { r.stepHit(1) })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { r.stepHit(-1) })
	c.OnShortcut(ui.Cmd|ui.Alt, ui.KeyG, r.focusPageBox)
	c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, r.navigateBack)
	c.OnShortcut(ui.Cmd, ui.KeyBracketRight, r.navigateForward)
	c.OnShortcut(ui.Cmd, ui.KeyZ, r.undoAnnotationChange)
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyZ, r.redoAnnotationChange)
}

func (r *nativeReader) focusPageBox() { r.pageBoxFocus = true }

func (r *nativeReader) zoomIn()  { r.zoomBy(1.1, r.viewW/2, r.viewH/2) }
func (r *nativeReader) zoomOut() { r.zoomBy(1/1.1, r.viewW/2, r.viewH/2) }

func (r *nativeReader) zoomReset() {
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
	busy := !r.sel.Empty() || r.tool != toolSelect || r.active != "" || r.annotPopupKey != "" || r.dragInk || r.imgSel || r.drag ||
		r.erase.active || r.textCreate.active || r.textDrag.active || r.noteDrag.active || r.imgResize.active
	r.tool = toolSelect
	r.active = ""
	r.annotPopupKey = ""
	r.clearHoverCursors()
	r.cancelGesture()
	return busy
}

func (r *nativeReader) handleKey(ev ui.InputEvent) bool {
	if r.layout == nil {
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

func (r *nativeReader) pageBox(c *ui.Context, t *ui.Theme) {
	cur := r.currentPage()
	if !r.pageEditing {
		r.pageDraft = r.pageLabel(cur)
	}
	in := ui.TextInputBase(c.Key("page-box"), &r.pageDraft).Width(40).Height(24).Radius(5).
		Background(t.Surface).Border(1, t.Border).FontSize(12).TextColor(t.Text).
		Label("页码").Tooltip("页码").Justify(ui.Center)
	if r.pageBoxFocus {
		r.pageBoxFocus = false
		in.Focus()
	}
	if in.Focused() {
		if !r.pageEditing {
			r.pageEditing = true
			in.SetTextSelection(0, len([]rune(r.pageDraft)))
		}
	} else if r.pageEditing {
		r.pageEditing = false
		r.pageDraft = r.pageLabel(r.currentPage())
	}
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape {
			k.SetText(r.pageLabel(r.currentPage()))
			r.pageDraft = r.pageLabel(r.currentPage())
			r.pageEditing = false
			r.focusCanvas = true
			return true
		}
		return false
	})
	if in.Submitted() {
		r.goToPageLabel(strings.TrimSpace(r.pageDraft))
	}
	ui.Text(c, "/ "+fmt.Sprint(r.pages)).FontSize(12).TextColor(t.TextMuted).SingleLine()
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
