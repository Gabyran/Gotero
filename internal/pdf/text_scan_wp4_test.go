package pdf

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"weak"

	"gotero/internal/pdf/text"
)

type wp4RangeReaderAt struct {
	data []byte
	lo   int64
	hi   int64
	hits atomic.Int64
}

type wp4DualSpy struct {
	data []byte
	a, b *wp4RangeReaderAt
}

func (d *wp4DualSpy) ReadAt(p []byte, off int64) (int, error) {
	if off == d.a.lo && int64(len(p)) == d.a.hi-d.a.lo {
		d.a.hits.Add(1)
	}
	if off == d.b.lo && int64(len(p)) == d.b.hi-d.b.lo {
		d.b.hits.Add(1)
	}
	return bytes.NewReader(d.data).ReadAt(p, off)
}

type wp4MultiPageFixture struct {
	pdf        []byte
	emptyStart int64
	emptyEnd   int64
	textStart  int64
	textEnd    int64
}

func wp4BuildFormCachePDF(t testing.TB) wp4MultiPageFixture {
	t.Helper()
	var emptyForm bytes.Buffer
	for i := range 500 {
		fmt.Fprintf(&emptyForm, "q 1 0 0 1 %d 0 cm 0 0 m 1 2 3 4 5 6 c f Q\n", i)
	}
	var textForm bytes.Buffer
	for i := range 500 {
		fmt.Fprintf(&textForm, "q 1 0 0 1 %d 0 cm 0 0 m 1 2 3 4 5 6 c f Q\n", i)
	}
	textForm.WriteString("BT /F1 12 Tf 10 20 Td (FormText42) Tj ET\n")

	p0 := "/FmEmpty Do\n/FmText Do\nBT /F1 12 Tf 10 50 Td (PageZero) Tj ET\n"
	p1 := "/FmEmpty Do\nBT /F1 12 Tf 10 50 Td (PageOne) Tj ET\n"

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, 10)
	writeObj := func(id int, body string) {
		offs[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>")
	res := "<< /Font << /F1 5 0 R >> /XObject << /FmEmpty 8 0 R /FmText 9 0 R >> >>"
	writeObj(3, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources %s /Contents 6 0 R >>", res))
	writeObj(4, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources %s /Contents 7 0 R >>", res))
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(6, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(p0), p0))
	writeObj(7, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(p1), p1))

	offs[8] = buf.Len()
	fmt.Fprintf(&buf, "8 0 obj\n<< /Type /XObject /Subtype /Form /BBox [0 0 500 500] /Length %d >>\nstream\n", emptyForm.Len())
	emptyStart := int64(buf.Len())
	buf.Write(emptyForm.Bytes())
	emptyEnd := int64(buf.Len())
	buf.WriteString("\nendstream\nendobj\n")

	offs[9] = buf.Len()
	fmt.Fprintf(&buf, "9 0 obj\n<< /Type /XObject /Subtype /Form /BBox [0 0 500 500] /Resources << /Font << /F1 5 0 R >> >> /Length %d >>\nstream\n", textForm.Len())
	textStart := int64(buf.Len())
	buf.Write(textForm.Bytes())
	textEnd := int64(buf.Len())
	buf.WriteString("\nendstream\nendobj\n")

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 10\n0000000000 65535 f \n")
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 10 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return wp4MultiPageFixture{
		pdf:        buf.Bytes(),
		emptyStart: emptyStart,
		emptyEnd:   emptyEnd,
		textStart:  textStart,
		textEnd:    textEnd,
	}
}

func wp4JoinCharSlice(chars []text.Char) string {
	var b strings.Builder
	for _, c := range chars {
		b.WriteString(c.C)
	}
	return b.String()
}

func TestWP4NoTextFormCacheAndPurge(t *testing.T) {
	fx := wp4BuildFormCachePDF(t)
	emptySpy := &wp4RangeReaderAt{data: fx.pdf, lo: fx.emptyStart, hi: fx.emptyEnd}
	textSpy := &wp4RangeReaderAt{data: fx.pdf, lo: fx.textStart, hi: fx.textEnd}
	combined := &wp4DualSpy{data: fx.pdf, a: emptySpy, b: textSpy}

	doc, err := Open(combined, int64(len(fx.pdf)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	p1, err := doc.Page(1)
	if err != nil {
		t.Fatal(err)
	}

	raw0First, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got0 := wp4JoinCharSlice(raw0First)
	if !strings.Contains(got0, "FormText42") || !strings.Contains(got0, "PageZero") {
		t.Fatalf("unexpected page 0 text: %q", got0)
	}
	if emptySpy.hits.Load() != 1 {
		t.Fatalf("expected /FmEmpty read once on page 0, got %d", emptySpy.hits.Load())
	}
	if textSpy.hits.Load() != 1 {
		t.Fatalf("expected /FmText read once on page 0, got %d", textSpy.hits.Load())
	}

	raw1First, err := p1.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got1 := wp4JoinCharSlice(raw1First)
	if !strings.Contains(got1, "PageOne") {
		t.Fatalf("unexpected page 1 text: %q", got1)
	}
	if emptySpy.hits.Load() != 1 {
		t.Fatalf("expected /FmEmpty skipped via no-text cache on page 1, reads=%d", emptySpy.hits.Load())
	}

	raw0Copy, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(raw0First, raw0Copy) {
		t.Fatalf("repeated RawChars mismatch")
	}
	if textSpy.hits.Load() != 1 {
		t.Fatalf("expected repeated page 0 RawChars to avoid re-reading /FmText, reads=%d", textSpy.hits.Load())
	}
	raw0Copy[0].C = "MUTATED"
	raw0Third, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(raw0First, raw0Third) {
		t.Fatalf("caller mutation corrupted cached RawChars")
	}

	doc.PurgeCache()

	if _, err := p1.RawChars(context.Background()); err != nil {
		t.Fatal(err)
	}
	if emptySpy.hits.Load() != 2 {
		t.Fatalf("expected PurgeCache to clear no-text form cache so /FmEmpty re-reads, reads=%d", emptySpy.hits.Load())
	}
	raw0AfterPurge, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(raw0First, raw0AfterPurge) {
		t.Fatalf("post-PurgeCache RawChars mismatch")
	}
	if textSpy.hits.Load() != 2 {
		t.Fatalf("expected PurgeCache to clear page text cache so /FmText re-reads, reads=%d", textSpy.hits.Load())
	}
}

func TestWP4CanceledFormDoesNotPoisonNoTextCache(t *testing.T) {
	fx := wp4BuildFormCachePDF(t)
	doc, err := OpenBytes(fx.pdf, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &cancelAfter{Context: context.Background(), left: 1}
	_, err = p0.RawChars(ctx)
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	raw, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := wp4JoinCharSlice(raw)
	if !strings.Contains(got, "FormText42") || !strings.Contains(got, "PageZero") {
		t.Fatalf("canceled run poisoned cache, got %q", got)
	}
}

func TestWP4DocumentNoTextCacheReleasesWithDoc(t *testing.T) {
	fx := wp4BuildFormCachePDF(t)
	wp := func() weak.Pointer[Document] {
		doc, err := OpenBytes(fx.pdf, Options{})
		if err != nil {
			t.Fatal(err)
		}
		p0, _ := doc.Page(0)
		if _, err := p0.RawChars(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := doc.Close(); err != nil {
			t.Fatal(err)
		}
		return weak.Make(doc)
	}()
	for range 10 {
		runtime.GC()
		if wp.Value() == nil {
			return
		}
	}
	t.Fatalf("Document was retained after Close and GC")
}

func BenchmarkWP4VectorSampleText(b *testing.B) {
	path := os.Getenv("GOTERO_VECTOR_SAMPLE")
	if path == "" {
		b.Skip("set GOTERO_VECTOR_SAMPLE")
	}
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p01", 0},
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name+"_RawChars_first", func(b *testing.B) {
			doc, err := OpenFile(path, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			pg, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				doc.PurgeCache()
				b.StartTimer()
				if _, err := pg.RawChars(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"_RawChars_repeat", func(b *testing.B) {
			doc, err := OpenFile(path, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			pg, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := pg.RawChars(context.Background()); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				if _, err := pg.RawChars(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"_Chars_first", func(b *testing.B) {
			doc, err := OpenFile(path, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			pg, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				b.StopTimer()
				doc.PurgeCache()
				b.StartTimer()
				if _, err := pg.Chars(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(tc.name+"_Chars_repeat", func(b *testing.B) {
			doc, err := OpenFile(path, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			pg, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := pg.Chars(context.Background()); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for range b.N {
				if _, err := pg.Chars(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
