package app

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

func flowReaderOpts(t *testing.T, data []byte, ct string, store *flowTestStore, tweak func(*flowOptions)) *flowReader {
	t.Helper()
	if store == nil {
		store = newFlowTestStore()
	}
	path := filepath.Join(t.TempDir(), "attachment")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	opts := flowOptions{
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
		LibraryID:   1,
		LibraryType: "user",
		Author:      "Gabi",
	}
	if tweak != nil {
		tweak(&opts)
	}
	r, err := newFlowReader(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	return r
}

func dragAcross(tt *ui.Tester, a, b ui.Rect, ax, ay, bx, by float32) {
	tt.Press(ui.Point{X: a.X + a.W*ax, Y: a.Y + a.H*ay}, 0)
	tt.MoveTo(ui.Point{X: b.X + b.W*bx, Y: b.Y + b.H*by})
	tt.Release(ui.Point{X: b.X + b.W*bx, Y: b.Y + b.H*by})
	tt.MoveTo(ui.Point{X: b.X + b.W*bx + 1, Y: b.Y + b.H*by + 1})
}

func twoParagraphEPUB(t *testing.T) []byte {
	return buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: `<p>Primer párrafo con varias palabras claras.</p><p>Segundo párrafo con otras palabras distintas.</p><p>Tercero corto.</p>`}})
}

func TestFlowSelectCreatesEPUBHighlight(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[3], 0.01, 0.3, 0.35, 0.5)
	flowSettle(tt, 3)
	parts := r.selectionParts()
	if len(parts) != 2 {
		t.Fatalf("selection parts = %d, want 2: %+v", len(parts), parts)
	}
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	list, err := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations = %d, %v", len(list), err)
	}
	a := list[0].Data
	if a.AnnotationType != "highlight" {
		t.Fatalf("type = %q", a.AnnotationType)
	}
	if !strings.Contains(a.AnnotationText, "párrafo con varias palabras") || !strings.Contains(a.AnnotationText, "\n\n") || !strings.Contains(a.AnnotationText, "Segundo párrafo") {
		t.Fatalf("text = %q", a.AnnotationText)
	}
	var pos struct {
		Type       string `json:"type"`
		ConformsTo string `json:"conformsTo"`
		Value      string `json:"value"`
	}
	if err := json.Unmarshal([]byte(a.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if pos.Type != "FragmentSelector" || !strings.Contains(pos.ConformsTo, "epub-cfi") || !strings.HasPrefix(pos.Value, "epubcfi(") {
		t.Fatalf("position = %+v", pos)
	}
	if !strings.Contains(pos.Value, ",") {
		t.Fatalf("position is not a range: %q", pos.Value)
	}
	if !regexp.MustCompile(`^\d{5}\|\d{8}$`).MatchString(a.AnnotationSortIndex) {
		t.Fatalf("sort index = %q", a.AnnotationSortIndex)
	}
	if a.AnnotationColor != "#ffd400" || a.AnnotationAuthorName != "Gabi" || a.DateAdded == "" {
		t.Fatalf("fields = %+v", a)
	}
	re := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	if len(re.annots) != 1 {
		t.Fatalf("reloaded annotations = %d", len(re.annots))
	}
	re.resolveAnnot(&re.annots[0])
	got := re.annots[0]
	if !got.ok {
		t.Fatal("annotation did not resolve after reload")
	}
	ch := re.chapterAt(got.chapter)
	text := utf16Slice(ch.doc.Text(), got.start, got.end)
	if !strings.Contains(collapseSpace(text), "párrafo con varias palabras") || !strings.Contains(collapseSpace(text), "Segundo párrafo") {
		t.Fatalf("resolved range = %q", text)
	}
}

func TestFlowSnapshotHighlightRoundTrip(t *testing.T) {
	store := newFlowTestStore()
	data := []byte(`<!doctype html><html><body><article><p>El modernismo fue un movimiento literario.</p><p>Se desarrolló entre 1880 y 1920.</p></article></body></html>`)
	r := flowReaderOpts(t, data, "text/html", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[1], r.rowRects[2], 0.02, 0.4, 0.5, 0.6)
	flowSettle(tt, 3)
	if len(r.selectionParts()) != 2 {
		t.Fatalf("parts = %+v", r.selectionParts())
	}
	if err := tt.Click("标记颜色 #5fb236"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	list, err := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations = %d, %v", len(list), err)
	}
	a := list[0].Data
	if a.AnnotationType != "highlight" || !strings.Contains(a.AnnotationText, "modernismo") {
		t.Fatalf("fields = %+v", a)
	}
	var sel struct {
		Type      string `json:"type"`
		Value     string `json:"value"`
		RefinedBy *struct {
			Type  string `json:"type"`
			Start int    `json:"start"`
			End   int    `json:"end"`
		} `json:"refinedBy"`
	}
	if err := json.Unmarshal([]byte(a.AnnotationPosition), &sel); err != nil {
		t.Fatal(err)
	}
	if sel.Type != "CssSelector" && sel.Type != "TextPositionSelector" {
		t.Fatalf("selector = %+v", sel)
	}
	if len(a.AnnotationSortIndex) != 7 {
		t.Fatalf("sort index = %q", a.AnnotationSortIndex)
	}
	re := flowReaderOpts(t, data, "text/html", store, nil)
	re.resolveAnnot(&re.annots[0])
	got := re.annots[0]
	if !got.ok {
		t.Fatal("snapshot annotation did not resolve")
	}
	text := utf16Slice(re.snap.doc.Text(), got.start, got.end)
	if !strings.Contains(collapseSpace(text), "modernismo") {
		t.Fatalf("resolved = %q", text)
	}
}

func TestFlowUnderlineAndNote(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	if err := tt.Click("下划线"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 2)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.02, 0.3, 0.5, 0.6)
	flowSettle(tt, 3)
	list, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(list) != 1 || list[0].Data.AnnotationType != "underline" {
		t.Fatalf("annotations = %+v", list)
	}
	if err := tt.Click("便签"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 2)
	row := r.rowRects[3]
	tt.ClickAt(ui.Point{X: row.X + row.W*0.4, Y: row.Y + row.H*0.5})
	flowSettle(tt, 4)
	list, _ = store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(list) != 2 {
		t.Fatalf("annotations = %d", len(list))
	}
	var note reader.Annotation
	for _, a := range list {
		if a.Data.AnnotationType == "note" {
			note = a
		}
	}
	if note.Key == "" {
		t.Fatal("no note annotation")
	}
	if note.Data.AnnotationPosition == "" || note.Data.AnnotationText != "" {
		t.Fatalf("note fields = %+v", note.Data)
	}
	if r.commentKey != note.Key {
		t.Fatalf("comment editor not opened for the note")
	}
}

