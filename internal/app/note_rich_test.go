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
