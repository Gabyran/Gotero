package app

// 原生阅读器的界面状态约定（PRD-0011 WP-3a；WP-3b / WP-3d 照这里接）。
//
// nativeReader 的字段照旧是普通值，逻辑代码直接读写。界面靠 r.sig() 里的信号跟上：
//
//	rev                 任何字段变了都加一；绑定里先读 sg.rev.Get()，再读普通字段
//	page zoom tool …    常用字段的镜像，值没变不通知，绑定优先读它们
//
// 改完字段后通知界面：
//
//	r.changed()     镜像同步 + rev 加一 + 重画画布；事件回调末尾调一次
//	r.moved()       只同步镜像 + 重画画布；滚动、拖动这类高频路径用
//	r.setStatus(s)  写状态栏
//	r.opts.Wake()   任何线程可调，排到界面线程后等于 r.changed()
//
// 控件要信号的地方（弹层开关、输入框、勾选框）用 bind(r, &r.field)：
// 信号跟着字段走，控件改了信号会写回字段并 r.changed()。只给 r 自己身上的字段用。
// OnChange / OnSubmit 回调里要马上用新值，就先自己把 sig.Peek() 赋回字段。
//
// changed / moved / setStatus 只能在界面线程调，不能在视图函数、绑定和 Draw 里调。
// 画布与缩略图的 Draw 只读普通字段，不读信号；要重画调 r.repaint()。
// 根节点挂了 ObserveInput：阅读器里任何按键、点击之后都会补一次 r.changed()，
// 子视图回调里漏调也会在下一帧前跟上。

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

type readerSignals struct {
	rev *ui.Signal[int]

	page      *ui.Signal[int]
	zoom      *ui.Signal[float32]
	scale     *ui.Signal[string]
	sideOpen  *ui.Signal[bool]
	sideTab   *ui.Signal[int]
	ctxOpen   *ui.Signal[bool]
	ctxTab    *ui.Signal[string]
	split     *ui.Signal[int]
	splitSize *ui.Signal[float32]
	tool      *ui.Signal[int]
	hand      *ui.Signal[bool]
	status    *ui.Signal[string]
	cursor    *ui.Signal[s.CursorShape]
	active    *ui.Signal[string]

	query     *ui.Signal[string]
	annotQ    *ui.Signal[string]
	outlineQ  *ui.Signal[string]
	pageDraft *ui.Signal[string]

	bound map[any]any
	pulls []func()
}

func mirrorOf[T comparable](r *nativeReader, field *T) *ui.Signal[T] {
	sg := r.sig()
	if v, ok := sg.bound[field]; ok {
		return v.(*ui.Signal[T])
	}
	v := ui.NewSignal(*field)
	sg.bound[field] = v
	sg.pulls = append(sg.pulls, func() { v.Set(*field) })
	return v
}

func bind[T comparable](r *nativeReader, field *T) *ui.Signal[T] {
	v := mirrorOf(r, field)
	first := true
	ui.Watch(v.Get, func(cur, _ T) {
		if first {
			first = false
			return
		}
		if *field != cur {
			*field = cur
			r.changed()
		}
	})
	return v
}

func (r *nativeReader) sig() *readerSignals {
	r.sigOnce.Do(func() {
		r.sigs = &readerSignals{
			rev:       ui.NewSignal(0),
			page:      ui.NewSignal(r.currentPage()),
			zoom:      ui.NewSignal(r.zoom),
			scale:     ui.NewSignal(r.scaleMode()),
			sideOpen:  ui.NewSignal(r.sideOpen),
			sideTab:   ui.NewSignal(r.sideTab),
			ctxOpen:   ui.NewSignal(r.notes.open),
			ctxTab:    ui.NewSignal(r.contextTab()),
			split:     ui.NewSignal(r.splitType),
			splitSize: ui.NewSignal(100 - r.splitSize),
			tool:      ui.NewSignal(r.tool),
			hand:      ui.NewSignal(r.hand),
			status:    ui.NewSignal(r.status),
			cursor:    ui.NewSignal(r.canvasCursor()),
			active:    ui.NewSignal(r.active),
			query:     ui.NewSignal(r.query),
			annotQ:    ui.NewSignal(r.annotQ),
			outlineQ:  ui.NewSignal(r.outlineQ),
			pageDraft: ui.NewSignal(r.pageDraft),
			bound:     map[any]any{},
		}
	})
	return r.sigs
}

