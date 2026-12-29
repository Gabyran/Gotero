package app

import (
	"context"
	"fmt"
	"image"
	"math"
	"sync"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
)

const (
	hoverPreviewCardW    = float32(320)
	hoverPreviewPad      = float32(8)
	hoverPreviewImgW     = hoverPreviewCardW - hoverPreviewPad*2
	hoverPreviewImgMaxH  = float32(190)
	hoverPreviewGap      = float32(6)
	hoverPreviewCacheCap = 24
)

type HoverPreviewSnapshot struct {
	Visible   bool
	Loading   bool
	Ready     bool
	Page      int
	DestX     float32
	DestY     float32
	PageLabel string
	Area      pdfapi.Rect
	Rect      ui.Rect
	Seq       uint64
	Err       string
}

type hoverPreviewCacheKey struct {
	page    int
	x0      int
	y0      int
	x1      int
	y1      int
	scale   int
	themeID string
}

type hoverPreviewCacheItem struct {
	bmp  *ui.Bitmap
	used int64
}

type hoverPreviewResult struct {
	seq uint64
	key hoverPreviewCacheKey
	img *image.RGBA
	err error
}

type hoverPreviewState struct {
	active         bool
	link           pdfapi.Link
	sourcePane     int
	anchor         ui.Rect
	area           pdfapi.Rect
	dispW          float32
	dispH          float32
	pageLabel      string
	themeID        string
	key            hoverPreviewCacheKey
	seq            uint64
	loading        bool
	bmp            *ui.Bitmap
	errMsg         string
	cardW          float32
	cardH          float32
	suppressed     bool
	suppressedLink pdfapi.Link
	cancel         context.CancelFunc
	cache          map[hoverPreviewCacheKey]*hoverPreviewCacheItem
	cacheSeq       int64
	revOnce        sync.Once
	rev            *ui.Signal[int]

	mu      sync.Mutex
	pending *hoverPreviewResult
	queued  atomic.Pointer[ui.Context]
	wg      sync.WaitGroup
}

type hoverPreviewBodyKey struct {
	seq     uint64
	loading bool
	ready   bool
	errMsg  string
	dispW   float32
	dispH   float32
}

func (hp *hoverPreviewState) getCache(k hoverPreviewCacheKey) (*ui.Bitmap, bool) {
	if hp.cache == nil {
		return nil, false
	}
	it := hp.cache[k]
	if it == nil || it.bmp == nil {
		return nil, false
	}
	hp.cacheSeq++
	it.used = hp.cacheSeq
	return it.bmp, true
}

func (hp *hoverPreviewState) putCache(k hoverPreviewCacheKey, bmp *ui.Bitmap) {
	if bmp == nil {
		return
	}
	if hp.cache == nil {
		hp.cache = map[hoverPreviewCacheKey]*hoverPreviewCacheItem{}
	}
	hp.cacheSeq++
	hp.cache[k] = &hoverPreviewCacheItem{bmp: bmp, used: hp.cacheSeq}
	for len(hp.cache) > hoverPreviewCacheCap {
		var oldestKey hoverPreviewCacheKey
		var oldestUsed int64
		first := true
		for ck, it := range hp.cache {
			if first || it.used < oldestUsed {
				oldestKey, oldestUsed, first = ck, it.used, false
			}
		}
		delete(hp.cache, oldestKey)
	}
}

func sanitizeCoord(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
}

func hoverPreviewArea(size pdfapi.Size, x, y float32) (pdfapi.Rect, bool) {
	if size.W <= 0 || size.H <= 0 || math.IsNaN(float64(size.W)) || math.IsNaN(float64(size.H)) {
		return pdfapi.Rect{}, false
	}
	cropW := min(size.W, max(size.W*0.75, float32(360)))
	cropH := min(size.H, cropW*0.625)
	tx := clampF(sanitizeCoord(x), 0, size.W)
	ty := clampF(sanitizeCoord(y), 0, size.H)
	x0 := clampF(tx-cropW*0.25, 0, max(0, size.W-cropW))
	y0 := clampF(ty-cropH*0.18, 0, max(0, size.H-cropH))
	x1 := min(size.W, x0+cropW)
	y1 := min(size.H, y0+cropH)
	if x1 <= x0 || y1 <= y0 {
		return pdfapi.Rect{}, false
	}
	return pdfapi.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}, true
}

