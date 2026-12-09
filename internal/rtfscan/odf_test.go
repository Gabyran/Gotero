package rtfscan

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type odfTestEntry struct {
	name   string
	data   []byte
	method uint16
}

func buildTestODT(t *testing.T, path string, entries []odfTestEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		hdr := &zip.FileHeader{
			Name:   e.name,
			Method: e.method,
		}
		if hdr.Method == 0 && e.name != "mimetype" {
			hdr.Method = zip.Deflate
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		if _, err := w.Write(e.data); err != nil {
			f.Close()
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func minimalODTEntries(contentXML string, extra ...odfTestEntry) []odfTestEntry {
	entries := []odfTestEntry{
		{name: "mimetype", data: []byte("application/vnd.oasis.opendocument.text"), method: zip.Store},
		{name: "META-INF/manifest.xml", data: []byte(`<?xml version="1.0" encoding="UTF-8"?>
<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2">
 <manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="application/vnd.oasis.opendocument.text"/>
 <manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>
</manifest:manifest>`), method: zip.Deflate},
		{name: "content.xml", data: []byte(contentXML), method: zip.Deflate},
	}
	return append(entries, extra...)
}

func wrapODFContentXML(body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.2">
 <office:body>
  <office:text>` + body + `</office:text>
 </office:body>
</office:document-content>`
}

type odfFakeRenderer struct {
	note bool
	bib  string
}

func (f *odfFakeRenderer) NoteStyle() bool { return f.note }

func (f *odfFakeRenderer) Citation(c Citation) (string, error) {
	return "[" + strings.Join(c.Strings, "; ") + " & <ok>]", nil
}

func (f *odfFakeRenderer) Bibliography() (string, error) { return f.bib, nil }

func TestIsODFPath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"paper.odt", true},
		{"PAPER.ODT", true},
		{"/tmp/dir/My Draft.OdT", true},
		{"paper.rtf", false},
		{"paper.docx", false},
		{"odt", false},
		{"paper.odt.bak", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsODFPath(tc.path); got != tc.want {
			t.Errorf("IsODFPath(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestScanODFExtractsCitations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scan.odt")
	xmlDoc := wrapODFContentXML(`
   <text:p>Intro {Smith, 2020} and {Smith, 2020; Jones, 2021}.</text:p>
   <text:p>Page {Brown, 2019, 15} and range {Taylor, 2018, pp. 10-14}.</text:p>
   <text:p>Suppressed Smith {2020} here.</text:p>
   <text:p>Span {Lee, <text:span text:style-name="T1">2022</text:span>} end.</text:p>
   <text:p>Ignored {not a citation} text.</text:p>`)
	buildTestODT(t, path, minimalODTEntries(xmlDoc))

	got, err := ScanODF(path)
	if err != nil {
		t.Fatalf("ScanODF failed: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("ScanODF count = %d, want 6: %+v", len(got), got)
	}
	if len(got[0].Strings) != 1 || got[0].Strings[0] != "Smith, 2020" {
		t.Fatalf("c0 = %+v", got[0])
	}
	if len(got[1].Strings) != 2 || got[1].Strings[0] != "Smith, 2020" || got[1].Strings[1] != "Jones, 2021" {
		t.Fatalf("c1 = %+v", got[1])
	}
	if got[2].Pages[0] != "15" || got[2].Data[0].Creators != "Brown" || got[2].Data[0].Date != "2019" {
		t.Fatalf("c2 = %+v", got[2])
	}
	if got[3].Pages[0] != "10-14" || got[3].Data[0].Creators != "Taylor" || got[3].Data[0].Date != "2018" {
		t.Fatalf("c3 = %+v", got[3])
	}
	if !got[4].SuppressAuthor || got[4].Strings[0] != "Smith {2020}" {
		t.Fatalf("c4 = %+v", got[4])
	}
	if got[5].Strings[0] != "Lee, 2022" {
		t.Fatalf("c5 = %+v", got[5])
	}
}

func TestFormatODFReplacesCitationsAppendsBibliographyAndPreservesZip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.odt")
	dst := filepath.Join(dir, "dst.odt")
	stylesXML := []byte(`<?xml version="1.0" encoding="UTF-8"?><office:document-styles xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"/>`)
	thumbData := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	xmlDoc := wrapODFContentXML(`
   <text:p>Alpha &amp; Beta {Smith, 2020} &lt;keep&gt; and {Smith, 2020; Jones, 2021}.</text:p>
   <text:p>Page {Brown, 2019, 42}.</text:p>`)
	buildTestODT(t, src, minimalODTEntries(xmlDoc,
		odfTestEntry{name: "styles.xml", data: stylesXML, method: zip.Deflate},
		odfTestEntry{name: "Thumbnails/thumbnail.png", data: thumbData, method: zip.Deflate},
	))
	srcBefore, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	renderer := &odfFakeRenderer{
		bib: "Smith, A. & B. <2020>. First > Second.\nJones, C. (2021). Second Book.",
	}
	if err := FormatODF(src, dst, renderer, FormatOptions{}); err != nil {
		t.Fatalf("FormatODF failed: %v", err)
	}

	srcAfter, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(srcBefore, srcAfter) {
		t.Fatal("source .odt was modified")
	}

	zr, err := zip.OpenReader(dst)
	if err != nil {
		t.Fatalf("open dst zip: %v", err)
	}
	defer zr.Close()

	if len(zr.File) < 5 {
		t.Fatalf("zip entries = %d, want >= 5", len(zr.File))
	}
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatalf("first entry = (%q, method=%d), want (mimetype, Store=%d)", zr.File[0].Name, zr.File[0].Method, zip.Store)
	}

	gotFiles := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		gotFiles[f.Name] = b
	}
	if string(gotFiles["mimetype"]) != "application/vnd.oasis.opendocument.text" {
		t.Fatalf("mimetype = %q", string(gotFiles["mimetype"]))
	}
	if !bytes.Equal(gotFiles["styles.xml"], stylesXML) {
		t.Fatal("styles.xml was not preserved")
	}
	if !bytes.Equal(gotFiles["Thumbnails/thumbnail.png"], thumbData) {
		t.Fatal("thumbnail.png was not preserved")
	}
	if _, ok := gotFiles["META-INF/manifest.xml"]; !ok {
		t.Fatal("META-INF/manifest.xml missing")
	}

	outXML := string(gotFiles["content.xml"])
	dec := xml.NewDecoder(strings.NewReader(outXML))
	for {
		if _, err := dec.Token(); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("invalid output content.xml: %v\n%s", err, outXML)
		}
	}

	for _, forbidden := range []string{"{Smith, 2020}", "{Jones, 2021}", "{Brown, 2019, 42}"} {
		if strings.Contains(outXML, forbidden) {
			t.Fatalf("placeholder %q left in content.xml: %s", forbidden, outXML)
		}
	}
	for _, want := range []string{
		"Alpha &amp; Beta [Smith, 2020 &amp; &lt;ok&gt;] &lt;keep&gt; and [Smith, 2020; Jones, 2021 &amp; &lt;ok&gt;].",
		"[Brown, 2019 &amp; &lt;ok&gt;]",
		"<text:p>Smith, A. &amp; B. &lt;2020&gt;. First &gt; Second.</text:p>",
		"<text:p>Jones, C. (2021). Second Book.</text:p>",
	} {
		if !strings.Contains(outXML, want) {
			t.Fatalf("content.xml missing %q\ngot:\n%s", want, outXML)
		}
	}
	if strings.Index(outXML, "Smith, A. &amp; B.") > strings.Index(outXML, "</office:text>") {
		t.Fatalf("bibliography placed after </office:text>: %s", outXML)
	}
}

