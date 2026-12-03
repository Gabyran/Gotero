package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type epubFile struct {
	name string
	body string
}

func zipBytes(t *testing.T, files []epubFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(f.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func bookFromFiles(t *testing.T, files []epubFile) *Book {
	t.Helper()
	data := zipBytes(t, files)
	b, err := NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func writeEPUBFile(t *testing.T, files []epubFile) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "book.epub")
	if err := os.WriteFile(name, zipBytes(t, files), 0o644); err != nil {
		t.Fatal(err)
	}
	return name
}

func epub3Files() []epubFile {
	return []epubFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`},
		{"OEBPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="other">other-id</dc:identifier>
<dc:identifier id="bookid">urn:uuid:1234-5678</dc:identifier>
<dc:title>测试书 Three</dc:title>
<dc:creator>作者甲</dc:creator>
<dc:creator>作者乙</dc:creator>
<dc:language>zh-CN</dc:language>
<dc:publisher>测试出版社</dc:publisher>
<dc:date>2024-05-01</dc:date>
<meta property="dcterms:modified">2024-05-01T00:00:00Z</meta>
</metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="cover-img" href="images/cover.png" media-type="image/png" properties="cover-image"/>
<item id="ch1" href="text/ch1.xhtml" media-type="application/xhtml+xml"/>
<item id="ch2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
<item id="css" href="style.css" media-type="text/css"/>
</manifest>
<spine page-progression-direction="rtl">
<itemref id="chap01ref" idref="ch1"/>
<itemref id="chap02ref" idref="ch2" linear="no"/>
</spine>
</package>`},
		{"OEBPS/nav.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">
<head><title>导航</title></head>
<body>
<nav epub:type="toc"><h1>目录</h1><ol>
<li><a href="text/ch1.xhtml">第一章</a><ol><li><a href="text/ch1.xhtml#sec1">第一节</a></li></ol></li>
<li><a href="text/ch2.xhtml#%E4%BA%8C">第二章</a></li>
</ol></nav>
<nav epub:type="page-list"><ol>
<li><a href="text/ch1.xhtml#p1">1</a></li>
<li><a href="text/ch2.xhtml#p2">2</a></li>
</ol></nav>
</body></html>`},
		{"OEBPS/text/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml">
<head><title>一章</title><style>p{color:red}</style></head>
<body>
<h1 id="h1">第一章</h1>
<p id="para05">中文内容 abc</p>
<p id="emoji">a😀b</p>
<p id="sec1">第一节</p>
<script>var x=1;</script>
</body></html>`},
		{"OEBPS/text/ch2.xhtml", "\ufeff" + `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>二</title></head>
<body><h1 id="二">第二章</h1><p>第二个文件</p></body></html>`},
		{"OEBPS/images/cover.png", "PNGDATA"},
	}
}

