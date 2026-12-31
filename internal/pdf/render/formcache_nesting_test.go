package render

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

func heavyMarks(tail string) string {
	var b strings.Builder
	for i := range 1500 {
		fmt.Fprintf(&b, "q 1 0 0 1 %d.%03d %d.%03d cm 0 0 m 3 0 l 3 3 l 0 3 l h f Q\n", i%190, (i*37)%1000, (i*7)%190, (i*91)%1000)
	}
	b.WriteString(tail)
	return b.String()
}

func openFormObjects(t *testing.T, bodies map[int]string, form uint32) (*cos.Doc, *cos.Stream) {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.7\n")
	offs := make([]int, len(bodies)+1)
	for id := 1; id <= len(bodies); id++ {
		offs[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, bodies[id])
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offs))
	for _, off := range offs[1:] {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs), xref)
	doc, err := cos.Open(bytes.NewReader(buf.Bytes()), int64(buf.Len()), cos.Options{})
	if err != nil {
		t.Fatal(err)
	}
	stream, ok := doc.Resolve(cos.Ref{Num: form}).(*cos.Stream)
	if !ok {
		t.Fatal("missing form stream")
	}
	return doc, stream
}

func streamObject(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

func drawFormOnWhite(doc *cos.Doc, form *cos.Stream, size int, scale float64, opt Options) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	c := NewCanvas(dst, dst.Rect)
	defer c.Release()
	c.Fill(dst.Rect, [4]uint8{255, 255, 255, 255})
	r := New(doc, c, geom.Scale(scale, scale), opt)
	r.ctx = context.Background()
	r.DrawForm(form, geom.Identity, nil)
	return dst
}

func TestFormInsideAPatternOfACachedFormStaysOnOneGoroutine(t *testing.T) {
	const formDict = "/Type /XObject /Subtype /Form /BBox [0 0 300 300]"
	doc, form := openFormObjects(t, map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [] /Count 0 >>",
		3: "<< /Type /OCG /Name (Layer) >>",
		4: streamObject(formDict+" /Resources << /Pattern << /P1 5 0 R >> >>", heavyMarks("/Pattern cs /P1 scn 0 0 300 300 re f\n")),
		5: streamObject("/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 300 300] /XStep 300 /YStep 300 /Resources << /XObject << /N 6 0 R >> >>", "/N Do"),
		6: streamObject(formDict+" /Resources << /Properties << /O 3 0 R >> >>", heavyMarks("/OC /O BDC 1 0 0 rg 0 0 300 300 re f EMC\n")),
	}, 4)
	defer doc.Close()
	var running, overlapped atomic.Int32
	dst := drawFormOnWhite(doc, form, 256, 6.8, Options{
		Cache: NewCache(0),
		Visible: func(cos.Object) bool {
			if running.Add(1) > 1 {
				overlapped.Add(1)
			}
			time.Sleep(20 * time.Millisecond)
			running.Add(-1)
			return true
		},
	})
	if got := dst.RGBAAt(128, 128); got.R < 250 || got.G > 5 || got.B > 5 {
		t.Fatalf("pattern pixel = %+v, want red", got)
	}
	if overlapped.Load() != 0 {
		t.Fatal("one form render asked for layer visibility from several goroutines at once")
	}
}

func TestClosedCacheStillDrawsFormsAndKeepsNothing(t *testing.T) {
	doc, form := openFormObjects(t, map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [] /Count 0 >>",
		3: streamObject("/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Resources << >>", heavyMarks("1 0 0 rg 0 0 200 200 re f\n")),
	}, 3)
	defer doc.Close()
	cache := NewCache(0)
	cache.Close()
	dst := drawFormOnWhite(doc, form, 200, 1, Options{Cache: cache})
	if got := dst.RGBAAt(100, 100); got.R < 250 || got.G > 5 || got.B > 5 {
		t.Fatalf("form pixel = %+v, want red", got)
	}
	if entries, size := cache.FormStats(); entries != 0 || size != 0 {
		t.Fatalf("closed cache kept %d forms, %d bytes", entries, size)
	}
}

func TestFormThatCannotBeCachedIsTriedOnlyOnce(t *testing.T) {
	doc, form := openFormObjects(t, map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [] /Count 0 >>",
		3: "<< /Type /OCG /Name (Layer) >>",
		4: streamObject("/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Resources << /Properties << /O 3 0 R >> >>",
			"/OC /O BDC 0 0 5 5 re f EMC\n"+heavyMarks("q 9 0 0 9 1 1 cm BI /W 2 /H 2 /BPC 8 /CS /G ID abcd EI Q\n")),
	}, 4)
	defer doc.Close()
	var runs atomic.Int32
	opt := Options{
		Cache:   NewCache(0),
		Theme:   &Theme{Background: [3]uint8{30, 30, 30}, Foreground: [3]uint8{220, 220, 220}},
		Visible: func(cos.Object) bool { runs.Add(1); return true },
	}
	first := drawFormOnWhite(doc, form, 200, 1, opt)
	runs.Store(0)
	second := drawFormOnWhite(doc, form, 200, 1, opt)
	if got := runs.Load(); got != 1 {
		t.Fatalf("redrawing an uncacheable form ran its content %d times, want 1", got)
	}
	if !bytes.Equal(first.Pix, second.Pix) {
		t.Fatal("redrawing an uncacheable form changed the picture")
	}
	opt.Theme = nil
	drawFormOnWhite(doc, form, 200, 1, opt)
	if entries, _ := opt.Cache.FormStats(); entries != 1 {
		t.Fatalf("the same form without a theme left %d cached entries, want 1", entries)
	}
}
