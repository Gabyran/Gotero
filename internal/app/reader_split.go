package app

import (
	"encoding/json"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	splitNone = iota
	splitVertical
	splitHorizontal
)

const (
	minSplitSize = 20
	maxSplitSize = 80
)

type readerPane struct {
	layout     *nreader.Layout
	zoom       float32
	applied    float32
	appRot     int
	appSpread  int
	appScroll  int
	rotate     int
	fit        bool
	fitMode    string
	scroll     float32
	scrollX    float32
	layW       float32
	anchorX    float32
	anchorY    float32
	anchored   bool
	viewW      float32
	viewH      float32
	canvasX    float32
	canvasY    float32
	ratio      float32
	pending    *pendingView
	spread     int
	scrollMode int
	openPage   int
	hist       readerHistory
	want       []nreader.Request
	barDrag    int
	barHover   int
	barGrab    float32
}

func newReaderPane() *readerPane {
	return &readerPane{zoom: 1, ratio: 1, viewW: 820, viewH: 900}
}

func (r *nativeReader) usePane(p *readerPane) {
	r.readerPane = p
}

func (r *nativeReader) syncPane() {
	r.readerPane = r.panes[r.activeIndex()]
}

func (r *nativeReader) activeIndex() int {
	if r.activeView == 1 && r.splitType != splitNone {
		return 1
	}
	return 0
}

func (r *nativeReader) paneActive(p *readerPane) bool {
	return r.panes[r.activeIndex()] == p
}

func (r *nativeReader) activatePane(p *readerPane) {
	if p == r.panes[1] && r.splitType != splitNone {
		r.activeView = 1
		r.readerPane = r.panes[1]
		return
	}
	r.activeView = 0
	r.readerPane = r.panes[0]
}

func (r *nativeReader) setSplitType(kind int) {
	if kind != splitVertical && kind != splitHorizontal {
		kind = splitNone
	}
	if kind == r.splitType {
		return
	}
	if r.splitType == splitNone && kind != splitNone {
		r.startSplitView()
	}
	r.splitType = kind
	if kind == splitNone {
		r.activeView = 0
		r.readerPane = r.panes[0]
	}
}

func (r *nativeReader) toggleSplitType(kind int) {
	if r.splitType == kind {
		r.setSplitType(splitNone)
		return
	}
	r.setSplitType(kind)
}

func (r *nativeReader) startSplitView() {
	second := r.panes[1]
	second.layout = nil
	second.layW = 0
	second.applied = 0
	second.appRot, second.appSpread, second.appScroll = -1, -1, -1
	second.hist = readerHistory{}
	second.barDrag = barAxisNone
	second.barHover = barAxisNone
	second.barGrab = 0
	second.openPage = 0
	second.zoom = r.zoom
	second.fit = r.fit
	second.fitMode = r.fitMode
	second.rotate = r.rotate
	second.spread = r.spread
	second.scrollMode = r.scrollMode
	second.ratio = r.ratio
	second.viewW, second.viewH = r.viewW, r.viewH
	second.pending = r.pendingViewFromView()
}

func (r *nativeReader) pendingViewFromView() *pendingView {
	v, ok := r.currentView()
	if !ok {
		return nil
	}
	p := &pendingView{page: v.PageIndex, rotate: pdfapi.NormalizeRotate(v.Rotation), spread: v.SpreadMode, scroll: v.ScrollMode}
	switch s := v.Scale.(type) {
	case string:
		p.mode = s
	case float32:
		p.zoom = s
	}
	top, left := v.Top, v.Left
	p.top, p.left = &top, &left
	return p
}

func (r *nativeReader) splitArea() {
	sg := r.sig()
	firstPane := func() { r.canvas(r.panes[0]) }
	secondPane := func() { r.canvas(r.panes[1]) }
	fill := style.Of(style.Grow(1), style.Width(style.Fill), style.Height(style.Fill))
	ui.Watch(sg.splitSize.Get, func(first, _ float32) {
		if second := clampF(100-first, minSplitSize, maxSplitSize); second != r.splitSize {
			r.splitSize = second
			r.moved()
		}
	})
	ui.DynamicOn(sg.split.Get, func(kind int) {
		switch kind {
		case splitVertical:
			ui.SplitPercent(sg.splitSize, firstPane, secondPane).Style(fill)
		case splitHorizontal:
			ui.SplitVerticalPercent(sg.splitSize, firstPane, secondPane).Style(fill)
		default:
			firstPane()
		}
	})
}

func (r *nativeReader) setSplitSize(second float32) {
	second = clampF(second, minSplitSize, maxSplitSize)
	if second != r.splitSize {
		r.splitSize = second
	}
}

func (r *nativeReader) splitMenu(m *ui.Menu) {
	for _, it := range []struct {
		kind  int
		label string
	}{
		{splitNone, "无"},
		{splitVertical, "竖向拆分"},
		{splitHorizontal, "横向拆分"},
	} {
		m.Item(it.label).Radio(r.splitType == it.kind).OnClick(func() {
			r.setSplitType(it.kind)
			r.changed()
		})
	}
}

type splitSavedView struct {
	savedView
	SplitType string     `json:"splitType,omitempty"`
	SplitSize float32    `json:"splitSize,omitempty"`
	Secondary *savedView `json:"secondary,omitempty"`
}

func splitTypeName(kind int) string {
	switch kind {
	case splitVertical:
		return "vertical"
	case splitHorizontal:
		return "horizontal"
	}
	return ""
}

func splitTypeByName(name string) int {
	switch name {
	case "vertical":
		return splitVertical
	case "horizontal":
		return splitHorizontal
	}
	return splitNone
}

func (r *nativeReader) savedViewState(v savedView) (json.RawMessage, error) {
	out := splitSavedView{savedView: v}
	if r.splitType != splitNone {
		out.SplitType = splitTypeName(r.splitType)
		out.SplitSize = r.splitSize
		if sec, ok := r.viewOfPane(r.panes[1]); ok {
			out.Secondary = &sec
		}
	}
	return json.Marshal(out)
}

func (r *nativeReader) viewOfPane(p *readerPane) (savedView, bool) {
	prev := r.readerPane
	r.readerPane = p
	v, ok := r.currentView()
	r.readerPane = prev
	return v, ok
}

func (r *nativeReader) restoreSplitState(raw json.RawMessage) {
	var st struct {
		SplitType string          `json:"splitType"`
		SplitSize float32         `json:"splitSize"`
		Secondary json.RawMessage `json:"secondary"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &st) != nil {
		return
	}
	kind := splitTypeByName(st.SplitType)
	if kind == splitNone {
		return
	}
	r.splitType = kind
	if st.SplitSize >= minSplitSize && st.SplitSize <= maxSplitSize {
		r.splitSize = st.SplitSize
	}
	if p := r.parsePendingView(st.Secondary); p != nil {
		r.panes[1].pending = p
		return
	}
	r.startSplitView()
}
