package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/flowdoc"
	"gotero/internal/reader"
)

type flowTestChapter struct {
	title string
	body  string
}

func buildFlowEPUB(t *testing.T, chapters []flowTestChapter) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, data string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	put("mimetype", "application/epub+zip")
	put("META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	var manifest, spine, nav strings.Builder
	manifest.WriteString(`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`)
	manifest.WriteString(`<item id="css" href="style.css" media-type="text/css"/>`)
	nav.WriteString(`<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>目录</title></head><body><nav epub:type="toc"><ol>`)
	for i, ch := range chapters {
		id := fmt.Sprintf("ch%d", i+1)
		manifest.WriteString(fmt.Sprintf(`<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`, id, id))
		spine.WriteString(fmt.Sprintf(`<itemref idref="%s"/>`, id))
		nav.WriteString(fmt.Sprintf(`<li><a href="%s.xhtml">%s</a></li>`, id, ch.title))
		put("OEBPS/"+id+".xhtml", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>%s</title><link rel="stylesheet" type="text/css" href="style.css"/></head>
<body><h1>%s</h1>%s</body></html>`, ch.title, ch.title, ch.body))
	}
	nav.WriteString(`</ol></nav></body></html>`)
	put("OEBPS/nav.xhtml", nav.String())
	put("OEBPS/style.css", `body { font-family: serif; } p { margin: 0 0 1em; text-align: justify; }`)
	put("OEBPS/content.opf", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">urn:test:flow</dc:identifier><dc:title>Prueba</dc:title><dc:language>es</dc:language></metadata>
<manifest>%s</manifest><spine>%s</spine></package>`, manifest.String(), spine.String()))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildFlowEncryptedEPUB(t *testing.T) []byte {
	t.Helper()
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>Hola</p>"}})
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(w, rc)
		rc.Close()
	}
	w, err := zw.Create("META-INF/encryption.xml")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(`<?xml version="1.0"?><encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#"><enc:EncryptedData><enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/></enc:EncryptedData></encryption>`))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type flowTestStore struct {
	prefs  map[string]string
	annots *reader.MemoryAnnotations
}

func newFlowTestStore() *flowTestStore {
	return &flowTestStore{prefs: map[string]string{}, annots: reader.NewMemoryAnnotations()}
}

func (s *flowTestStore) pref(key, def string) string {
	if v, ok := s.prefs[key]; ok {
		return v
	}
	return def
}

func (s *flowTestStore) setPref(key, val string) error {
	s.prefs[key] = val
	return nil
}

