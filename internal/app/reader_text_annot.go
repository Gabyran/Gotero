package app

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

const (
	defaultTextFontSize = 12
	textToolFontSize    = 14
	textToolWidth       = 200
	textToolHeight      = 64
	textEditorMinHeight = 28
	textEditorMinWidth  = 80

	textMinSize       = 10
	textHandleSize    = 8
	textHandleHitSize = 16
	textFontSizeMin   = 6
	textFontSizeMax   = 192

	textRotateGap     = 16
	textRotateSticky  = 7
	textRotateHandleR = 4
	textRotateHitR    = 11
)

const (
	textDragMoving = iota + 1
	textDragResizing
	textDragRotating
)

type textCreateState struct {
	active bool
	page   int
	from   nreader.Point
	rect   pdfapi.Rect
	moved  bool
}

type textDragState struct {
	active    bool
	key       string
	page      int
	mode      int
	corner    int
	wasActive bool
	rot0      float32
	rotation  float32
	font0     float32
	font      float32
	start     nreader.Point
	rect0     pdfapi.Rect
	rect      pdfapi.Rect
	moved     bool
}

func textFontSize(a nreader.Annotation) float32 {
	if a.FontSize > 0 {
		return a.FontSize
	}
	return defaultTextFontSize
}

func textFontZoom(a nreader.Annotation, zoom float32) float32 {
	if zoom <= 0 {
		zoom = 1
	}
	return max(1, textFontSize(a)*zoom)
}

func textBody(a nreader.Annotation) string {
	if txt := strings.TrimSpace(a.Text); txt != "" {
		return txt
	}
	return strings.TrimSpace(a.Comment)
}

func textRectHit(rects []pdfapi.Rect, pt nreader.Point) bool {
	for _, rr := range rects {
		if rr.X1 < rr.X0 || rr.Y1 < rr.Y0 {
			continue
		}
		if pt.X >= rr.X0 && pt.X <= rr.X1 && pt.Y >= rr.Y0 && pt.Y <= rr.Y1 {
			return true
		}
	}
	return false
}

