package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/note"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestSyntaxHighlightCodeSpansPreservesTextAndColorsTokens(t *testing.T) {
	cases := []struct {
		lang string
		line string
	}{
		{lang: "go", line: `func add(a int) int { return a + 1 // sum }`},
		{lang: "python", line: `def greet(name): return "hello" # comment`},
		{lang: "sql", line: `SELECT id, title FROM items WHERE id = 42`},
		{lang: "json", line: `{"name": "gotero", "count": 7, "ok": true}`},
	}
	for _, dark := range []bool{false, true} {
		for _, tc := range cases {
			spans := highlightCodeLine(tc.line, tc.lang, dark)
			var joined strings.Builder
			for _, sp := range spans {
				joined.WriteString(sp.Text)
			}
			if joined.String() != tc.line {
				t.Fatalf("highlightCodeLine(%q, %q, dark=%v) text=%q, want %q", tc.lang, tc.line, dark, joined.String(), tc.line)
			}
			if len(spans) < 3 {
				t.Fatalf("highlightCodeLine(%q, %q, dark=%v) produced only %d spans, expected syntax tokenization", tc.lang, tc.line, dark, len(spans))
			}
		}
	}
}

func TestLiveTypingHRAndCalloutShortcuts(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()

	tt := openNoteForTest(t, a, parent, id)
	tt.Type("前文")
	tt.Key(0, ui.KeyEnter)
	tt.Type("---")
	tt.Key(0, ui.KeyEnter)
	tt.Type("> [!tip] 核心直觉")
	frames(tt, 2)

	hasHR := false
	hasTip := false
	for _, p := range a.ned.doc.Text().Paragraphs() {
		for _, r := range p.Runs {
			if at, ok := note.AtomOf(r.Attributes.Attachment); ok && at.Kind == note.AtomHR {
				hasHR = true
			}
		}
		if note.CalloutOf(p.Style) == "tip" {
			var pb strings.Builder
			for _, r := range p.Runs {
				pb.WriteString(r.Text)
			}
			if strings.Contains(pb.String(), "核心直觉") && !strings.Contains(pb.String(), "[!tip]") {
				hasTip = true
			}
		}
	}
	if !hasHR {
		t.Fatalf("typing --- + Enter did not create HR atom (doc=%q)", a.ned.doc.Text().String())
	}
	if !hasTip {
		t.Fatalf("typing > [!tip] did not create tip callout (doc=%q)", a.ned.doc.Text().String())
	}

	a.saveNote()
	saved := storedNote(t, a, id)
	if !strings.Contains(saved, "<hr>") {
		t.Fatalf("saved HTML missing <hr>:\n%s", saved)
	}
	if !strings.Contains(saved, `<blockquote data-callout="tip">`) {
		t.Fatalf("saved HTML missing tip callout:\n%s", saved)
	}
}

func TestImageAtomUsesNaturalAspectRatioWhenUnsized(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	if err := st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{
		Key: "ITEM0001", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "book", "title": "Book", "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{
		Key: "IMGWIDE1", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "attachment", "parentItem": "ITEM0001", "linkMode": "imported_image", "contentType": "image/png", "filename": "wide.png"},
	}); err != nil {
		t.Fatal(err)
	}
	pic := filepath.Join(dir, "storage", "IMGWIDE1", "wide.png")
	if err := os.MkdirAll(filepath.Dir(pic), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 300, 100))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pic, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	parent := itemIDByKey(t, &App{st: st}, "ITEM0001")
	id, err := st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveNote(id, `<div data-schema-version="9"><p><img data-attachment-key="IMGWIDE1"></p></div>`); err != nil {
		t.Fatal(err)
	}
	e := loadNoteEditor(st, &noteHub{}, id)
	at := imageAtom(t, e)
	if at.Image == nil {
		t.Fatal("image not decoded")
	}
	if at.Width <= at.Height*2.5 || at.Width < 250 {
		t.Fatalf("expected 3:1 natural aspect ratio for 300x100 image, got %.1fx%.1f", at.Width, at.Height)
	}
}

