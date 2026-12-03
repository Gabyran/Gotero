package epub

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func markupFiles() []epubFile {
	files := epub3Files()
	for i := range files {
		switch files[i].name {
		case "OEBPS/content.opf":
			files[i].body = strings.Replace(files[i].body, "<dc:title>测试书 Three</dc:title>", "<dc:title>测试<b>书</b> Three</dc:title>", 1)
			files[i].body = strings.Replace(files[i].body, "<dc:creator>作者甲</dc:creator>", "<dc:creator>作者<em>甲</em></dc:creator>", 1)
		case "OEBPS/nav.xhtml":
			files[i].body = strings.Replace(files[i].body, `<li><a href="text/ch2.xhtml#%E4%BA%8C">第二章</a></li>`, `<li><a href="text/ch2.xhtml#%E4%BA%8C">第二章</a></li><li><a href="#toc-top">回到目录</a></li>`, 1)
		}
	}
	return files
}

func noCoverFiles(image string) []epubFile {
	files := epub3Files()
	for i := range files {
		switch files[i].name {
		case "OEBPS/content.opf":
			files[i].body = strings.Replace(files[i].body, ` properties="cover-image"`, "", 1)
		case "OEBPS/text/ch1.xhtml":
			files[i].body = strings.Replace(files[i].body, "<body>", "<body>"+image, 1)
		}
	}
	return files
}

func manyChaptersFiles(n int) []epubFile {
	var items, refs strings.Builder
	files := []epubFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`},
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("ch%d", i)
		items.WriteString(fmt.Sprintf(`<item id="%s" href="text/%s.xhtml" media-type="application/xhtml+xml"/>`, id, id))
		refs.WriteString(fmt.Sprintf(`<itemref idref="%s"/>`, id))
		files = append(files, epubFile{
			name: fmt.Sprintf("OEBPS/text/%s.xhtml", id),
			body: fmt.Sprintf(`<html><head><title>%d</title></head><body><p>chapter %d</p></body></html>`, i, i),
		})
	}
	files = append(files, epubFile{"OEBPS/content.opf", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Many</dc:title></metadata>
<manifest>%s</manifest><spine>%s</spine></package>`, items.String(), refs.String())})
	return files
}

func TestDocumentCacheLimitAndRelease(t *testing.T) {
	b := bookFromFiles(t, manyChaptersFiles(9))
	first, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	last, err := b.Document(7)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 8; i++ {
		if i == 7 {
			continue
		}
		if _, err := b.Document(i); err != nil {
			t.Fatal(err)
		}
	}
	again, err := b.Document(7)
	if err != nil {
		t.Fatal(err)
	}
	if again != last {
		t.Fatal("recent document was evicted")
	}
	evicted, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if evicted == first {
		t.Fatal("oldest document was not evicted")
	}
	b.ReleaseDocument(0)
	released, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if released == evicted {
		t.Fatal("released document came back from cache")
	}
}

func TestDocumentCacheAdjust(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	b.SetDocumentCache(1)
	d0, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Document(1); err != nil {
		t.Fatal(err)
	}
	d0b, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if d0b == d0 {
		t.Fatal("cache size 1 did not evict")
	}
	b.SetDocumentCache(0)
	d1, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	d2, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatal("cache size 0 still cached")
	}
}

func TestTextLength(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	total := 0
	for i := range b.Spine() {
		length, err := b.TextLength(i)
		if err != nil {
			t.Fatal(err)
		}
		text, err := b.Text(i)
		if err != nil {
			t.Fatal(err)
		}
		if length != utf16Len(text) {
			t.Fatalf("TextLength(%d) = %d, want %d", i, length, utf16Len(text))
		}
		total += length
	}
	sum, err := b.TotalTextLength()
	if err != nil {
		t.Fatal(err)
	}
	if sum != total {
		t.Fatalf("TotalTextLength = %d, want %d", sum, total)
	}
	if _, ok := b.textLens[0]; !ok {
		t.Fatal("text length was not cached")
	}
}

func TestTextLengthDoesNotCacheDocument(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	if _, err := b.TextLength(0); err != nil {
		t.Fatal(err)
	}
	if len(b.cachedDocs) != 0 {
		t.Fatalf("TextLength cached %d documents", len(b.cachedDocs))
	}
	d1, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	b.ReleaseDocument(0)
	d2, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Fatal("ReleaseDocument did not drop the tree")
	}
}

func TestSpineIndexFrom(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	cases := []struct {
		base, ref string
		want      int
	}{
		{"OEBPS/text/ch1.xhtml", "ch2.xhtml", 1},
		{"OEBPS/text/ch1.xhtml", "ch2.xhtml#二", 1},
		{"OEBPS/text/ch1.xhtml", "ch2.xhtml?ver=1#二", 1},
		{"OEBPS/nav.xhtml", "text/ch1.xhtml#sec1", 0},
		{"OEBPS/text/ch1.xhtml", "../text/ch1.xhtml", 0},
		{"OEBPS/text/ch1.xhtml", "missing.xhtml", -1},
		{"OEBPS/text/ch1.xhtml", "https://example.com/ch1.xhtml", -1},
	}
	for _, c := range cases {
		if got := b.SpineIndexFrom(c.base, c.ref); got != c.want {
			t.Errorf("SpineIndexFrom(%q, %q) = %d, want %d", c.base, c.ref, got, c.want)
		}
	}
}