func (r *nativeReader) textAt(page int, pt nreader.Point) (nreader.Annotation, bool) {
	for _, a := range r.annots {
		if a.Page != page || a.Type != nreader.TypeText {
			continue
		}
		if textRotatedHit(a.Rects, a.Rotation, pt) {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

func textRectCenter(rr pdfapi.Rect) nreader.Point {
	return nreader.Point{X: (rr.X0 + rr.X1) / 2, Y: (rr.Y0 + rr.Y1) / 2}
}

func textRotatePoint(p, c nreader.Point, deg float32) nreader.Point {
	if deg == 0 {
		return p
	}
	sin, cos := math.Sincos(float64(deg) * math.Pi / 180)
	dx, dy := float64(p.X-c.X), float64(p.Y-c.Y)
	return nreader.Point{X: c.X + float32(dx*cos-dy*sin), Y: c.Y + float32(dx*sin+dy*cos)}
}

func textUnrotatePoint(p, c nreader.Point, deg float32) nreader.Point {
	return textRotatePoint(p, c, -deg)
}

func textRotatedCorners(rr pdfapi.Rect, deg float32) [4]nreader.Point {
	c := textRectCenter(rr)
	corners := [4]nreader.Point{
		{X: rr.X0, Y: rr.Y0},
		{X: rr.X1, Y: rr.Y0},
		{X: rr.X1, Y: rr.Y1},
		{X: rr.X0, Y: rr.Y1},
	}
	for i := range corners {
		corners[i] = textRotatePoint(corners[i], c, deg)
	}
	return corners
}

func textRotatedHit(rects []pdfapi.Rect, deg float32, pt nreader.Point) bool {
	for _, rr := range rects {
		if textRectHit([]pdfapi.Rect{rr}, textUnrotatePoint(pt, textRectCenter(rr), deg)) {
			return true
		}
	}
	return false
}

func textToolRect(pt nreader.Point, pageW, pageH float32) pdfapi.Rect {
	w := min(textToolWidth, max(40, pageW))
	h := min(textToolHeight, max(20, pageH))
	x := wp3bClampF(pt.X, 0, max(0, pageW-w))
	y := wp3bClampF(pt.Y, 0, max(0, pageH-h))
	return pdfapi.Rect{X0: x, Y0: y, X1: x + w, Y1: y + h}
}

func (r *nativeReader) addTextAt(page int, pt nreader.Point) bool {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	if r.opts.Store == nil || r.opts.Key == "" {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return false
	}
	size, err := r.doc.Size(page)
	if err != nil {
		r.status = "读取页面失败：" + err.Error()
		r.wp3bBump()
		return false
	}
	return r.addTextRect(page, textToolRect(pt, size.W, size.H), size.H)
}

func (r *nativeReader) addTextRect(page int, rect pdfapi.Rect, pageH float32) bool {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	if r.opts.Store == nil || r.opts.Key == "" {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return false
	}
	fontSize := r.textSizeDefault()
	now := wp3bIsoNow()
	a := nreader.Annotation{
		Key:          reader.GenerateKey(),
		Type:         nreader.TypeText,
		Color:        r.pen,
		AuthorName:   r.opts.Author,
		Page:         page,
		PageLabel:    r.pageLabelSafe(page),
		Rects:        []pdfapi.Rect{rect},
		FontSize:     fontSize,
		Rotation:     0,
		Position:     string(nreader.TextPositionJSON(page, []pdfapi.Rect{rect}, pageH, fontSize, 0)),
		DateAdded:    now,
		DateModified: now,
	}
	a.SortIndex = nreader.SortIndex(page, 0, a.Rects)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		r.status = "保存文本批注失败：" + err.Error()
		r.wp3bBump()
		return false
	}
	r.annots = append(r.annots, a)
	r.annotRecordCreated(a.Key)
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
	r.rebuildGroups()
	r.selectCreated(a.Key)
	if r.opts.Pref == nil || r.wp3bAutoDisableTool(prefAutoDisableTextTool) {
		r.tool = toolSelect
	}
	r.sel = nreader.Selection{}
	r.beginTextEdit(a.Key)
	r.status = "文本批注已创建"
	r.wp3bBump()
	return true
}

func (r *nativeReader) textCreateStart(page int, pt nreader.Point) bool {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	if r.opts.Store == nil || r.opts.Key == "" {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return false
	}
	r.textCreate = textCreateState{
		active: true,
		page:   page,
		from:   pt,
		rect:   pdfapi.Rect{X0: pt.X, Y0: pt.Y, X1: pt.X, Y1: pt.Y},
	}
	return true
}

func (r *nativeReader) textCreateMove(x, y float32) {
	tc := &r.textCreate
	pane := r.mainPane()
	if !tc.active || pane == nil || pane.layout == nil || tc.page < 0 || tc.page >= len(pane.layout.Pages) {
		return
	}
	box := pane.layout.Pages[tc.page]
	pt := r.textPagePointOn(tc.page, x, y)
	pt.X = wp3bClampF(pt.X, 0, box.Points.W)
	pt.Y = wp3bClampF(pt.Y, 0, box.Points.H)
	if !tc.moved {
		if math.Hypot(float64(pt.X-tc.from.X), float64(pt.Y-tc.from.Y)) <= float64(r.wp3bGestureSlopPt()) {
			return
		}
		tc.moved = true
	}
	tc.rect = pdfapi.Rect{
		X0: min(tc.from.X, pt.X),
		Y0: min(tc.from.Y, pt.Y),
		X1: max(tc.from.X, pt.X),
		Y1: max(tc.from.Y, pt.Y),
	}
}

func (r *nativeReader) cancelTextCreate() {
	r.textCreate = textCreateState{}
}

func (r *nativeReader) textCreateCommit() {
	tc := r.textCreate
	r.textCreate = textCreateState{}
	if !tc.active {
		return
	}
	size, err := r.doc.Size(tc.page)
	if err != nil {
		r.status = "读取页面失败：" + err.Error()
		r.wp3bBump()
		return
	}
	rect := textToolRect(tc.from, size.W, size.H)
	if tc.moved && (tc.rect.W() >= 24 || tc.rect.H() >= 16) {
		w := wp3bClampF(tc.rect.W(), min(40, size.W), size.W)
		h := wp3bClampF(tc.rect.H(), min(24, size.H), size.H)
		x0 := wp3bClampF(tc.rect.X0, 0, max(0, size.W-w))
		y0 := wp3bClampF(tc.rect.Y0, 0, max(0, size.H-h))
		rect = pdfapi.Rect{X0: x0, Y0: y0, X1: x0 + w, Y1: y0 + h}
	}
	r.addTextRect(tc.page, rect, size.H)
}

func (r *nativeReader) beginTextEdit(key string) bool {
	a, ok := r.annotationByKey(key)
	if !ok || a.Type != nreader.TypeText {
		return false
	}
	r.selectSingleAnnot(a.Key)
	if !r.wp3bEditable(a) {
		r.wp3bBump()
		return false
	}
	r.textEditKey = a.Key
	r.textEditDraft = textBody(a)
	r.textEditFocus = true
	r.textEditShown = false
	r.sel = nreader.Selection{}
	r.wp3bSigs().textEditDraft.Set(r.textEditDraft)
	r.wp3bBump()
	return true
}

func (r *nativeReader) finishTextEdit() {
	key := r.textEditKey
	if key == "" {
		return
	}
	sg := r.wp3bSigs()
	draft := r.textEditDraft
	if sgDraft := sg.textEditDraft.Peek(); sgDraft != draft && draft == "" {
		draft = sgDraft
	}
	r.textEditKey, r.textEditDraft = "", ""
	r.textEditFocus, r.textEditShown = false, false
	sg.textEditDraft.Set("")
	a, ok := r.annotationByKey(key)
	if !ok {
		r.wp3bBump()
		return
	}
	if strings.TrimSpace(draft) == "" {
		if strings.TrimSpace(a.Text) == "" {
			r.deleteAnnotation(key)
			r.status = "文本批注已删除"
		}
		r.wp3bBump()
		return
	}
	r.setTextBody(key, draft)
	r.wp3bBump()
}

func (r *nativeReader) setTextBody(key, body string) {
	for i := range r.annots {
		if r.annots[i].Key != key {
			continue
		}
		if r.annots[i].Comment == body && r.annots[i].Text == "" {
			return
		}
		prev := r.annotBefore(key)
		old := r.annots[i]
		r.annots[i].Comment = body
		r.annots[i].Text = ""
		r.annots[i].DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
				r.annots[i] = old
				r.status = "保存失败: " + err.Error()
				return
			}
		}
		r.status = "批注已更新"
		r.annotRecord(prev)
		return
	}
}