func TestFlowAnnotEditAndUndo(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.02, 0.3, 0.6, 0.6)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	key := r.annots[0].Key
	if !r.setAnnotColor(key, "#2ea8e5") {
		t.Fatal("set color failed")
	}
	if !r.setAnnotComment(key, "una nota") {
		t.Fatal("set comment failed")
	}
	if !r.setAnnotTags(key, []string{"tema", "clave"}) {
		t.Fatal("set tags failed")
	}
	a, _ := r.annotByKey(key)
	if a.Color != "#2ea8e5" || a.Comment != "una nota" || len(a.Tags) != 2 {
		t.Fatalf("annotation = %+v", a)
	}
	stored, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(stored) != 1 || stored[0].Data.AnnotationColor != "#2ea8e5" || stored[0].Data.AnnotationComment != "una nota" || len(stored[0].Data.Tags) != 2 {
		t.Fatalf("stored = %+v", stored)
	}
	if n := r.deleteAnnots([]string{key}); n != 1 {
		t.Fatalf("deleted %d", n)
	}
	if len(r.annots) != 0 {
		t.Fatal("annotation still listed")
	}
	r.undoAnnot()
	if len(r.annots) != 1 {
		t.Fatalf("undo did not restore: %d", len(r.annots))
	}
	if r.annots[0].Key != key || r.annots[0].Comment != "una nota" {
		t.Fatalf("restored = %+v", r.annots[0])
	}
	stored, _ = store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(stored) != 1 || stored[0].Data.AnnotationComment != "una nota" {
		t.Fatalf("store after undo = %+v", stored)
	}
	r.undoAnnot()
	if a, ok := r.annotByKey(key); !ok || len(a.Tags) != 0 {
		t.Fatalf("undo of tags failed: %+v", a)
	}
	r.undoAnnot()
	if a, ok := r.annotByKey(key); !ok || a.Comment != "" {
		t.Fatalf("undo of comment failed: %+v", a)
	}
	r.undoAnnot()
	if a, ok := r.annotByKey(key); !ok || a.Color == "#2ea8e5" {
		t.Fatalf("undo of color failed: %+v", a)
	}
	r.undoAnnot()
	if len(r.annots) != 0 {
		t.Fatal("undo of creation should remove the annotation")
	}
}

