package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testNotePNG(t *testing.T, r uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: r, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSaveNoteWithExternalImagesCreatesDiskFileAndChildAttachment(t *testing.T) {
	st, dbPath := noteStore(t)
	dataDir := filepath.Dir(dbPath)
	parent, err := st.itemID(userLib, "BOOK0001")
	if err != nil {
		t.Fatal(err)
	}
	noteID, err := st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}

	pngRaw := testNotePNG(t, 200)
	html := `<div data-schema-version="9"><h1>图片笔记</h1><p><img alt="shot" src="data:image/png;base64,` +
		base64.StdEncoding.EncodeToString(pngRaw) + `"></p></div>`

	savedHTML, keys, err := st.SaveNoteWithExternalImages(noteID, html)
	if err != nil {
		t.Fatalf("SaveNoteWithExternalImages: %v", err)
	}
	if len(keys) != 1 || keys[0] == "" {
		t.Fatalf("keys = %v, want 1 non-empty key", keys)
	}
	key := keys[0]
	if strings.Contains(savedHTML, "data:image/") {
		t.Fatalf("savedHTML still contains base64 data URI: %s", savedHTML)
	}
	if !strings.Contains(savedHTML, `data-attachment-key="`+key+`"`) {
		t.Fatalf("savedHTML missing data-attachment-key=%q: %s", key, savedHTML)
	}

	n, err := st.Note(noteID)
	if err != nil {
		t.Fatal(err)
	}
	if n.HTML != savedHTML {
		t.Fatalf("notes.html = %q, want %q", n.HTML, savedHTML)
	}
	if strings.Contains(n.HTML, "data:image/") {
		t.Fatalf("notes.html in sqlite still contains base64: %s", n.HTML)
	}

	wantDisk := filepath.Join(dataDir, "storage", key, "image.png")
	diskBytes, err := os.ReadFile(wantDisk)
	if err != nil {
		t.Fatalf("read disk image %s: %v", wantDisk, err)
	}
	if !bytes.Equal(diskBytes, pngRaw) {
		t.Fatalf("disk image bytes mismatch: got %d bytes, want %d", len(diskBytes), len(pngRaw))
	}

	gotPath, err := st.NoteImagePath(key)
	if err != nil {
		t.Fatalf("NoteImagePath(%q): %v", key, err)
	}
	if gotPath != wantDisk {
		t.Fatalf("NoteImagePath = %q, want %q", gotPath, wantDisk)
	}

	r, err := st.Query(`SELECT i.id, i.parent, i.type, a.parent AS aparent, a.content_type, a.path
		FROM items i JOIN attachments a ON a.item=i.id
		WHERE i.key=? AND i.deleted=0`, key)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("missing attachment row for key %s", key)
	}
	if r.Int("parent") != noteID || r.Int("aparent") != noteID || r.Str("type") != "attachment" {
		t.Errorf("unexpected item/attachment parent/type: parent=%d aparent=%d type=%q", r.Int("parent"), r.Int("aparent"), r.Str("type"))
	}
	if r.Str("content_type") != "image/png" || r.Str("path") != "storage:image.png" {
		t.Errorf("unexpected attachment meta: ct=%q path=%q", r.Str("content_type"), r.Str("path"))
	}
}