func (r *nativeReader) textAnnotCanvasRect(a nreader.Annotation) (ui.Rect, bool) {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || a.Page < 0 || a.Page >= len(pane.layout.Pages) || len(a.Rects) == 0 {
		return ui.Rect{}, false
	}
	box := pane.layout.Pages[a.Page]
	dst := ui.Rect{X: box.X - pane.scrollX, Y: box.Y - pane.scroll, W: box.W, H: box.H}
	return r.wp3bUIRect(box, dst, a.Rects[0]), true
}

func textHandleCorners(dr ui.Rect) [4]ui.Rect {
	h := float32(textHandleSize)
	return [4]ui.Rect{
		{X: dr.X - h/2, Y: dr.Y - h/2, W: h, H: h},
		{X: dr.X + dr.W - h/2, Y: dr.Y - h/2, W: h, H: h},
		{X: dr.X + dr.W - h/2, Y: dr.Y + dr.H - h/2, W: h, H: h},
		{X: dr.X - h/2, Y: dr.Y + dr.H - h/2, W: h, H: h},
	}
}

func textHandleHitCorners(dr ui.Rect) [4]ui.Rect {
	h := float32(textHandleHitSize)
	return [4]ui.Rect{
		{X: dr.X - h/2, Y: dr.Y - h/2, W: h, H: h},
		{X: dr.X + dr.W - h/2, Y: dr.Y - h/2, W: h, H: h},
		{X: dr.X + dr.W - h/2, Y: dr.Y + dr.H - h/2, W: h, H: h},
		{X: dr.X - h/2, Y: dr.Y + dr.H - h/2, W: h, H: h},
	}
}