func TestFlowReadOnlyAnnotations(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, func(o *flowOptions) {
		o.ReadOnly = true
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.02, 0.3, 0.6, 0.6)
	flowSettle(tt, 3)
	parts := r.selectionParts()
	if len(parts) == 0 {
		t.Fatal("nothing selected")
	}
	if r.createAnnotation("highlight", "#ffd400", parts, false) {
		t.Fatal("read-only reader created an annotation")
	}
	list, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(list) != 0 {
		t.Fatalf("annotations = %d", len(list))
	}
}

func TestFlowSelectionCopyKeepsNewline(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[3], 0.01, 0.3, 0.4, 0.5)
	flowSettle(tt, 3)
	text := r.selectionPlainText()
	if !strings.Contains(text, "\n") {
		t.Fatalf("copy text has no newline: %q", text)
	}
	if !strings.Contains(text, "párrafo") || !strings.Contains(text, "Segundo") {
		t.Fatalf("copy text = %q", text)
	}
}

func TestFlowCopyShortcut(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[3], 0.02, 0.4, 0.4, 0.5)
	flowSettle(tt, 3)
	tt.Key(ui.Cmd, ui.KeyC)
	flowSettle(tt, 2)
	got := tt.Clipboard()
	if !strings.Contains(got, "\n") || !strings.Contains(got, "Segundo") {
		t.Fatalf("clipboard = %q", got)
	}
}

func TestFlowClickAnnotationSelects(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.05, 0.4, 0.5, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	key := r.annots[0].Key
	r.setActive("")
	flowSettle(tt, 2)
	row := r.rowRects[2]
	tt.ClickAt(ui.Point{X: row.X + row.W*0.2, Y: row.Y + row.H*0.5})
	flowSettle(tt, 3)
	if r.active != key {
		t.Fatalf("active = %q, want %q", r.active, key)
	}
	if !tt.HasText("删除") {
		t.Fatalf("annotation bar missing actions: %v", tt.Texts())
	}
}

func TestFlowReadOnlyUI(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, func(o *flowOptions) {
		o.ReadOnly = true
	})
	r.annots = append(r.annots, flowAnnot{
		Key: "ANNOTRO01", Type: "highlight", Color: "#ffd400", Text: "Primer párrafo",
		Raw: "", chapter: -1,
	})
	r.sideTab = 1
	r.sideOpen = true
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 6)
	for _, label := range []string{"删除批注", "添加标签", "批注评论"} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("read-only reader shows %q", label)
		}
	}
	if !r.canWrite() == false {
		t.Fatal("canWrite true for read-only")
	}
}

func TestFlowUndoShortcutAfterDelete(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.05, 0.4, 0.5, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #5fb236"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	key := r.annots[0].Key
	r.deleteAnnots([]string{key})
	flowSettle(tt, 2)
	tt.Key(ui.Cmd, ui.KeyZ)
	flowSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Key != key {
		t.Fatalf("undo shortcut did not restore: %+v", r.annots)
	}
}

