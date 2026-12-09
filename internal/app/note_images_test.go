package app

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"gotero/internal/note"
)

func noteEditorPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{G: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestNoteEditorSaveExternalizesInlineBase64Images(t *testing.T) {
	a, _ := noteTestApp(t)
	book := itemIDByKey(t, a, "BOOK0001")
	noteID := itemIDByKey(t, a, "NOTE0001")
	tt := openNoteForTest(t, a, book, noteID)

	pngBytes := noteEditorPNGBytes(t)
	htmlWithDataURI := `<div data-schema-version="9"><h1>带图笔记</h1><p><img alt="inline" src="data:image/png;base64,` +
		base64.StdEncoding.EncodeToString(pngBytes) + `"></p></div>`

	a.ned.note = note.Parse(htmlWithDataURI)
	a.ned.doc.SetText(a.ned.note.Text)
	a.ned.dirty = true
	a.saveNote()
	tt.Frame()

	stored := storedNote(t, a, noteID)
	if strings.Contains(stored, "data:image/") {
		t.Fatalf("stored note in SQLite still contains base64 data URI: %s", stored)
	}
	if !strings.Contains(stored, "data-attachment-key=") {
		t.Fatalf("stored note missing data-attachment-key: %s", stored)
	}

	parsed := note.Parse(stored)
	var key string
	for _, p := range parsed.Text.Paragraphs() {
		for _, r := range p.Runs {
			if at, ok := note.AtomOf(r.Attributes.Attachment); ok && at.Kind == note.AtomImage {
				key = at.Key
			}
		}
	}
	if key == "" {
		t.Fatalf("no image atom key found in saved note: %s", stored)
	}
	diskPath, err := a.st.NoteImagePath(key)
	if err != nil {
		t.Fatalf("NoteImagePath(%q): %v", key, err)
	}
	diskBytes, err := os.ReadFile(diskPath)
	if err != nil {
		t.Fatalf("read saved image %s: %v", diskPath, err)
	}
	if !bytes.Equal(diskBytes, pngBytes) {
		t.Fatalf("saved image bytes mismatch: got %d, want %d", len(diskBytes), len(pngBytes))
	}

	a.addNoteWithHTML(false, htmlWithDataURI)
	tt.Frame()
	if a.ned == nil {
		t.Fatal("new note editor not opened")
	}
	newStored := storedNote(t, a, a.ned.id)
	if strings.Contains(newStored, "data:image/") {
		t.Fatalf("new note in SQLite still contains base64 data URI: %s", newStored)
	}
	if !strings.Contains(newStored, "data-attachment-key=") {
		t.Fatalf("new note missing data-attachment-key: %s", newStored)
	}
}

func TestNoteEditorPreservesTextEditWhenBadDataImagePresent(t *testing.T) {
	a, _ := noteTestApp(t)
	book := itemIDByKey(t, a, "BOOK0001")
	otherBook := itemIDByKey(t, a, "BOOK0002")
	noteID := itemIDByKey(t, a, "NOTE0001")

	badImgHTML := `<div data-schema-version="9"><p>旧正文</p>` + "\n" + `<p><img alt="broken" src="data:image/png;base64,!!!invalid-base64!!!"></p>` + "\n</div>"
	if err := a.st.SaveNote(noteID, badImgHTML); err != nil {
		t.Fatal(err)
	}

	tt := openNoteForTest(t, a, book, noteID)
	a.ned.doc.SetSelection(0, 0)
	tt.Frame()
	tt.Type("新加正文：")
	tt.Frame()

	a.saveNote()
	tt.Frame()

	a.choose(otherBook)
	tt.Frame()

	stored := storedNote(t, a, noteID)
	if !strings.Contains(stored, "新加正文：旧正文") {
		t.Fatalf("edited note text was lost: %s", stored)
	}
	if !strings.Contains(stored, "data:image/png;base64,!!!invalid-base64!!!") {
		t.Fatalf("broken image tag was lost or corrupted: %s", stored)
	}
}
