//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/nreader"
)

const maxReaderHistory = 50

type readerPosition struct {
	page int
	fx   float32
	fy   float32
}

type readerHistory struct {
	back []readerPosition
	fwd  []readerPosition
	cur  readerPosition
	has  bool
}

func (h *readerHistory) save(p readerPosition) {
	if h.has && h.cur == p {
		return
	}
	if h.has {
		h.back = append(h.back, h.cur)
		if len(h.back) > maxReaderHistory {
			h.back = h.back[len(h.back)-maxReaderHistory:]
		}
	}
	h.cur = p
	h.has = true
	h.fwd = nil
}

func (h *readerHistory) canBack() bool { return len(h.back) > 0 }

func (h *readerHistory) canForward() bool { return len(h.fwd) > 0 }

func (h *readerHistory) stepBack() (readerPosition, bool) {
	if !h.canBack() {
		return readerPosition{}, false
	}
	if h.has {
		h.fwd = append(h.fwd, h.cur)
	}
	h.cur = h.back[len(h.back)-1]
	h.back = h.back[:len(h.back)-1]
	h.has = true
	return h.cur, true
}

func (h *readerHistory) stepForward() (readerPosition, bool) {
	if !h.canForward() {
		return readerPosition{}, false
	}
	if h.has {
		h.back = append(h.back, h.cur)
	}
	h.cur = h.fwd[len(h.fwd)-1]
	h.fwd = h.fwd[:len(h.fwd)-1]
	h.has = true
	return h.cur, true
}

func (r *nativeReader) readerPosition() readerPosition {
	p := readerPosition{page: r.currentPage()}
	if r.layout == nil || p.page < 0 || p.page >= len(r.layout.Pages) {
		return p
	}
	box := r.layout.Pages[p.page]
	if r.layout.Scroll == nreader.ScrollHorizontal {
		if box.W > 0 {
			p.fx = clampF((r.scrollX-box.X)/box.W, -1, 1)
		}
		return p
	}
	if box.H > 0 {
		p.fy = clampF((r.scroll-box.Y)/box.H, -1, 1)
	}
	return p
}

func (r *nativeReader) recordPosition() {
	if r.layout == nil || r.pages == 0 {
		return
	}
	r.hist.save(r.readerPosition())
}

func (r *nativeReader) restorePosition(p readerPosition) {
	if r.layout == nil || r.pages == 0 {
		return
	}
	page := clampInt(p.page, 0, max(0, r.pages-1))
	r.jumpTo(page)
	if page < len(r.layout.Pages) {
		box := r.layout.Pages[page]
		if r.layout.Scroll == nreader.ScrollHorizontal {
			r.scrollX = box.X + p.fx*box.W
		} else {
			r.scroll = box.Y + p.fy*box.H
		}
	}
	r.clampScroll()
}

func (r *nativeReader) jumpToRecorded(page int) {
	if r.layout == nil || r.pages == 0 || page < 0 || page >= r.pages {
		return
	}
	r.recordPosition()
	r.jumpTo(page)
	r.recordPosition()
}

func (r *nativeReader) canNavigateBack() bool { return r.hist.canBack() }

func (r *nativeReader) canNavigateForward() bool { return r.hist.canForward() }

func (r *nativeReader) navigateBack() {
	if p, ok := r.hist.stepBack(); ok {
		r.restorePosition(p)
	}
}

func (r *nativeReader) navigateForward() {
	if p, ok := r.hist.stepForward(); ok {
		r.restorePosition(p)
	}
}

func (r *nativeReader) navigateToFirstPage() {
	r.jumpToRecorded(0)
}

func (r *nativeReader) navigateToLastPage() {
	r.jumpToRecorded(r.pages - 1)
}

func (a *App) goReader(fn func(*nativeReader)) {
	r := a.activeReader()
	if r == nil {
		a.setStatus(tr("没有打开的阅读器"))
		return
	}
	fn(r)
	a.invalidate()
}

func (a *App) goMenu() []*mygo.MenuItem {
	cmd := func(fn func(*nativeReader)) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.goReader(fn) }
	}
	items := []*mygo.MenuItem{
		{Label: tr("首页"), Click: cmd((*nativeReader).navigateToFirstPage)},
		{Label: tr("尾页"), Click: cmd((*nativeReader).navigateToLastPage)},
		mygo.Separator(),
		{Label: tr("后退"), Accelerator: "CmdOrCtrl+[", Click: cmd((*nativeReader).navigateBack)},
		{Label: tr("前进"), Accelerator: "CmdOrCtrl+]", Click: cmd((*nativeReader).navigateForward)},
	}
	for _, it := range items {
		if it.Type != mygo.MenuItemSeparator {
			it.Disabled = a.activeReader() == nil
			a.nativeOnlyMenu = append(a.nativeOnlyMenu, it)
		}
	}
	return items
}