func (r *nativeReader) sync() {
	sg := r.sig()
	if !r.pageEditing {
		r.pageDraft = r.pageLabel(r.currentPage())
	}
	sg.page.Set(r.currentPage())
	sg.zoom.Set(r.zoom)
	sg.scale.Set(r.scaleMode())
	sg.sideOpen.Set(r.sideOpen)
	sg.sideTab.Set(r.sideTab)
	sg.ctxOpen.Set(r.notes.open)
	sg.ctxTab.Set(r.contextTab())
	sg.split.Set(r.splitType)
	sg.splitSize.Set(100 - r.splitSize)
	sg.tool.Set(r.tool)
	sg.hand.Set(r.hand)
	sg.status.Set(r.status)
	sg.cursor.Set(r.canvasCursor())
	sg.active.Set(r.active)
	sg.query.Set(r.query)
	sg.annotQ.Set(r.annotQ)
	sg.outlineQ.Set(r.outlineQ)
	sg.pageDraft.Set(r.pageDraft)
	for _, pull := range sg.pulls {
		pull()
	}
}

func (r *nativeReader) changed() {
	if r == nil || r.readerPane == nil || r.flushing {
		return
	}
	r.flushing = true
	r.applyAnnotMenu()
	r.flushing = false
	if id := r.switchTo; id != 0 {
		r.switchTo = 0
		if r.opts.OnSwitchAttachment != nil {
			r.opts.OnSwitchAttachment(id)
		}
		return
	}
	r.settleComment()
	r.sync()
	bumpRev(r.sig().rev)
	r.wp3bBumpOnly()
	r.applyFocus()
	r.repaint()
	r.autosave()
}

func (r *nativeReader) moved() {
	r.sync()
	r.repaint()
	r.autosave()
}

func (r *nativeReader) setStatus(msg string) {
	r.status = msg
	r.sig().status.Set(msg)
}

func (r *nativeReader) repaint() {
	for _, el := range r.canvasEls {
		el.Repaint()
	}
	for _, el := range r.thumbEls {
		el.Repaint()
	}
}

func (r *nativeReader) mount(c *ui.Context) {
	r.uiMu.Lock()
	r.uiCtx = c
	r.uiMu.Unlock()
	ui.OnCleanup(func() {
		r.uiMu.Lock()
		if r.uiCtx == c {
			r.uiCtx = nil
		}
		r.uiMu.Unlock()
	})
}

func (r *nativeReader) postUI(queued *atomic.Bool, fn func()) {
	r.uiMu.Lock()
	c := r.uiCtx
	r.uiMu.Unlock()
	if c == nil || !queued.CompareAndSwap(false, true) {
		return
	}
	c.Post(func() {
		queued.Store(false)
		if !r.closed {
			fn()
		}
	})
}

func (r *nativeReader) poke() {
	r.postUI(&r.pokeQueued, r.changed)
}

func (r *nativeReader) tilesReady() {
	r.postUI(&r.tilesQueued, func() {
		r.pump()
		r.sig().status.Set(r.status)
		r.repaint()
	})
}

const (
	scalePageWidth = "page-width"
	scalePageFit   = "page-fit"
	scaleAuto      = "auto"
)

type readerExtra struct {
	embedded      bool
	stateSig      string
	savedAt       time.Time
	focusCanvas   bool
	focusSearch   bool
	suspended     bool
	notes         notesPane
	ned           *noteEditor
	ctxTab        string
	ai            *aiPane
	info          *store.Detail
	infoFor       int64
	annotHist     annotHistory
	colorPick     annotColorPick
	ocrChecked    bool
	ocrScanned    bool
	ocrHintClosed bool
}

type pendingView struct {
	page   int
	mode   string
	zoom   float32
	rotate int
	top    *float32
	left   *float32
	spread int
	scroll int
}

