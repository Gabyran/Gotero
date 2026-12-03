package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const testNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"`

func documentXML(body string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document ` + testNS + `><w:body>` + body + `</w:body></w:document>`
}

func coreXML(title, author string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><cp:coreProperties ` + testNS + `><dc:title>` + title + `</dc:title><dc:creator>` + author + `</dc:creator></cp:coreProperties>`
}

func relsXML(rels ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + strings.Join(rels, "") + `</Relationships>`
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(0, 0, color.RGBA{R: 200, G: 30, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildDocx(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	if _, ok := parts["word/document.xml"]; !ok {
		parts["word/document.xml"] = documentXML("")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"word/document.xml", "word/styles.xml", "word/numbering.xml", "word/footnotes.xml", "word/endnotes.xml", "word/_rels/document.xml.rels", "docProps/core.xml"} {
		data, ok := parts[name]
		if !ok {
			continue
		}
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := parts["word/media/image1.png"]; !ok {
		w, err := zw.Create("word/media/image1.png")
		if err != nil {
			t.Fatal(err)
		}
		w.Write(pngBytes(t))
	} else {
		w, err := zw.Create("word/media/image1.png")
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(parts["word/media/image1.png"]))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func renderNode(t *testing.T, n *html.Node) string {
	t.Helper()
	var buf bytes.Buffer
	if err := html.Render(&buf, n); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func parseDocx(t *testing.T, body string, extra map[string]string) *Document {
	t.Helper()
	parts := map[string]string{"word/document.xml": documentXML(body)}
	for k, v := range extra {
		parts[k] = v
	}
	data := buildDocx(t, parts)
	doc, err := Parse(data, "prueba.docx")
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestDocxRunFormattingAndMetadata(t *testing.T) {
	body := `<w:p><w:pPr><w:jc w:val="center"/><w:ind w:left="480" w:firstLine="240"/></w:pPr><w:r><w:rPr><w:b/><w:i/><w:u w:val="single"/><w:strike/><w:color w:val="C00000"/><w:sz w:val="44"/></w:rPr><w:t>Negrita</w:t></w:r><w:r><w:t xml:space="preserve"> y texto</w:t></w:r></w:p>`
	extra := map[string]string{
		"docProps/core.xml": coreXML("Informe anual", "Ana Pérez"),
		"word/styles.xml": `<?xml version="1.0"?><w:styles ` + testNS + `>
			<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault></w:docDefaults>
		</w:styles>`,
	}
	doc := parseDocx(t, body, extra)
	if doc.Title != "Informe anual" || doc.Author != "Ana Pérez" {
		t.Fatalf("metadata = %q %q", doc.Title, doc.Author)
	}
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`<p style="text-align:center;margin-left:2.00em;text-indent:1.00em">`,
		`<span style="font-weight:bold;font-style:italic;text-decoration:underline line-through;font-size:2.000em;color:#C00000">Negrita</span>`,
		` y texto`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
}

func TestDocxStyleInheritance(t *testing.T) {
	body := `<w:p><w:pPr><w:pStyle w:val="Cuerpo"/></w:pPr><w:r><w:t>Texto heredado</w:t></w:r></w:p>
		<w:p><w:pPr><w:pStyle w:val="Cuerpo"/></w:pPr><w:r><w:rPr><w:b w:val="0"/></w:rPr><w:t>Sin negrita</w:t></w:r></w:p>`
	extra := map[string]string{"word/styles.xml": `<?xml version="1.0"?><w:styles ` + testNS + `>
		<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="20"/></w:rPr></w:rPrDefault></w:docDefaults>
		<w:style w:type="paragraph" w:styleId="Base"><w:name w:val="Base"/><w:rPr><w:b/><w:sz w:val="24"/></w:rPr></w:style>
		<w:style w:type="paragraph" w:styleId="Cuerpo"><w:name w:val="Cuerpo"/><w:basedOn w:val="Base"/><w:rPr><w:i/></w:rPr></w:style>
		<w:style w:type="character" w:styleId="Code"><w:name w:val="Code"/><w:rPr><w:color w:val="008000"/></w:rPr></w:style>
	</w:styles>`}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	if !strings.Contains(got, `<span style="font-weight:bold;font-style:italic;font-size:1.200em">Texto heredado</span>`) {
		t.Fatalf("paragraph style not inherited: %s", got)
	}
	if !strings.Contains(got, `<span style="font-style:italic;font-size:1.200em">Sin negrita</span>`) {
		t.Fatalf("direct formatting did not override style: %s", got)
	}
}

func TestDocxHeadings(t *testing.T) {
	body := `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Primera parte</w:t></w:r></w:p>
		<w:p><w:pPr><w:pStyle w:val="Titulo2"/></w:pPr><w:r><w:t>Capítulo 中文</w:t></w:r></w:p>
		<w:p><w:pPr><w:outlineLvl w:val="2"/></w:pPr><w:r><w:t>Nivel por esquema</w:t></w:r></w:p>
		<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t>Título del libro</w:t></w:r></w:p>`
	extra := map[string]string{"word/styles.xml": `<?xml version="1.0"?><w:styles ` + testNS + `>
		<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style>
		<w:style w:type="paragraph" w:styleId="Titulo2"><w:name w:val="标题 2"/></w:style>
		<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/></w:style>
	</w:styles>`}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`<h1 id="doc-heading-1">Primera parte</h1>`,
		`<h2 id="doc-heading-2">Capítulo 中文</h2>`,
		`<h3 id="doc-heading-3">Nivel por esquema</h3>`,
		`<h1 id="doc-heading-4">Título del libro</h1>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s in %s", want, got)
		}
	}
}

func numberingXML() string {
	return `<?xml version="1.0"?><w:numbering ` + testNS + `>
	<w:abstractNum w:abstractNumId="0">
		<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="第%1章"/><w:pPr><w:ind w:left="0" w:hanging="0"/></w:pPr></w:lvl>
		<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1.%2."/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl>
		<w:lvl w:ilvl="2"><w:start w:val="1"/><w:numFmt w:val="chineseCounting"/><w:lvlText w:val="（%3）"/><w:pPr><w:ind w:left="1440" w:hanging="360"/></w:pPr></w:lvl>
	</w:abstractNum>
	<w:abstractNum w:abstractNumId="1">
		<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/></w:lvl>
		<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="◦"/></w:lvl>
	</w:abstractNum>
	<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>
	<w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>
</w:numbering>`
}

func listPara(numID, level int, text string) string {
	return fmt.Sprintf(`<w:p><w:pPr><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr></w:pPr><w:r><w:t>%s</w:t></w:r></w:p>`, level, numID, text)
}

func TestDocxNumbering(t *testing.T) {
	body := listPara(1, 0, "Introducción") +
		listPara(1, 1, "Antecedentes") +
		listPara(1, 2, "Primer punto") +
		listPara(1, 2, "Segundo punto") +
		listPara(1, 1, "Objetivos") +
		listPara(1, 0, "Método") +
		listPara(2, 0, "Viñeta uno") +
		listPara(2, 1, "Viñeta anidada")
	extra := map[string]string{"word/numbering.xml": numberingXML()}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`第1章 Introducción`,
		`第2章 Método`,
		`<p style="margin-left:3.00em;text-indent:-1.50em">1.1. Antecedentes</p>`,
		`<p style="margin-left:6.00em;text-indent:-1.50em">（一） Primer punto</p>`,
		`<p style="margin-left:6.00em;text-indent:-1.50em">（二） Segundo punto</p>`,
		`<p style="margin-left:3.00em;text-indent:-1.50em">1.2. Objetivos</p>`,
		`<ul><li>Viñeta uno<ul><li>Viñeta anidada</li></ul></li></ul>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestDocxNumberingStandardList(t *testing.T) {
	body := listPara(1, 0, "Uno") + listPara(1, 0, "Dos") + listPara(1, 0, "Tres")
	num := `<?xml version="1.0"?><w:numbering ` + testNS + `>
		<w:abstractNum w:abstractNumId="7"><w:lvl w:ilvl="0"><w:start w:val="3"/><w:numFmt w:val="lowerLetter"/><w:lvlText w:val="%1."/></w:lvl></w:abstractNum>
		<w:num w:numId="1"><w:abstractNumId w:val="7"/></w:num></w:numbering>`
	doc := parseDocx(t, body, map[string]string{"word/numbering.xml": num})
	got := renderNode(t, doc.Node())
	for _, want := range []string{`<ol type="a">`, `<li value="3">Uno</li>`, `<li value="4">Dos</li>`, `<li value="5">Tres</li>`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestDocxTable(t *testing.T) {
	body := `<w:tbl>
		<w:tr><w:trPr><w:tblHeader/></w:trPr>
			<w:tc><w:tcPr><w:tcW w:w="2000"/></w:tcPr><w:p><w:r><w:t>Nombre</w:t></w:r></w:p></w:tc>
			<w:tc><w:p><w:r><w:t>Nota</w:t></w:r></w:p></w:tc>
		</w:tr>
		<w:tr>
			<w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p><w:r><w:t>Fila combinada</w:t></w:r></w:p></w:tc>
		</w:tr>
		<w:tr>
			<w:tc><w:tcPr><w:vMerge w:val="restart"/></w:tcPr><w:p><w:r><w:t>Alto</w:t></w:r></w:p></w:tc>
			<w:tc><w:p><w:r><w:t>Dato</w:t></w:r></w:p></w:tc>
		</w:tr>
		<w:tr>
			<w:tc><w:tcPr><w:vMerge/></w:tcPr><w:p></w:p></w:tc>
			<w:tc><w:p><w:r><w:t>Otro</w:t></w:r></w:p></w:tc>
		</w:tr>
	</w:tbl>`
	doc := parseDocx(t, body, nil)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`<table><thead><tr><th><p>Nombre</p></th><th><p>Nota</p></th></tr></thead><tbody>`,
		`<td colspan="2"><p>Fila combinada</p></td>`,
		`<td class="vmerge"></td>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestDocxImagesAndReadFile(t *testing.T) {
	body := `<w:p><w:r><w:t>Antes</w:t></w:r><w:r><w:drawing><wp:inline><wp:extent cx="1905000" cy="952500"/><wp:docPr id="1" name="figura" descr="Un paisaje"/><a:graphic><a:graphicData><pic:pic><pic:blipFill><a:blip r:embed="rId9"/></pic:blipFill></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r><w:r><w:t>Después</w:t></w:r></w:p>
		<w:p><w:r><w:drawing><wp:anchor><wp:extent cx="952500" cy="952500"/><wp:docPr id="2" name="flotante" descr="Flotante"/><a:graphic><a:graphicData><pic:pic><pic:blipFill><a:blip r:embed="rId9"/></pic:blipFill></pic:pic></a:graphicData></a:graphic></wp:anchor></w:drawing></w:r></w:p>
		<w:p><w:r><w:drawing><wp:inline><wp:extent cx="952500" cy="952500"/><wp:docPr id="3" name="vector" descr="Diagrama"/><a:graphic><a:graphicData><pic:pic><pic:blipFill><a:blip r:embed="rId8"/></pic:blipFill></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`
	extra := map[string]string{
		"word/_rels/document.xml.rels": relsXML(
			`<Relationship Id="rId9" Type="image" Target="media/image1.png"/>`,
			`<Relationship Id="rId8" Type="image" Target="media/figura.emf"/>`,
		),
	}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`<img src="word/media/image1.png" alt="Un paisaje" width="200" height="100"/>`,
		`［图：Diagrama］`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	data, err := doc.ReadFile("word/media/image1.png")
	if err != nil || len(data) == 0 {
		t.Fatalf("ReadFile: %v %d", err, len(data))
	}
	if _, err := doc.ReadFile("word/media/missing.png"); err == nil {
		t.Fatal("missing file read without error")
	}
}

func TestDocxFootnotesEndnotesAndBookmarks(t *testing.T) {
	body := `<w:p><w:bookmarkStart w:id="0" w:name="inicio"/><w:r><w:t>Texto con nota</w:t></w:r>
		<w:r><w:footnoteReference w:id="2"/></w:r>
		<w:r><w:t> y fin</w:t></w:r><w:r><w:endnoteReference w:id="1"/></w:r></w:p>
		<w:p><w:hyperlink w:anchor="inicio"><w:r><w:t>Volver</w:t></w:r></w:hyperlink>
		<w:hyperlink r:id="rId5"><w:r><w:t>Enlace externo</w:t></w:r></w:hyperlink></w:p>`
	extra := map[string]string{
		"word/footnotes.xml": `<?xml version="1.0"?><w:footnotes ` + testNS + `>
			<w:footnote w:id="2"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr><w:r><w:t>Una nota al pie</w:t></w:r></w:p></w:footnote>
		</w:footnotes>`,
		"word/endnotes.xml": `<?xml version="1.0"?><w:endnotes ` + testNS + `>
			<w:endnote w:id="1"><w:p><w:r><w:t>Nota final</w:t></w:r></w:p></w:endnote>
		</w:endnotes>`,
		"word/_rels/document.xml.rels": relsXML(`<Relationship Id="rId5" Type="hyperlink" Target="https://example.org/x" TargetMode="External"/>`),
	}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`<a id="inicio"></a>`,
		`<a href="#fn-1"><sup>1</sup></a>`,
		`<a href="#en-1"><sup>1</sup></a>`,
		`<a href="https://example.org/x">Enlace externo</a>`,
		`<p id="fn-1"><sup>1</sup> Una nota al pie</p>`,
		`<p id="en-1"><sup>1</sup> Nota final</p>`,
		`<a href="#inicio">Volver</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestDocxRevisionsFieldsMathSymbols(t *testing.T) {
	body := `<w:p>
		<w:ins w:id="1"><w:r><w:t>Se queda</w:t></w:r></w:ins>
		<w:del w:id="2"><w:r><w:delText>Se borra</w:delText></w:r></w:del>
		<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> PAGE </w:instrText></w:r>
		<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>7</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r>
		<w:r><w:sym w:font="Wingdings" w:char="F0FC"/></w:r>
		<w:r><w:t>Tab</w:t></w:r><w:r><w:tab/></w:r><w:r><w:t>después</w:t></w:r>
		<w:r><w:br/></w:r><w:r><w:t>nueva línea</w:t></w:r>
		<m:oMath><m:r><m:t>x=2</m:t></m:r></m:oMath>
	</w:p>`
	doc := parseDocx(t, body, nil)
	got := renderNode(t, doc.Node())
	for _, want := range []string{`Se queda`, `7`, `✓`, `nueva línea`, `x=2`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	for _, no := range []string{`Se borra`, `PAGE`} {
		if strings.Contains(got, no) {
			t.Fatalf("%q should not appear: %s", no, got)
		}
	}
}

func TestDocxTextStreaming(t *testing.T) {
	body := `<w:p><w:r><w:t>Uno</w:t></w:r><w:r><w:del><w:rPr/><w:delText>oculto</w:delText></w:del></w:r></w:p>
		<w:p><w:r><w:t>Dos 中文</w:t></w:r><w:r><w:tab/></w:r><w:r><w:t>fin</w:t></w:r></w:p>`
	data := buildDocx(t, map[string]string{"word/document.xml": documentXML(body)})
	path := t.TempDir() + "/texto.docx"
	if err := writeFile(path, data); err != nil {
		t.Fatal(err)
	}
	text, err := Text(path)
	if err != nil {
		t.Fatal(err)
	}
	if text != "Uno\nDos 中文\tfin" {
		t.Fatalf("text = %q", text)
	}
}

func TestDocxErrors(t *testing.T) {
	ole := make([]byte, 600)
	copy(ole, oleMagic)
	if _, err := Parse(ole, "secreto.docx"); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("encrypted = %v", err)
	}
	if _, err := Parse(ole, "viejo.doc"); !errors.Is(err, ErrLegacy) {
		t.Fatalf("legacy = %v", err)
	}
	if _, err := Parse([]byte("not a zip"), "roto.docx"); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt = %v", err)
	}
	empty := buildDocx(t, map[string]string{"word/document.xml": ""})
	if _, err := Parse(empty, "vacio.docx"); err == nil {
		t.Fatal("empty document parsed")
	}
	if _, err := TextReader(bytes.NewReader(ole), int64(len(ole)), "x.doc"); !errors.Is(err, ErrLegacy) {
		t.Fatalf("legacy text = %v", err)
	}
}

func TestDocxDeterministic(t *testing.T) {
	body := listPara(1, 0, "Uno") + `<w:p><w:r><w:t>Medio</w:t></w:r></w:p>` + listPara(1, 0, "Dos")
	extra := map[string]string{"word/numbering.xml": numberingXML()}
	first := renderNode(t, parseDocx(t, body, extra).Node())
	for i := 0; i < 3; i++ {
		again := renderNode(t, parseDocx(t, body, extra).Node())
		if again != first {
			t.Fatalf("node tree differs between runs:\n%s\n---\n%s", first, again)
		}
	}
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o644)
}

func TestDocxMoreFormatting(t *testing.T) {
	body := `<w:p><w:r><w:t>Antes</w:t></w:r><w:r><w:br w:type="page"/></w:r></w:p>
		<w:p><w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:t>2</w:t></w:r><w:r><w:rPr><w:vertAlign w:val="subscript"/></w:rPr><w:t>3</w:t></w:r><w:r><w:rPr><w:smallCaps/></w:rPr><w:t>caps</w:t></w:r></w:p>
		<w:p><w:commentRangeStart w:id="0"/><w:r><w:t>Con comentario</w:t></w:r><w:commentRangeEnd w:id="0"/><w:r><w:commentReference w:id="0"/></w:r></w:p>
		<w:p><w:r><w:drawing><wp:inline><wp:extent cx="952500" cy="952500"/><w:txbxContent><w:p><w:r><w:t>Texto en cuadro</w:t></w:r></w:p></w:txbxContent></wp:inline></w:drawing></w:r><w:r><w:t>Cuerpo</w:t></w:r></w:p>`
	extra := map[string]string{
		"word/header1.xml": `<?xml version="1.0"?><w:hdr ` + testNS + `><w:p><w:r><w:t>Cabecera oculta</w:t></w:r></w:p></w:hdr>`,
	}
	doc := parseDocx(t, body, extra)
	got := renderNode(t, doc.Node())
	for _, want := range []string{
		`break-before:page`,
		`vertical-align:super">2`,
		`vertical-align:sub">3`,
		`font-variant:small-caps">caps`,
		`Con comentario`,
		`Texto en cuadro`,
		`Cuerpo`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	for _, no := range []string{"Cabecera oculta", "comment"} {
		if strings.Contains(got, no) {
			t.Fatalf("%q should not appear: %s", no, got)
		}
	}
}

func TestDocxFeatureTable(t *testing.T) {
	styles := `<?xml version="1.0"?><w:styles ` + testNS + `>
		<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="20"/></w:rPr></w:rPrDefault></w:docDefaults>
		<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style>
		<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/></w:style>
	</w:styles>`
	numbering := `<?xml version="1.0"?><w:numbering ` + testNS + `>
		<w:abstractNum w:abstractNumId="0">
			<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="upperRoman"/><w:lvlText w:val="%1."/></w:lvl>
		</w:abstractNum>
		<w:abstractNum w:abstractNumId="1">
			<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/></w:lvl>
		</w:abstractNum>
		<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>
		<w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>
	</w:numbering>`
	rels := relsXML(
		`<Relationship Id="rIdImg" Type="image" Target="media/image1.png"/>`,
		`<Relationship Id="rIdUrl" Type="hyperlink" Target="https://example.org" TargetMode="External"/>`,
	)
	cases := []struct {
		name     string
		body     string
		wants    []string
		notWants []string
	}{
		{
			name:  "bold italic underline strike",
			body:  `<w:p><w:r><w:rPr><w:b/><w:i/><w:u w:val="double"/><w:dstrike/></w:rPr><w:t>x</w:t></w:r></w:p>`,
			wants: []string{`font-weight:bold`, `font-style:italic`, `text-decoration:underline line-through`},
		},
		{
			name:  "super sub smallcaps",
			body:  `<w:p><w:r><w:rPr><w:vertAlign w:val="superscript"/></w:rPr><w:t>a</w:t></w:r><w:r><w:rPr><w:vertAlign w:val="subscript"/></w:rPr><w:t>b</w:t></w:r><w:r><w:rPr><w:smallCaps/></w:rPr><w:t>c</w:t></w:r></w:p>`,
			wants: []string{`vertical-align:super`, `vertical-align:sub`, `font-variant:small-caps`},
		},
		{
			name:  "size color align indent",
			body:  `<w:p><w:pPr><w:jc w:val="both"/><w:ind w:left="480" w:hanging="240"/></w:pPr><w:r><w:rPr><w:sz w:val="30"/><w:color w:val="00A000"/></w:rPr><w:t>x</w:t></w:r></w:p>`,
			wants: []string{`text-align:justify`, `margin-left:2.00em`, `text-indent:-1.00em`, `font-size:1.500em`, `color:#00A000`},
		},
		{
			name:  "page break",
			body:  `<w:p><w:r><w:t>a</w:t></w:r><w:r><w:br w:type="page"/></w:r></w:p><w:p><w:r><w:t>b</w:t></w:r></w:p>`,
			wants: []string{`<p style="break-before:page">b</p>`},
		},
		{
			name:  "heading by outline level",
			body:  `<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>T</w:t></w:r></w:p>`,
			wants: []string{`<h2 id="doc-heading-1">T</h2>`},
		},
		{
			name:  "roman list",
			body:  listPara(1, 0, "uno") + listPara(1, 0, "dos"),
			wants: []string{`<ol type="I">`, `<li value="1">uno</li>`, `<li value="2">dos</li>`},
		},
		{
			name:  "bullet list",
			body:  listPara(2, 0, "viñeta"),
			wants: []string{`<ul><li>viñeta</li></ul>`},
		},
		{
			name:  "external link and bookmark",
			body:  `<w:p><w:bookmarkStart w:id="1" w:name="marca"/><w:hyperlink r:id="rIdUrl"><w:r><w:t>fuera</w:t></w:r></w:hyperlink></w:p>`,
			wants: []string{`<a id="marca"></a>`, `<a href="https://example.org">fuera</a>`},
		},
		{
			name:     "revision and field",
			body:     `<w:p><w:del><w:r><w:delText>borrado</w:delText></w:r></w:del><w:ins><w:r><w:t>nuevo</w:t></w:r></w:ins><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText>DATE</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>2026</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`,
			wants:    []string{`nuevo`, `2026`},
			notWants: []string{`borrado`, `DATE`},
		},
		{
			name:  "symbol tab break math",
			body:  `<w:p><w:r><w:sym w:char="F0A7"/></w:r><w:r><w:tab/></w:r><w:r><w:t>a</w:t></w:r><w:r><w:br/></w:r><w:r><w:t>b</w:t></w:r><m:oMath><m:r><m:t>y=mx+b</m:t></m:r></m:oMath></w:p>`,
			wants: []string{`▪`, `y=mx+b`},
		},
		{
			name:  "textbox",
			body:  `<w:p><w:r><w:t>cuerpo</w:t></w:r><w:r><w:drawing><w:txbxContent><w:p><w:r><w:t>cuadro</w:t></w:r></w:p></w:txbxContent></w:drawing></w:r></w:p>`,
			wants: []string{`cuerpo`, `cuadro`},
		},
		{
			name:     "comment ignored",
			body:     `<w:p><w:commentRangeStart w:id="1"/><w:r><w:t>texto</w:t></w:r><w:commentRangeEnd w:id="1"/><w:r><w:commentReference w:id="1"/></w:r></w:p>`,
			wants:    []string{`texto`},
			notWants: []string{`comment`},
		},
		{
			name:  "image inline",
			body:  `<w:p><w:r><w:t>x</w:t></w:r><w:r><w:drawing><wp:inline><wp:extent cx="190500" cy="95250"/><wp:docPr id="1" name="n" descr="d"/><a:graphic><a:graphicData><pic:pic><pic:blipFill><a:blip r:embed="rIdImg"/></pic:blipFill></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
			wants: []string{`<img src="word/media/image1.png" alt="d" width="20" height="10"/>`},
		},
		{
			name:  "footnote",
			body:  `<w:p><w:r><w:t>x</w:t></w:r><w:r><w:footnoteReference w:id="1"/></w:r></w:p>`,
			wants: []string{`<a href="#fn-1"><sup>1</sup></a>`, `<p id="fn-1"><sup>1</sup> nota</p>`},
		},
		{
			name:  "table merge",
			body:  `<w:tbl><w:tr><w:tc><w:p><w:r><w:t>A</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>B</w:t></w:r></w:p></w:tc></w:tr><w:tr><w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p><w:r><w:t>C</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`,
			wants: []string{`<table><thead><tr><th><p>A</p></th><th><p>B</p></th></tr></thead><tbody><tr><td colspan="2"><p>C</p></td></tr></tbody></table>`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			extra := map[string]string{"word/styles.xml": styles, "word/numbering.xml": numbering, "word/_rels/document.xml.rels": rels}
			if tc.name == "footnote" {
				extra["word/footnotes.xml"] = `<?xml version="1.0"?><w:footnotes ` + testNS + `><w:footnote w:id="1"><w:p><w:r><w:t>nota</w:t></w:r></w:p></w:footnote></w:footnotes>`
			}
			doc := parseDocx(t, tc.body, extra)
			got := renderNode(t, doc.Node())
			for _, want := range tc.wants {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}
			for _, no := range tc.notWants {
				if strings.Contains(got, no) {
					t.Fatalf("%q should not appear in %s", no, got)
				}
			}
		})
	}
}

func TestDocxListKeepsParagraphAlign(t *testing.T) {
	body := `<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="2"/></w:numPr><w:jc w:val="both"/></w:pPr><w:r><w:t>Uno</w:t></w:r></w:p>`
	doc := parseDocx(t, body, map[string]string{"word/numbering.xml": numberingXML()})
	got := renderNode(t, doc.Node())
	if !strings.Contains(got, `<li style="text-align:justify">Uno</li>`) {
		t.Fatalf("list align missing: %s", got)
	}
}

func TestDocxHighlightBackground(t *testing.T) {
	body := `<w:p><w:r><w:rPr><w:highlight w:val="yellow"/></w:rPr><w:t>Marcado</w:t></w:r></w:p>`
	doc := parseDocx(t, body, nil)
	got := renderNode(t, doc.Node())
	if !strings.Contains(got, "background-color:#FFFF00") {
		t.Fatalf("highlight missing: %s", got)
	}
}
