package app

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func pageLabelFixture(t *testing.T) (*nativeReader, *store.Store, *ui.Tester, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gotero.db")
	st := rdFixtureStore(t, path, 1)
	t.Cleanup(func() { st.Close() })
	r := rdDemoReaderFor(t, st, "ATT00001", 4, st)
	t.Cleanup(r.close)
	for i := 0; i < 4; i++ {
		rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
		a := nreader.Annotation{
			Key:          fmt.Sprintf("PLBL%04d", i+1),
			Type:         nreader.TypeHighlight,
			Text:         "texto de prueba",
			Color:        "#ffd400",
			Page:         i,
			PageLabel:    fmt.Sprint(i + 1),
			Rects:        rects,
			DateAdded:    "2000-01-01T00:00:00Z",
			DateModified: "2000-01-01T00:00:00Z",
		}
		a.SortIndex = nreader.SortIndex(i, 0, rects)
		if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	r.loadAnnotations()
	r.sideOpen, r.sideTab = true, 2
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 6)
	return r, st, tt, path
}

func openPageLabelPopup(t *testing.T, tt *ui.Tester, card string) {
	t.Helper()
	if err := tt.RightClick(card); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("编辑页码…") {
		t.Fatalf("menu item missing: %v", tt.Texts())
	}
	if err := tt.Click("编辑页码…"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.HasText("编辑页码") {
		t.Fatalf("popup missing: %v", tt.Texts())
	}
}

func readerLabels(r *nativeReader) map[string]string {
	out := map[string]string{}
	for _, a := range r.annots {
		out[a.Key] = a.PageLabel
	}
	return out
}

func storedLabels(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, a := range list {
		out[a.Key] = a.Data.AnnotationPageLabel
	}
	return out
}

func wantLabels(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()
	for key, label := range want {
		if got[key] != label {
			t.Fatalf("%s label = %q, want %q (all: %v)", key, got[key], label, got)
		}
	}
}

func annotSynced(t *testing.T, st *store.Store, key string) int {
	t.Helper()
	r, err := st.Query(`SELECT synced FROM items WHERE key=?`, key)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("item %s missing", key)
	}
	return int(r.Int("synced"))
}

func TestAnnotPageLabelSingle(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt, path := pageLabelFixture(t)
	openPageLabelPopup(t, tt, "批注 PLBL0002")
	if r.pageLabelEdit.scope != pageLabelFrom {
		t.Fatalf("default scope = %q", r.pageLabelEdit.scope)
	}
	r.pageLabelEdit.label = "12"
	if err := tt.Click("此批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("更新"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	want := map[string]string{"PLBL0001": "1", "PLBL0002": "12", "PLBL0003": "3", "PLBL0004": "4"}
	wantLabels(t, readerLabels(r), want)
	wantLabels(t, storedLabels(t, st), want)
	if !tt.HasText("第 12 页") {
		t.Fatalf("card not refreshed: %v", tt.Texts())
	}
	r.loadAnnotations()
	wantLabels(t, readerLabels(r), want)
	st.Close()
	again, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	wantLabels(t, storedLabels(t, again), want)
}

func TestAnnotPageLabelFromPage(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt, _ := pageLabelFixture(t)
	openPageLabelPopup(t, tt, "批注 PLBL0002")
	r.pageLabelEdit.label = "20"
	if err := tt.Click("该页面和之后的页面。"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("更新"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	want := map[string]string{"PLBL0001": "1", "PLBL0002": "20", "PLBL0003": "21", "PLBL0004": "22"}
	wantLabels(t, readerLabels(r), want)
	wantLabels(t, storedLabels(t, st), want)
	r.loadAnnotations()
	wantLabels(t, readerLabels(r), want)
}

func TestAnnotPageLabelNonNumeric(t *testing.T) {
	needsAnnotCore(t)
	r, st, tt, _ := pageLabelFixture(t)
	openPageLabelPopup(t, tt, "批注 PLBL0002")
	r.pageLabelEdit.label = "iv"
	r.changed()
	settle(tt, 3)
	if r.pageLabelEdit.scope != pageLabelSingle {
		t.Fatalf("non-numeric scope = %q", r.pageLabelEdit.scope)
	}
	if err := tt.Click("更新"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	want := map[string]string{"PLBL0001": "1", "PLBL0002": "iv", "PLBL0003": "3", "PLBL0004": "4"}
	wantLabels(t, readerLabels(r), want)
	wantLabels(t, storedLabels(t, st), want)
	r.loadAnnotations()
	wantLabels(t, readerLabels(r), want)
}