type savedView struct {
	PageIndex  int     `json:"pageIndex"`
	Scale      any     `json:"scale"`
	Rotation   int     `json:"rotation"`
	Top        float32 `json:"top"`
	Left       float32 `json:"left"`
	ScrollMode int     `json:"scrollMode"`
	SpreadMode int     `json:"spreadMode"`
	Paper      string  `json:"paper,omitempty"`
}

func (r *nativeReader) scaleMode() string {
	if !r.fit {
		return ""
	}
	if r.fitMode == "" {
		return scalePageFit
	}
	return r.fitMode
}

func (r *nativeReader) setScale(mode string) {
	r.fit = true
	r.fitMode = mode
	r.relayout(r.viewW)
}

func (r *nativeReader) fitZoom(width float32) (float32, bool) {
	mode := r.scaleMode()
	if r.spread != nreader.SpreadNone {
		width = (width-46)/2 + 32
	}
	zw, err := nreader.FitZoom(r.doc, width, 16, r.rotate)
	if err != nil {
		return 0, false
	}
	if mode == scalePageWidth || r.pages == 0 {
		return zw, true
	}
	availH := r.viewH - 28
	if availH < 32 {
		return zw, true
	}
	n := min(r.pages, 64)
	var widest, tallest float32
	for i := 0; i < n; i++ {
		size, err := r.doc.Size(i)
		if err != nil {
			continue
		}
		cs := pdfapi.ContentSize(size, r.rotate)
		if cs.W > widest {
			widest = cs.W
		}
		if cs.H > tallest {
			tallest = cs.H
		}
	}
	if widest <= 0 || tallest <= 0 {
		return zw, true
	}
	zh := availH / tallest
	switch mode {
	case scalePageFit:
		return clampF(min(zw, zh), nreader.MinZoom, nreader.MaxZoom), true
	case scaleAuto:
		if widest > tallest {
			return clampF(min(zw, zh), nreader.MinZoom, nreader.MaxZoom), true
		}
		return clampF(min(zw, 1.25), nreader.MinZoom, nreader.MaxZoom), true
	}
	return zw, true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (r *nativeReader) currentView() (savedView, bool) {
	if p := r.pending; p != nil {
		v := savedView{PageIndex: p.page, Rotation: p.rotate, Scale: p.zoom, SpreadMode: p.spread, ScrollMode: p.scroll}
		if p.mode != "" {
			v.Scale = p.mode
		}
		if p.top != nil && p.left != nil {
			v.Top, v.Left = *p.top, *p.left
		} else if r.pages > 0 {
			if size, err := r.doc.Size(clampInt(p.page, 0, r.pages-1)); err == nil {
				v.Top = size.H
			}
		}
		return v, true
	}
	if r.layout == nil || len(r.layout.Pages) == 0 {
		return savedView{}, false
	}
	page := r.currentPage()
	box := r.layout.Pages[page]
	px, py := r.layout.PagePoint(box, r.scrollX-box.X, r.scroll-box.Y)
	v := savedView{PageIndex: page, Rotation: r.rotate, Top: round2(box.Points.H - py), Left: round2(px), SpreadMode: r.spread, ScrollMode: r.scrollMode}
	if mode := r.scaleMode(); mode != "" {
		v.Scale = mode
	} else {
		v.Scale = round2(r.zoom)
	}
	return v, true
}

func round2(v float32) float32 {
	f, _ := strconv.ParseFloat(fmt.Sprintf("%.2f", v), 32)
	return float32(f)
}

func (r *nativeReader) saveState() {
	if r.opts.ViewState == nil || r.opts.Key == "" {
		return
	}
	v, ok := r.viewOfPane(r.panes[0])
	if !ok {
		return
	}
	v.Paper = r.paperDoc
	raw, err := r.savedViewState(v)
	if err != nil {
		return
	}
	r.savedAt = time.Now()
	if string(raw) == r.stateSig {
		return
	}
	if err := r.opts.ViewState.SaveViewState(context.Background(), r.opts.Key, raw); err == nil {
		r.stateSig = string(raw)
		r.progressSaved(v)
	}
}

func (r *nativeReader) autosave() {
	if r.opts.ViewState == nil || r.pending != nil || r.layout == nil {
		return
	}
	if time.Since(r.savedAt) < 2*time.Second {
		return
	}
	r.saveState()
}

func (r *nativeReader) restoreState() {
	if r.opts.Scale != "" {
		r.fit = true
		r.fitMode = r.opts.Scale
	}
	switch r.opts.DefaultZoom {
	case scalePageFit:
		r.fit, r.fitMode = true, scalePageFit
	case zoom100:
		r.fit, r.fitMode = false, ""
		r.zoom = 1
	case scalePageWidth:
		r.fit, r.fitMode = true, scalePageWidth
	}
	if r.opts.ViewState == nil || r.opts.Key == "" {
		return
	}
	raw, err := r.opts.ViewState.ViewState(context.Background(), r.opts.Key)
	if err != nil || len(raw) == 0 {
		return
	}
	r.stateSig = string(raw)
	if p := r.parsePendingView(raw); p != nil {
		r.pending = p
	}
	r.paperDoc = paperFromState(raw)
	r.restoreSplitState(raw)
}

func (r *nativeReader) parsePendingView(raw []byte) *pendingView {
	if len(raw) == 0 {
		return nil
	}
	var st struct {
		PageIndex  *int            `json:"pageIndex"`
		Scale      json.RawMessage `json:"scale"`
		Rotation   int             `json:"rotation"`
		Top        *float32        `json:"top"`
		Left       *float32        `json:"left"`
		Page       int             `json:"page"`
		Zoom       float32         `json:"zoom"`
		Rotate     int             `json:"rotate"`
		SpreadMode int             `json:"spreadMode"`
		ScrollMode int             `json:"scrollMode"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return nil
	}
	p := &pendingView{page: st.Page, zoom: st.Zoom, rotate: pdfapi.NormalizeRotate(st.Rotate), spread: st.SpreadMode, scroll: st.ScrollMode}
	if st.PageIndex != nil {
		p.page = *st.PageIndex
		p.rotate = pdfapi.NormalizeRotate(st.Rotation)
		p.top, p.left = st.Top, st.Left
		var mode string
		var zoom float32
		if json.Unmarshal(st.Scale, &mode) == nil {
			switch mode {
			case scalePageWidth, scalePageFit, scaleAuto:
				p.mode = mode
			}
		} else if json.Unmarshal(st.Scale, &zoom) == nil {
			p.zoom = zoom
		}
	}
	if p.mode == "" && (p.zoom < nreader.MinZoom || p.zoom > nreader.MaxZoom) {
		p.zoom = 0
		p.mode = r.scaleMode()
	}
	p.page = clampInt(p.page, 0, max(0, r.pages-1))
	return p
}

func (r *nativeReader) applyPending(width float32) {
	p := r.pending
	r.rotate = p.rotate
	switch p.spread {
	case nreader.SpreadOdd, nreader.SpreadEven:
		r.spread = p.spread
	default:
		r.spread = nreader.SpreadNone
	}
	switch p.scroll {
	case nreader.ScrollHorizontal, nreader.ScrollWrapped:
		r.scrollMode = p.scroll
	default:
		r.scrollMode = nreader.ScrollVertical
	}
	if p.mode != "" {
		r.fit = true
		r.fitMode = p.mode
	} else if p.zoom > 0 {
		r.fit = false
		r.zoom = p.zoom
	}
	r.layout = nil
	r.scroll, r.scrollX = 0, 0
	r.relayout(width)
	r.pending = nil
	if r.layout == nil || len(r.layout.Pages) == 0 {
		return
	}
	page := clampInt(p.page, 0, len(r.layout.Pages)-1)
	if p.top != nil && p.left != nil {
		box := r.layout.Pages[page]
		dx, dy := r.layout.DisplayPoint(box, *p.left, box.Points.H-*p.top)
		r.scroll = box.Y + dy
		r.scrollX = box.X + dx
		r.clampScroll()
		return
	}
	r.jumpTo(page)
	r.clampScroll()
}
