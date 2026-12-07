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