func textHandleAt(dr ui.Rect, x, y float32) (int, bool) {
	for i, h := range textHandleHitCorners(dr) {
		if x >= h.X && x < h.X+h.W && y >= h.Y && y < h.Y+h.H {
			return i, true
		}
	}
	return -1, false
}

func textHandleAtRot(dr ui.Rect, deg float32, x, y float32) (int, bool) {
	if deg == 0 {
		return textHandleAt(dr, x, y)
	}
	c := nreader.Point{X: dr.X + dr.W/2, Y: dr.Y + dr.H/2}
	p := textUnrotatePoint(nreader.Point{X: x, Y: y}, c, deg)
	return textHandleAt(dr, p.X, p.Y)
}

func (r *nativeReader) textPagePointOn(page int, x, y float32) nreader.Point {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || page < 0 || page >= len(pane.layout.Pages) {
		return nreader.Point{}
	}
	box := pane.layout.Pages[page]
	px, py := pane.layout.PagePoint(box, x+pane.scrollX-box.X, y+pane.scroll-box.Y)
	return nreader.Point{X: px, Y: py}
}

func (r *nativeReader) textResizeHandleHit(x, y float32) (nreader.Annotation, bool) {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || r.textEditKey != "" {
		return nreader.Annotation{}, false
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || a.Type != nreader.TypeText || !r.wp3bEditable(a) {
		return nreader.Annotation{}, false
	}
	dr, ok := r.textAnnotCanvasRect(a)
	if !ok {
		return nreader.Annotation{}, false
	}
	if _, hit := textHandleAtRot(dr, a.Rotation, x, y); !hit {
		return nreader.Annotation{}, false
	}
	return a, true
}

func (r *nativeReader) textRotateHandleHit(x, y float32) (nreader.Annotation, bool) {
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || r.textEditKey != "" {
		return nreader.Annotation{}, false
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || a.Type != nreader.TypeText || !r.wp3bEditable(a) {
		return nreader.Annotation{}, false
	}
	dr, ok := r.textAnnotCanvasRect(a)
	if !ok {
		return nreader.Annotation{}, false
	}
	if !textRotateHandleTouched(dr, textRotateGap*pane.layout.Zoom, a.Rotation, x, y) {
		return nreader.Annotation{}, false
	}
	return a, true
}

func textRotateHandleTouched(dr ui.Rect, gap, deg, x, y float32) bool {
	c := nreader.Point{X: dr.X + dr.W/2, Y: dr.Y + dr.H/2}
	p := textUnrotatePoint(nreader.Point{X: x, Y: y}, c, deg)
	knob := nreader.Point{X: dr.X + dr.W/2, Y: dr.Y - gap}
	return math.Hypot(float64(p.X-knob.X), float64(p.Y-knob.Y)) <= textRotateHitR
}

func textNormalizeDegrees(deg float32) float32 {
	out := float32(math.Mod(float64(deg), 360))
	if out < 0 {
		out += 360
	}
	return out
}

func textSnapDegrees(deg float32) float32 {
	for _, snap := range []float32{0, 90, 180, 270, 360} {
		if math.Abs(float64(deg-snap)) <= textRotateSticky {
			if snap == 360 {
				return 0
			}
			return snap
		}
	}
	return deg
}

func textRotationFor(rot0 float32, pt, center nreader.Point) float32 {
	local := textUnrotatePoint(pt, center, rot0)
	dx, dy := local.X-center.X, local.Y-center.Y
	if dx == 0 && dy == 0 {
		return textNormalizeDegrees(rot0)
	}
	inc := float32(math.Atan2(float64(dx), float64(-dy)) * 180 / math.Pi)
	return textSnapDegrees(textNormalizeDegrees(rot0 + inc))
}

func textCornerCursor(corner int) s.CursorShape {
	if corner == 1 || corner == 3 {
		return s.CursorResizeNESW
	}
	return s.CursorResizeNWSE
}

func (r *nativeReader) drawTextHandles(p *ui.Painter, dr ui.Rect, col s.Color) {
	for _, h := range textHandleCorners(dr) {
		p.Fill(h, s.RGBA(255, 255, 255, 1), 1)
		p.Border(h, col, 1, 1)
	}
}

func (r *nativeReader) drawTextRotateHandle(p *ui.Painter, dr ui.Rect, col s.Color) {
	pane := r.mainPane()
	zoom := float32(1)
	if pane != nil && pane.layout != nil && pane.layout.Zoom > 0 {
		zoom = pane.layout.Zoom
	}
	gap := textRotateGap * zoom
	cx := dr.X + dr.W/2
	knob := ui.Rect{X: cx - textRotateHandleR, Y: dr.Y - gap - textRotateHandleR, W: 2 * textRotateHandleR, H: 2 * textRotateHandleR}
	link := (&ui.Path{}).MoveTo(cx, dr.Y).LineTo(cx, dr.Y-gap).Dash(0, 5, 3)
	p.StrokePath(link, 1, col)
	p.Fill(knob, s.RGBA(255, 255, 255, 1), textRotateHandleR)
	p.Border(knob, col, 1, textRotateHandleR)
}

func (r *nativeReader) textEditorRect() (ui.Rect, bool) {
	if r.textEditKey == "" {
		return ui.Rect{}, false
	}
	a, ok := r.annotationByKey(r.textEditKey)
	if !ok {
		return ui.Rect{}, false
	}
	dr, ok := r.textAnnotCanvasRect(a)
	if !ok {
		return ui.Rect{}, false
	}
	if dr.W < textEditorMinWidth {
		dr.X -= (textEditorMinWidth - dr.W) / 2
		dr.W = textEditorMinWidth
	}
	if dr.H < textEditorMinHeight {
		dr.Y -= (textEditorMinHeight - dr.H) / 2
		dr.H = textEditorMinHeight
	}
	return dr, true
}

func (r *nativeReader) overTextEditor(x, y float32) bool {
	dr, ok := r.textEditorRect()
	return ok && x >= dr.X && x < dr.X+dr.W && y >= dr.Y && y < dr.Y+dr.H
}

func (r *nativeReader) textAnnotEditor() {
	sg := r.wp3bSigs()
	ui.DynamicOn(func() string {
		sg.rev.Get()
		if _, ok := r.textEditorRect(); !ok {
			return ""
		}
		return r.textEditKey
	}, func(key string) {
		dr, ok := r.textEditorRect()
		if key == "" || !ok {
			return
		}
		pane := r.mainPane()
		zoom := float32(1)
		if pane != nil && pane.layout != nil && pane.layout.Zoom > 0 {
			zoom = pane.layout.Zoom
		}
		draftSig := ui.NewSignal(r.textEditDraft)
		field := ui.TextAreaBase(draftSig).
			Placeholder("输入文本…").
			OnChange(func() {
				r.textEditDraft = draftSig.Peek()
			}).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					r.textEditDraft = k.Text()
					r.finishTextEdit()
					return true
				}
				return false
			})
		if r.textEditFocus {
			r.textEditFocus = false
			field.AutoFocus()
		}
		if r.opts.App != nil {
			r.opts.App.trackReaderTextInput(field.Element)
		}
		field.Key("text-annot-editor").
			Label("文本批注编辑").
			OnFocus(func(in bool) {
				if in {
					r.textEditShown = true
				} else if r.textEditShown {
					r.finishTextEdit()
				}
			}).
			Style(
				s.Position(s.Absolute),
				s.Dynamic(func() s.Attr {
					sg.rev.Get()
					r.sig().scrollRev.Get()
					curRect, ok := r.textEditorRect()
					if !ok {
						curRect = dr
					}
					curAnnot, _ := r.annotationByKey(r.textEditKey)
					curZoom := zoom
					if p := r.mainPane(); p != nil && p.layout != nil && p.layout.Zoom > 0 {
						curZoom = p.layout.Zoom
					}
					curSize := textFontZoom(curAnnot, curZoom)
					col := r.annotationColor(curAnnot.Color)
					return s.Of(
						s.Left(curRect.X), s.Top(curRect.Y),
						s.Width(curRect.W), s.Height(curRect.H),
						s.FontSize(curSize), s.Rotate(curAnnot.Rotation),
						s.TextColor(col), s.BorderColor(col.Alpha(0.75)),
					)
				}),
				s.Padding(spaceHair, spaceTight), s.Radius(3),
				s.Background(s.RGBA(0, 0, 0, 0)),
				s.BorderWidth(1),
				s.PlaceholderColor(s.Palette.TextMuted.Alpha(0.75)),
			)
	})
}

