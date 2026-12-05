package pdfreflow

import (
	"context"
	"os"
	"strings"
	"testing"

	"gotero/internal/flowdoc"
	"gotero/internal/pdf/pdfengine"
)

func openBenchPDF(b *testing.B, path string) (*os.File, *pdfengine.Document) {
	b.Helper()
	f, err := os.Open(path)
	if err != nil {
		b.Skip(err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		b.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		f.Close()
		b.Fatal(err)
	}
	return f, doc.(*pdfengine.Document)
}

func BenchmarkReflowBigPDF_LegacyHTML(b *testing.B) {
	f, doc := openBenchPDF(b, "../reader/testdata/big.pdf")
	defer f.Close()
	defer doc.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.PurgeCache()
		pages, err := Extract(context.Background(), doc)
		if err != nil {
			b.Fatal(err)
		}
		res := Build(pages)
		if _, _, err := flowdoc.ParseHTMLRoot(strings.NewReader(res.HTML()), flowdoc.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReflowBigPDF_Direct(b *testing.B) {
	f, doc := openBenchPDF(b, "../reader/testdata/big.pdf")
	defer f.Close()
	defer doc.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.PurgeCache()
		pages, err := Extract(context.Background(), doc)
		if err != nil {
			b.Fatal(err)
		}
		res := Build(pages)
		if fd := res.FlowDoc(); fd == nil || len(fd.Blocks) == 0 {
			b.Fatal("empty flowdoc")
		}
	}
}

func BenchmarkReflowBigPDF_FirstWindow(b *testing.B) {
	f, doc := openBenchPDF(b, "../reader/testdata/big.pdf")
	defer f.Close()
	defer doc.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.PurgeCache()
		pages, err := ExtractRange(context.Background(), doc, 0, 16)
		if err != nil {
			b.Fatal(err)
		}
		res := BuildRange(pages, 0, doc.PageCount())
		if fd := res.FlowDoc(); fd == nil || len(fd.Blocks) == 0 {
			b.Fatal("empty flowdoc")
		}
	}
}

func BenchmarkReflowEnPDF_Direct(b *testing.B) {
	f, doc := openBenchPDF(b, "../reader/testdata/en.pdf")
	defer f.Close()
	defer doc.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc.PurgeCache()
		pages, err := Extract(context.Background(), doc)
		if err != nil {
			b.Fatal(err)
		}
		res := Build(pages)
		if fd := res.FlowDoc(); fd == nil || len(fd.Blocks) == 0 {
			b.Fatal("empty flowdoc")
		}
	}
}