func hoverPreviewDisplaySize(area pdfapi.Rect) (float32, float32) {
	if area.Empty() || area.W() <= 0 || area.H() <= 0 {
		return hoverPreviewImgW, 140
	}
	aspect := area.H() / area.W()
	w := hoverPreviewImgW
	h := w * aspect
	if h > hoverPreviewImgMaxH {
		h = hoverPreviewImgMaxH
		w = h / aspect
	}
	return max(1, w), max(1, h)
}

func sameHoverLink(a, b pdfapi.Link) bool {
	return a.Page == b.Page && a.X == b.X && a.Y == b.Y && a.URL == b.URL && a.Rect == b.Rect
}

func (r *nativeReader) hoverPreviewSig() *ui.Signal[int] {
	hp := &r.hoverPreview
	hp.revOnce.Do(func() {
		hp.rev = ui.NewSignal(0)
	})
	return hp.rev
}

func (r *nativeReader) bumpHoverPreview() {
	if r == nil || r.hoverPreview.rev == nil {
		return
	}
	bumpRev(r.hoverPreview.rev)
}

func (r *nativeReader) hoverPreviewVisible() bool {
	return r != nil && !r.closed && !r.suspended && r.hoverPreview.active
}

func (r *nativeReader) validHoverPreviewTarget(link pdfapi.Link) bool {
	if r == nil || r.closed || r.suspended || r.doc == nil || r.layout == nil {
		return false
	}
	if link.URL != "" {
		return false
	}
	return link.Page >= 0 && link.Page < r.pages && link.Page < len(r.layout.Pages)
}

func (r *nativeReader) hoverPreviewAnchor(x, y float32, link pdfapi.Link) (ui.Rect, bool) {
	if r.layout == nil {
		return ui.Rect{}, false
	}
	cy := y + r.scroll
	page := r.layout.PageAtPoint(x+r.scrollX, cy)
	if page < 0 || page >= len(r.layout.Pages) {
		return ui.Rect{}, false
	}
	box := r.layout.Pages[page]
	dr := r.layout.DisplayRect(box, link.Rect)
	return ui.Rect{
		X: box.X - r.scrollX + dr.X0,
		Y: box.Y - r.scroll + dr.Y0,
		W: dr.W(),
		H: dr.H(),
	}, true
}

func (r *nativeReader) hoverPreviewBounds() (float32, float32) {
	hp := &r.hoverPreview
	w := hp.cardW
	if w <= 0 {
		w = hoverPreviewCardW
	}
	h := hp.cardH
	if h <= 0 {
		h = max(80, hp.dispH+44)
	}
	return w, h
}

func (r *nativeReader) paneIndex(pane *readerPane) int {
	if r != nil && pane != nil && pane == r.panes[1] {
		return 1
	}
	return 0
}

func (r *nativeReader) hoverPreviewViewSize() (float32, float32) {
	viewW, viewH := r.viewW, r.viewH
	idx := r.hoverPreview.sourcePane
	if idx >= 0 && idx < len(r.panes) && r.panes[idx] != nil {
		viewW, viewH = r.panes[idx].viewW, r.panes[idx].viewH
	}
	if viewW <= 0 {
		viewW = 800
	}
	if viewH <= 0 {
		viewH = 600
	}
	return viewW, viewH
}