func (r *nativeReader) drawTextAnnot(p *ui.Painter, dst ui.Rect, box nreader.PageBox, a nreader.Annotation, rr pdfapi.Rect, col s.Color) {
	body := textBody(a)
	pane := r.mainPane()
	if body == "" || pane == nil || pane.layout == nil {
		return
	}
	size := textFontZoom(a, pane.layout.Zoom)
	pad := size * 0.15
	dr := r.wp3bUIRect(box, dst, rr)
	if dr.W <= 1 || dr.H <= 1 {
		return
	}
	inner := ui.Rect{X: dr.X + pad, Y: dr.Y + pad, W: max(1, dr.W-2*pad), H: max(1, dr.H-2*pad)}
	p.Clip(dr, 0, func() {
		p.RichText(inner.X, inner.Y, inner.W, ui.Span{
			Text:  body,
			Style: s.Of(s.FontSize(size), s.TextColor(col)),
		})
	})
}

func textPositionJSON(pos string, page int, rects []pdfapi.Rect, pageH, fontSize, rotation float32) string {
	fields := map[string]json.RawMessage{}
	if pos != "" {
		if err := json.Unmarshal([]byte(pos), &fields); err != nil {
			fields = map[string]json.RawMessage{}
		}
	}
	pageRaw, _ := json.Marshal(page)
	fields["pageIndex"] = pageRaw
	sizeRaw, _ := json.Marshal(float64(fontSize))
	fields["fontSize"] = sizeRaw
	rotRaw, _ := json.Marshal(float64(rotation))
	fields["rotation"] = rotRaw
	flat := make([][4]float64, 0, len(rects))
	for _, rr := range nreader.ToPDF(rects, pageH) {
		flat = append(flat, [4]float64{roundCoord(rr.X0), roundCoord(rr.Y0), roundCoord(rr.X1), roundCoord(rr.Y1)})
	}
	rectsRaw, _ := json.Marshal(flat)
	fields["rects"] = rectsRaw
	out, _ := json.Marshal(fields)
	return string(out)
}

