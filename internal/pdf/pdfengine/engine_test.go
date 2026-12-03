package pdfengine

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/pdfapi"
)

func open(t *testing.T, path string) (pdfapi.Document, []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip(err)
	}
	doc, err := Engine{}.Open(context.Background(), bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc, b
}

func reopen(t *testing.T, b []byte) pdfapi.Document {
	t.Helper()
	doc, err := Engine{}.Open(context.Background(), bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

var enPDF = filepath.Join("..", "..", "reader", "testdata", "en.pdf")
var annotsPDF = filepath.Join("..", "zotero", "testdata", "annots.pdf")

func ink(img *image.RGBA) int {
	n := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 128 {
			n++
		}
	}
	return n
}

func TestFileAnnotations(t *testing.T) {
	doc, _ := open(t, annotsPDF)
	anns, err := doc.FileAnnotations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(anns) != 20 {
		t.Fatalf("%d annotations", len(anns))
	}
	var pos struct {
		PageIndex int         `json:"pageIndex"`
		Rects     [][]float64 `json:"rects"`
	}
	if err := json.Unmarshal(anns[0].Position, &pos); err != nil || len(pos.Rects) != 2 {
		t.Fatalf("position %s %v", anns[0].Position, err)
	}
	if anns[0].Text == "" || anns[0].SortIndex != "00000|000088|00101" || anns[0].PageLabel != "i" {
		t.Fatalf("annotation %+v", anns[0])
	}
}

func TestEditor(t *testing.T) {
	ctx := context.Background()
	doc, raw := open(t, enPDF)
	ed := doc.(pdfapi.Editor)
	out, err := ed.WriteFileAnnotations(ctx, []pdfapi.FileAnnotation{{
		ID:           "ABCD2345",
		Type:         "highlight",
		Comment:      "round trip",
		Color:        "#ffd400",
		Position:     json.RawMessage(`{"pageIndex":0,"rects":[[107.5,676.3,505.2,688.1]]}`),
		DateModified: "2024-01-02T03:04:05.000Z",
		Tags:         []string{"t1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, raw) {
		t.Error("annotation export is not an incremental update")
	}
	anns, err := reopen(t, out).FileAnnotations(ctx)
	if err != nil || len(anns) != 1 {
		t.Fatalf("reimport %d %v", len(anns), err)
	}
	a := anns[0]
	if a.ID != "ABCD2345" || a.Comment != "round trip" || a.Color != "#ffd400" || a.DateModified != "2024-01-02T03:04:05.000Z" || len(a.Tags) != 1 || a.Text == "" {
		t.Fatalf("reimported %+v", a)
	}
	out, err = ed.RotatePages(ctx, []int{1}, 90)
	if err != nil {
		t.Fatal(err)
	}
	if sz, _ := reopen(t, out).Size(1); sz.W != 792 || sz.H != 612 {
		t.Fatalf("rotated size %v", sz)
	}
	out, err = ed.DeletePages(ctx, []int{0, 2})
	if err != nil {
		t.Fatal(err)
	}
	if n := reopen(t, out).PageCount(); n != 13 {
		t.Fatalf("pages after delete %d", n)
	}
}