func (r *nativeReader) hoverPreviewPlace() (rect ui.Rect, above, ok bool) {
	if !r.hoverPreviewVisible() {
		return ui.Rect{}, false, false
	}
	at := r.hoverPreview.anchor
	pw, ph := r.hoverPreviewBounds()
	viewW, viewH := r.hoverPreviewViewSize()
	if rx := at.X + at.W + hoverPreviewGap; rx+pw <= viewW-6 {
		y := clampF(at.Y, 6, max(6, viewH-ph-6))
		return ui.Rect{X: rx, Y: y, W: pw, H: ph}, false, true
	}
	if lx := at.X - pw - hoverPreviewGap; lx >= 6 {
		y := clampF(at.Y, 6, max(6, viewH-ph-6))
		return ui.Rect{X: lx, Y: y, W: pw, H: ph}, false, true
	}
	x := clampF(at.X+at.W/2-pw/2, 6, max(6, viewW-pw-6))
	y := at.Y + at.H + hoverPreviewGap
	if y+ph > viewH-6 && at.Y-hoverPreviewGap > viewH-6-y {
		top := max(6, at.Y-ph-hoverPreviewGap)
		return ui.Rect{X: x, Y: top, W: pw, H: ph}, at.Y-ph-hoverPreviewGap >= 6, true
	}
	return ui.Rect{X: x, Y: y, W: pw, H: ph}, false, true
}

func (r *nativeReader) hoverPreviewRect() (ui.Rect, bool) {
	rect, _, ok := r.hoverPreviewPlace()
	return rect, ok
}

func (r *nativeReader) overHoverPreview(x, y float32) bool {
	if r == nil || r.paneIndex(r.readerPane) != r.hoverPreview.sourcePane {
		return false
	}
	p, ok := r.hoverPreviewRect()
	return ok && x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H
}

func (r *nativeReader) cancelHoverRender() {
	hp := &r.hoverPreview
	if hp.cancel != nil {
		hp.cancel()
		hp.cancel = nil
	}
	hp.mu.Lock()
	hp.pending = nil
	hp.mu.Unlock()
}

func (r *nativeReader) hideHoverPreview() {
	if r == nil {
		return
	}
	hp := &r.hoverPreview
	wasActive := hp.active || hp.loading || hp.cancel != nil
	r.cancelHoverRender()
	hp.seq++
	hp.active = false
	hp.loading = false
	hp.bmp = nil
	hp.errMsg = ""
	hp.link = pdfapi.Link{}
	hp.cardW = 0
	hp.cardH = 0
	if wasActive {
		r.bumpHoverPreview()
	}
}

func (r *nativeReader) invalidateHoverPreviewCache() {
	if r == nil {
		return
	}
	clear(r.hoverPreview.cache)
	r.hideHoverPreview()
}

func (r *nativeReader) closeHoverPreview() {
	if r == nil {
		return
	}
	r.hideHoverPreview()
	r.hoverPreview.wg.Wait()
}

func (r *nativeReader) DismissHoverPreview() bool {
	if r == nil {
		return false
	}
	hp := &r.hoverPreview
	was := hp.active || hp.loading || hp.cancel != nil
	if was {
		hp.suppressed = true
		hp.suppressedLink = hp.link
	}
	r.hideHoverPreview()
	return was
}

func (r *nativeReader) UpdateLinkHoverAt(x, y float32) {
	if r == nil {
		return
	}
	r.ptrX, r.ptrY, r.ptrSet = x, y, true
	r.updateLinkHover()
}

func (r *nativeReader) HoverPreview() HoverPreviewSnapshot {
	if r == nil {
		return HoverPreviewSnapshot{}
	}
	hp := &r.hoverPreview
	rect, _ := r.hoverPreviewRect()
	return HoverPreviewSnapshot{
		Visible:   r.hoverPreviewVisible(),
		Loading:   hp.loading,
		Ready:     hp.bmp != nil,
		Page:      hp.link.Page,
		DestX:     hp.link.X,
		DestY:     hp.link.Y,
		PageLabel: hp.pageLabel,
		Area:      hp.area,
		Rect:      rect,
		Seq:       hp.seq,
		Err:       hp.errMsg,
	}
}