func textMoveRect(orig pdfapi.Rect, from, to nreader.Point, pageW, pageH float32) pdfapi.Rect {
	dx, dy := to.X-from.X, to.Y-from.Y
	w, h := orig.W(), orig.H()
	out := pdfapi.Rect{X0: orig.X0 + dx, Y0: orig.Y0 + dy, X1: orig.X1 + dx, Y1: orig.Y1 + dy}
	out.X0 = wp3bClampF(out.X0, 0, max(0, pageW-w))
	out.X1 = out.X0 + w
	out.Y0 = wp3bClampF(out.Y0, 0, max(0, pageH-h))
	out.Y1 = out.Y0 + h
	return out
}

func textResizeScale(orig, now pdfapi.Rect) float32 {
	w1, h1 := orig.W(), orig.H()
	w2, h2 := now.W(), now.H()
	if w1 <= 0 || h1 <= 0 || w2 <= 0 || h2 <= 0 {
		return 0
	}
	ar1 := w1 / h1
	if w2/h2 == ar1 {
		return w2 / w1
	}
	scaledW := h2 * ar1
	scaledH := w2 / ar1
	if scaledW <= w2 {
		return scaledW / w1
	}
	return scaledH / h1
}

func textResizeFont(font0 float32, orig, now pdfapi.Rect) float32 {
	if font0 <= 0 {
		return font0
	}
	scale := textResizeScale(orig, now)
	if scale <= 0 {
		return font0
	}
	size := float32(math.Floor(float64(font0*scale)*2) / 2)
	return wp3bClampF(size, textFontSizeMin, textFontSizeMax)
}

