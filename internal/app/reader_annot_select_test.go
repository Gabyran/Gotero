package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func annotSelKeys(r *nativeReader) []string {
	return slices.Clone(r.annotSel.keys)
}

func seedSelAnnot(t *testing.T, r *nativeReader, st *store.Store, key string, external bool, offset int) {
	t.Helper()
	a := nreader.Annotation{
		Key:          key,
		Type:         nreader.TypeHighlight,
		Text:         "texto " + key,
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        []pdfapi.Rect{{X0: 72, Y0: float32(100 + offset), X1: 300, Y1: float32(112 + offset)}},
		DateAdded:    "2000-01-01T00:00:00Z",
		DateModified: "2000-01-01T00:00:00Z",
	}
	a.SortIndex = nreader.SortIndex(0, offset, a.Rects)
	ra := r.toReader(a)
	ra.Data.AnnotationIsExternal = external
	if err := st.SaveAnnotation(context.Background(), ra); err != nil {
		t.Fatal(err)
	}
}

func annotSelReader(t *testing.T) (*nativeReader, *store.Store, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 4, st)
	t.Cleanup(r.close)
	seedSelAnnot(t, r, st, "SEL00001", false, 0)
	seedSelAnnot(t, r, st, "SEL00002", false, 40)
	seedSelAnnot(t, r, st, "SEL00003", false, 80)
	seedSelAnnot(t, r, st, "EXT00001", true, 120)
	r.loadAnnotations()
	r.sideOpen, r.sideTab = true, 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 6)
	return r, st, tt
}

func storedColors(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, a := range list {
		out[a.Key] = a.Data.AnnotationColor
	}
	return out
}

func rightClickAnnotCard(t *testing.T, tt *ui.Tester, key string) {
	t.Helper()
	box, ok := tt.Find("批注 " + key)
	if !ok {
		t.Fatalf("no card for %q", key)
	}
	tt.RightClickAt(ui.Point{X: box.X + 30, Y: box.Y + 12})
	wp3bSettle(tt, 2)
}

func clickAnnotCard(t *testing.T, tt *ui.Tester, mods ui.Modifiers, key string) {
	t.Helper()
	tt.Advance(400 * time.Millisecond)
	box, ok := tt.Find("批注 " + key)
	if !ok {
		t.Fatalf("no card for %q", key)
	}
	pt := ui.Point{X: box.X + 30, Y: box.Y + 10}
	tt.Press(pt, mods)
	tt.Release(pt)
	wp3bSettle(tt, 2)
}

func TestAnnotCardMultiSelectModifiers(t *testing.T) {
	r, _, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "SEL00001")
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00001"}) {
		t.Fatalf("plain click selects %v", got)
	}
	clickAnnotCard(t, tt, ui.Cmd, "SEL00003")
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00001", "SEL00003"}) {
		t.Fatalf("cmd click selects %v", got)
	}
	clickAnnotCard(t, tt, ui.Cmd, "SEL00003")
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00001"}) {
		t.Fatalf("cmd click toggles off to %v", got)
	}
	clickAnnotCard(t, tt, ui.Shift, "SEL00003")
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00001", "SEL00002", "SEL00003"}) {
		t.Fatalf("shift click selects %v", got)
	}
	clickAnnotCard(t, tt, 0, "SEL00002")
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00002"}) {
		t.Fatalf("plain click resets to %v", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	wp3bSettle(tt, 2)
	if got := annotSelKeys(r); !slices.Equal(got, []string{"SEL00001", "SEL00002", "SEL00003", "EXT00001"}) {
		t.Fatalf("cmd-A selects %v", got)
	}
	if wp3aActive() {
		r.annotSel.keys, r.annotSel.anchor = nil, ""
		r.setFocusCanvas(true)
		tt.Frame()
		tt.Key(ui.Cmd, ui.KeyA)
		wp3bSettle(tt, 2)
		if got := annotSelKeys(r); len(got) != 0 {
			t.Fatalf("cmd-A outside the sidebar selected %v", got)
		}
	}
}

func TestAnnotCardMultiColor(t *testing.T) {
	r, st, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "SEL00001")
	clickAnnotCard(t, tt, ui.Cmd, "SEL00002")
	clickAnnotCard(t, tt, ui.Cmd, "EXT00001")
	rightClickAnnotCard(t, tt, "SEL00002")
	if err := tt.Click("颜色"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click(annotColorMenuLabel(r.annotColors(), "#2ea8e5", "蓝色")); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	colors := storedColors(t, st)
	if colors["SEL00001"] != "#2ea8e5" || colors["SEL00002"] != "#2ea8e5" {
		t.Fatalf("selected colors = %v", colors)
	}
	if colors["EXT00001"] != "#ffd400" {
		t.Fatalf("external annotation changed: %v", colors)
	}
	r.loadAnnotations()
	byKey := map[string]string{}
	for _, a := range r.annots {
		byKey[a.Key] = nreader.ColorHex(a.Color)
	}
	if byKey["SEL00001"] != "#2ea8e5" || byKey["SEL00002"] != "#2ea8e5" || byKey["EXT00001"] != "#ffd400" {
		t.Fatalf("reloaded colors = %v", byKey)
	}
}

func TestAnnotCardMultiDeleteSkipsExternal(t *testing.T) {
	r, st, tt := annotSelReader(t)
	clickAnnotCard(t, tt, 0, "SEL00001")
	tt.Key(ui.Cmd, ui.KeyA)
	wp3bSettle(tt, 2)
	rightClickAnnotCard(t, tt, "SEL00002")
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if !tt.HasText("确定要删除选中的批注吗？") {
		t.Fatalf("no delete confirmation: %v", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if len(r.annots) != 4 {
		t.Fatalf("cancel deleted %d annotations", 4-len(r.annots))
	}
	rightClickAnnotCard(t, tt, "SEL00002")
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Key != "EXT00001" {
		t.Fatalf("annots left = %+v", r.annots)
	}
	if got := annotSelKeys(r); !slices.Equal(got, []string{"EXT00001"}) {
		t.Fatalf("selection after delete = %v", got)
	}
	if !tt.HasText("已删除 3 个批注") {
		t.Fatalf("status missing: %v", tt.Texts())
	}
	r.loadAnnotations()
	if len(r.annots) != 1 || r.annots[0].Key != "EXT00001" {
		t.Fatalf("reloaded annots = %+v", r.annots)
	}
	if colors := storedColors(t, st); len(colors) != 1 || colors["EXT00001"] == "" {
		t.Fatalf("stored = %v", colors)
	}
}