func epub2Files() []epubFile {
	return []epubFile{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OPS/package.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`},
		{"OPS/package.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="2.0" unique-identifier="uid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:title>旧书 Two</dc:title>
<dc:creator>老作者</dc:creator>
<dc:language>en</dc:language>
<dc:identifier id="uid">isbn-978</dc:identifier>
<dc:publisher>Old Press</dc:publisher>
<dc:date>2001</dc:date>
<meta name="cover" content="cover-image"/>
</metadata>
<manifest>
<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
<item id="cover-image" href="images/cover.jpg" media-type="image/jpeg"/>
<item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
<item id="c2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
</manifest>
<spine toc="ncx"><itemref id="c1ref" idref="c1"/><itemref idref="c2"/></spine>
</package>`},
		{"OPS/toc.ncx", `<?xml version="1.0" encoding="utf-8"?>
<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">
<head><meta name="dtb:uid" content="isbn-978"/></head>
<docTitle><text>旧书</text></docTitle>
<navMap>
<navPoint id="n1" playOrder="1"><navLabel><text>第一章</text></navLabel><content src="ch1.xhtml"/>
<navPoint id="n1a" playOrder="2"><navLabel><text>第一节</text></navLabel><content src="ch1.xhtml#sec1"/></navPoint>
</navPoint>
<navPoint id="n2" playOrder="3"><navLabel><text>第二章</text></navLabel><content src="ch2.xhtml"/></navPoint>
</navMap>
<pageList><pageTarget id="p1" type="normal" value="1"><navLabel><text>1</text></navLabel><content src="ch1.xhtml"/></pageTarget></pageList>
</ncx>`},
		{"OPS/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>one</title></head>
<body><p id="sec1">hello world</p></body></html>`},
		{"OPS/ch2.xhtml", "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<html xmlns=\"http://www.w3.org/1999/xhtml\"><head><title>two</title></head><body><p>caf\xe9</p></body></html>"},
		{"OPS/images/cover.jpg", "JPGDATA"},
	}
}

func TestOpenEPUB3(t *testing.T) {
	name := writeEPUBFile(t, epub3Files())
	b, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	md := b.Metadata()
	if md.Title != "测试书 Three" {
		t.Fatalf("title = %q", md.Title)
	}
	if len(md.Authors) != 2 || md.Authors[0] != "作者甲" || md.Authors[1] != "作者乙" {
		t.Fatalf("authors = %#v", md.Authors)
	}
	if md.Language != "zh-CN" || md.Identifier != "urn:uuid:1234-5678" || md.Publisher != "测试出版社" || md.Date != "2024-05-01" {
		t.Fatalf("metadata = %#v", md)
	}
	if md.Direction != "rtl" || md.Version != "3.0" {
		t.Fatalf("direction/version = %q %q", md.Direction, md.Version)
	}
	if got := b.CoverHref(); got != "OEBPS/images/cover.png" {
		t.Fatalf("cover = %q", got)
	}
	spine := b.Spine()
	if len(spine) != 2 {
		t.Fatalf("spine len = %d", len(spine))
	}
	if spine[0].Index != 0 || spine[0].ID != "ch1" || spine[0].Href != "OEBPS/text/ch1.xhtml" || spine[0].MediaType != "application/xhtml+xml" || !spine[0].Linear {
		t.Fatalf("spine[0] = %#v", spine[0])
	}
	if spine[1].Linear {
		t.Fatalf("spine[1] should be non-linear: %#v", spine[1])
	}
	manifest := b.Manifest()
	if len(manifest) != 5 {
		t.Fatalf("manifest len = %d", len(manifest))
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpenEPUB2(t *testing.T) {
	b := bookFromFiles(t, epub2Files())
	md := b.Metadata()
	if md.Title != "旧书 Two" || md.Language != "en" || md.Identifier != "isbn-978" || md.Publisher != "Old Press" || md.Date != "2001" {
		t.Fatalf("metadata = %#v", md)
	}
	if md.Version != "2.0" || md.Direction != "" {
		t.Fatalf("version/direction = %q %q", md.Version, md.Direction)
	}
	if len(md.Authors) != 1 || md.Authors[0] != "老作者" {
		t.Fatalf("authors = %#v", md.Authors)
	}
	if got := b.CoverHref(); got != "OPS/images/cover.jpg" {
		t.Fatalf("cover = %q", got)
	}
	if got := b.Spine()[0].Href; got != "OPS/ch1.xhtml" {
		t.Fatalf("first href = %q", got)
	}
}

func TestEncrypted(t *testing.T) {
	files := epub3Files()
	files = append(files, epubFile{"META-INF/encryption.xml", `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
<enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes256-cbc"/>
<enc:CipherData><enc:CipherReference URI="OEBPS/text/ch1.xhtml"/></enc:CipherData></enc:EncryptedData>
</encryption>`})
	data := zipBytes(t, files)
	if _, err := NewReader(bytes.NewReader(data), int64(len(data))); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("err = %v", err)
	}
	name := writeEPUBFile(t, files)
	book, err := Open(name)
	if !errors.Is(err, ErrEncrypted) {
		t.Fatalf("open err = %v", err)
	}
	if book != nil {
		book.Close()
	}
}

func TestFontObfuscationAllowed(t *testing.T) {
	files := epub3Files()
	files = append(files, epubFile{"META-INF/encryption.xml", `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
<enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/>
<enc:CipherData><enc:CipherReference URI="OEBPS/fonts/a.otf"/></enc:CipherData></enc:EncryptedData>
</encryption>`})
	b := bookFromFiles(t, files)
	if b.Metadata().Title != "测试书 Three" {
		t.Fatal("book did not open")
	}
}

func TestTOCEPUB3(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	toc := b.TOC()
	if len(toc) != 2 {
		t.Fatalf("toc = %#v", toc)
	}
	if toc[0].Title != "第一章" || toc[0].Href != "OEBPS/text/ch1.xhtml" {
		t.Fatalf("toc[0] = %#v", toc[0])
	}
	if len(toc[0].Children) != 1 || toc[0].Children[0].Title != "第一节" || toc[0].Children[0].Href != "OEBPS/text/ch1.xhtml#sec1" {
		t.Fatalf("children = %#v", toc[0].Children)
	}
	if toc[1].Href != "OEBPS/text/ch2.xhtml#二" {
		t.Fatalf("toc[1] = %#v", toc[1])
	}
	pages := b.PageList()
	if len(pages) != 2 || pages[0].Href != "OEBPS/text/ch1.xhtml#p1" || pages[1].Title != "2" {
		t.Fatalf("page list = %#v", pages)
	}
}

func TestTOCEPUB2NCX(t *testing.T) {
	b := bookFromFiles(t, epub2Files())
	toc := b.TOC()
	if len(toc) != 2 {
		t.Fatalf("toc = %#v", toc)
	}
	if toc[0].Title != "第一章" || toc[0].Href != "OPS/ch1.xhtml" {
		t.Fatalf("toc[0] = %#v", toc[0])
	}
	if len(toc[0].Children) != 1 || toc[0].Children[0].Href != "OPS/ch1.xhtml#sec1" {
		t.Fatalf("children = %#v", toc[0].Children)
	}
	pages := b.PageList()
	if len(pages) != 1 || pages[0].Title != "1" || pages[0].Href != "OPS/ch1.xhtml" {
		t.Fatalf("pages = %#v", pages)
	}
}

func TestResolveAndSpineIndex(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	cases := []struct {
		base, ref, want string
	}{
		{"OEBPS/text/ch1.xhtml", "../images/cover.png", "OEBPS/images/cover.png"},
		{"OEBPS/text/ch1.xhtml", "#sec1", "OEBPS/text/ch1.xhtml#sec1"},
		{"OEBPS/text/ch1.xhtml", "ch%202.xhtml", "OEBPS/text/ch 2.xhtml"},
		{"OEBPS/text/ch1.xhtml", "/OEBPS/style.css", "OEBPS/style.css"},
		{"OEBPS/text/ch1.xhtml", "https://example.com/a", "https://example.com/a"},
	}
	for _, c := range cases {
		if got := b.Resolve(c.base, c.ref); got != c.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", c.base, c.ref, got, c.want)
		}
	}
	if got := b.SpineIndex("OEBPS/text/ch1.xhtml#x"); got != 0 {
		t.Fatalf("spine index = %d", got)
	}
	if got := b.SpineIndex("OEBPS/TEXT/CH1.XHTML"); got != 0 {
		t.Fatalf("case-insensitive spine index = %d", got)
	}
	if got := b.SpineIndex("OEBPS/text/missing.xhtml"); got != -1 {
		t.Fatalf("missing spine index = %d", got)
	}
}

func TestReadFileAndDocument(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	data, err := b.ReadFile("OEBPS/images/cover.png")
	if err != nil || string(data) != "PNGDATA" {
		t.Fatalf("read cover = %q %v", data, err)
	}
	if data, err := b.ReadFile("oebps/TEXT/CH1.XHTML#h1"); err != nil || !bytes.Contains(data, []byte("中文内容")) {
		t.Fatalf("case-insensitive read = %v", err)
	}
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	if findElementByID(doc, "para05") == nil {
		t.Fatal("paragraph not found")
	}
	text, err := b.Text(0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "中文内容 abc") || strings.Contains(text, "var x=1") || strings.Contains(text, "color:red") {
		t.Fatalf("text = %q", text)
	}
	doc2, err := b.Document(1)
	if err != nil {
		t.Fatal(err)
	}
	if findElementByID(doc2, "二") == nil {
		t.Fatal("bom document not parsed")
	}
}

func TestDocumentEncodingDeclaration(t *testing.T) {
	b := bookFromFiles(t, epub2Files())
	text, err := b.Text(1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "café") {
		t.Fatalf("text = %q", text)
	}
}