func TestNoteEditorInternalLinkNavigatesInApp(t *testing.T) {
	a, _ := noteTestApp(t)
	bookID := itemIDByKey(t, a, "BOOK0001")
	noteID, err := a.st.NewNote(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveNote(noteID, `<div data-schema-version="9"><p>参见 <a href="gotero://item/BOOK0001">镜子之屋</a></p></div>`); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openNote(noteID)
	if a.ned.onLink == nil {
		t.Fatal("noteEditor.onLink not wired")
	}
	a.ned.onLink("gotero://item/BOOK0001")
	if got := a.sig().selID.Peek(); got != bookID {
		t.Fatalf("clicking gotero://item/BOOK0001 selected item %d, want %d", got, bookID)
	}
}

func TestCalloutAndSyntaxCodeVisualRenderLightAndDark(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	rawHTML := `<div data-schema-version="9">` +
		`<h1>富文本渲染测试</h1>` +
		`<blockquote data-callout="tip"><p>这是一条提示块</p></blockquote>` +
		`<blockquote data-callout="warning"><p>这是一条警告块</p></blockquote>` +
		`<pre><code class="language-go">func main() { return }</code></pre>` +
		`<pre class="math">$$\boxed{\textcolor{#c43c2b}{E} = mc^2}$$</pre>` +
		`</div>`
	if err := a.st.SaveNote(id, rawHTML); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	tt := newV1Tester(t, a.notePane, 420, 740)
	tt.SetScale(2)
	frames(tt, 3)
	if tt.Image() == nil {
		t.Fatal("missing light frame")
	}

	darkTT := newV1Tester(t, func() {
		ui.Current().SetTheme(ui.DarkTheme())
		a.notePane()
	}, 420, 740)
	darkTT.SetScale(2)
	frames(darkTT, 3)
	if darkTT.Image() == nil {
		t.Fatal("missing dark frame")
	}
}

func TestNoteColorAndHighlightPopoverAppliesStyles(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveNote(id, `<div data-schema-version="9"><p>关键结论</p></div>`); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	tt := newV1Tester(t, a.notePane, 420, 740)
	frames(tt, 3)

	a.ned.doc.SetSelection(0, 4)
	frames(tt, 1)
	if err := tt.Click("文字颜色与高亮"); err != nil {
		t.Fatalf("missing color/highlight toolbar button: %v", err)
	}
	frames(tt, 2)
	if err := tt.Click("朱红"); err != nil {
		t.Fatalf("missing text color swatch 朱红: %v", err)
	}
	frames(tt, 1)
	if err := tt.Click("暖黄"); err != nil {
		t.Fatalf("missing highlight swatch 暖黄: %v", err)
	}
	frames(tt, 2)

	a.saveNote()
	saved := storedNote(t, a, id)
	if !strings.Contains(saved, "color: #c43c2b") {
		t.Fatalf("saved HTML missing text color #c43c2b:\n%s", saved)
	}
	if !strings.Contains(saved, "background-color: #fff3a3") {
		t.Fatalf("saved HTML missing highlight #fff3a3:\n%s", saved)
	}
}

func TestNoteInsertToolsTableCodeCalloutHRImageAndItemLink(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	tt := newV1Tester(t, a.notePane, 420, 740)
	frames(tt, 3)

	if _, ok := tt.Find("插入元素"); !ok {
		t.Fatalf("toolbar missing 插入元素 button: %v", tt.Texts())
	}

	a.ned.insertTable(2, 2)
	a.ned.addTableRow()
	a.ned.addTableCol()
	frames(tt, 1)
	html := a.ned.note.HTML(a.ned.doc.Text())
	if !strings.Contains(html, "<table>") || strings.Count(html, "<tr>") != 3 || strings.Count(html, "<th>") != 3 {
		t.Fatalf("table insert/addRow/addCol produced unexpected HTML:\n%s", html)
	}
	a.ned.deleteTableCol()
	a.ned.deleteTableRow()
	frames(tt, 1)
	html = a.ned.note.HTML(a.ned.doc.Text())
	if strings.Count(html, "<tr>") != 2 || strings.Count(html, "<th>") != 2 {
		t.Fatalf("table deleteRow/deleteCol produced unexpected HTML:\n%s", html)
	}

	end := a.ned.doc.Text().Len()
	a.ned.doc.SetSelection(end, end)
	a.ned.insertHR()
	end = a.ned.doc.Text().Len()
	a.ned.doc.SetSelection(end, end)
	a.ned.doc.InsertText("\nprint(1)")
	a.ned.setCodeBlock("python")
	end = a.ned.doc.Text().Len()
	a.ned.doc.SetSelection(end, end)
	a.ned.doc.InsertText("\n重要结论")
	a.ned.setCallout("important")
	end = a.ned.doc.Text().Len()
	a.ned.doc.SetSelection(end, end)
	a.ned.doc.InsertText("\n")
	a.ned.insertItemLink("BOOK0001", "镜子之屋")

	pngPath := filepath.Join(t.TempDir(), "chart.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 240, 80))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.ned.insertImageFromFile(pngPath); err != nil {
		t.Fatalf("insertImageFromFile failed: %v", err)
	}

	a.saveNote()
	saved := storedNote(t, a, id)
	for _, want := range []string{
		"<table>",
		"<hr>",
		`<pre><code class="language-python">print(1)</code></pre>`,
		`<blockquote data-callout="important">`,
		`<a href="gotero://item/BOOK0001"`,
		`data-attachment-key="`,
	} {
		if !strings.Contains(saved, want) {
			t.Fatalf("saved HTML missing %q:\n%s", want, saved)
		}
	}
}

func TestNoteInPlaceFindAndHeadingOutline(t *testing.T) {
	a, _ := noteTestApp(t)
	parent := itemIDByKey(t, a, "BOOK0001")
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	rawHTML := `<div data-schema-version="9">` +
		`<h1>Attention 架构</h1>` +
		`<p>第一段介绍 attention 机制。</p>` +
		`<h2>实验对比</h2>` +
		`<p>第三段总结 ATTENTION 收益。</p>` +
		`</div>`
	if err := a.st.SaveNote(id, rawHTML); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.openChildNote(id)
	a.openNote(id)

	headings := noteHeadings(a.ned.doc)
	if len(headings) != 2 || headings[0].Level != 1 || headings[0].Title != "Attention 架构" || headings[1].Level != 2 || headings[1].Title != "实验对比" {
		t.Fatalf("unexpected headings: %+v", headings)
	}

	tt := newV1Tester(t, a.notePane, 420, 740)
	frames(tt, 3)

	a.ned.openFind()
	frames(tt, 2)
	if _, ok := tt.Find("在笔记中查找"); !ok {
		t.Fatalf("find input did not open: %v", tt.Texts())
	}
	tt.Type("attention")
	frames(tt, 2)
	if !strings.Contains(strings.Join(tt.Texts(), " | "), "1 / 3") {
		t.Fatalf("expected 1 / 3 match counter, got: %v", tt.Texts())
	}
	a0, z0 := a.ned.doc.Selection()
	if z0-a0 != len("attention") {
		t.Fatalf("first match selection = [%d,%d]", a0, z0)
	}
	if err := tt.Click("下一个匹配"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !strings.Contains(strings.Join(tt.Texts(), " | "), "2 / 3") {
		t.Fatalf("expected 2 / 3 after next, got: %v", tt.Texts())
	}
	a1, z1 := a.ned.doc.Selection()
	if a1 <= a0 || z1-a1 != len("attention") {
		t.Fatalf("second match selection = [%d,%d] did not advance from %d", a1, z1, a0)
	}
	if err := tt.Click("上一个匹配"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !strings.Contains(strings.Join(tt.Texts(), " | "), "1 / 3") {
		t.Fatalf("expected 1 / 3 after prev, got: %v", tt.Texts())
	}
	if err := tt.Click("关闭查找"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if _, ok := tt.Find("在笔记中查找"); ok {
		t.Fatal("find bar did not close")
	}
}
