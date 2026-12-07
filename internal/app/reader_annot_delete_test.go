package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func deleteKeyReader(t *testing.T) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	r, st, tt := eraserReader(t)
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 400, Y1: 212}}
	a := nreader.Annotation{Key: "DELKE001", Type: nreader.TypeHighlight, Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = "DELKE001"
	r.wp3bBump()
	wp3bSettle(tt, 3)
	return r, st, tt
}

func TestNativeReaderDeleteKey(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyDelete, ui.KeyBackspace} {
		r, st, tt := deleteKeyReader(t)
		tt.Key(0, key)
		wp3bSettle(tt, 2)
		if len(r.annots) != 0 || r.active != "" {
			t.Fatalf("key %v: annots = %+v active %q", key, r.annots, r.active)
		}
		list, err := st.Annotations(context.Background(), "ATT00001")
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 0 {
			t.Fatalf("key %v: stored = %d", key, len(list))
		}
	}
}

func TestNativeReaderDeleteKeyIgnoredInInput(t *testing.T) {
	r, st, tt := deleteKeyReader(t)
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if !tt.Focused("批注评论") {
		t.Fatal("comment field not focused")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyDelete)
	wp3bSettle(tt, 2)
	if len(r.annots) != 1 {
		t.Fatalf("annots = %+v", r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 1 {
		t.Fatalf("stored = %d", len(list))
	}
}

func TestNativeReaderDeleteKeySkipsExternal(t *testing.T) {
	r, st, tt := deleteKeyReader(t)
	raw, _ := st.Annotations(context.Background(), "ATT00001")
	a := raw[0]
	a.Data.AnnotationIsExternal = true
	if err := st.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = "DELKE001"
	r.wp3bBump()
	wp3bSettle(tt, 3)
	tt.Key(0, ui.KeyDelete)
	wp3bSettle(tt, 2)
	if len(r.annots) != 1 || r.active != "DELKE001" {
		t.Fatalf("external annotation went away: active=%q annots=%+v", r.active, r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 1 {
		t.Fatalf("stored = %d", len(list))
	}
}

func TestNativeReaderSidebarBackspaceDeletesSingle(t *testing.T) {
	for _, key := range []ui.Key{ui.KeyBackspace, ui.KeyDelete} {
		r, st, tt := annotSelReader(t)
		clickAnnotCard(t, tt, 0, "SEL00001")
		tt.Key(0, key)
		wp3bSettle(tt, 2)
		if _, ok := r.annotationByKey("SEL00001"); ok {
			t.Fatalf("key %v: sidebar backspace did not delete SEL00001", key)
		}
		if len(r.annots) != 3 {
			t.Fatalf("key %v: annots = %d, want 3", key, len(r.annots))
		}
		if list, err := st.Annotations(context.Background(), "ATT00001"); err != nil || len(list) != 3 {
			t.Fatalf("key %v: stored = %d, err = %v", key, len(list), err)
		}
		tt.Key(ui.Cmd, ui.KeyZ)
		wp3bSettle(tt, 2)
		if _, ok := r.annotationByKey("SEL00001"); !ok || len(r.annots) != 4 {
			t.Fatalf("key %v: undo did not restore SEL00001: len=%d", key, len(r.annots))
		}
	}
}

func TestNativeReaderSidebarBackspaceIgnoredInInputs(t *testing.T) {
	r, st, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "SEL00001")

	for _, label := range []string{"批注评论", "添加标签"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		wp3bSettle(tt, 2)
		if !tt.Focused(label) {
			t.Fatalf("%s not focused", label)
		}
		tt.Type("ab")
		tt.Key(0, ui.KeyBackspace)
		tt.Key(0, ui.KeyDelete)
		wp3bSettle(tt, 2)
		if _, ok := r.annotationByKey("SEL00001"); !ok {
			t.Fatalf("backspace inside %s deleted annotation", label)
		}
	}

	r.beginAnnotTextEdit("SEL00001")
	r.wp3bBump()
	wp3bSettle(tt, 2)
	if !tt.Focused("批注文本编辑") {
		t.Fatal("text editor not focused")
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyDelete)
	wp3bSettle(tt, 2)
	if _, ok := r.annotationByKey("SEL00001"); !ok {
		t.Fatal("backspace inside text editor deleted annotation")
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 4 {
		t.Fatalf("stored = %d, want 4", len(list))
	}
}

func TestNativeReaderSidebarBackspaceMultiSelectConfirmsAndUndo(t *testing.T) {
	r, st, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "SEL00001")
	clickAnnotCard(t, tt, ui.Shift, "EXT00001")
	tt.Key(0, ui.KeyBackspace)
	wp3bSettle(tt, 2)
	if !tt.HasText("确定要删除选中的批注吗？") {
		t.Fatalf("expected multi-delete confirmation alert, texts=%v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if len(r.annots) != 4 {
		t.Fatalf("cancel deleted annotations: len=%d", len(r.annots))
	}

	clickAnnotCard(t, tt, 0, "SEL00001")
	clickAnnotCard(t, tt, ui.Shift, "EXT00001")
	tt.Key(0, ui.KeyBackspace)
	wp3bSettle(tt, 2)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Key != "EXT00001" {
		t.Fatalf("multi-delete left %+v, want only external EXT00001", r.annots)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 1 {
		t.Fatalf("stored = %d, want 1", len(list))
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	wp3bSettle(tt, 2)
	if len(r.annots) != 4 {
		t.Fatalf("single Cmd+Z did not restore all multi-deleted annots: len=%d", len(r.annots))
	}
}

func TestNativeReaderSidebarBackspaceSkipsExternal(t *testing.T) {
	r, st, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "EXT00001")
	tt.Key(0, ui.KeyBackspace)
	wp3bSettle(tt, 2)
	if _, ok := r.annotationByKey("EXT00001"); !ok || len(r.annots) != 4 {
		t.Fatalf("external annotation deleted: len=%d", len(r.annots))
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 4 {
		t.Fatalf("stored = %d, want 4", len(list))
	}
}

func TestNativeReaderCanvasClickHighlightThenBackspace(t *testing.T) {
	r, st, tt := deleteKeyReader(t)
	r.active = ""
	r.annotSel = annotSelection{}
	r.wp3bBump()
	wp3bSettle(tt, 2)

	box := r.layout.Pages[0]
	dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
	hr := r.uiRect(box, dst, r.annots[0].Rects[0])
	tt.ClickAt(ui.Point{X: hr.X + hr.W/2, Y: hr.Y + hr.H/2})
	wp3bSettle(tt, 2)
	if r.active != "DELKE001" {
		t.Fatalf("clicking highlight on canvas did not select it: active=%q", r.active)
	}
	tt.Key(0, ui.KeyBackspace)
	wp3bSettle(tt, 2)
	if len(r.annots) != 0 || r.active != "" {
		t.Fatalf("backspace after clicking highlight left annots=%+v active=%q", r.annots, r.active)
	}
	if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 0 {
		t.Fatalf("stored = %d, want 0", len(list))
	}
}

func TestNativeReaderPopupHighlightThenBackspace(t *testing.T) {
	for _, trigger := range []string{"高亮", "选区颜色 #ffd400"} {
		r, st, tt := eraserReader(t)
		box := r.layout.Pages[0]
		pt, err := r.tl.Page(context.Background(), 0)
		if err != nil || len(pt.Chars) < 10 {
			t.Fatalf("text layer page err=%v chars=%d", err, len(pt.Chars))
		}
		dst := ui.Rect{X: r.canvasX + box.X - r.scrollX, Y: r.canvasY + box.Y - r.scroll, W: box.W, H: box.H}
		r0 := r.uiRect(box, dst, pt.Chars[0].Rect)
		r1 := r.uiRect(box, dst, pt.Chars[8].Rect)
		tt.Press(ui.Point{X: r0.X + 1, Y: r0.Y + r0.H/2}, 0)
		tt.MoveTo(ui.Point{X: r1.X + r1.W, Y: r1.Y + r1.H/2})
		tt.Release(ui.Point{X: r1.X + r1.W, Y: r1.Y + r1.H/2})
		wp3bSettle(tt, 3)
		if r.sel.Empty() {
			t.Fatalf("%s: drag did not select text", trigger)
		}
		if err := tt.Click(trigger); err != nil {
			t.Fatalf("%s: click: %v", trigger, err)
		}
		wp3bSettle(tt, 3)
		if len(r.annots) != 1 {
			t.Fatalf("%s: annots after highlight = %d", trigger, len(r.annots))
		}
		tt.Key(0, ui.KeyBackspace)
		wp3bSettle(tt, 2)
		if len(r.annots) != 0 {
			t.Fatalf("%s: immediate backspace left %+v", trigger, r.annots)
		}
		if list, _ := st.Annotations(context.Background(), "ATT00001"); len(list) != 0 {
			t.Fatalf("%s: stored = %d, want 0", trigger, len(list))
		}
	}
}

func TestDeleteActiveAnnotationUnit(t *testing.T) {
	path := "testdata"
	_ = path
	st := reader.NewMemoryAnnotations()
	r := &nativeReader{
		opts: nativeOptions{
			Key:         "ATT00001",
			Store:       st,
			LibraryID:   1,
			LibraryType: "user",
		},
		pages:  2,
		labels: []string{"1", "2"},
	}
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 400, Y1: 212}}
	a := nreader.Annotation{Key: "DELUNIT1", Type: nreader.TypeHighlight, Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = "DELUNIT1"
	if !r.deleteActiveAnnotation() {
		t.Fatal("deleteActiveAnnotation returned false")
	}
	if len(r.annots) != 0 || r.active != "" {
		t.Fatalf("annots=%+v active=%q", r.annots, r.active)
	}
}
