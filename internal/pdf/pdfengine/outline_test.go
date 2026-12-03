package pdfengine

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"gotero/internal/pdfapi"
)

var _ pdfapi.OutlineEditor = (*Document)(nil)

func outlineEditor(t *testing.T, path string) pdfapi.OutlineEditor {
	t.Helper()
	doc, _ := open(t, path)
	return doc.(pdfapi.OutlineEditor)
}

func TestWriteOutlineRoundTrip(t *testing.T) {
	ctx := context.Background()
	ed := outlineEditor(t, enPDF)
	in := []pdfapi.OutlineItem{
		{Title: "第一章 引言", Page: 0, Depth: 0},
		{Title: "1.1 背景", Page: 1, Depth: 1},
		{Title: "1.1.1 细节", Page: 2, Depth: 2},
		{Title: "第二章 Method", Page: 3, Depth: 0},
		{Title: "2.1 Results", Page: 4, Depth: 1},
	}
	out, err := ed.WriteOutline(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopen(t, out).Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("outline = %+v, want %+v", got, in)
	}
}

func TestWriteOutlineDepthClamp(t *testing.T) {
	ctx := context.Background()
	ed := outlineEditor(t, enPDF)
	in := []pdfapi.OutlineItem{
		{Title: "A", Page: 0, Depth: 0},
		{Title: "B", Page: 1, Depth: 5},
		{Title: "C", Page: 2, Depth: 9},
		{Title: "D", Page: 3, Depth: -3},
	}
	want := []pdfapi.OutlineItem{
		{Title: "A", Page: 0, Depth: 0},
		{Title: "B", Page: 1, Depth: 1},
		{Title: "C", Page: 2, Depth: 2},
		{Title: "D", Page: 3, Depth: 0},
	}
	out, err := ed.WriteOutline(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopen(t, out).Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("outline = %+v, want %+v", got, want)
	}
}

func TestWriteOutlineSkipEmptyTitle(t *testing.T) {
	ctx := context.Background()
	ed := outlineEditor(t, enPDF)
	in := []pdfapi.OutlineItem{
		{Title: "  A  ", Page: 0, Depth: 0},
		{Title: "   ", Page: 1, Depth: 1},
		{Title: "", Page: 2, Depth: 1},
		{Title: "B", Page: 3, Depth: 0},
	}
	want := []pdfapi.OutlineItem{
		{Title: "A", Page: 0, Depth: 0},
		{Title: "B", Page: 3, Depth: 0},
	}
	out, err := ed.WriteOutline(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopen(t, out).Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("outline = %+v, want %+v", got, want)
	}
}

func TestWriteOutlinePageRange(t *testing.T) {
	ctx := context.Background()
	doc, _ := open(t, enPDF)
	ed := doc.(pdfapi.OutlineEditor)
	_, err := ed.WriteOutline(ctx, []pdfapi.OutlineItem{{Title: "A", Page: doc.PageCount(), Depth: 0}})
	if err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("err = %v", err)
	}
	out, err := ed.WriteOutline(ctx, []pdfapi.OutlineItem{{Title: "A", Page: -1, Depth: 0}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := editableOutlineOf(t, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Page != -1 || items[0].URL != "" || items[0].Title != "A" {
		t.Fatalf("items = %+v", items)
	}
}

func editableOutlineOf(t *testing.T, data []byte) ([]pdfapi.OutlineItem, error) {
	t.Helper()
	doc := reopen(t, data)
	ed, ok := doc.(interface {
		EditableOutline(context.Context) ([]pdfapi.OutlineItem, error)
	})
	if !ok {
		t.Fatal("engine document has no EditableOutline")
	}
	return ed.EditableOutline(context.Background())
}

func TestEditableOutlineRoundTrip(t *testing.T) {
	ctx := context.Background()
	doc, _ := open(t, enPDF)
	ed := doc.(pdfapi.OutlineEditor)
	size, err := doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	rect := [4]float64{60, float64(size.H) - 80, 60, float64(size.H) - 80}
	in := []pdfapi.OutlineItem{
		{Title: "Uno", Page: 0, Depth: 0, Rect: rect},
		{Title: "Sitio", Page: -1, Depth: 1, URL: "https://www.zotero.org"},
		{Title: "Sin destino", Page: -1, Depth: 1},
		{Title: "Dos", Page: 2, Depth: 0, Rect: [4]float64{20, 300, 20, 300}},
	}
	out, err := ed.WriteOutline(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := editableOutlineOf(t, out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("editable outline = %+v, want %+v", got, in)
	}
	flat, err := reopen(t, out).Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []pdfapi.OutlineItem{
		{Title: "Uno", Page: 0, Depth: 0},
		{Title: "Dos", Page: 2, Depth: 0},
	}
	if !reflect.DeepEqual(flat, want) {
		t.Fatalf("flattened outline = %+v, want %+v", flat, want)
	}
}

func TestEditableOutlineEmpty(t *testing.T) {
	ctx := context.Background()
	doc, _ := open(t, enPDF)
	ed := doc.(pdfapi.OutlineEditor)
	out, err := ed.WriteOutline(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := editableOutlineOf(t, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("items = %+v", items)
	}
}

func TestEditableOutlineKeepsWholeTree(t *testing.T) {
	ctx := context.Background()
	doc, _ := open(t, enPDF)
	ed, ok := doc.(interface {
		EditableOutline(context.Context) ([]pdfapi.OutlineItem, error)
	})
	if !ok {
		t.Fatal("engine document has no EditableOutline")
	}
	items, err := ed.EditableOutline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	flat, err := doc.Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || len(items) < len(flat) {
		t.Fatalf("editable %d, flat %d", len(items), len(flat))
	}
	for _, it := range items {
		if it.Page < 0 && it.URL == "" {
			t.Fatalf("item without page or url: %+v", it)
		}
		if it.Page >= 0 && it.Rect == [4]float64{} {
			t.Fatalf("page item without a rect: %+v", it)
		}
	}
}

func TestWriteOutlineEmpty(t *testing.T) {
	ctx := context.Background()
	ed := outlineEditor(t, enPDF)
	out, err := ed.WriteOutline(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopen(t, out).Outline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("outline = %+v", got)
	}
}

func TestOutlineFromTOC(t *testing.T) {
	ctx := context.Background()
	ed := outlineEditor(t, enPDF)
	lines := []string{
		"第一章 引言 .......... 1",
		"1.1 背景 .......... 2",
		"第二章 Method .......... 3",
	}
	offset := 3
	items, got, err := ed.OutlineFromTOC(ctx, lines, &offset)
	if err != nil {
		t.Fatal(err)
	}
	if got != offset {
		t.Fatalf("offset = %d, want %d", got, offset)
	}
	want := []pdfapi.OutlineItem{
		{Title: "第一章 引言", Page: 3, Depth: 0},
		{Title: "1.1 背景", Page: 4, Depth: 1},
		{Title: "第二章 Method", Page: 5, Depth: 0},
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("items = %+v, want %+v", items, want)
	}
}
