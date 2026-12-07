//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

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
	page := 0
	switch {
	case r.pending != nil:
		page = r.pending.page
	case r.layout != nil:
		page = r.currentPage()
	}
	size, err := r.doc.Size(clampInt(page, 0, r.pages-1))
	if err != nil {
		return zw, true
	}
	cs := pdfapi.ContentSize(size, r.rotate)
	if cs.W <= 0 || cs.H <= 0 {
		return zw, true
	}
	zh := (r.viewH - 28) / cs.H
	switch mode {
	case scalePageFit:
		return clampF(min(zw, zh), nreader.MinZoom, nreader.MaxZoom), true
	case scaleAuto:
		if cs.W > cs.H {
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
