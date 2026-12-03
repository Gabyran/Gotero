//go:build darwin

package ocr

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

func renderPage(t *testing.T, name string) *image.RGBA {
	t.Helper()
	if !Available() {
		t.Fatal("Vision is not available")
	}
	path := filepath.Join("..", "reader", "testdata", name)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	img, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestRecognizeChinese(t *testing.T) {
	img := renderPage(t, "zh.pdf")
	lines, err := Recognize(context.Background(), img, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("no text recognized")
	}
	var found *Line
	for i := range lines {
		if strings.Contains(lines[i].Text, "先秦典籍") {
			found = &lines[i]
			break
		}
	}
	if found == nil {
		for _, l := range lines {
			t.Logf("line %q %v", l.Text, l.Bounds)
		}
		t.Fatal("first page does not contain 先秦典籍")
	}
	if found.Bounds.Max.Y > img.Rect.Dy()/2 {
		t.Fatalf("line %q at %v is not in the top half of a %dx%d page", found.Text, found.Bounds, img.Rect.Dx(), img.Rect.Dy())
	}
}

func TestRecognizeEnglish(t *testing.T) {
	img := renderPage(t, "en.pdf")
	lines, err := Recognize(context.Background(), img, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("no text recognized")
	}
	var found *Line
	for i := range lines {
		if strings.Contains(lines[i].Text, "Attention Is All You Need") {
			found = &lines[i]
			break
		}
	}
	if found == nil {
		for _, l := range lines {
			t.Logf("line %q %v", l.Text, l.Bounds)
		}
		t.Fatal("first page does not contain Attention Is All You Need")
	}
	const tolerance = 3
	for _, l := range lines {
		for _, w := range l.Words {
			b := w.Bounds
			if b.Min.X < l.Bounds.Min.X-tolerance || b.Min.Y < l.Bounds.Min.Y-tolerance ||
				b.Max.X > l.Bounds.Max.X+tolerance || b.Max.Y > l.Bounds.Max.Y+tolerance {
				t.Fatalf("word %q at %v is outside line %q at %v", w.Text, b, l.Text, l.Bounds)
			}
		}
	}
}