func (r *nativeReader) ClickHoverPreview() bool {
	if !r.hoverPreviewVisible() {
		return false
	}
	hp := &r.hoverPreview
	link := hp.link
	targetPane := r.readerPane
	if hp.sourcePane >= 0 && hp.sourcePane < len(r.panes) && r.panes[hp.sourcePane] != nil {
		targetPane = r.panes[hp.sourcePane]
	}
	r.hideHoverPreview()
	if link.URL != "" || link.Page < 0 || link.Page >= r.pages {
		return false
	}
	r.onPane(targetPane, func() {
		r.jumpToLinkTarget(link.Page, link.X, link.Y)
		r.changed()
	})
	return true
}

func (r *nativeReader) syncHoverPreview(link pdfapi.Link) {
	if !r.validHoverPreviewTarget(link) {
		r.hoverPreview.suppressed = false
		r.hideHoverPreview()
		return
	}
	hp := &r.hoverPreview
	if hp.suppressed {
		if sameHoverLink(hp.suppressedLink, link) {
			return
		}
		hp.suppressed = false
	}
	anchor, ok := r.hoverPreviewAnchor(r.ptrX, r.ptrY, link)
	if !ok {
		r.hideHoverPreview()
		return
	}
	paneIdx := r.paneIndex(r.readerPane)
	if hp.active && hp.sourcePane == paneIdx && hp.themeID == r.themeID && sameHoverLink(hp.link, link) {
		hp.anchor = anchor
		return
	}
	sz, err := r.doc.Size(link.Page)
	if err != nil {
		r.hideHoverPreview()
		return
	}
	area, ok := hoverPreviewArea(sz, link.X, link.Y)
	if !ok {
		r.hideHoverPreview()
		return
	}
	dispW, dispH := hoverPreviewDisplaySize(area)
	ratio := r.ratio
	if ratio <= 0 {
		ratio = 1
	}
	scale := clampF(dispW*ratio/area.W(), 0.5, 2.5)
	key := hoverPreviewCacheKey{
		page:    link.Page,
		x0:      int(area.X0*10 + 0.5),
		y0:      int(area.Y0*10 + 0.5),
		x1:      int(area.X1*10 + 0.5),
		y1:      int(area.Y1*10 + 0.5),
		scale:   int(scale*100 + 0.5),
		themeID: r.themeID,
	}

	r.cancelHoverRender()
	hp.seq++
	seq := hp.seq
	hp.active = true
	hp.link = link
	hp.sourcePane = paneIdx
	hp.anchor = anchor
	hp.area = area
	hp.dispW = dispW
	hp.dispH = dispH
	hp.pageLabel = fmt.Sprintf("p. %d", link.Page+1)
	hp.themeID = r.themeID
	hp.key = key
	hp.errMsg = ""
	hp.cardW = 0
	hp.cardH = 0

	if bmp, hit := hp.getCache(key); hit {
		hp.bmp = bmp
		hp.loading = false
		r.bumpHoverPreview()
		return
	}

	hp.bmp = nil
	hp.loading = true
	ctx, cancel := context.WithCancel(context.Background())
	hp.cancel = cancel
	req := pdfapi.RenderRequest{
		Page:       link.Page,
		Scale:      scale,
		SkipMarkup: true,
		Area:       area,
		Theme:      r.pageTheme,
	}
	r.bumpHoverPreview()

	hp.wg.Add(1)
	go func(seq uint64, key hoverPreviewCacheKey, req pdfapi.RenderRequest, doc pdfapi.Document) {
		defer hp.wg.Done()
		defer cancel()
		img, rerr := pdfapi.RenderTo(ctx, doc, req)
		if ctx.Err() != nil {
			return
		}
		hp.mu.Lock()
		if hp.pending == nil || seq >= hp.pending.seq {
			hp.pending = &hoverPreviewResult{seq: seq, key: key, img: img, err: rerr}
		}
		hp.mu.Unlock()
		r.postUI(&hp.queued, r.applyHoverPreviewResult)
		if r.opts.Wake != nil {
			r.opts.Wake()
		}
	}(seq, key, req, r.doc)
}

