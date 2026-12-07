package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

type readerFindState struct {
	open          bool
	lastAutoQuery string
}

var (
	findStateMu sync.Mutex
	findStates  = map[*nativeReader]*readerFindState{}
)

func (r *nativeReader) findState() *readerFindState {
	findStateMu.Lock()
	defer findStateMu.Unlock()
	for k := range findStates {
		if k.closed {
			delete(findStates, k)
		}
	}
	st := findStates[r]
	if st == nil {
		st = &readerFindState{}
		findStates[r] = st
	}
	return st
}

func (r *nativeReader) isFindOpen() bool {
	st := r.findState()
	if !st.open && r.query != "" && r.query != st.lastAutoQuery {
		st.open = true
		st.lastAutoQuery = r.query
	}
	return st.open
}

func (r *nativeReader) setFindOpen(open bool) {
	st := r.findState()
	st.open = open
	st.lastAutoQuery = r.query
	if open {
		r.focusSearch = true
	} else {
		r.focusCanvas = true
	}
}

func (r *nativeReader) closeFindBar() {
	r.setFindOpen(false)
}

func (r *nativeReader) syncFindQuery() {
	st := r.findState()
	st.lastAutoQuery = r.query
}

func (r *nativeReader) pageHits(page int) []int {
	var out []int
	for i := range r.hits {
		if r.hits[i].Page != page {
			continue
		}
		if !r.highlightAll && i != r.hitIdx {
			continue
		}
		out = append(out, i)
	}
	return out
}

func hitBounds(rects []pdfapi.Rect) (pdfapi.Rect, bool) {
	if len(rects) == 0 {
		return pdfapi.Rect{}, false
	}
	b := rects[0]
	for _, rr := range rects[1:] {
		b = b.Union(rr)
	}
	return b, true
}

func (r *nativeReader) scrollToHit(h nreader.Hit) {
	if r.layout == nil || h.Page < 0 || h.Page >= len(r.layout.Pages) {
		return
	}
	rr, ok := hitBounds(h.Rects)
	if !ok {
		r.jumpTo(h.Page)
		r.clampScroll()
		return
	}
	box := r.layout.Pages[h.Page]
	dr := r.layout.DisplayRect(box, rr)
	first := r.layout.DisplayRect(box, h.Rects[0])
	cx := box.X + dr.X0 + dr.W()/2
	cy := box.Y + dr.Y0 + dr.H()/2
	if r.viewW > 0 && dr.W() > r.viewW {
		cx = box.X + first.X0 + first.W()/2
	}
	if r.viewH > 0 && dr.H() > r.viewH {
		cy = box.Y + first.Y0 + first.H()/2
	}
	r.scroll = cy - r.viewH/2
	r.scrollX = cx - r.viewW/2
	r.clampScroll()
}

func (r *nativeReader) jumpToHit(h nreader.Hit) {
	if r.layout == nil || r.pages == 0 || h.Page < 0 || h.Page >= r.pages || h.Page >= len(r.layout.Pages) {
		return
	}
	r.recordPosition()
	r.scrollToHit(h)
	r.recordPosition()
}

func (r *nativeReader) findBar(c *ui.Context) {
	if !r.isFindOpen() {
		return
	}
	t := c.Theme()
	ui.Divider(c)
	ui.Row(c).Height(38).Padding(0, 12).Gap(8).AlignItems(ui.Center).Background(t.Background).Label(tr("页内查找栏")).Children(func() {
		search := ui.SearchField(c.Key("reader-find-input"), &r.query).Width(220).Placeholder(tr("在文档中查找")).Label(tr("在文档中查找"))
		if r.focusSearch {
			r.focusSearch = false
			search.Focus()
		}
		search.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEscape {
				r.closeFindBar()
				return true
			}
			if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
				r.stepHit(-1)
				return true
			}
			return false
		})
		if search.Changed() {
			r.syncFindQuery()
			r.runSearch()
		}
		if search.Submitted() {
			r.stepHit(1)
		}
		if strings.TrimSpace(r.query) != "" {
			if len(r.hits) > 0 {
				ui.Text(c, trf("第 %d 处，共 %d 处", r.hitIdx+1, len(r.hits))).FontSize(12).TextColor(t.TextMuted).SingleLine()
			} else {
				ui.Text(c, tr("没找到")).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		}
		prev := ui.ButtonBase(c.Key("find-prev")).Padding(4).Radius(5).Label(tr("上一个")).Tooltip(tr("上一个")).Disabled(len(r.hits) == 0)
		hovered := prev.Hovered() && len(r.hits) > 0
		if hovered {
			prev.Background(t.SurfaceHover)
		}
		hoverFade(prev, hovered)
		prev.Children(func() {
			ui.Icon(c, icons.Get("chevron-up")).FontSize(14).TextColor(t.TextMuted)
		})
		if prev.Clicked() {
			r.stepHit(-1)
		}
		next := ui.ButtonBase(c.Key("find-next")).Padding(4).Radius(5).Label(tr("下一个")).Tooltip(tr("下一个")).Disabled(len(r.hits) == 0)
		nextHovered := next.Hovered() && len(r.hits) > 0
		if nextHovered {
			next.Background(t.SurfaceHover)
		}
		hoverFade(next, nextHovered)
		next.Children(func() {
			ui.Icon(c, icons.Get("chevron-down")).FontSize(14).TextColor(t.TextMuted)
		})
		if next.Clicked() {
			r.stepHit(1)
		}
		ui.Box(c).Size(1, 16).Background(t.Border).Margin(0, 4)
		ui.Checkbox(c.Key("find-highlight-all"), &r.highlightAll, tr("全部高亮")).FontSize(12)
		if ui.Checkbox(c.Key("find-match-case"), &r.matchCase, tr("区分大小写")).FontSize(12).Changed() {
			r.runSearch()
		}
		if ui.Checkbox(c.Key("find-whole-words"), &r.wholeWords, tr("整词")).FontSize(12).Changed() {
			r.runSearch()
		}
		ui.Spacer(c)
		if ui.Button(c.Key("find-done"), tr("完成")).Clicked() {
			r.closeFindBar()
		}
	})
}
