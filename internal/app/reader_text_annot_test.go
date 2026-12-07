package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func addTextAnnotation(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations, key string, page int, rects []pdfapi.Rect, text string) nreader.Position {
	t.Helper()
	pageH := r.pageH(page)
	pos := nreader.Position{PageIndex: page, FontSize: 14, Rects: make([][4]float64, 0, len(rects))}
	for _, rr := range rects {
		pos.Rects = append(pos.Rects, [4]float64{float64(rr.X0), float64(pageH - rr.Y1), float64(rr.X1), float64(pageH - rr.Y0)})
	}
	raw, err := json.Marshal(pos)
	if err != nil {
		t.Fatal(err)
	}
	a := reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			Key:                 key,
			ItemType:            "annotation",
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeText,
			AnnotationText:      text,
			AnnotationColor:     "#2ea8e5",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00001|00000100|00150",
			AnnotationPosition:  string(raw),
		},
	}
	if err := st.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	return pos
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func textAnnotReader(t *testing.T, readOnly bool) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader 画布输入与渲染")
	}
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
	st := reader.NewMemoryAnnotations()
	opts := nativeOptions{
		Key:         "ATT00001",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
		ReadOnly:    readOnly,
	}
	setOptField(&opts, "Title", "en.pdf")
	r := newNativeReader(doc, opts)
	t.Cleanup(func() {
		r.close()
		done()
	})
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 12)
	r.relayout(r.mainPane().viewW)
	return r, st, tt
}

func TestTextToolCreatesAndEditsAnnotation(t *testing.T) {
	r, st, tt := textAnnotReader(t, false)
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	if r.tool != toolText {
		t.Fatalf("tool = %v", r.tool)
	}
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	x := ox + 120*pane.layout.Zoom
	y := oy + 300*pane.layout.Zoom
	pt := ui.Point{X: x, Y: y}
	tt.Press(pt, 0)
	tt.Release(pt)
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeText {
		t.Fatalf("annots = %+v", r.annots)
	}
	if r.tool != toolSelect {
		t.Fatalf("tool after create = %v", r.tool)
	}
	key := r.annots[0].Key
	if r.textEditKey != key {
		t.Fatalf("editing %q", r.textEditKey)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("stored %d: %v", len(list), err)
	}
	data := list[0].Data
	if data.AnnotationType != nreader.TypeText || data.AnnotationColor != r.pen || data.AnnotationPageLabel != "1" {
		t.Fatalf("data = %+v", data)
	}
	if !regexp.MustCompile(`^\d{5}\|\d{6}\|\d{5}$`).MatchString(data.AnnotationSortIndex) {
		t.Fatalf("sort index = %q", data.AnnotationSortIndex)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if pos.PageIndex != 0 || pos.FontSize != 14 || pos.Rotation != 0 || len(pos.Rects) != 1 {
		t.Fatalf("position = %+v", pos)
	}
	rr := pos.Rects[0]
	if rr[2]-rr[0] != textToolWidth || rr[3]-rr[1] != textToolHeight {
		t.Fatalf("rect = %v", rr)
	}
	if rr[0] < 0 || rr[1] < 0 || rr[2] > float64(box.Points.W) || rr[3] > float64(box.Points.H) {
		t.Fatalf("rect outside page: %v page %v", rr, box.Points)
	}
	if !tt.HasText("文本批注") {
		t.Fatalf("sidebar missing type label in %v", tt.Texts())
	}
	dr, ok := r.textEditorRect()
	got, found := tt.Find("文本批注编辑")
	if !ok || !found {
		t.Fatalf("editor missing: %v %v", ok, found)
	}
	if absF(got.X-(dr.X+pane.canvasX)) > 2 || absF(got.Y-(dr.Y+pane.canvasY)) > 2 || absF(got.W-dr.W) > 2 {
		t.Fatalf("editor at %+v want %+v", got, dr)
	}
	if !tt.Focused("文本批注编辑") {
		t.Fatal("editor not focused")
	}
	tt.Type("工具建的文本注释")
	wp3bSettle(tt, 2)
	if out := os.Getenv("GOTERO_UI_SHOTS"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		wp3bWriteShot(t, tt, filepath.Join(out, "rx2-edit.png"))
	}
	tt.Key(0, ui.KeyEscape)
	wp3bSettle(tt, 2)
	if r.textEditKey != "" {
		t.Fatalf("still editing %q", r.textEditKey)
	}
	if got := r.annots[0].Comment; got != "工具建的文本注释" {
		t.Fatalf("comment = %q", got)
	}
	list, err = st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 || list[0].Data.AnnotationComment != "工具建的文本注释" {
		t.Fatalf("stored comment = %+v %v", list, err)
	}
	if list[0].Data.AnnotationPosition != data.AnnotationPosition {
		t.Fatalf("position changed to %q", list[0].Data.AnnotationPosition)
	}
	r.annots = nil
	r.loadAnnotations()
	wp3bSettle(tt, 2)
	if len(r.annots) != 1 || r.annots[0].Comment != "工具建的文本注释" || r.annots[0].FontSize != 14 {
		t.Fatalf("reloaded = %+v", r.annots)
	}
	r.active = ""
	tt.Press(pt, 0)
	tt.Release(pt)
	wp3bSettle(tt, 2)
	if r.active != key || r.textEditKey != "" {
		t.Fatalf("first click active=%q editing=%q", r.active, r.textEditKey)
	}
	tt.Press(pt, 0)
	tt.Release(pt)
	wp3bSettle(tt, 2)
	if r.textEditKey != key || r.textEditDraft != "工具建的文本注释" {
		t.Fatalf("second click editing=%q draft=%q", r.textEditKey, r.textEditDraft)
	}
}

func TestTextToolEmptyEditDeletes(t *testing.T) {
	r, st, tt := textAnnotReader(t, false)
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	pt := ui.Point{X: ox + 120*pane.layout.Zoom, Y: oy + 300*pane.layout.Zoom}
	tt.Press(pt, 0)
	tt.Release(pt)
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 {
		t.Fatalf("annots = %+v", r.annots)
	}
	tt.Key(0, ui.KeyEscape)
	wp3bSettle(tt, 2)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.annots) != 0 || len(list) != 0 {
		t.Fatalf("kept %+v stored %d", r.annots, len(list))
	}
	if r.status != "文本批注已删除" {
		t.Fatalf("status = %q", r.status)
	}
}

