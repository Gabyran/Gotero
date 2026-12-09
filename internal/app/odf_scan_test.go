package app

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestODT(t *testing.T, path, body string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entries := []struct {
		name   string
		data   string
		method uint16
	}{
		{"mimetype", "application/vnd.oasis.opendocument.text", zip.Store},
		{"META-INF/manifest.xml", `<?xml version="1.0" encoding="UTF-8"?>
<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2">
 <manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="application/vnd.oasis.opendocument.text"/>
 <manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>
</manifest:manifest>`, zip.Deflate},
		{"content.xml", `<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.2">
 <office:body>
  <office:text>` + body + `</office:text>
 </office:body>
</office:document-content>`, zip.Deflate},
	}
	for _, e := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: e.method})
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.data)); err != nil {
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

func readTestODT(t *testing.T, path string) (firstName string, firstMethod uint16, files map[string]string) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	files = make(map[string]string, len(zr.File))
	for i, f := range zr.File {
		if i == 0 {
			firstName = f.Name
			firstMethod = f.Method
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(b)
	}
	return firstName, firstMethod, files
}

func TestRTFScanSuggestionForODFAndRTF(t *testing.T) {
	a, _ := freshApp(t)
	if got := a.rtfScanSuggestion("/tmp/My Paper.odt"); got != "My Paper (Cited).odt" {
		t.Fatalf("odt suggestion = %q", got)
	}
	if got := a.rtfScanSuggestion("/tmp/My Paper.ODT"); got != "My Paper (Cited).odt" {
		t.Fatalf("ODT suggestion = %q", got)
	}
	if got := a.rtfScanSuggestion("/tmp/My Paper.rtf"); got != "My Paper （已扫描）.rtf" {
		t.Fatalf("rtf suggestion = %q", got)
	}
	if got := a.rtfScanSuggestion(""); got != "Untitled.rtf" {
		t.Fatalf("empty suggestion = %q", got)
	}
}

func TestODFScanEndToEndWorkflow(t *testing.T) {
	a, _ := citeGoApp(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "Draft.odt")
	out := filepath.Join(dir, a.rtfScanSuggestion(in))
	if filepath.Base(out) != "Draft (Cited).odt" {
		t.Fatalf("output filename = %q", filepath.Base(out))
	}
	writeTestODT(t, in, `<text:p>Prior work {LeCun et al., 2015} and {Borges, 1944, 12}.</text:p>`)

	tt := openRTFScanTest(t, a, in, out)
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if a.rtf.step != rtfStepCitations {
		t.Fatalf("step = %d, err=%q", a.rtf.step, a.rtf.err)
	}
	if len(a.rtf.maps) != 2 {
		t.Fatalf("maps = %+v", a.rtf.maps)
	}
	for _, m := range a.rtf.maps {
		if m.kind != rtfScanMapped || m.id == 0 {
			t.Fatalf("unmapped citation in ODF scan: %+v", m)
		}
	}
	if !tt.HasText("Deep learning") || !tt.HasText("Ficciones") {
		t.Fatalf("mapped item titles missing in %v", tt.Texts())
	}
	if err := tt.Click("下一步"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if a.rtf.step != rtfStepStyle {
		t.Fatalf("step = %d", a.rtf.step)
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.settle()
	tt.Frame()
	if a.rtf.err != "" {
		t.Fatalf("unexpected error: %s", a.rtf.err)
	}
	if a.rtf.step != rtfStepDone {
		t.Fatalf("step = %d", a.rtf.step)
	}

	firstName, firstMethod, files := readTestODT(t, out)
	if firstName != "mimetype" || firstMethod != zip.Store {
		t.Fatalf("first zip entry = (%q, method=%d)", firstName, firstMethod)
	}
	if _, ok := files["META-INF/manifest.xml"]; !ok {
		t.Fatal("META-INF/manifest.xml missing from output .odt")
	}
	contentXML := files["content.xml"]
	dec := xml.NewDecoder(strings.NewReader(contentXML))
	for {
		if _, err := dec.Token(); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("invalid output content.xml: %v", err)
		}
	}
	if strings.Contains(contentXML, "{LeCun") || strings.Contains(contentXML, "{Borges") {
		t.Fatalf("raw placeholders remained in content.xml: %s", contentXML)
	}
	if !strings.Contains(contentXML, "(LeCun et al., 2015)") {
		t.Fatalf("formatted LeCun citation missing: %s", contentXML)
	}
	if !strings.Contains(contentXML, "(Borges, 1944, p. 12)") {
		t.Fatalf("formatted Borges citation with locator missing: %s", contentXML)
	}
	if !strings.Contains(contentXML, "Deep learning") || !strings.Contains(contentXML, "Ficciones") {
		t.Fatalf("bibliography entries missing from content.xml: %s", contentXML)
	}
	if strings.Index(contentXML, "Deep learning") < strings.Index(contentXML, "(LeCun et al., 2015)") {
		t.Fatalf("bibliography appeared before body text: %s", contentXML)
	}
}

func TestODFScanCorruptAndZeroCitations(t *testing.T) {
	t.Run("zero-citations", func(t *testing.T) {
		a, _ := freshApp(t)
		dir := t.TempDir()
		in := filepath.Join(dir, "Plain.odt")
		out := filepath.Join(dir, "Plain (Cited).odt")
		writeTestODT(t, in, `<text:p>Just plain text {not a citation}.</text:p>`)
		tt := openRTFScanTest(t, a, in, out)
		if err := tt.Click("下一步"); err != nil {
			t.Fatal(err)
		}
		if len(a.rtf.maps) != 0 || !a.rtfMappingDone() {
			t.Fatalf("maps = %+v", a.rtf.maps)
		}
		if err := tt.Click("下一步"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("完成"); err != nil {
			t.Fatal(err)
		}
		a.settle()
		firstName, firstMethod, files := readTestODT(t, out)
		if firstName != "mimetype" || firstMethod != zip.Store {
			t.Fatalf("first zip entry = (%q, method=%d)", firstName, firstMethod)
		}
		if !strings.Contains(files["content.xml"], "Just plain text {not a citation}.") {
			t.Fatalf("body altered: %s", files["content.xml"])
		}
	})

	t.Run("corrupt-odt", func(t *testing.T) {
		a, _ := freshApp(t)
		dir := t.TempDir()
		in := filepath.Join(dir, "Bad.odt")
		out := filepath.Join(dir, "Bad (Cited).odt")
		if err := os.WriteFile(in, []byte("corrupt"), 0o644); err != nil {
			t.Fatal(err)
		}
		tt := openRTFScanTest(t, a, in, out)
		if err := tt.Click("下一步"); err != nil {
			t.Fatal(err)
		}
		if a.rtf.step != rtfStepIntro || a.rtf.err == "" {
			t.Fatalf("expected error staying on intro, step=%d err=%q", a.rtf.step, a.rtf.err)
		}
	})
}