func textResizeRect(orig pdfapi.Rect, corner int, pt nreader.Point, pageW, pageH float32) pdfapi.Rect {
	out := orig
	switch corner {
	case 0:
		out.X0 = wp3bClampF(pt.X, 0, orig.X1-textMinSize)
		out.Y0 = wp3bClampF(pt.Y, 0, orig.Y1-textMinSize)
	case 1:
		out.X1 = wp3bClampF(pt.X, orig.X0+textMinSize, pageW)
		out.Y0 = wp3bClampF(pt.Y, 0, orig.Y1-textMinSize)
	case 2:
		out.X1 = wp3bClampF(pt.X, orig.X0+textMinSize, pageW)
		out.Y1 = wp3bClampF(pt.Y, orig.Y0+textMinSize, pageH)
	case 3:
		out.X0 = wp3bClampF(pt.X, 0, orig.X1-textMinSize)
		out.Y1 = wp3bClampF(pt.Y, orig.Y0+textMinSize, pageH)
	}
	return out
}

func (r *nativeReader) textDragStart(a nreader.Annotation, page int, pt nreader.Point, x, y float32) bool {
	pane := r.mainPane()
	if r.opts.ReadOnly || r.opts.Store == nil || a.External || len(a.Rects) == 0 || pane == nil || pane.layout == nil {
		return false
	}
	if r.textEditKey == a.Key {
		return false
	}
	wasActive := a.Key == r.active
	mode, corner := textDragMoving, -1
	if wasActive {
		if dr, ok := r.textAnnotCanvasRect(a); ok {
			switch {
			case textRotateHandleTouched(dr, textRotateGap*pane.layout.Zoom, a.Rotation, x, y):
				mode = textDragRotating
			default:
				if c, hit := textHandleAtRot(dr, a.Rotation, x, y); hit {
					mode, corner = textDragResizing, c
				}
			}
		}
	}
	font := textFontSize(a)
	r.textDrag = textDragState{active: true, key: a.Key, page: page, mode: mode, corner: corner,
		wasActive: wasActive, rot0: a.Rotation, rotation: a.Rotation, font0: font, font: font,
		start: pt, rect0: a.Rects[0], rect: a.Rects[0]}
	r.selectSingleAnnot(a.Key)
	r.sel = nreader.Selection{}
	r.wp3bBump()
	return true
}

func (r *nativeReader) textDragMove(x, y float32) {
	d := &r.textDrag
	pane := r.mainPane()
	if !d.active || pane == nil || pane.layout == nil || d.page < 0 || d.page >= len(pane.layout.Pages) {
		return
	}
	box := pane.layout.Pages[d.page]
	pt := r.textPagePointOn(d.page, x, y)
	if !d.moved {
		if math.Hypot(float64(pt.X-d.start.X), float64(pt.Y-d.start.Y)) <= float64(r.wp3bGestureSlopPt()) {
			return
		}
		d.moved = true
	}
	if d.mode == textDragRotating {
		d.rotation = textRotationFor(d.rot0, pt, textRectCenter(d.rect0))
		return
	}
	if d.mode == textDragResizing {
		local := textUnrotatePoint(pt, textRectCenter(d.rect0), d.rotation)
		d.rect = textResizeRect(d.rect0, d.corner, local, box.Points.W, box.Points.H)
		d.font = textResizeFont(d.font0, d.rect0, d.rect)
		return
	}
	d.rect = textMoveRect(d.rect0, d.start, pt, box.Points.W, box.Points.H)
}