func TestFlowSnapshotCommentEdit(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, []byte(`<!doctype html><html><body><p>Texto para comentar aquí.</p></body></html>`), "text/html", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	dragAcross(tt, r.rowRects[1], r.rowRects[1], 0.05, 0.4, 0.4, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #a28ae5"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	key := r.annots[0].Key
	if !r.setAnnotComment(key, "comentario de prueba") {
		t.Fatal("comment failed")
	}
	a, _ := r.annotByKey(key)
	if a.Comment != "comentario de prueba" {
		t.Fatalf("comment = %q", a.Comment)
	}
	stored, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(stored) != 1 || stored[0].Data.AnnotationComment != "comentario de prueba" {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestFlowDoubleAndTripleClickSelect(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	row := r.rowRects[2]
	x, y := row.X+row.W*0.12, row.Y+row.H*0.35
	tt.ClickCount(ui.Point{X: x, Y: y}, 2)
	flowSettle(tt, 3)
	word := r.selectionPlainText()
	if word == "" || strings.Contains(word, " ") {
		t.Fatalf("double click selected %q", word)
	}
	tt.ClickCount(ui.Point{X: x, Y: y}, 3)
	flowSettle(tt, 3)
	line := r.selectionPlainText()
	if !strings.Contains(line, "Primer párrafo") {
		t.Fatalf("triple click selected %q", line)
	}
}

func TestFlowAnnotBackspaceDelete(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)

	// Create highlight from selection bar and immediately press Backspace.
	dragAcross(tt, r.rowRects[2], r.rowRects[2], 0.05, 0.4, 0.45, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if len(r.annots) != 1 {
		t.Fatalf("annots = %d, want 1", len(r.annots))
	}
	key1 := r.annots[0].Key
	tt.Key(0, ui.KeyBackspace)
	flowSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("immediate backspace left %+v", r.annots)
	}

	// Undo restores it; typing in comment field must NOT delete it on Backspace.
	tt.Key(ui.Cmd, ui.KeyZ)
	flowSettle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Key != key1 {
		t.Fatalf("undo failed: %+v", r.annots)
	}
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 2)
	tt.Type("xy")
	tt.Key(0, ui.KeyBackspace)
	flowSettle(tt, 2)
	if len(r.annots) != 1 {
		t.Fatalf("backspace inside comment field deleted annot")
	}

	// Clicking card header in sidebar and pressing Backspace deletes it.
	cardBox, ok := tt.Find("批注 " + key1)
	if !ok {
		t.Fatalf("missing card %s", key1)
	}
	tt.ClickAt(ui.Point{X: cardBox.X + 10, Y: cardBox.Y + 10})
	flowSettle(tt, 2)
	tt.Key(0, ui.KeyBackspace)
	flowSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("sidebar card backspace left %+v", r.annots)
	}

	// Restore, create a second annotation, multi-select both, Backspace asks confirmation.
	tt.Key(ui.Cmd, ui.KeyZ)
	flowSettle(tt, 3)
	dragAcross(tt, r.rowRects[3], r.rowRects[3], 0.05, 0.4, 0.45, 0.5)
	flowSettle(tt, 3)
	if err := tt.Click("标记颜色 #5fb236"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if len(r.annots) != 2 {
		t.Fatalf("annots = %d, want 2", len(r.annots))
	}
	kA, kB := r.annots[0].Key, r.annots[1].Key
	boxA, ok := tt.Find("批注 " + kA)
	if !ok {
		t.Fatalf("missing card %s", kA)
	}
	tt.Press(ui.Point{X: boxA.X + 10, Y: boxA.Y + 10}, ui.Cmd)
	tt.Release(ui.Point{X: boxA.X + 10, Y: boxA.Y + 10})
	flowSettle(tt, 2)
	boxB, ok := tt.Find("批注 " + kB)
	if !ok {
		t.Fatalf("missing card %s", kB)
	}
	tt.Press(ui.Point{X: boxB.X + 10, Y: boxB.Y + 10}, ui.Cmd)
	tt.Release(ui.Point{X: boxB.X + 10, Y: boxB.Y + 10})
	flowSettle(tt, 2)
	tt.Key(0, ui.KeyBackspace)
	flowSettle(tt, 2)
	if !tt.HasText("确定要删除选中的批注吗？") {
		t.Fatalf("expected confirm dialog on multi-select backspace, texts=%v", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	if len(r.annots) != 0 {
		t.Fatalf("confirm multi-delete left %+v", r.annots)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	flowSettle(tt, 3)
	if len(r.annots) != 2 {
		t.Fatalf("single Cmd+Z did not restore both annots: len=%d", len(r.annots))
	}
}
