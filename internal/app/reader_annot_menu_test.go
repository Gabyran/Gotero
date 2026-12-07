package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func annotMenuReader(t *testing.T, kind string) (*nativeReader, *store.Store, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 4, st)
	t.Cleanup(r.close)
	rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
	a := nreader.Annotation{
		Key:          "MENU0001",
		Type:         kind,
		Text:         "la luz de la tarde",
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        rects,
		DateAdded:    "2000-01-01T00:00:00Z",
		DateModified: "2000-01-01T00:00:00Z",
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.sideOpen, r.sideTab = true, 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 6)
	return r, st, tt
}

func openAnnotCardMenu(t *testing.T, tt *ui.Tester) {
	t.Helper()
	r, ok := tt.Find("第 1 页")
	if !ok {
		t.Fatalf("page label missing: %v", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	wp3bSettle(tt, 2)
}

func storedAnnot(t *testing.T, st *store.Store) reader.Annotation {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		return reader.Annotation{}
	}
	return list[0]
}

func TestAnnotCardMenuColor(t *testing.T) {
	r, st, tt := annotMenuReader(t, nreader.TypeHighlight)
	openAnnotCardMenu(t, tt)
	for _, want := range []string{"复制", "添加至笔记", "颜色", "转换为下划线", "编辑批注文本", "编辑页码…", "删除"} {
		if !tt.HasText(want) {
			t.Fatalf("menu item %q missing: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("颜色"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if _, ok := tt.Find("颜色圆点 红色"); !ok {
		t.Fatalf("color menu has no drawn dot: %v", tt.Texts())
	}
	if err := tt.Click(annotColorMenuLabel(r.annotColors(), "#ff6666", "红色")); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Color != "#ff6666" {
		t.Fatalf("annots = %+v", r.annots)
	}
	r.loadAnnotations()
	if len(r.annots) != 1 || nreader.ColorHex(r.annots[0].Color) != "#ff6666" {
		t.Fatalf("reloaded annots = %+v", r.annots)
	}
	if got := storedAnnot(t, st).Data.AnnotationColor; got != "#ff6666" {
		t.Fatalf("stored color = %q", got)
	}
}

func TestAnnotCardMenuConvert(t *testing.T) {
	r, st, tt := annotMenuReader(t, nreader.TypeHighlight)
	openAnnotCardMenu(t, tt)
	if err := tt.Click("转换为下划线"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	r.loadAnnotations()
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeUnderline {
		t.Fatalf("after convert annots = %+v", r.annots)
	}
	if got := storedAnnot(t, st).Data.AnnotationType; got != nreader.TypeUnderline {
		t.Fatalf("stored type = %q", got)
	}
	openAnnotCardMenu(t, tt)
	if err := tt.Click("转换为高亮"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	r.loadAnnotations()
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeHighlight {
		t.Fatalf("after convert back annots = %+v", r.annots)
	}
	if got := storedAnnot(t, st).Data.AnnotationType; got != nreader.TypeHighlight {
		t.Fatalf("stored type = %q", got)
	}
	if got := storedAnnot(t, st).Data.AnnotationText; got != "la luz de la tarde" {
		t.Fatalf("stored text = %q", got)
	}
}

func TestAnnotCardMenuEditTextAndCopy(t *testing.T) {
	r, st, tt := annotMenuReader(t, nreader.TypeHighlight)
	openAnnotCardMenu(t, tt)
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if got := tt.Clipboard(); got != "la luz de la tarde" {
		t.Fatalf("clipboard = %q", got)
	}
	openAnnotCardMenu(t, tt)
	if err := tt.Click("编辑批注文本"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if _, ok := tt.Find("批注文本编辑"); !ok {
		t.Fatalf("no text editor: %v", tt.Texts())
	}
	r.annotMenu.textDraft = "la sombra"
	tt.Key(0, ui.KeyEscape)
	wp3bSettle(tt, 3)
	r.loadAnnotations()
	if len(r.annots) != 1 || r.annots[0].Text != "la sombra" {
		t.Fatalf("annots = %+v", r.annots)
	}
	if got := storedAnnot(t, st).Data.AnnotationText; got != "la sombra" {
		t.Fatalf("stored text = %q", got)
	}
}
