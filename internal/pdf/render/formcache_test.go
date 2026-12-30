package render

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"image"
	"strings"
	"sync/atomic"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type wp3RenderReaderAt struct {
	r     *bytes.Reader
	start int64
	end   int64
	reads atomic.Int64
}

func (c *wp3RenderReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if c.end > c.start && off == c.start && int64(len(p)) == c.end-c.start {
		c.reads.Add(1)
	}
	return c.r.ReadAt(p, off)
}

func wp3BuildOCGFormDoc(t *testing.T) (*cos.Doc, *cos.Stream, cos.Ref, *wp3RenderReaderAt) {
	t.Helper()
	var body strings.Builder
	body.WriteString("0.1 0.2 0.9 rg 0 0 200 200 re f\n")
	body.WriteString("/OC /L1 BDC\n")
	body.WriteString("0.9 0.1 0.1 rg 40 40 120 120 re f\n")
	body.WriteString("EMC\n")
	for i := 0; i < 2500; i++ {
		x := float64(5 + (i%45)*4)
		y := float64(5 + ((i/45)%45)*4)
		fmt.Fprintf(&body, "q 0.2 0.7 0.2 rg %.1f %.1f 2 2 re f Q\n", x, y)
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write([]byte(body.String()))
	_ = zw.Close()
	formData := zbuf.Bytes()

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, 5)
	offs[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	offs[2] = buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n")
	offs[3] = buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /OCG /Name (Layer1) >>\nendobj\n")
	offs[4] = buf.Len()
	fmt.Fprintf(&buf, "4 0 obj\n<< /Type /XObject /Subtype /Form /BBox [0 0 200 200] /Resources << /Properties << /L1 3 0 R >> >> /Filter /FlateDecode /Length %d >>\nstream\n", len(formData))
	start := int64(buf.Len())
	buf.Write(formData)
	end := int64(buf.Len())
	buf.WriteString("\nendstream\nendobj\n")

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 5\n0000000000 65535 f \n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)

	raw := buf.Bytes()
	cr := &wp3RenderReaderAt{r: bytes.NewReader(raw), start: start, end: end}
	doc, err := cos.Open(cr, int64(len(raw)), cos.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s, ok := doc.Resolve(cos.Ref{Num: 4, Gen: 0}).(*cos.Stream)
	if !ok {
		t.Fatal("missing form stream")
	}
	cr.reads.Store(0)
	return doc, s, cos.Ref{Num: 3, Gen: 0}, cr
}

func TestWP3OCGVisibilityKeyDistinguishesCustomVisible(t *testing.T) {
	doc, form, ocRef, cr := wp3BuildOCGFormDoc(t)
	defer doc.Close()

	cache := NewCache(0)
	renderWith := func(layerOn bool) *image.RGBA {
		dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
		c := NewCanvas(dst, dst.Rect)
		defer c.Release()
		c.Fill(dst.Rect, [4]uint8{255, 255, 255, 255})
		r := New(doc, c, geom.Identity, Options{
			Cache: cache,
			Visible: func(oc cos.Object) bool {
				if ref, ok := oc.(cos.Ref); ok && ref == ocRef {
					return layerOn
				}
				return true
			},
		})
		r.ctx = context.Background()
		r.DrawForm(form, geom.Identity, nil)
		return dst
	}

	on1 := renderWith(true)
	if on1.RGBAAt(100, 100).R < 200 {
		t.Fatalf("expected red layer when OCG visible, got %+v", on1.RGBAAt(100, 100))
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("first OCG=true reads=%d, want 1", got)
	}

	on2 := renderWith(true)
	if !bytes.Equal(on1.Pix, on2.Pix) {
		t.Fatal("second OCG=true render differed from first")
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("cached OCG=true reads=%d, want 1", got)
	}

	off1 := renderWith(false)
	if off1.RGBAAt(100, 100).B < 200 || off1.RGBAAt(100, 100).R > 80 {
		t.Fatalf("expected blue background when OCG hidden, got %+v", off1.RGBAAt(100, 100))
	}
	if got := cr.reads.Load(); got != 2 {
		t.Fatalf("first OCG=false reads=%d, want 2", got)
	}

	off2 := renderWith(false)
	if !bytes.Equal(off1.Pix, off2.Pix) {
		t.Fatal("second OCG=false render differed from first")
	}
	if got := cr.reads.Load(); got != 2 {
		t.Fatalf("cached OCG=false reads=%d, want 2", got)
	}

	on3 := renderWith(true)
	if !bytes.Equal(on1.Pix, on3.Pix) {
		t.Fatal("third OCG=true render differed from first")
	}
	if got := cr.reads.Load(); got != 2 {
		t.Fatalf("re-cached OCG=true reads=%d, want 2", got)
	}
}
