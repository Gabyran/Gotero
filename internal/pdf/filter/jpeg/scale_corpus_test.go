package jpeg_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"gotero/internal/pdf/cos"
)

func dctFilter(d cos.Dict) bool {
	switch f := d["Filter"].(type) {
	case cos.Name:
		return strings.EqualFold(string(f), "DCTDecode")
	case cos.Array:
		if len(f) != 1 {
			return false
		}
		n, ok := cos.AsName(f[0])
		return ok && strings.EqualFold(string(n), "DCTDecode")
	}
	return false
}

func pdfDCTStreams(path string) [][]byte {
	doc, err := cos.OpenFile(path, cos.Options{})
	if err != nil {
		return nil
	}
	defer doc.Close()
	var out [][]byte
	doc.ForEachObject(func(r cos.Ref) {
		o, err := doc.Get(r)
		if err != nil {
			return
		}
		s, ok := o.(*cos.Stream)
		if !ok {
			return
		}
		sub, _ := cos.AsName(doc.Resolve(s.Dict["Subtype"]))
		if sub != "Image" || !dctFilter(s.Dict) {
			return
		}
		data, err := doc.RawStreamData(s)
		if err != nil || len(data) < 4 {
			return
		}
		out = append(out, append([]byte(nil), data...))
	})
	return out
}

func corpusStreams(t *testing.T, maxDocs, maxStreams int) [][]byte {
	t.Helper()
	if os.Getenv("GOTERO_JPEG_CORPUS") != "1" {
		t.Skip("set GOTERO_JPEG_CORPUS=1 and GOTERO_PDF_CORPUS to scan a PDF corpus")
	}
	root := os.Getenv("GOTERO_PDF_CORPUS")
	if root == "" {
		t.Skip("set GOTERO_PDF_CORPUS to a directory of PDFs")
	}
	if _, err := os.Stat(root); err != nil {
		t.Skip("GOTERO_PDF_CORPUS points at a missing directory")
	}
	var pdfs []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".pdf") {
			return nil
		}
		pdfs = append(pdfs, path)
		if len(pdfs) >= maxDocs {
			return filepath.SkipAll
		}
		return nil
	})
	if len(pdfs) == 0 {
		t.Skip("no library at", root)
	}
	sort.Strings(pdfs)
	var out [][]byte
	for _, path := range pdfs {
		for _, data := range pdfDCTStreams(path) {
			if len(out) >= maxStreams {
				return out
			}
			out = append(out, data)
		}
	}
	return out
}

func benchmarkStream(b *testing.B) []byte {
	if os.Getenv("GOTERO_JPEG_CORPUS") != "1" {
		b.Skip("set GOTERO_JPEG_CORPUS=1 and GOTERO_PDF_CORPUS to use a PDF corpus")
	}
	root := os.Getenv("GOTERO_PDF_CORPUS")
	if root == "" {
		b.Skip("set GOTERO_PDF_CORPUS to a directory of PDFs")
	}
	if _, err := os.Stat(root); err != nil {
		b.Skip("GOTERO_PDF_CORPUS points at a missing directory")
	}
	var pdfs []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".pdf") {
			return nil
		}
		pdfs = append(pdfs, path)
		if len(pdfs) >= 20 {
			return filepath.SkipAll
		}
		return nil
	})
	sort.Strings(pdfs)
	var best []byte
	for _, path := range pdfs {
		for _, data := range pdfDCTStreams(path) {
			if len(data) > len(best) {
				best = data
			}
		}
	}
	if len(best) == 0 {
		b.Skip("no DCTDecode images in the corpus")
	}
	b.Logf("largest stream %d bytes", len(best))
	return best
}
