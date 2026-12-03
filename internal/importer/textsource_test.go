package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type epubEntry struct {
	name string
	body string
}

func zipEntries(t testing.TB, entries []epubEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeEPUB(t testing.TB, version int, chapters []string) []byte {
	t.Helper()
	container := `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`
	var manifest, spine strings.Builder
	entries := []epubEntry{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", container},
	}
	for i, text := range chapters {
		id := fmt.Sprintf("ch%d", i+1)
		href := fmt.Sprintf("text/%s.xhtml", id)
		fmt.Fprintf(&manifest, `<item id="%s" href="%s" media-type="application/xhtml+xml"/>`, id, href)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, id)
		entries = append(entries, epubEntry{"OEBPS/" + href, fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>%d</title></head><body><h1>第%d章</h1><p>%s</p></body></html>`, i+1, i+1, text)})
	}
	opf := ""
	if version >= 3 {
		opf = fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">urn:uuid:test</dc:identifier><dc:title>样本</dc:title><dc:language>zh</dc:language></metadata>
<manifest>%s</manifest><spine>%s</spine></package>`, manifest.String(), spine.String())
	} else {
		opf = fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="bookid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">urn:uuid:test</dc:identifier><dc:title>样本</dc:title><dc:language>zh</dc:language></metadata>
<manifest><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>%s</manifest><spine toc="ncx">%s</spine></package>`, manifest.String(), spine.String())
		entries = append(entries, epubEntry{"OEBPS/toc.ncx", `<?xml version="1.0"?><ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1"><navMap></navMap></ncx>`})
	}
	entries = append(entries, epubEntry{"OEBPS/content.opf", opf})
	return zipEntries(t, entries)
}

func TestExtractEPUB2(t *testing.T) {
	data := makeEPUB(t, 2, []string{"第一章 山雨欲来。", "第二章 风满楼。"})
	text, pages, err := ExtractEPUBText(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 {
		t.Fatalf("pages = %d", pages)
	}
	if !strings.Contains(text, "山雨欲来") || !strings.Contains(text, "风满楼") {
		t.Fatalf("text = %q", text)
	}
	if !strings.Contains(text, "\n") {
		t.Fatalf("chapters not joined with newline: %q", text)
	}
	if strings.Index(text, "山雨欲来") > strings.Index(text, "风满楼") {
		t.Fatalf("chapter order wrong: %q", text)
	}
}

func TestExtractEPUB3(t *testing.T) {
	data := makeEPUB(t, 3, []string{"La lírica de Tomás.", "El jardín de las águilas."})
	text, pages, err := ExtractEPUBText(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 || !strings.Contains(text, "Tomás") || !strings.Contains(text, "águilas") {
		t.Fatalf("pages=%d text=%q", pages, text)
	}
}

func TestExtractEPUBEncrypted(t *testing.T) {
	data := zipEntries(t, []epubEntry{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
		{"META-INF/encryption.xml", `<?xml version="1.0"?><encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/></enc:EncryptedData></encryption>`},
		{"OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>加密</dc:title></metadata><manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`},
		{"OEBPS/c1.xhtml", `<html><body><p>看不到</p></body></html>`},
	})
	_, _, err := ExtractEPUBText(context.Background(), data)
	if !errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractEPUBBroken(t *testing.T) {
	if _, _, err := ExtractEPUBText(context.Background(), []byte("not a zip")); err == nil || errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v", err)
	}
	empty := zipEntries(t, []epubEntry{{"mimetype", "application/epub+zip"}})
	if _, _, err := ExtractEPUBText(context.Background(), empty); err == nil || errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractHTMLSnapshotGBK(t *testing.T) {
	raw := `<html><head><meta charset="gbk"><title>旧网页</title></head><body><div class="sidebar">广告位</div><article><p>雾港手记里的陆怀川。</p></article></body></html>`
	enc, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	text, pages, err := ExtractHTMLText(enc)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 0 {
		t.Fatalf("pages = %d", pages)
	}
	if !strings.Contains(text, "陆怀川") {
		t.Fatalf("text = %q", text)
	}
	if strings.Contains(text, "广告位") {
		t.Fatalf("readable kept sidebar: %q", text)
	}
}

func TestExtractHTMLEmpty(t *testing.T) {
	if _, _, err := ExtractHTMLText([]byte(`<html><body><p>   </p></body></html>`)); !errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v", err)
	}
	text, _, err := ExtractHTMLText([]byte(`<html><body><nav><p>只有导航</p></nav></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "只有导航") {
		t.Fatalf("fallback text = %q", text)
	}
}

func TestExtractPlainText(t *testing.T) {
	text, _, err := ExtractPlainText([]byte("第一行\n第二行 canción\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "第二行 canción") {
		t.Fatalf("text = %q", text)
	}
	if _, _, err := ExtractPlainText([]byte("  \n\t ")); !errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractTruncates(t *testing.T) {
	body := strings.Repeat("字", maxExtractRunes+500)
	text, _, err := ExtractPlainText([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(text)); n != maxExtractRunes {
		t.Fatalf("runes = %d", n)
	}
	chapters := []string{body, body}
	data := makeEPUB(t, 3, chapters)
	text, _, err = ExtractEPUBText(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(text)); n > maxExtractRunes+2 {
		t.Fatalf("epub runes = %d", n)
	}
}

func TestFileKindDispatch(t *testing.T) {
	cases := []struct {
		ct, name string
		want     FileKind
	}{
		{"application/pdf", "storage:a.pdf", KindPDF},
		{"", "storage:a.epub", KindEPUB},
		{"application/epub+zip", "file", KindEPUB},
		{"text/html", "storage:snap.html", KindHTML},
		{"application/xhtml+xml", "storage:snap.xhtml", KindHTML},
		{"", "storage:note.md", KindText},
		{"text/plain", "file", KindText},
		{"application/msword", "storage:a.doc", KindDocx},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "file", KindDocx},
		{"", "storage:a.docx", KindDocx},
	}
	for _, c := range cases {
		if got := FileKindOf(c.ct, c.name); got != c.want {
			t.Fatalf("FileKindOf(%q,%q) = %v want %v", c.ct, c.name, got, c.want)
		}
	}
}

func makeDOCX(t testing.TB, text string) []byte {
	t.Helper()
	body := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`
	return zipEntries(t, []epubEntry{{"word/document.xml", body}})
}

func TestExtractDOCXText(t *testing.T) {
	text, pages, err := ExtractDOCXText(makeDOCX(t, "Word 文档里的文字。"), "storage:a.docx")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 0 || !strings.Contains(text, "Word 文档里的文字") {
		t.Fatalf("pages=%d text=%q", pages, text)
	}
}

func TestExtractDOCXNoText(t *testing.T) {
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 32)...)
	for _, c := range []struct {
		data []byte
		name string
	}{
		{ole, "storage:encrypted.docx"},
		{ole, "storage:old.doc"},
		{[]byte("not a zip"), "storage:broken.docx"},
		{zipEntries(t, []epubEntry{{"word/document.xml", `<w:document><w:body><w:p/></w:body></w:document>`}}), "storage:empty.docx"},
	} {
		if _, _, err := ExtractDOCXText(c.data, c.name); !errors.Is(err, ErrNoText) {
			t.Fatalf("%s: err = %v", c.name, err)
		}
	}
}

func TestEngineFileTextSourceDispatch(t *testing.T) {
	src := EngineFileTextSource(nil)
	epubData := makeEPUB(t, 3, []string{"从 EPUB 来的一段文字。"})
	text, pages, err := src(context.Background(), TextRequest{Key: "A", ContentType: "application/epub+zip", Filename: "storage:a.epub", Data: epubData})
	if err != nil || pages != 1 || !strings.Contains(text, "从 EPUB 来") {
		t.Fatalf("epub: %q %d %v", text, pages, err)
	}
	text, _, err = src(context.Background(), TextRequest{Key: "B", ContentType: "", Filename: "storage:b.html", Data: []byte(`<html><body><p>快照正文</p></body></html>`)})
	if err != nil || !strings.Contains(text, "快照正文") {
		t.Fatalf("html: %q %v", text, err)
	}
	if _, _, err := src(context.Background(), TextRequest{Key: "C", ContentType: "application/pdf", Filename: "storage:c.pdf", Data: []byte("%PDF")}); !errors.Is(err, ErrNoText) {
		t.Fatalf("pdf without engine: %v", err)
	}
	if _, _, err := src(context.Background(), TextRequest{Key: "D", ContentType: "image/png", Filename: "storage:d.png"}); !errors.Is(err, ErrNoText) {
		t.Fatalf("png: %v", err)
	}
}
