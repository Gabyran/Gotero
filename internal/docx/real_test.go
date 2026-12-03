package docx

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDocxFromTextutil(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("textutil no está en este sistema")
	}
	tool, err := exec.LookPath("textutil")
	if err != nil {
		t.Skip("textutil no está instalado")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "fuente.html")
	html := `<html><head><meta charset="utf-8"></head><body><h1>Informe real</h1>
<p>Un párrafo con <b>negrita</b> y <i>cursiva</i> — 中文内容。</p>
<h2>Segunda parte</h2><ul><li>uno</li><li>dos</li></ul>
<ol><li>primero</li><li>segundo</li></ol>
<table border="1"><tr><th>A</th><th>B</th></tr><tr><td>1</td><td>2</td></tr></table>
</body></html>`
	if err := writeFile(src, []byte(html)); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "real.docx")
	cmd := exec.Command(tool, "-convert", "docx", "-output", out, src)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("textutil no pudo generar el archivo: %v %s", err, msg)
	}
	doc, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	got := renderNode(t, doc.Node())
	for _, want := range []string{"Informe real", "Un párrafo con ", "negrita", "cursiva", "中文内容", "uno", "dos", "primero", "segundo", "A", "B"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if !strings.Contains(got, "font-weight:bold") || !strings.Contains(got, "font-style:italic") {
		t.Fatalf("formatting lost: %s", got)
	}
	if !strings.Contains(got, "margin-left:") {
		t.Fatalf("list indentation lost: %s", got)
	}
	text, err := Text(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "Informe real") || !strings.Contains(text, "中文内容") {
		t.Fatalf("text = %q", text)
	}
}
