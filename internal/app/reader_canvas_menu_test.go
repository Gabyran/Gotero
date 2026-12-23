package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func canvasOnlyTester(r *nativeReader) *ui.Tester {
	return ui.NewTester(func() { r.canvas(r.panes[0]) }, 1000, 900)
}

func newCanvasOnlyTester(t *testing.T, r *nativeReader) *ui.Tester {
	t.Helper()
	tt := canvasOnlyTester(r)
	t.Cleanup(tt.Close)
	return tt
}

func openCanvasMenu(t *testing.T, tt *ui.Tester, x, y float32) {
	t.Helper()
	tt.RightClickAt(ui.Point{X: x, Y: y})
	tt.Frame()
}

func TestCanvasMenuZoomsAndFits(t *testing.T) {
	r, _ := demoNative(t, 6)
	tt := newCanvasOnlyTester(t, r)
	settle(tt, 12)
	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	zoom := r.zoom
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("放大"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.zoom <= zoom {
		t.Fatalf("zoom did not grow: %v -> %v", zoom, r.zoom)
	}
	bigger := r.zoom
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("缩小"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.zoom >= bigger {
		t.Fatalf("zoom did not shrink: %v -> %v", bigger, r.zoom)
	}
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("适应页面宽度"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.scaleMode() != scalePageWidth {
		t.Fatalf("scale mode %q after 适应页面宽度", r.scaleMode())
	}
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("适应页面高度"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.scaleMode() != scalePageFit {
		t.Fatalf("scale mode %q after 适应页面高度", r.scaleMode())
	}
}

func TestCanvasMenuTurnsPage(t *testing.T) {
	r, _ := demoNative(t, 6)
	tt := newCanvasOnlyTester(t, r)
	settle(tt, 12)
	if got := r.currentPage(); got != 0 {
		t.Fatalf("start page %d", got)
	}
	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("下一页"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if got := r.currentPage(); got != 1 {
		t.Fatalf("page %d after 下一页", got)
	}
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("上一页"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if got := r.currentPage(); got != 0 {
		t.Fatalf("page %d after 上一页", got)
	}
}

func TestCanvasMenuEditsPageNumber(t *testing.T) {
	r, _ := demoNative(t, 6)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	openCanvasMenu(t, tt, x, y)
	if err := tt.Click("编辑页码…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !r.pageEditing {
		t.Fatalf("page box not editing: %s", r.status)
	}
	tt.Type("4")
	settle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 4)
	if got := r.currentPage(); got != 3 {
		t.Fatalf("page %d after 编辑页码…", got)
	}
}

func TestCanvasMenuOnSelection(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 6)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	rdSelectDemoText(t, r, tt)
	text := r.sel.Text
	if text == "" {
		t.Fatal("empty selection text")
	}
	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	openCanvasMenu(t, tt, x, y)
	for _, want := range []string{"复制", "高亮文本", "下划线文本", "添加至笔记"} {
		if !tt.HasText(want) {
			t.Fatalf("selection menu lacks %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("自动调整大小") || tt.HasText("适应页面宽度") {
		t.Fatalf("view items shown with a selection: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 2)
	if got := tt.Clipboard(); got != text {
		t.Fatalf("clipboard %q want %q", got, text)
	}
	if r.sel.Empty() {
		t.Fatal("menu copy cleared the selection")
	}
	openCanvasMenu(t, tt, x, y)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if !r.sel.Empty() {
		t.Fatal("selection kept after highlighting")
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Data.AnnotationType != nreader.TypeHighlight {
		t.Fatalf("highlight from the menu: %+v", list)
	}
	rdSelectDemoText(t, r, tt)
	openCanvasMenu(t, tt, x, y)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	list, err = st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("stored %d annotations", len(list))
	}
	kinds := list[0].Data.AnnotationType + " " + list[1].Data.AnnotationType
	if !strings.Contains(kinds, nreader.TypeHighlight) || !strings.Contains(kinds, nreader.TypeUnderline) {
		t.Fatalf("annotation types %q", kinds)
	}
}

func TestCanvasMenuAddsSelectionToNote(t *testing.T) {
	_, r, _ := rdNoteApp(t)
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 5)
	rdOpenFreshNote(t, r, tt)
	rdSelectDemoText(t, r, tt)
	text := r.sel.Text
	x, y := r.canvasX+r.viewW/2, r.canvasY+r.viewH-60
	openCanvasMenu(t, tt, x, y)
	for i := 0; i < 4; i++ {
		tt.Key(0, ui.KeyDown)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if !r.sel.Empty() {
		t.Error("selection kept after adding to the note")
	}
	if got := r.ned.doc.Text().String(); !strings.Contains(got, text) {
		t.Fatalf("note lacks %q: %q", text, got)
	}
}
