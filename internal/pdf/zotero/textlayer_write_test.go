package zotero

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"gotero/internal/pdf"
	"gotero/internal/pdf/geom"
)

func twWrite(t *testing.T, doc *pdf.Document, pages []OCRPage) *pdf.Document {
	t.Helper()
	out, err := WriteTextLayer(context.Background(), doc, pages)
	if err != nil {
		t.Fatal(err)
	}
	d, err := pdf.OpenBytes(out, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func twPages() []OCRPage {
	return []OCRPage{{PageIndex: 0, Words: []OCRWord{
		{Text: "中文", Rect: [4]float64{72, 700, 112, 712}},
		{Text: "Hello", Rect: [4]float64{72, 680, 132, 692}},
	}}}
}

func TestWriteTextLayerFulltext(t *testing.T) {
	d := twWrite(t, openFixture(t, "scanned"), twPages())
	got, err := Fulltext(context.Background(), d, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"中文", "Hello"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("fulltext %q does not contain %q", got.Text, want)
		}
	}
}

func TestWriteTextLayerKeepsAppearance(t *testing.T) {
	doc := openFixture(t, "scanned")
	before := wtRender(t, doc, 0)
	d := twWrite(t, doc, twPages())
	after := wtRender(t, d, 0)
	if before.Bounds() != after.Bounds() {
		t.Fatalf("bounds changed: %v -> %v", before.Bounds(), after.Bounds())
	}
	if !bytes.Equal(before.Pix, after.Pix) {
		t.Fatal("page pixels changed after writing text layer")
	}
}

func TestWriteTextLayerCharPositions(t *testing.T) {
	pages := twPages()
	d := twWrite(t, openFixture(t, "scanned"), pages)
	p, err := d.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := p.Chars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	at := 0
	for _, word := range pages[0].Words {
		for _, r := range word.Text {
			if at >= len(chars) {
				t.Fatalf("missing char %q", string(r))
			}
			c := chars[at]
			if c.C != string(r) {
				t.Fatalf("char %d = %q, want %q", at, c.C, string(r))
			}
			cx := (c.Rect[0] + c.Rect[2]) / 2
			cy := (c.Rect[1] + c.Rect[3]) / 2
			if cx < word.Rect[0]-2 || cx > word.Rect[2]+2 || cy < word.Rect[1]-2 || cy > word.Rect[3]+2 {
				t.Fatalf("char %q center (%v,%v) outside %v", c.C, cx, cy, word.Rect)
			}
			at++
		}
	}
	if at != len(chars) {
		t.Fatalf("got %d chars, want %d", len(chars), at)
	}
}

func twRotated(t *testing.T, doc *pdf.Document, degrees int) *pdf.Document {
	t.Helper()
	out, err := RotatePages(context.Background(), doc, []int{0}, degrees)
	if err != nil {
		t.Fatal(err)
	}
	d, err := pdf.OpenBytes(out, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestWriteTextLayerRotate(t *testing.T) {
	for _, deg := range []int{0, 90, 180, 270} {
		doc := openFixture(t, "scanned")
		if deg != 0 {
			doc = twRotated(t, doc, deg)
		}
		p, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		if p.Rotate != deg {
			t.Fatalf("%d: page rotate %d", deg, p.Rotate)
		}
		pages := twPages()
		pages[0].Rotate = deg
		d := twWrite(t, doc, pages)
		out, err := d.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		tp, err := out.TextPage(context.Background())
		if err != nil {
			t.Fatalf("%d: %v", deg, err)
		}
		if text := strings.Join(strings.Fields(tp.String()), ""); text != "中文Hello" {
			t.Fatalf("%d: text %q", deg, text)
		}
		if len(tp.Words) != len(pages[0].Words) {
			t.Fatalf("%d: %d words", deg, len(tp.Words))
		}
		for i, word := range pages[0].Words {
			if tp.Words[i].Text != word.Text {
				t.Fatalf("%d: word %d is %q, want %q", deg, i, tp.Words[i].Text, word.Text)
			}
			want := p.Transform(0).TransformRect(geom.Rect{X0: word.Rect[0], Y0: word.Rect[1], X1: word.Rect[2], Y1: word.Rect[3]})
			for _, c := range tp.Chars[tp.Words[i].Start:tp.Words[i].End] {
				if c.Ignorable {
					continue
				}
				cx := (c.Bounds.X0 + c.Bounds.X1) / 2
				cy := (c.Bounds.Y0 + c.Bounds.Y1) / 2
				if cx < want.X0-4 || cx > want.X1+4 || cy < want.Y0-4 || cy > want.Y1+4 {
					t.Fatalf("%d: char %q center (%v,%v) outside %v", deg, c.Text, cx, cy, want)
				}
			}
		}
	}
}