func (r *nativeReader) applyHoverPreviewResult() {
	if r == nil || r.closed {
		return
	}
	hp := &r.hoverPreview
	hp.mu.Lock()
	res := hp.pending
	hp.pending = nil
	hp.mu.Unlock()
	if res == nil || r.suspended || !hp.active || res.seq != hp.seq {
		return
	}
	hp.loading = false
	if res.err != nil || res.img == nil {
		hp.bmp = nil
		hp.errMsg = tr("无法加载预览")
		r.bumpHoverPreview()
		r.repaint()
		return
	}
	bmp := ui.NewBitmap(res.img)
	hp.putCache(res.key, bmp)
	hp.bmp = bmp
	hp.errMsg = ""
	r.bumpHoverPreview()
	r.repaint()
}

func (r *nativeReader) hoverPreviewCard(pane *readerPane) {
	rev := r.hoverPreviewSig()
	idx := r.paneIndex(pane)
	ui.OnCleanup(func() {
		if r.hoverPreview.sourcePane == idx {
			r.hideHoverPreview()
		}
	})
	ui.Show(func() bool {
		rev.Get()
		return r.hoverPreviewVisible() && r.hoverPreview.sourcePane == idx
	}, func() {
		card := ui.ButtonBase().Key(fmt.Sprintf("hover-preview-card-%d", idx)).Label("链接预览").
			Tooltip(tr("点击跳转到目标位置")).
			Style(
				s.Position(s.Absolute),
				s.Dynamic(func() s.Attr {
					rev.Get()
					rect, above, ok := r.hoverPreviewPlace()
					if !ok {
						return s.Attr{}
					}
					if above {
						_, viewH := r.hoverPreviewViewSize()
						return s.Of(s.Left(rect.X), s.Bottom(max(6, viewH-rect.Y-rect.H)))
					}
					return s.Of(s.Left(rect.X), s.Top(rect.Y))
				}),
				s.Width(hoverPreviewCardW),
				s.Padding(hoverPreviewPad),
				s.Radius(10),
				s.Background(s.Palette.Surface),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: popupShadowCol}),
				s.Cursor(s.CursorPointer),
			)
		card.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
			r.hoverPreview.cardW, r.hoverPreview.cardH = bounds.W, bounds.H
		})
		card.OnClick(func() {
			r.ClickHoverPreview()
		})
		card.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEscape && r.DismissHoverPreview() {
				r.changed()
				return true
			}
			return false
		})
		card.Children(func() {
			ui.Column().Style(s.Width(hoverPreviewImgW), s.Gap(spaceGroup)).Children(func() {
				ui.DynamicOn(func() hoverPreviewBodyKey {
					rev.Get()
					hp := &r.hoverPreview
					return hoverPreviewBodyKey{
						seq:     hp.seq,
						loading: hp.loading,
						ready:   hp.bmp != nil,
						errMsg:  hp.errMsg,
						dispW:   hp.dispW,
						dispH:   hp.dispH,
					}
				}, func(bk hoverPreviewBodyKey) {
					w := bk.dispW
					h := bk.dispH
					if w <= 0 {
						w = hoverPreviewImgW
					}
					if h <= 0 {
						h = 140
					}
					switch {
					case bk.ready && r.hoverPreview.bmp != nil:
						ui.Box().Style(
							s.Width(w), s.Height(h), s.Radius(6), s.Overflow(s.Clip),
							s.Background(pageBG(r)),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Image(r.hoverPreview.bmp).Fit(ui.Contain).Label("链接目标预览图").
								Style(s.Width(w), s.Height(h))
						})
					case bk.errMsg != "":
						ui.Box().Style(
							s.Width(w), s.Height(72), s.Radius(6),
							s.Background(s.Palette.SurfaceHover),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text(bk.errMsg).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
					default:
						ui.Box().Style(
							s.Width(w), s.Height(h), s.Radius(6),
							s.Background(s.Palette.SurfaceHover),
							s.Align(s.Center), s.Justify(s.Center),
						).Children(func() {
							ui.Text(tr("正在加载预览…")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(func() string {
						rev.Get()
						return r.hoverPreview.pageLabel
					}).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					ui.Text(tr("点击跳转")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		})
	})
}
