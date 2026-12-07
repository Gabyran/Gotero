package app

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/flowdoc"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

const docxContentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

const fileTestNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"`

func buildDocxAttachment(t *testing.T, body string, extra map[string]string) []byte {
	t.Helper()
	parts := map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document ` + fileTestNS + `><w:body>` + body + `</w:body></w:document>`,
		"docProps/core.xml": `<?xml version="1.0" encoding="UTF-8"?><cp:coreProperties ` + fileTestNS + `><dc:title>Informe de prueba</dc:title><dc:creator>Ana</dc:creator></cp:coreProperties>`,
	}
	for k, v := range extra {
		parts[k] = v
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func richDocxBody() string {
	return `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Primera parte</w:t></w:r></w:p>
		<w:p><w:pPr><w:pStyle w:val="Heading2"/></w:pPr><w:r><w:t>中文标题</w:t></w:r></w:p>
		<w:p><w:r><w:t>Texto con </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>negrita</w:t></w:r><w:r><w:t> y palabra clave.</w:t></w:r></w:p>
		<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Uno</w:t></w:r></w:p>
		<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Dos</w:t></w:r></w:p>`
}

func richDocxStyles() string {
	return `<?xml version="1.0"?><w:styles ` + fileTestNS + `>
		<w:docDefaults><w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault></w:docDefaults>
		<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style>
		<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/></w:style>
	</w:styles>`
}

func richDocxNumbering() string {
	return `<?xml version="1.0"?><w:numbering ` + fileTestNS + `>
		<w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl></w:abstractNum>
		<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>
	</w:numbering>`
}

func writeAttachment(t *testing.T, a *App, book connector.Item, name string, data []byte, ct string) (int64, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       name,
		LinkMode:    "linked_file",
		ContentType: ct,
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return flowSavedItemID(t, a, saved[0].Key), path
}

func openFlowAttachment(t *testing.T, a *App, id int64, ct string) *flowReader {
	t.Helper()
	a.openAttachment(id, ct)
	tab := a.tabs().cur
	if tab != nil && tab.flow != nil {
		return tab.flow
	}
	rows, err := a.st.Query(`SELECT key, title FROM items WHERE id=?`, id)
	if err != nil || !rows.Next() {
		needsWP(t, "WP-3a", "openAttachment")
	}
	tab = &readerTab{att: id, key: rows.Str("key"), title: rows.Str("title")}
	f, err := a.loadFlowTab(tab)
	if err != nil {
		t.Fatalf("loadFlowTab: %v", err)
	}
	if title := f.displayTitle(); title != "" {
		tab.title = title
	}
	tab.flow = f
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab
	t.Cleanup(f.close)
	return f
}

func TestFlowDocxAttachmentTab(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Pérez", "2020")
	data := buildDocxAttachment(t, richDocxBody(), map[string]string{
		"word/styles.xml":    richDocxStyles(),
		"word/numbering.xml": richDocxNumbering(),
	})
	id, _ := writeAttachment(t, a, book, "informe.docx", data, docxContentType)
	r := openFlowAttachment(t, a, id, docxContentType)

	if r.chapterCount() != 1 {
		t.Fatalf("chapters = %d", r.chapterCount())
	}
	if tab := a.tabs().cur; tab.title != "Informe de prueba" {
		t.Fatalf("tab title = %q", tab.title)
	}
	blocks := r.blocks()
	if len(blocks) < 5 || blocks[0].Kind != flowdoc.KindHeading || blocks[1].Kind != flowdoc.KindHeading {
		t.Fatalf("blocks = %d, first kinds %v %v", len(blocks), blocks[0].Kind, blocks[1].Kind)
	}
	if len(r.toc) != 2 || r.toc[0].Title != "Primera parte" || r.toc[1].Title != "中文标题" {
		t.Fatalf("toc = %+v", r.toc)
	}
	r.tocJump(1)
	if r.jump == nil || r.jump.Block <= 0 {
		t.Fatalf("jump = %+v", r.jump)
	}
	target := r.jump.Block
	if !strings.Contains(blockText(blocks[target]), "中文标题") && !strings.Contains(blockText(blocks[target-1]), "中文标题") {
		t.Fatalf("toc jump landed on %q", blockText(blocks[target]))
	}
	r.query = "palabra"
	r.runSearch()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n == 0 {
		t.Fatal("search found nothing")
	}
	if a.activeReader() != nil {
		t.Fatal("activeReader should be nil")
	}
	tt := newV1Tester(t, r.view, 1200, 800)
	flowSettle(tt, 6)
	if !tt.HasText("Primera parte") {
		t.Fatalf("title not drawn: %v", tt.Texts())
	}
	a.syncFileMenu()
	a.readerCmd(func(*nativeReader) { t.Fatal("command ran on a docx tab") })
}

func TestFlowDocxReadingPosition(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Pérez", "2020")
	data := buildDocxAttachment(t, richDocxBody(), map[string]string{
		"word/styles.xml":    richDocxStyles(),
		"word/numbering.xml": richDocxNumbering(),
	})
	id, _ := writeAttachment(t, a, book, "informe.docx", data, docxContentType)
	r := openFlowAttachment(t, a, id, docxContentType)
	r.jump = &flowPos{Chapter: 0, Block: 3}
	r.saveState()
	again, err := a.loadFlowTab(a.tabs().cur)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.close)
	if again.jump == nil || again.jump.Block != 3 {
		t.Fatalf("restored position = %+v", again.jump)
	}
}

func TestFlowDocxErrorPages(t *testing.T) {
	ole := make([]byte, 512)
	copy(ole, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	cases := []struct {
		name string
		data []byte
		ct   string
		want string
	}{
		{"roto.docx", []byte("esto no es un zip"), docxContentType, "文件打不开或已损坏"},
		{"secreto.docx", ole, docxContentType, "这个文档加了密码"},
		{"viejo.doc", ole, "application/msword", "老版本的 .doc 格式暂不支持"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := flowTestApp(t)
			book := putBook(t, a, "Libro", "Pérez", "2020")
			id, _ := writeAttachment(t, a, book, tc.name, tc.data, tc.ct)
			r := openFlowAttachment(t, a, id, tc.ct)
			if r.failure == nil {
				t.Fatalf("no failure page for %s", tc.name)
			}
			if r.failure.Title != tc.want {
				t.Fatalf("failure = %q, want %q", r.failure.Title, tc.want)
			}
			tt := newV1Tester(t, r.view, 900, 600)
			flowSettle(tt, 6)
			if !tt.HasText("用系统默认应用打开") {
				t.Fatalf("no system button: %v", tt.Texts())
			}
		})
	}
}

func TestFlowMarkdownAttachmentTab(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Notas", "Ruiz", "2021")
	md := "---\ntitle: Nota de trabajo\n---\n\n# Introducción\n\nUn párrafo con **negrita** y `código`.\n\n## Detalles\n\n- uno\n- dos\n\n| a | b |\n| - | - |\n| 1 | 2 |\n"
	id, path := writeAttachment(t, a, book, "nota.md", []byte(md), "text/markdown")
	r := openFlowAttachment(t, a, id, "text/markdown")
	if tab := a.tabs().cur; tab.title != "Nota de trabajo" {
		t.Fatalf("tab title = %q", tab.title)
	}
	if len(r.toc) != 2 || r.toc[0].Title != "Introducción" {
		t.Fatalf("toc = %+v", r.toc)
	}
	blocks := r.blocks()
	if len(blocks) < 7 || blocks[0].Kind != flowdoc.KindHeading {
		t.Fatalf("blocks = %d", len(blocks))
	}
	var hasTable bool
	for _, b := range blocks {
		if b.Kind == flowdoc.KindTableRow && len(b.Cells) == 2 {
			hasTable = true
		}
	}
	if !hasTable {
		t.Fatalf("table not parsed: %+v", blocks)
	}
	r.query = "código"
	r.runSearch()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n == 0 {
		t.Fatal("search found nothing")
	}

	r.jump = &flowPos{Chapter: 0, Block: 2}
	r.saveState()
	before := len(r.blocks())
	time.Sleep(20 * time.Millisecond)
	updated := md + "\n## Nueva sección\n\nOtro párrafo.\n"
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	r.statAt = time.Now().Add(-2 * time.Second)
	after := len(r.blocks())
	if after <= before {
		t.Fatalf("file did not reload: %d -> %d", before, after)
	}
	if r.jump == nil || r.jump.Block != 2 {
		t.Fatalf("reading position lost: %+v", r.jump)
	}
	if !strings.Contains(r.status, "重新载入") {
		t.Fatalf("status = %q", r.status)
	}
}

func TestFlowMarkdownRelativeImageAndLink(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Notas", "Ruiz", "2021")
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "principal.md")
	if err := os.WriteFile(mdPath, []byte("![falta](nada.png)\n\n![ok](foto.png)\n\n[otra](segunda.md)\n\n[externa](https://example.org)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	if err := os.WriteFile(filepath.Join(dir, "foto.png"), img, 0o644); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "segunda.md")
	if err := os.WriteFile(second, []byte("# Segunda\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "attachment", ParentItem: book.Key, Title: "principal.md", LinkMode: "linked_file", ContentType: "text/markdown", Extra: map[string]any{"path": mdPath}},
		{ItemType: "attachment", ParentItem: book.Key, Title: "segunda.md", LinkMode: "linked_file", ContentType: "text/markdown", Extra: map[string]any{"path": second}},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := flowSavedItemID(t, a, saved[0].Key)
	r := openFlowAttachment(t, a, id, "text/markdown")
	var external []string
	r.opts.OpenURL = func(u string) { external = append(external, u) }
	var opened []string
	r.opts.OpenAttachment = func(key string) { opened = append(opened, key) }
	r.followLink("segunda.md")
	if len(opened) != 1 || opened[0] != saved[1].Key {
		t.Fatalf("sibling link opened %v, want %q", opened, saved[1].Key)
	}
	r.followLink("https://example.org")
	if len(external) != 1 {
		t.Fatalf("external link = %v", external)
	}
	if len(r.blocks()) < 4 {
		t.Fatalf("blocks = %d", len(r.blocks()))
	}
}

func TestFlowDocxAndMarkdownSystemHandlerPrefs(t *testing.T) {
	a := flowTestApp(t)
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	book := putBook(t, a, "Libro", "Pérez", "2020")
	docxData := buildDocxAttachment(t, `<w:p><w:r><w:t>Hola</w:t></w:r></w:p>`, nil)
	docxID, docxPath := writeAttachment(t, a, book, "carta.docx", docxData, docxContentType)
	mdID, mdPath := writeAttachment(t, a, book, "nota.md", []byte("# Nota\n"), "text/markdown")

	if a.docxOpensInSystem() || a.markdownOpensInSystem() {
		t.Fatal("docx and markdown must default to the reader")
	}
	a.openAttachment(docxID, docxContentType)
	a.openAttachment(mdID, "text/markdown")
	if len(opened) != 0 {
		t.Fatalf("opened externally without the pref: %v", opened)
	}
	a.closeAllTabs()

	if err := a.st.SetPref(prefDocxHandler, "system"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefMarkdownHandler, "system"); err != nil {
		t.Fatal(err)
	}
	a.openAttachment(docxID, docxContentType)
	if a.tabs().cur == nil && len(opened) == 0 {
		needsWP(t, "WP-3a", "openAttachment")
	}
	a.openAttachment(mdID, "text/markdown")
	if len(opened) != 2 || opened[0] != docxPath || opened[1] != mdPath {
		t.Fatalf("opened %v, want %q and %q", opened, docxPath, mdPath)
	}
}

func TestFlowDocxAnnotationsStayLocal(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Pérez", "2020")
	data := buildDocxAttachment(t, richDocxBody(), map[string]string{
		"word/styles.xml":    richDocxStyles(),
		"word/numbering.xml": richDocxNumbering(),
	})
	id, _ := writeAttachment(t, a, book, "informe.docx", data, docxContentType)
	openFlowAttachment(t, a, id, docxContentType)
	tab := a.tabs().cur
	if tab == nil || tab.flow == nil {
		t.Fatal("no docx tab")
	}
	key := "ANNDOCX01"
	err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     key,
		Library: reader.Library{Type: "user", ID: 1},
		Data: reader.AnnotationData{
			Key: key, ItemType: "annotation", ParentItem: tab.key,
			AnnotationType: "highlight", AnnotationText: "texto",
			AnnotationPosition: `{"type":"CssSelector","value":"body > p:nth-child(1)"}`,
			Tags:               []reader.Tag{},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := a.st.Annotations(context.Background(), tab.key)
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations = %d, %v", len(list), err)
	}
	rows, err := a.st.Query(`SELECT COUNT(*) AS n FROM sync_object WHERE key=?`, key)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() && rows.Int("n") != 0 {
		t.Fatalf("annotation entered the sync queue: %d", rows.Int("n"))
	}
	keys, err := a.st.UnsyncedKeys(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k == key {
			t.Fatal("annotation would be uploaded to Zotero")
		}
	}
}

func TestFlowDocxAnnotationRoundTrip(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Pérez", "2020")
	data := buildDocxAttachment(t, richDocxBody(), map[string]string{
		"word/styles.xml":    richDocxStyles(),
		"word/numbering.xml": richDocxNumbering(),
	})
	id, _ := writeAttachment(t, a, book, "informe.docx", data, docxContentType)
	r := openFlowAttachment(t, a, id, docxContentType)
	blocks := r.blocks()
	idx := -1
	for i, b := range blocks {
		if strings.Contains(blockText(b), "palabra") {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("text block not found")
	}
	from := blocks[idx].Start + 6
	to := from + 7
	pos, sortIndex, _, ok := r.positionForParts([]flowSelPart{{Block: idx, Start: 6, End: 13, DocStart: from, DocEnd: to}})
	if !ok || pos == "" {
		t.Fatalf("position = %q", pos)
	}
	key := "ANNDOCX02"
	if err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     key,
		Library: reader.Library{Type: "user", ID: 1},
		Data: reader.AnnotationData{
			Key: key, ItemType: "annotation", ParentItem: a.tabs().cur.key,
			AnnotationType: "highlight", AnnotationText: "palabra",
			AnnotationPosition: pos, AnnotationSortIndex: sortIndex, Tags: []reader.Tag{},
		},
	}); err != nil {
		t.Fatal(err)
	}
	again, err := a.loadFlowTab(a.tabs().cur)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.close)
	if len(again.annots) != 1 {
		t.Fatalf("annotations = %d", len(again.annots))
	}
	ann := again.annots[0]
	again.resolveAnnot(&ann)
	if !ann.resolved || ann.end <= ann.start {
		t.Fatalf("annotation not resolved: %+v", ann)
	}
	if got := again.annots[0].Type; got != "highlight" {
		t.Fatalf("type = %q", got)
	}
}

func TestFlowDocxAndMarkdownFallbackTitles(t *testing.T) {
	a := flowTestApp(t)
	if err := a.st.SetPref(prefReaderTabTitle, "filename"); err != nil {
		t.Fatal(err)
	}
	book := putBook(t, a, "Libro", "Pérez", "2020")
	docxData := buildDocxAttachment(t, `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Solo un encabezado</w:t></w:r></w:p>`, map[string]string{
		"docProps/core.xml":  "",
		"word/styles.xml":    richDocxStyles(),
		"word/numbering.xml": richDocxNumbering(),
	})
	id, _ := writeAttachment(t, a, book, "sin-titulo.docx", docxData, docxContentType)
	a.openAttachment(id, docxContentType)
	if a.tabs().cur == nil {
		needsWP(t, "WP-3a", "openAttachment")
	}
	if tab := a.tabs().cur; tab == nil || !strings.Contains(tab.title, "sin-titulo") {
		t.Fatalf("docx tab title = %q", tab.title)
	}
	a.closeAllTabs()

	mdID, _ := writeAttachment(t, a, book, "sin-titulo.md", []byte("## Solo subtítulo\n\ntexto\n"), "text/markdown")
	a.openAttachment(mdID, "text/markdown")
	if tab := a.tabs().cur; tab == nil || !strings.Contains(tab.title, "sin-titulo") {
		t.Fatalf("md tab title = %q", tab.title)
	}
}

func TestFlowLegacyDocConverts(t *testing.T) {
	tool, err := exec.LookPath("textutil")
	if runtime.GOOS != "darwin" || err != nil {
		t.Skip("需要 macOS 的 textutil")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "origen.html")
	if err := os.WriteFile(src, []byte("<html><head><meta charset=\"utf-8\"></head><body><h1>Título viejo</h1><p>Un párrafo en formato doc.</p></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "viejo.doc")
	if err := exec.Command(tool, "-convert", "doc", "-output", out, src).Run(); err != nil {
		t.Skipf("textutil no pudo crear el .doc: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Pérez", "2020")
	id, _ := writeAttachment(t, a, book, "viejo.doc", data, "application/msword")
	r := openFlowAttachment(t, a, id, "application/msword")
	if r.failure != nil {
		t.Fatalf("falló: %q", r.failure.Title)
	}
	tt := newV1Tester(t, r.view, 900, 600)
	flowSettle(tt, 6)
	if !tt.HasText("Un párrafo en formato doc.") {
		t.Fatalf("no se ve el texto: %v", tt.Texts())
	}
}