func TestSaveNoteWithExternalImagesRejectsBadPayloadWithoutCorruptingNote(t *testing.T) {
	st, _ := noteStore(t)
	noteID, err := st.NewNote(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	origHTML := `<div data-schema-version="9"><p>原始内容保持不变</p></div>`
	if err := st.SaveNote(noteID, origHTML); err != nil {
		t.Fatal(err)
	}

	badHTML := `<div data-schema-version="9"><p>坏图</p><img src="data:image/png;base64,@@@bad@@@"></div>`
	if _, _, err := st.SaveNoteWithExternalImages(noteID, badHTML); err == nil {
		t.Fatal("expected error for invalid base64")
	}

	n, err := st.Note(noteID)
	if err != nil {
		t.Fatal(err)
	}
	if n.HTML != origHTML {
		t.Fatalf("note corrupted after failed save: got %q, want %q", n.HTML, origHTML)
	}

	tooBig := bytes.Repeat([]byte{'A'}, (20<<20)+1)
	bigHTML := `<div data-schema-version="9"><p>大图</p><img src="data:image/png;base64,` +
		base64.StdEncoding.EncodeToString(tooBig) + `"></div>`
	if _, _, err := st.SaveNoteWithExternalImages(noteID, bigHTML); err == nil {
		t.Fatal("expected error for >20 MiB image")
	}
	n, err = st.Note(noteID)
	if err != nil {
		t.Fatal(err)
	}
	if n.HTML != origHTML {
		t.Fatalf("note corrupted after oversized image: got %q, want %q", n.HTML, origHTML)
	}
}

func TestNoteImagePathRejectsTraversal(t *testing.T) {
	st, _ := noteStore(t)
	badKeys := []string{
		"",
		".",
		"..",
		"../etc/passwd",
		"../../secret",
		`..\secret`,
		"a/b",
		`a\b`,
		"KEY..01",
		"KEY 01",
		"NONEXISTENTKEY",
	}
	for _, k := range badKeys {
		if p, err := st.NoteImagePath(k); err == nil {
			t.Errorf("NoteImagePath(%q) succeeded with %q, want error", k, p)
		}
	}
}

func TestPruneUnusedNoteImages(t *testing.T) {
	st, dbPath := noteStore(t)
	dataDir := filepath.Dir(dbPath)
	noteID, err := st.NewNote(0, 0)
	if err != nil {
		t.Fatal(err)
	}

	png1 := testNotePNG(t, 10)
	png2 := testNotePNG(t, 200)
	html := `<div data-schema-version="9">` +
		`<p><img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(png1) + `"></p>` +
		`<p><img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(png2) + `"></p>` +
		`</div>`

	savedHTML, keys, err := st.SaveNoteWithExternalImages(noteID, html)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("keys = %v, want 2", keys)
	}
	keepKey, dropKey := keys[0], keys[1]

	updatedHTML := `<div data-schema-version="9"><p><img data-attachment-key="` + keepKey + `"></p></div>`
	if _, _, err := st.SaveNoteWithExternalImages(noteID, updatedHTML); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(savedHTML, keepKey) {
		t.Fatalf("unexpected savedHTML %s", savedHTML)
	}

	pruned, err := st.PruneUnusedNoteImages(noteID, updatedHTML)
	if err != nil {
		t.Fatalf("PruneUnusedNoteImages: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("pruned = %d, want 1", pruned)
	}

	if _, err := st.NoteImagePath(keepKey); err != nil {
		t.Errorf("kept image path missing: %v", err)
	}
	if _, err := st.NoteImagePath(dropKey); err == nil {
		t.Errorf("dropped image %s still resolves", dropKey)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "storage", dropKey)); !os.IsNotExist(err) {
		t.Errorf("dropped storage dir still exists: %v", err)
	}
	r, err := st.Query(`SELECT count(*) AS n FROM attachments WHERE parent=?`, noteID)
	if err != nil || !r.Next() {
		t.Fatalf("query attachments: %v", err)
	}
	if r.Int("n") != 1 {
		t.Errorf("remaining child attachments = %d, want 1", r.Int("n"))
	}
}

func TestSaveNoteWithExternalImagesUsesEmbeddedImageLinkMode(t *testing.T) {
	st, _ := noteStore(t)
	parent, err := st.itemID(userLib, "BOOK0001")
	if err != nil {
		t.Fatal(err)
	}
	noteID, err := st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	html := `<div data-schema-version="9"><p><img src="data:image/png;base64,` +
		base64.StdEncoding.EncodeToString(testNotePNG(t, 42)) + `"></p></div>`

	_, keys, err := st.SaveNoteWithExternalImages(noteID, html)
	if err != nil {
		t.Fatalf("SaveNoteWithExternalImages: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("keys = %v, want 1", keys)
	}
	item, err := st.Item(context.Background(), 1, keys[0])
	if err != nil {
		t.Fatalf("Item(%q): %v", keys[0], err)
	}
	if item.Data.LinkMode != "embedded_image" {
		t.Fatalf("attachment LinkMode = %q, want %q", item.Data.LinkMode, "embedded_image")
	}
	r, err := st.Query(`SELECT a.link_mode FROM attachments a JOIN items i ON i.id=a.item WHERE i.key=?`, keys[0])
	if err != nil || !r.Next() {
		t.Fatalf("query link_mode: %v", err)
	}
	if lm := r.Str("link_mode"); lm != "embedded_image" && lm != "4" {
		t.Fatalf("db attachments.link_mode = %q, want embedded_image or 4", lm)
	}
}