func TestTextToolReadOnlyDoesNotCreate(t *testing.T) {
	r, st, tt := textAnnotReader(t, true)
	if err := tt.Click("新增文字"); err != nil {
		t.Fatal(err)
	}
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	pt := ui.Point{X: ox + 120*pane.layout.Zoom, Y: oy + 300*pane.layout.Zoom}
	tt.Press(pt, 0)
	tt.Release(pt)
	wp3bSettle(tt, 2)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.annots) != 0 || len(list) != 0 {
		t.Fatalf("created in read-only: %+v %d", r.annots, len(list))
	}
	if r.status != "文档只读" || r.textEditKey != "" {
		t.Fatalf("status = %q editing %q", r.status, r.textEditKey)
	}
}

func TestTextExternalAnnotationNotEditable(t *testing.T) {
	r, st, tt := textAnnotReader(t, false)
	pageH := r.pageH(0)
	pos := nreader.Position{PageIndex: 0, FontSize: 14, Rects: [][4]float64{{72, float64(pageH - 190), 272, float64(pageH - 126)}}}
	raw, err := json.Marshal(pos)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: "TXTEXT01",
		Data: reader.AnnotationData{
			Key:                  "TXTEXT01",
			ItemType:             "annotation",
			ParentItem:           "ATT00001",
			AnnotationType:       nreader.TypeText,
			AnnotationComment:    "外部来的注释",
			AnnotationColor:      "#2ea8e5",
			AnnotationPageLabel:  "1",
			AnnotationSortIndex:  "00001|00000100|00150",
			AnnotationPosition:   string(raw),
			AnnotationIsExternal: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	wp3bSettle(tt, 2)
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	ox := pane.canvasX + box.X - pane.scrollX
	oy := pane.canvasY + box.Y - pane.scroll
	pt := ui.Point{X: ox + 150*pane.layout.Zoom, Y: oy + 160*pane.layout.Zoom}
	for i := 0; i < 2; i++ {
		tt.Press(pt, 0)
		tt.Release(pt)
		wp3bSettle(tt, 2)
	}
	if r.active != "TXTEXT01" || r.textEditKey != "" {
		t.Fatalf("active=%q editing=%q", r.active, r.textEditKey)
	}
	if r.annots[0].Comment != "外部来的注释" {
		t.Fatalf("comment = %q", r.annots[0].Comment)
	}
}

func textDragReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester, pdfapi.Rect) {
	t.Helper()
	r, st, tt := eraserReader(t)
	rect := pdfapi.Rect{X0: 72, Y0: 120, X1: 272, Y1: 184}
	addTextAnnotation(t, r, st, "TXTDRAG1", 0, []pdfapi.Rect{rect}, "拖动的文本注释")
	wp3bSettle(tt, 3)
	return r, st, tt, rect
}