func TestQueryAndFragmentStripping(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	if data, err := b.ReadFile("OEBPS/text/ch1.xhtml?ver=1#h1"); err != nil || !bytes.Contains(data, []byte("中文内容")) {
		t.Fatalf("ReadFile with query = %v", err)
	}
	if got := b.SpineIndex("OEBPS/text/ch1.xhtml?ver=1#h1"); got != 0 {
		t.Fatalf("SpineIndex with query = %d", got)
	}
	if got := b.Resolve("OEBPS/text/ch1.xhtml?ver=1", "ch2.xhtml?x=2#二"); got != "OEBPS/text/ch2.xhtml#二" {
		t.Fatalf("Resolve with query = %q", got)
	}
	if got := b.Resolve("OEBPS/text/ch1.xhtml", "#sec1?x=1"); got != "OEBPS/text/ch1.xhtml#sec1?x=1" {
		t.Fatalf("fragment with question mark = %q", got)
	}
}

func TestMetadataMarkupAndNavFragment(t *testing.T) {
	b := bookFromFiles(t, markupFiles())
	md := b.Metadata()
	if md.Title != "测试书 Three" {
		t.Fatalf("title = %q", md.Title)
	}
	if len(md.Authors) != 2 || md.Authors[0] != "作者甲" || md.Authors[1] != "作者乙" {
		t.Fatalf("authors = %#v", md.Authors)
	}
	toc := b.TOC()
	if len(toc) != 3 {
		t.Fatalf("toc len = %d", len(toc))
	}
	if toc[2].Title != "回到目录" || toc[2].Href != "OEBPS/nav.xhtml#toc-top" {
		t.Fatalf("fragment link = %#v", toc[2])
	}
}

func TestEncryptedPartialBook(t *testing.T) {
	files := epub3Files()
	files = append(files, epubFile{"META-INF/encryption.xml", `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
<enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/>
<enc:CipherData><enc:CipherReference URI="OEBPS/text/ch1.xhtml"/></enc:CipherData></enc:EncryptedData>
</encryption>`})
	data := zipBytes(t, files)
	b, err := NewReader(bytes.NewReader(data), int64(len(data)))
	if !errors.Is(err, ErrEncrypted) {
		t.Fatalf("err = %v", err)
	}
	if b == nil {
		t.Fatal("book is nil for encrypted file")
	}
	if b.Metadata().Title != "测试书 Three" || b.CoverHref() != "OEBPS/images/cover.png" {
		t.Fatalf("metadata = %#v cover = %q", b.Metadata(), b.CoverHref())
	}
	if _, err := b.ReadFile("OEBPS/text/ch1.xhtml"); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("ReadFile err = %v", err)
	}
	if _, err := b.Document(0); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("Document err = %v", err)
	}
	if _, err := b.Text(0); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("Text err = %v", err)
	}
	if _, err := b.TextLength(0); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("TextLength err = %v", err)
	}
	if _, err := b.TotalTextLength(); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("TotalTextLength err = %v", err)
	}
	if _, _, err := b.Cover(); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("Cover err = %v", err)
	}
	name := writeEPUBFile(t, files)
	ob, err := Open(name)
	if !errors.Is(err, ErrEncrypted) || ob == nil {
		t.Fatalf("Open = %v %v", ob, err)
	}
	if err := ob.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCoverDeclared(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	data, mediaType, err := b.Cover()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "PNGDATA" || mediaType != "image/png" {
		t.Fatalf("cover = %q %q", data, mediaType)
	}
	epub2 := bookFromFiles(t, epub2Files())
	data, mediaType, err = epub2.Cover()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "JPGDATA" || mediaType != "image/jpeg" {
		t.Fatalf("epub2 cover = %q %q", data, mediaType)
	}
}

func TestCoverFallbackImage(t *testing.T) {
	b := bookFromFiles(t, noCoverFiles(`<img src="../images/cover.png" alt="cover"/>`))
	if b.CoverHref() != "" {
		t.Fatalf("unexpected cover href %q", b.CoverHref())
	}
	data, mediaType, err := b.Cover()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "PNGDATA" || mediaType != "image/png" {
		t.Fatalf("cover = %q %q", data, mediaType)
	}
}

func TestCoverFallbackSVGImage(t *testing.T) {
	b := bookFromFiles(t, noCoverFiles(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="../images/cover.png"/></svg>`))
	data, mediaType, err := b.Cover()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "PNGDATA" || mediaType != "image/png" {
		t.Fatalf("cover = %q %q", data, mediaType)
	}
}

func TestCoverMissing(t *testing.T) {
	b := bookFromFiles(t, noCoverFiles(""))
	if _, _, err := b.Cover(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}
