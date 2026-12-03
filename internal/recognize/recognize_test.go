package recognize

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPDF(t *testing.T) {
	ctx := context.Background()
	id, ok, err := PDF(ctx, "testdata/doi.pdf")
	if err != nil || !ok || id != (Identifier{Type: "DOI", Value: "10.1234/jt.2020.0042"}) {
		t.Fatalf("doi.pdf: %+v %v %v", id, ok, err)
	}
	id, ok, err = PDF(ctx, "testdata/isbn.pdf")
	if err != nil || !ok || id != (Identifier{Type: "ISBN", Value: "9788437624129"}) {
		t.Fatalf("isbn.pdf: %+v %v %v", id, ok, err)
	}
	if id, ok, err = PDF(ctx, "testdata/plain.pdf"); err != nil || ok {
		t.Fatalf("plain.pdf only has an identifier on page 3: %+v %v %v", id, ok, err)
	}
	pages, err := PDFPages(ctx, "testdata/plain.pdf", 2)
	if err != nil || len(pages) != 2 || pages[0] != "Nothing to see here" {
		t.Fatalf("pages %q %v", pages, err)
	}
	if _, _, err := PDF(ctx, "testdata/missing.pdf"); err == nil {
		t.Fatal("missing file should fail")
	}
}

func TestEPUB(t *testing.T) {
	write := func(opf string) string {
		path := filepath.Join(t.TempDir(), "book.epub")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		w, _ := z.Create("META-INF/container.xml")
		w.Write([]byte(`<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`))
		w, _ = z.Create("OEBPS/content.opf")
		w.Write([]byte(opf))
		z.Close()
		f.Close()
		return path
	}
	isbn := write(`<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:identifier id="uid">urn:uuid:1234</dc:identifier><dc:identifier>urn:isbn:978-84-376-2412-9</dc:identifier></metadata></package>`)
	if id, ok, err := EPUB(isbn); err != nil || !ok || id.Value != "9788437624129" {
		t.Fatalf("epub isbn: %+v %v %v", id, ok, err)
	}
	doi := write(`<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:identifier>doi:10.5555/book.1</dc:identifier></metadata></package>`)
	if id, ok, err := EPUB(doi); err != nil || !ok || id.Value != "10.5555/book.1" {
		t.Fatalf("epub doi: %+v %v %v", id, ok, err)
	}
	none := write(`<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:identifier>urn:uuid:1</dc:identifier></metadata></package>`)
	if _, ok, err := EPUB(none); err != nil || ok {
		t.Fatalf("epub none: %v %v", ok, err)
	}
}