func textPageOrigin(r *nativeReader) (float32, float32) {
	pane := r.mainPane()
	box := pane.layout.Pages[0]
	return pane.canvasX + box.X - pane.scrollX, pane.canvasY + box.Y - pane.scroll
}

func textAnnotRect(t *testing.T, r *nativeReader) pdfapi.Rect {
	t.Helper()
	if len(r.annots) != 1 || len(r.annots[0].Rects) != 1 {
		t.Fatalf("annots = %+v", r.annots)
	}
	return r.annots[0].Rects[0]
}

func textStoredRect(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations) pdfapi.Rect {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("stored %d: %v", len(list), err)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(list[0].Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if len(pos.Rects) != 1 {
		t.Fatalf("rects = %v", pos.Rects)
	}
	rr := pos.Rects[0]
	pageH := r.pageH(pos.PageIndex)
	return pdfapi.Rect{X0: float32(rr[0]), Y0: pageH - float32(rr[3]), X1: float32(rr[2]), Y1: pageH - float32(rr[1])}
}

func textStoredPosition(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations) nreader.Position {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("stored %d: %v", len(list), err)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(list[0].Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	return pos
}

func nearCoord(a, b float32) bool {
	return absF(a-b) < 0.3
}

func TestTextAnnotationDragMoves(t *testing.T) {
	r, st, tt, rect := textDragReader(t)
	ox, oy := textPageOrigin(r)
	z := r.mainPane().layout.Zoom
	cx := ox + (rect.X0+rect.X1)/2*z
	cy := oy + (rect.Y0+rect.Y1)/2*z
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.Release(ui.Point{X: cx, Y: cy})
	wp3bSettle(tt, 2)
	if r.active != "TXTDRAG1" || r.textEditKey != "" {
		t.Fatalf("active=%q editing=%q", r.active, r.textEditKey)
	}
	tt.MoveTo(ui.Point{X: cx, Y: cy})
	wp3bSettle(tt, 2)
	if tt.Cursor() != s.CursorGrab {
		t.Fatalf("cursor over annotation = %v", tt.Cursor())
	}
	tt.MoveTo(ui.Point{X: ox + rect.X1*z, Y: oy + rect.Y1*z})
	wp3bSettle(tt, 2)
	if tt.Cursor() != s.CursorResizeNWSE {
		t.Fatalf("cursor over handle = %v", tt.Cursor())
	}
	before := textStoredRect(t, r, st)
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.MoveTo(ui.Point{X: cx + 40, Y: cy + 30})
	wp3bSettle(tt, 1)
	if !r.textDrag.active || !r.textDrag.moved {
		t.Fatalf("drag = %+v", r.textDrag)
	}
	if got := textStoredRect(t, r, st); got != before {
		t.Fatalf("saved during drag: %+v", got)
	}
	tt.Release(ui.Point{X: cx + 40, Y: cy + 30})
	wp3bSettle(tt, 2)
	if r.textDrag.active {
		t.Fatal("drag not cleared")
	}
	got := textAnnotRect(t, r)
	if !nearCoord(got.X0, rect.X0+40/z) || !nearCoord(got.Y0, rect.Y0+30/z) {
		t.Fatalf("rect = %+v", got)
	}
	stored := textStoredRect(t, r, st)
	if !nearCoord(stored.X0, got.X0) || !nearCoord(stored.Y1, got.Y1) || !nearCoord(stored.W(), got.W()) {
		t.Fatalf("stored = %+v want %+v", stored, got)
	}
	if r.annots[0].FontSize != 14 || r.annots[0].Text != "拖动的文本注释" {
		t.Fatalf("annotation = %+v", r.annots[0])
	}
}

func TestTextAnnotationDragResizes(t *testing.T) {
	r, st, tt, rect := textDragReader(t)
	ox, oy := textPageOrigin(r)
	z := r.mainPane().layout.Zoom
	cx := ox + (rect.X0+rect.X1)/2*z
	cy := oy + (rect.Y0+rect.Y1)/2*z
	tt.Press(ui.Point{X: cx, Y: cy}, 0)
	tt.Release(ui.Point{X: cx, Y: cy})
	wp3bSettle(tt, 2)
	hx := ox + rect.X1*z
	hy := oy + rect.Y1*z
	tt.Press(ui.Point{X: hx, Y: hy}, 0)
	tt.MoveTo(ui.Point{X: hx + 50, Y: hy + 30})
	wp3bSettle(tt, 1)
	if r.textDrag.mode != textDragResizing || r.textDrag.corner != 2 {
		t.Fatalf("drag = %+v", r.textDrag)
	}
	tt.Release(ui.Point{X: hx + 50, Y: hy + 30})
	wp3bSettle(tt, 2)
	got := textAnnotRect(t, r)
	if !nearCoord(got.W(), rect.W()+50/z) || !nearCoord(got.H(), rect.H()+30/z) {
		t.Fatalf("rect = %+v", got)
	}
	if !nearCoord(got.X0, rect.X0) || !nearCoord(got.Y0, rect.Y0) {
		t.Fatalf("origin moved: %+v", got)
	}
	stored := textStoredRect(t, r, st)
	if !nearCoord(stored.W(), got.W()) || !nearCoord(stored.H(), got.H()) {
		t.Fatalf("stored = %+v want %+v", stored, got)
	}
	if out := os.Getenv("GOTERO_UI_SHOTS"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		wp3bWriteShot(t, tt, filepath.Join(out, "rx3-resize.png"))
	}
}

func addRotatedTextAnnotation(t *testing.T, r *nativeReader, st *reader.MemoryAnnotations, key string, page int, rect pdfapi.Rect, rot float32, text string) {
	t.Helper()
	pageH := r.pageH(page)
	pos := nreader.Position{PageIndex: page, FontSize: 14, Rotation: float64(rot), Rects: [][4]float64{
		{float64(rect.X0), float64(pageH - rect.Y1), float64(rect.X1), float64(pageH - rect.Y0)},
	}}
	raw, err := json.Marshal(pos)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			Key:                 key,
			ItemType:            "annotation",
			ParentItem:          "ATT00001",
			AnnotationType:      nreader.TypeText,
			AnnotationText:      text,
			AnnotationColor:     "#2ea8e5",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00001|00000100|00200",
			AnnotationPosition:  string(raw),
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
}

func TestTextRotatedDragAndResize(t *testing.T) {
	r, st, tt := eraserReader(t)
	rect := pdfapi.Rect{X0: 200, Y0: 200, X1: 400, Y1: 264}
	addRotatedTextAnnotation(t, r, st, "ROTATED1", 0, rect, 90, "旋转的文本注释")
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Rotation != 90 {
		t.Fatalf("annots = %+v", r.annots)
	}
	ox, oy := textPageOrigin(r)
	z := r.mainPane().layout.Zoom
	if _, hit := r.textAt(0, nreader.Point{X: 300, Y: 150}); !hit {
		t.Fatal("rotated annotation not hit")
	}
	tt.Press(ui.Point{X: ox + 300*z, Y: oy + 150*z}, 0)
	tt.MoveTo(ui.Point{X: ox + 330*z, Y: oy + 190*z})
	tt.Release(ui.Point{X: ox + 330*z, Y: oy + 190*z})
	wp3bSettle(tt, 2)
	got := textAnnotRect(t, r)
	if !nearCoord(got.X0, rect.X0+30) || !nearCoord(got.Y0, rect.Y0+40) || !nearCoord(got.W(), rect.W()) {
		t.Fatalf("moved rect = %+v", got)
	}
	if r.annots[0].Rotation != 90 || !nearCoord(r.annots[0].FontSize, 14) {
		t.Fatalf("annotation = %+v", r.annots[0])
	}
	moved := got
	corner := textRotatePoint(nreader.Point{X: moved.X1, Y: moved.Y1}, textRectCenter(moved), 90)
	tt.Press(ui.Point{X: ox + corner.X*z, Y: oy + corner.Y*z}, 0)
	tt.MoveTo(ui.Point{X: ox + corner.X*z, Y: oy + (corner.Y+40)*z})
	tt.Release(ui.Point{X: ox + corner.X*z, Y: oy + (corner.Y+40)*z})
	wp3bSettle(tt, 2)
	got = textAnnotRect(t, r)
	if !nearCoord(got.W(), moved.W()+40) || !nearCoord(got.H(), moved.H()) {
		t.Fatalf("resized rect = %+v", got)
	}
	if !nearCoord(got.X0, moved.X0) || !nearCoord(got.Y0, moved.Y0) {
		t.Fatalf("resize moved the origin: %+v", got)
	}
	if !nearCoord(r.annots[0].FontSize, 14) || r.annots[0].Rotation != 90 {
		t.Fatalf("annotation after resize = %+v", r.annots[0])
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("stored %d: %v", len(list), err)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(list[0].Data.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if pos.Rotation != 90 || !nearCoord(float32(pos.FontSize), 14) {
		t.Fatalf("stored position = %+v", pos)
	}
	if out := os.Getenv("GOTERO_UI_SHOTS"); out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		wp3bWriteShot(t, tt, filepath.Join(out, "rx4-rotate.png"))
	}
}

func textRotateReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester, pdfapi.Rect) {
	t.Helper()
	r, st, tt := eraserReader(t)
	rect := pdfapi.Rect{X0: 200, Y0: 200, X1: 400, Y1: 264}
	addTextAnnotation(t, r, st, "ROTHAND1", 0, []pdfapi.Rect{rect}, "带旋转手柄的注释")
	wp3bSettle(tt, 3)
	return r, st, tt, rect
}

func TestTextAnnotationEditorAndGeometryUnit(t *testing.T) {
	path := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(path); err != nil {
		t.Skip("missing test pdf")
	}
	doc, done := wp3bOpenReal(t, path)
	defer done()
	st := reader.NewMemoryAnnotations()
	r := wp3bNewReader(t, doc, nativeOptions{Key: "ATT00001", Store: st, LibraryID: 1, LibraryType: "user"})
	r.pen = "#2ea8e5"
	sz, _ := doc.Size(0)
	r.mainPane().layout = &nreader.Layout{
		Zoom:  1,
		Pages: []nreader.PageBox{{Index: 0, Points: sz, W: sz.W, H: sz.H}},
	}
	if !r.addTextAt(0, nreader.Point{X: 120, Y: 300}) {
		t.Fatalf("addTextAt failed: %s", r.status)
	}
	tt := newV1Tester(t, func() {
		ui.Box().Style(s.Width(612), s.Height(792)).Children(func() {
			r.textAnnotEditor()
		})
	}, 700, 820)
	wp3bSettle(tt, 2)
	if !tt.Focused("文本批注编辑") {
		t.Fatal("editor not focused")
	}
	tt.Type("单元测试文本批注")
	wp3bSettle(tt, 1)
	tt.Key(0, ui.KeyEscape)
	wp3bSettle(tt, 2)
	if r.annots[0].Comment != "单元测试文本批注" {
		t.Fatalf("comment = %q", r.annots[0].Comment)
	}
	if got := textFontSizeStep(14, 1); got != 18 {
		t.Fatalf("step up from 14 = %v", got)
	}
	if got := textFontSizeStep(14, -1); got != 12 {
		t.Fatalf("step down from 14 = %v", got)
	}
}