func TestFormatODFNoteStyle(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "note.odt")
	dst := filepath.Join(dir, "note-out.odt")
	buildTestODT(t, src, minimalODTEntries(wrapODFContentXML(`<text:p>Claim {Smith, 2020}.</text:p>`)))

	renderer := &odfFakeRenderer{note: true}
	if err := FormatODF(src, dst, renderer, FormatOptions{DisplayAs: "endnotes"}); err != nil {
		t.Fatalf("FormatODF note failed: %v", err)
	}
	zr, err := zip.OpenReader(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var content []byte
	for _, f := range zr.File {
		if f.Name == "content.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	s := string(content)
	if !strings.Contains(s, `text:note-class="endnote"`) || !strings.Contains(s, "[Smith, 2020 &amp; &lt;ok&gt;]") {
		t.Fatalf("expected endnote XML in content.xml, got: %s", s)
	}
}

func TestODFErrorsDoNotCorruptOrLeavePartialFiles(t *testing.T) {
	t.Run("corrupt-zip", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "bad.odt")
		dst := filepath.Join(dir, "out.odt")
		orig := []byte("not a zip archive")
		if err := os.WriteFile(src, orig, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ScanODF(src); err == nil {
			t.Fatal("expected ScanODF error on corrupt zip")
		}
		if err := FormatODF(src, dst, &odfFakeRenderer{}, FormatOptions{}); err == nil {
			t.Fatal("expected FormatODF error on corrupt zip")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatalf("dst should not exist after error: %v", err)
		}
		after, _ := os.ReadFile(src)
		if !bytes.Equal(orig, after) {
			t.Fatal("src modified on error")
		}
	})

	t.Run("missing-content-xml", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "nocontent.odt")
		dst := filepath.Join(dir, "out.odt")
		buildTestODT(t, src, []odfTestEntry{
			{name: "mimetype", data: []byte("application/vnd.oasis.opendocument.text"), method: zip.Store},
		})
		if _, err := ScanODF(src); err == nil {
			t.Fatal("expected ScanODF error when content.xml missing")
		}
		if err := FormatODF(src, dst, &odfFakeRenderer{}, FormatOptions{}); err == nil {
			t.Fatal("expected FormatODF error when content.xml missing")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatalf("dst should not exist after error: %v", err)
		}
	})

	t.Run("zip-slip", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "slip.odt")
		dst := filepath.Join(dir, "out.odt")
		buildTestODT(t, src, minimalODTEntries(
			wrapODFContentXML(`<text:p>{Smith, 2020}</text:p>`),
			odfTestEntry{name: "../../evil.txt", data: []byte("x"), method: zip.Deflate},
		))
		if _, err := ScanODF(src); err == nil {
			t.Fatal("expected ScanODF error on zip-slip entry")
		}
		if err := FormatODF(src, dst, &odfFakeRenderer{}, FormatOptions{}); err == nil {
			t.Fatal("expected FormatODF error on zip-slip entry")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatalf("dst should not exist after error: %v", err)
		}
	})

	t.Run("zip-bomb-over-64mib", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "bomb.odt")
		dst := filepath.Join(dir, "out.odt")
		huge := bytes.Repeat([]byte("A"), (65<<20)+1024)
		buildTestODT(t, src, []odfTestEntry{
			{name: "mimetype", data: []byte("application/vnd.oasis.opendocument.text"), method: zip.Store},
			{name: "content.xml", data: huge, method: zip.Deflate},
		})
		if _, err := ScanODF(src); err == nil {
			t.Fatal("expected ScanODF error on >64 MiB content.xml")
		}
		if err := FormatODF(src, dst, &odfFakeRenderer{}, FormatOptions{}); err == nil {
			t.Fatal("expected FormatODF error on >64 MiB content.xml")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatalf("dst should not exist after error: %v", err)
		}
	})
}