func flowReaderFor(t *testing.T, data []byte, ct string, store *flowTestStore) *flowReader {
	t.Helper()
	if store == nil {
		store = newFlowTestStore()
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "attachment")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := newFlowReader(flowOptions{
		Key:         "ATTFLOW1",
		Title:       "prueba",
		ContentType: ct,
		Store:       store.annots,
		ViewState:   store.annots,
		Pref:        store.pref,
		PrefSet:     store.setPref,
		Open: func() (io.ReadSeekCloser, error) {
			return os.Open(path)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	return r
}

func flowSettle(tt *ui.Tester, rounds int) {
	for i := 0; i < rounds; i++ {
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func sampleEPUB(t *testing.T) []byte {
	return buildFlowEPUB(t, []flowTestChapter{
		{title: "Nuestra América", body: "<p>Cree el aldeano vanidoso que el mundo entero es su aldea.</p><p>Lo que quede de aldea en América ha de despertar.</p>"},
		{title: "Madre América", body: "<p>El continente, sacudido y desarmado.</p><p>Seamos breves y sinceros.</p>"},
		{title: "Tres héroes", body: "<p>Bolívar, el genio de la acción.</p><p>San Martín, el genio de la modestia.</p>"},
	})
}

func sampleSnapshot(t *testing.T) []byte {
	return []byte(`<!doctype html><html><head><title>Modernismo</title></head><body>
<article><h1>Modernismo</h1>
<p>El <b>modernismo</b> fue un movimiento literario.</p>
<h2>Orígenes</h2>
<p>Se suele tomar la publicación de <i>Azul...</i> en 1888.</p>
<h2>Temas</h2>
<p>Ambigüedad creativa y refinamiento.</p></article></body></html>`)
}

func TestFlowEPUBBlocksAndLazyChapters(t *testing.T) {
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", nil)
	if r.chapterCount() != 3 {
		t.Fatalf("chapters = %d, want 3", r.chapterCount())
	}
	blocks := r.blocks()
	if len(blocks) < 3 {
		t.Fatalf("blocks = %d, want at least 3", len(blocks))
	}
	if blocks[0].Kind != 1 {
		t.Fatalf("first block kind = %v, want heading", blocks[0].Kind)
	}
	if !strings.Contains(blockText(blocks[1]), "aldeano") {
		t.Fatalf("second block = %q", blockText(blocks[1]))
	}
	if got := len(r.docs); got != 1 {
		t.Fatalf("parsed chapters at open = %d, want 1", got)
	}
	if len(r.toc) != 3 {
		t.Fatalf("toc entries = %d, want 3", len(r.toc))
	}
	r.tocJump(2)
	if r.cur != 2 {
		t.Fatalf("chapter after jump = %d, want 2", r.cur)
	}
	if got := len(r.docs); got < 2 {
		t.Fatalf("parsed chapters after jump = %d", got)
	}
	if blockText(r.blocks()[1]) == "" {
		t.Fatal("chapter 3 has no text")
	}
	if !strings.Contains(r.progressText(), "第 3 / 3 章") {
		t.Fatalf("progress = %q", r.progressText())
	}
}

func TestFlowSnapshotHeadingsBuildTOC(t *testing.T) {
	r := flowReaderFor(t, sampleSnapshot(t), "text/html", nil)
	if r.chapterCount() != 1 {
		t.Fatalf("chapters = %d", r.chapterCount())
	}
	if len(r.toc) != 3 {
		t.Fatalf("toc = %d entries, want 3", len(r.toc))
	}
	r.tocJump(2)
	if r.jump == nil || r.jump.Block <= 0 {
		t.Fatalf("pending = %+v", r.jump)
	}
	blocks := r.blocks()
	target := r.jump.Block
	if !strings.Contains(blockText(blocks[target]), "Temas") && !strings.Contains(blockText(blocks[target-1]), "Temas") {
		t.Fatalf("jump landed on %q", blockText(blocks[target]))
	}
}

func longFlowEPUB(t *testing.T) []byte {
	var body strings.Builder
	for i := 0; i < 24; i++ {
		body.WriteString(fmt.Sprintf("<p>Párrafo número %d. Trincheras de ideas valen más que trincheras de piedra, y los pueblos que no se conocen han de darse prisa para conocerse.</p>", i))
	}
	return buildFlowEPUB(t, []flowTestChapter{{title: "Largo", body: body.String()}})
}

func TestFlowAppearancePrefsAndPosition(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, longFlowEPUB(t), "application/epub+zip", store)
	tt := newV1Tester(t, r.view, 1100, 780)
	flowSettle(tt, 8)
	before := r.scrollState().Y()
	tt.Scroll(ui.Point{X: 550, Y: 400}, 0, 900)
	flowSettle(tt, 8)
	if r.scrollState().Y() <= before {
		t.Fatalf("wheel did not scroll: %v -> %v", before, r.scrollState().Y())
	}
	top := r.currentPos().Block
	r.setFontSize(23)
	flowSettle(tt, 10)
	if got := store.pref(prefFlowFont, ""); got != "23" {
		t.Fatalf("font pref = %q", got)
	}
	if got := r.currentPos().Block; got != top {
		t.Fatalf("position moved from block %d to %d", top, got)
	}
	if r.fontSize != 23 {
		t.Fatalf("font size = %v", r.fontSize)
	}
	r.changeAppearance(func() {
		r.lineMode = 2
		r.setPref(prefFlowLine, "2")
	})
	if got := store.pref(prefFlowLine, ""); got != "2" {
		t.Fatalf("line pref = %q", got)
	}
	r.changeAppearance(func() {
		r.widthMode = 0
		r.setPref(prefFlowWidth, "0")
	})
	if got := store.pref(prefFlowWidth, ""); got != "0" {
		t.Fatalf("width pref = %q", got)
	}
	again := flowReaderFor(t, longFlowEPUB(t), "application/epub+zip", store)
	if again.fontSize != 23 || again.lineMode != 2 || again.widthMode != 0 {
		t.Fatalf("prefs not restored: %v %v %v", again.fontSize, again.lineMode, again.widthMode)
	}
}

func TestFlowStateRoundTrip(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	r.cur = 1
	r.chapterAt(1)
	r.jump = &flowPos{Chapter: 1, Block: 1}
	r.saveState()
	again := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	if again.cur != 1 {
		t.Fatalf("chapter = %d, want 1", again.cur)
	}
	if again.jump == nil || again.jump.Block != 1 {
		t.Fatalf("pending = %+v", again.jump)
	}
	raw, err := store.annots.ViewState(context.Background(), "ATTFLOW1")
	if err != nil {
		t.Fatal(err)
	}
	var st flowState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if st.Chapter != 1 || st.Block != 1 {
		t.Fatalf("state = %+v", st)
	}
	if !strings.HasPrefix(st.CFI, "epubcfi(") {
		t.Fatalf("cfi = %q", st.CFI)
	}
	if _, _, _, err := again.book.ResolveCFI(st.CFI); err != nil {
		t.Fatalf("saved cfi does not resolve: %v", err)
	}
}

func TestFlowFindAcrossChapters(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>nube de ideas</p>"},
		{title: "Dos", body: "<p>sin ideas</p>"},
		{title: "Tres", body: "<p>una idea enérgica</p>"},
	})
	r := flowReaderFor(t, data, "application/epub+zip", nil)
	r.query = "ideas"
	r.runSearch()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if r.searchDone() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !r.searchDone() {
		t.Fatal("search did not finish")
	}
	n, _ := r.hitCount()
	if n != 2 {
		t.Fatalf("hits = %d, want 2", n)
	}
	hits := r.hitList()
	if hits[0].Chapter != 0 || hits[1].Chapter != 1 {
		t.Fatalf("hit chapters = %d %d", hits[0].Chapter, hits[1].Chapter)
	}
	r.stepHit(1)
	if label := r.hitLabel(); label != "2 / 2" {
		t.Fatalf("label = %q", label)
	}
}

func TestFlowEPUBAnnotationResolves(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	ch := r.chapterAt(0)
	block := ch.doc.Blocks[1]
	off := block.Start + 5
	node, noff, ok := ch.doc.NodeAt(off)
	if !ok {
		t.Fatal("no node at offset")
	}
	cfi := r.book.CFIFromPosition(ch.spine, ch.node, node, noff)
	pos := map[string]any{"type": "FragmentSelector", "conformsTo": "http://www.idpf.org/epub/linking/cfi/epub-cfi.html", "value": cfi}
	raw, _ := json.Marshal(pos)
	if err := store.annots.SaveAnnotation(context.Background(), reader.Annotation{
		Key: "ANNOT0001",
		Data: reader.AnnotationData{
			Key:                "ANNOT0001",
			ParentItem:         "ATTFLOW1",
			ItemType:           "annotation",
			AnnotationType:     "highlight",
			AnnotationText:     "el aldeano",
			AnnotationColor:    "#ffd400",
			AnnotationPosition: string(raw),
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	if len(r.annots) != 1 {
		t.Fatalf("annotations = %d", len(r.annots))
	}
	r.resolveAnnot(&r.annots[0])
	a := r.annots[0]
	if !a.ok {
		t.Fatal("annotation did not resolve")
	}
	if a.chapter != 0 || a.start != off {
		t.Fatalf("resolved to chapter %d offset %d, want 0 and %d", a.chapter, a.start, off)
	}
	if a.end <= a.start {
		t.Fatalf("range = %d..%d", a.start, a.end)
	}
	if a.block != 1 {
		t.Fatalf("block = %d", a.block)
	}
}

func TestFlowSnapshotAnnotationResolves(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleSnapshot(t), "text/html", store)
	doc := r.snap.doc
	sel := `{"type":"CssSelector","value":"p","refinedBy":{"type":"TextPositionSelector","start":3,"end":13}}`
	raw := []byte(sel)
	if err := store.annots.SaveAnnotation(context.Background(), reader.Annotation{
		Key: "ANNOT0002",
		Data: reader.AnnotationData{
			Key:                "ANNOT0002",
			ParentItem:         "ATTFLOW1",
			ItemType:           "annotation",
			AnnotationType:     "underline",
			AnnotationText:     "modernismo",
			AnnotationPosition: string(raw),
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.resolveAnnot(&r.annots[0])
	a := r.annots[0]
	if !a.ok {
		t.Fatal("snapshot annotation did not resolve")
	}
	if a.end <= a.start {
		t.Fatalf("range = %d..%d", a.start, a.end)
	}
	if got := doc.Text()[a.start:a.end]; got != "modernismo" {
		t.Fatalf("range text = %q", got)
	}
}

func TestFlowUnresolvedAnnotationStaysListed(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	if err := store.annots.SaveAnnotation(context.Background(), reader.Annotation{
		Key: "ANNOT0003",
		Data: reader.AnnotationData{
			Key:                "ANNOT0003",
			ParentItem:         "ATTFLOW1",
			ItemType:           "annotation",
			AnnotationType:     "highlight",
			AnnotationText:     "texto perdido",
			AnnotationPosition: `{"type":"FragmentSelector","value":"epubcfi(/6/999!/4/2/1:0)"}`,
		},
	}); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	if len(r.annots) != 1 {
		t.Fatalf("annotations = %d", len(r.annots))
	}
	r.resolveAnnot(&r.annots[0])
	if r.annots[0].ok {
		t.Fatal("annotation with bad CFI resolved")
	}
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 5)
	if err := tt.Click("批注"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if !tt.HasText("找不到原位置") {
		t.Fatalf("missing unresolved marker: %v", tt.Texts())
	}
	if !tt.HasText("texto perdido") {
		t.Fatalf("missing excerpt: %v", tt.Texts())
	}
}

func TestFlowEncryptedEPUB(t *testing.T) {
	r := flowReaderFor(t, buildFlowEncryptedEPUB(t), "application/epub+zip", nil)
	if !r.encrypted {
		t.Fatal("encryption not detected")
	}
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 4)
	for _, want := range []string{"这本书有版权保护，打不开", "用系统默认应用打开"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
}

func flowTestApp(t *testing.T) *App {
	t.Helper()
	return newV1App(t)
}

func flowSavedItemID(t *testing.T, a *App, key string) int64 {
	t.Helper()
	rows, err := a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatalf("item %q not found", key)
	}
	return rows.Int("id")
}

func TestFlowTabsActiveReaderNil(t *testing.T) {
	a := flowTestApp(t)
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	tab := &readerTab{att: 1, key: "ATTFLOW1", title: "Prueba", flow: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab
	if a.activeReader() != nil {
		t.Fatal("activeReader should be nil for a flow tab")
	}
	if a.handToolOn() {
		t.Fatal("hand tool on for a flow tab")
	}
	a.readerCmd(func(*nativeReader) { t.Fatal("command ran on a flow tab") })
	a.goReader(func(*nativeReader) { t.Fatal("go command ran on a flow tab") })
}

func TestFlowMenuCommandsDoNotCrash(t *testing.T) {
	a := flowTestApp(t)
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", nil)
	tab := &readerTab{att: 1, key: "ATTFLOW1", title: "Prueba", flow: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab
	tt := newV1Tester(t, a.rootView, 1200, 800)
	flowSettle(tt, 6)
	if len(tt.Texts()) == 0 {
		needsWP(t, "WP-3b", "rootView / closeActiveTab")
	}
	if !tt.HasText("Nuestra América") {
		t.Fatalf("chapter title missing: %v", tt.Texts())
	}
	a.closeActiveTab()
	if len(a.tabs().list) != 0 {
		t.Fatal("tab not closed")
	}
}

func TestFlowInternalAndExternalLinks(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: `<p>ver <a href="ch2.xhtml#mid">allá</a> y <a href="https://example.org/x">fuera</a></p>`},
		{title: "Dos", body: `<h2 id="mid">Medio</h2><p>texto</p>`},
	})
	dir := t.TempDir()
	path := filepath.Join(dir, "book")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var opened []string
	store := newFlowTestStore()
	r, err := newFlowReader(flowOptions{
		Key: "ATTFLOW1", Title: "prueba", ContentType: "application/epub+zip",
		Store: store.annots, ViewState: store.annots, Pref: store.pref, PrefSet: store.setPref,
		Open:    func() (io.ReadSeekCloser, error) { return os.Open(path) },
		OpenURL: func(u string) { opened = append(opened, u) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	tt := newV1Tester(t, r.view, 1000, 760)
	flowSettle(tt, 6)
	r.followLink("ch2.xhtml#mid")
	flowSettle(tt, 6)
	if r.cur != 1 {
		t.Fatalf("chapter = %d, want 1", r.cur)
	}
	ch2 := r.chapterAt(1)
	if ch2.doc.BlockByID("mid") < 0 {
		t.Fatal("anchor not recorded")
	}
	if !r.canBack() {
		t.Fatal("no history after following a link")
	}
	r.goBack()
	flowSettle(tt, 6)
	if r.cur != 0 {
		t.Fatalf("chapter after back = %d, want 0", r.cur)
	}
	r.followLink("https://example.org/x")
	if len(opened) != 1 || opened[0] != "https://example.org/x" {
		t.Fatalf("opened = %v", opened)
	}
	r.followLink("#mid")
	if r.cur != 0 {
		t.Fatalf("anchor link changed chapter to %d", r.cur)
	}
}

func TestFlowPageFlipKeepsOverlap(t *testing.T) {
	r := flowReaderFor(t, tallParagraphEPUB(t, 900), "application/epub+zip", nil)
	r.pageMode = 1
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 8)
	y0 := r.scrollState().Y()
	r.flipPage(1)
	flowSettle(tt, 8)
	if r.scrollState().Y() <= y0 {
		t.Fatalf("page did not flip: %v -> %v", y0, r.scrollState().Y())
	}
	y1 := r.scrollState().Y()
	tt.Key(0, ui.KeySpace)
	flowSettle(tt, 8)
	if r.scrollState().Y() <= y1 {
		t.Fatalf("space did not flip the page: %v -> %v", y1, r.scrollState().Y())
	}
	y2 := r.scrollState().Y()
	tt.Key(0, ui.KeyPageDown)
	flowSettle(tt, 8)
	if r.scrollState().Y() < y2 {
		t.Fatalf("PageDown flipped back: %v -> %v", y2, r.scrollState().Y())
	}
	y3 := r.scrollState().Y()
	tt.Key(0, ui.KeyLeft)
	flowSettle(tt, 8)
	if r.scrollState().Y() >= y3 {
		t.Fatalf("left arrow did not flip back: %v", r.scrollState().Y())
	}
}

func TestFlowSnapshotImageDecodes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 12, 8))
	for x := 0; x < 12; x++ {
		for y := 0; y < 8; y++ {
			img.Set(x, y, color.RGBA{R: 200, G: 30, B: 30, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	html := []byte(`<!doctype html><html><body><article><h1>Con imagen</h1><p>antes</p><img src="` + dataURI + `" alt="Retrato"/><p>después</p></article></body></html>`)
	r := flowReaderFor(t, html, "text/html", nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	var found bool
	for _, b := range r.blocks() {
		imgs := []*flowdoc.Image{}
		if b.Image != nil {
			imgs = append(imgs, b.Image)
		}
		for _, sp := range b.Spans {
			if sp.Image != nil {
				imgs = append(imgs, sp.Image)
			}
		}
		for _, src := range imgs {
			found = true
			img := r.imageFor(r.snap, src.Src, src.Alt)
			if img == nil {
				t.Fatal("image missing")
			}
			deadline := time.Now().Add(3 * time.Second)
			for img.bmp == nil && !img.failed && time.Now().Before(deadline) {
				tt.Frame()
				img = r.imageFor(r.snap, src.Src, src.Alt)
			}
			if img.failed || img.bmp == nil {
				t.Fatal("image did not decode")
			}
			if img.nativeW != 12 || img.nativeH != 8 {
				t.Fatalf("image size = %vx%v", img.nativeW, img.nativeH)
			}
		}
	}
	if !found {
		t.Fatal("no image span in snapshot")
	}
	flowSettle(tt, 8)
}

func TestFlowRestorePositionOnReopen(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, longFlowEPUB(t), "application/epub+zip", store)
	r.jump = &flowPos{Chapter: 0, Block: 12}
	r.saveState()

	again := flowReaderFor(t, longFlowEPUB(t), "application/epub+zip", store)
	tt := newV1Tester(t, again.view, 1000, 700)
	flowSettle(tt, 10)
	if got := again.currentPos().Block; got != 12 {
		t.Fatalf("restored to block %d, want 12", got)
	}
	if again.scrollState().Y() <= 0 {
		t.Fatalf("scroll not restored: %v", again.scrollState().Y())
	}
}

func TestFlowOpenAttachmentRoutesToTab(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro EPUB", "Ensayo", "2010")
	dir := t.TempDir()
	path := filepath.Join(dir, "libro.epub")
	if err := os.WriteFile(path, sampleEPUB(t), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       "libro.epub",
		LinkMode:    "linked_file",
		ContentType: "application/epub+zip",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.closeAllTabs)
	a.openAttachment(flowSavedItemID(t, a, saved[0].Key), "application/epub+zip")
	tab := a.tabs().cur
	if tab == nil {
		needsWP(t, "WP-3a", "openAttachment")
	}
	if tab.flow == nil {
		t.Fatalf("EPUB did not open a flow tab: %q", a.status)
	}
	if a.activeReader() != nil {
		t.Fatal("activeReader is not nil for a flow tab")
	}
	tt := newV1Tester(t, a.rootView, 1200, 800)
	flowSettle(tt, 8)
	if !tt.HasText("Nuestra América") {
		t.Fatalf("chapter missing: %v", tt.Texts())
	}
}

func TestFlowEPUBAnnotationRangeMapsText(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderFor(t, sampleEPUB(t), "application/epub+zip", store)
	ch := r.chapterAt(0)
	want := "aldeano vanidoso"
	text := ch.doc.Text()
	start := strings.Index(text, want)
	if start < 0 {
		t.Fatal("sample text missing")
	}
	start16 := utf16LenString(text[:start])
	end16 := start16 + utf16LenString(want)
	n1, o1, ok1 := ch.doc.NodeAt(start16)
	n2, o2, ok2 := ch.doc.NodeAt(end16)
	if !ok1 || !ok2 {
		t.Fatal("cannot map range ends")
	}
	cfi := r.book.CFIFromRange(ch.spine, ch.node, n1, o1, n2, o2)
	if !strings.Contains(cfi, ",") {
		t.Fatalf("not a range cfi: %q", cfi)
	}
	raw, _ := json.Marshal(map[string]any{"type": "FragmentSelector", "value": cfi})
	store.annots.SaveAnnotation(context.Background(), reader.Annotation{Key: "ANN00009", Data: reader.AnnotationData{
		Key: "ANN00009", ParentItem: "ATTFLOW1", ItemType: "annotation", AnnotationType: "highlight",
		AnnotationText: want, AnnotationColor: "#5fb236", AnnotationPosition: string(raw),
	}})
	r.loadAnnotations()
	r.resolveAnnot(&r.annots[0])
	a := r.annots[0]
	if !a.ok {
		t.Fatal("range annotation did not resolve")
	}
	got := utf16Slice(text, a.start, a.end)
	if got != want {
		t.Fatalf("range text = %q, want %q", got, want)
	}
	r.marksDirty = true
	r.ensureMarks()
	if len(r.marks[a.block]) == 0 {
		t.Fatal("no highlight mark on the block")
	}
}
