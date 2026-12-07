package app

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func pdfDocWithText(t *testing.T, pageW, pageH int, content string) pdfapi.Document {
	t.Helper()
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>", pageW, pageH))
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func TestReaderMultiColumnPDFDragSelection(t *testing.T) {
	needsAnnotCore(t)
	leftLines := []string{
		"argued that evaluative audience",
		"root of the human concern for",
		"reputation management and social",
		"a variety of cues indicating an",
		"such as images of eyes or a",
	}
	rightLines := []string{
		"children through movement tracking",
		"system in Hattori et al 2020 study",
		"adults use eye gaze to detect cues",
		"the hypothesis that children adapt",
		"their behavior under observation",
	}

	cases := []struct {
		name  string
		build func() string
	}{
		{
			name: "interleaved_slightly_offset_baselines",
			build: func() string {
				var b strings.Builder
				b.WriteString("BT /F1 10 Tf\n")
				for i := range leftLines {
					yL := 700.0 - float64(i)*14.0
					yR := yL - 0.3 // slight baseline difference causes separate lines in pdf/text
					fmt.Fprintf(&b, "1 0 0 1 50 %.1f Tm (%s) Tj\n", yL, leftLines[i])
					fmt.Fprintf(&b, "1 0 0 1 320 %.1f Tm (%s) Tj\n", yR, rightLines[i])
				}
				b.WriteString("ET\n")
				return b.String()
			},
		},
		{
			name: "interleaved_same_baseline_glued",
			build: func() string {
				var b strings.Builder
				b.WriteString("BT /F1 10 Tf\n")
				for i := range leftLines {
					y := 700.0 - float64(i)*14.0
					fmt.Fprintf(&b, "1 0 0 1 50 %.1f Tm (%s) Tj\n", y, leftLines[i])
					fmt.Fprintf(&b, "1 0 0 1 320 %.1f Tm (%s) Tj\n", y, rightLines[i])
				}
				b.WriteString("ET\n")
				return b.String()
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := pdfDocWithText(t, 612, 792, tc.build())
			st := reader.NewMemoryAnnotations()
			r := newNativeReader(doc, nativeOptions{
				Key:         "TWOCOL01",
				Title:       tc.name + ".pdf",
				Store:       st,
				HideSidebar: true,
			})
			defer r.close()
			tt := newV1Tester(t, r.view, 900, 900)
			for i := 0; i < 6; i++ {
				tt.Frame()
			}

			box := r.layout.Pages[0]
			toScreen := func(px, py float32) (float32, float32) {
				dx, dy := r.layout.DisplayPoint(box, px, py)
				return r.canvasX + box.X - r.scrollX + dx, r.canvasY + box.Y - r.scroll + dy
			}

			// Drag down the left column from line 0 to line 4.
			// PDF y=700..644 maps to top-down page y=92..148.
			sx0, sy0 := toScreen(54, 88)
			sx1, sy1 := toScreen(220, 146)
			tt.Press(ui.Point{X: sx0, Y: sy0}, 0)
			tt.Frame()
			for _, f := range []float32{0.25, 0.5, 0.75, 1.0} {
				tt.MoveTo(ui.Point{X: sx0 + (sx1-sx0)*f, Y: sy0 + (sy1-sy0)*f})
			}
			tt.Frame()
			tt.Release(ui.Point{X: sx1, Y: sy1})
			tt.Frame()

			if r.sel.Empty() {
				t.Fatalf("drag did not select text")
			}
			if strings.Contains(r.sel.Text, "children") || strings.Contains(r.sel.Text, "Hattori") || strings.Contains(r.sel.Text, "observation") {
				t.Fatalf("left-column drag leaked right-column text:\n%s", r.sel.Text)
			}
			if !strings.Contains(r.sel.Text, "evaluative audience") || !strings.Contains(r.sel.Text, "images of eyes") {
				t.Fatalf("left-column drag missed expected left-column text:\n%s", r.sel.Text)
			}
			for _, rc := range r.sel.Rects[0] {
				if rc.X1 > 300 {
					t.Fatalf("selection rect crossed gutter into right column: %+v", rc)
				}
			}

			// Save highlight and verify saved rects stay strictly in left column.
			r.pen = "#ffd400"
			if !r.addAnnotationComment(nreader.TypeHighlight, "") {
				t.Fatalf("addAnnotationComment failed: %s", r.status)
			}
			if len(r.annots) != 1 {
				t.Fatalf("saved %d annotations, want 1", len(r.annots))
			}
			for _, rc := range r.annots[0].Rects {
				if rc.X1 > 300 {
					t.Fatalf("saved highlight rect crossed into right column: %+v", rc)
				}
			}
		})
	}
}