func (r *nativeReader) cancelTextDrag() {
	r.textDrag = textDragState{}
}

func (r *nativeReader) textDragCommit() {
	d := r.textDrag
	r.textDrag = textDragState{}
	if !d.active {
		return
	}
	if !d.moved {
		if d.wasActive && d.mode != textDragRotating {
			r.beginTextEdit(d.key)
		}
		return
	}
	r.setTextRect(d.key, d.rect, d.font, d.rotation)
}

func (r *nativeReader) setTextRect(key string, rect pdfapi.Rect, fontSize, rotation float32) {
	prev := r.annotBefore(key)
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != key {
			continue
		}
		a.Rects = []pdfapi.Rect{rect}
		if fontSize > 0 {
			a.FontSize = wp3bClampF(fontSize, textFontSizeMin, textFontSizeMax)
		}
		a.Rotation = textNormalizeDegrees(rotation)
		a.Position = textPositionJSON(a.Position, a.Page, a.Rects, r.pageH(a.Page), textFontSize(*a), a.Rotation)
		a.SortIndex = nreader.SortIndex(a.Page, 0, a.Rects)
		a.DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
				r.status = "保存文本批注失败：" + err.Error()
				r.wp3bBump()
				return
			}
		}
		page := a.Page
		sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
		r.rebuildGroups()
		r.invalidatePage(page)
		r.status = "文本批注已更新"
		r.annotRecord(prev)
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) setTextFontSize(key string, size float32) {
	size = wp3bClampF(size, textFontSizeMin, textFontSizeMax)
	prev := r.annotBefore(key)
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != key {
			continue
		}
		if textFontSize(*a) == size {
			return
		}
		a.FontSize = size
		a.Position = textPositionJSON(a.Position, a.Page, a.Rects, r.pageH(a.Page), size, a.Rotation)
		a.DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
				r.status = "保存字号失败：" + err.Error()
				r.wp3bBump()
				return
			}
		}
		r.invalidatePage(a.Page)
		r.status = "字号已改为 " + strconv.Itoa(int(size))
		r.annotRecord(prev)
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) textCursor() (s.CursorShape, bool) {
	if r.textDrag.active {
		switch r.textDrag.mode {
		case textDragResizing:
			return textCornerCursor(r.textDrag.corner), true
		case textDragRotating:
			return s.CursorMove, true
		}
		return s.CursorGrabbing, true
	}
	pane := r.mainPane()
	if !r.ptrSet || pane == nil || pane.layout == nil || r.textEditKey != "" {
		return 0, false
	}
	switch r.tool {
	case toolSelect, toolHighlight, toolUnderline:
	default:
		return 0, false
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || a.Type != nreader.TypeText || !r.wp3bEditable(a) {
		return 0, false
	}
	dr, ok := r.textAnnotCanvasRect(a)
	if !ok {
		return 0, false
	}
	if textRotateHandleTouched(dr, textRotateGap*pane.layout.Zoom, a.Rotation, r.ptrX, r.ptrY) {
		return s.CursorMove, true
	}
	if c, hit := textHandleAtRot(dr, a.Rotation, r.ptrX, r.ptrY); hit {
		return textCornerCursor(c), true
	}
	if page, pt, ok := r.pagePoint(r.ptrX, r.ptrY); ok && page == a.Page && textRotatedHit(a.Rects, a.Rotation, pt) {
		return s.CursorGrab, true
	}
	return 0, false
}

var textFontSizes = []float32{6, 8, 10, 12, 14, 18, 24, 36, 48, 64, 72, 96, 144, 192}

func textFontSizeStep(cur float32, dir int) float32 {
	if dir > 0 {
		for _, v := range textFontSizes {
			if v > cur {
				return v
			}
		}
		return textFontSizeMax
	}
	for _, v := range slices.Backward(textFontSizes) {
		if v < cur {
			return v
		}
	}
	return textFontSizeMin
}
