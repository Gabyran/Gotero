package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
	stsync "gotero/internal/sync"
)

func attLibrary() stsync.Library {
	return stsync.Library{Type: stsync.UserLibrary, ID: 1}
}

type backfillItem struct {
	key         string
	title       string
	contentType string
	path        string
	file        []byte
}

func typedBackfillStore(t *testing.T, items []backfillItem) *store.Store {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	for i, it := range items {
		id := int64(i + 1)
		if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(?,?,'1','attachment',0,1,'2024-01-01 00:00:00','2024-01-01 00:00:00',?,0)`, id, it.key, it.title); err != nil {
			t.Fatal(err)
		}
		if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,?,?)`, id, it.contentType, it.path); err != nil {
			t.Fatal(err)
		}
		if it.file == nil {
			continue
		}
		p := filepath.Join(dir, "storage", it.key)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, strings.TrimPrefix(it.path, "storage:")), it.file, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func typedItems(t *testing.T) []backfillItem {
	t.Helper()
	return []backfillItem{
		{key: "ATT00001", title: "paper.pdf", contentType: "application/pdf", path: "storage:paper.pdf", file: []byte("%PDF-1.7 fake")},
		{key: "ATT00002", title: "book.epub", contentType: "application/epub+zip", path: "storage:book.epub", file: makeEPUB(t, 3, []string{"第一章 陆怀川在雾港。", "第二章 风停了。"})},
		{key: "ATT00003", title: "snap.html", contentType: "text/html", path: "storage:snap.html", file: []byte(`<html><body><article><p>网页快照里的正文。</p></article></body></html>`)},
		{key: "ATT00004", title: "notes.txt", contentType: "text/plain", path: "storage:notes.txt", file: []byte("纯文本笔记 canción\n")},
		{key: "ATT00005", title: "done.epub", contentType: "application/epub+zip", path: "storage:done.epub", file: makeEPUB(t, 2, []string{"早就抽过了。"})},
		{key: "ATT00006", title: "gone.epub", contentType: "application/epub+zip", path: "storage:gone.epub", file: nil},
		{key: "ATT00007", title: "shot.png", contentType: "image/png", path: "storage:shot.png", file: []byte("png")},
	}
}

func TestBackfillCoversEPUBHTMLText(t *testing.T) {
	st := typedBackfillStore(t, typedItems(t))
	if err := st.SetItemFullText(5, "旧的文字"); err != nil {
		t.Fatal(err)
	}
	n, err := FullTextCandidates(st, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("candidates = %d", n)
	}
	var progress [][2]int
	res, err := BackfillText(context.Background(), st, EngineFileTextSource(nil), BackfillOptions{
		Apply: true,
		Progress: func(done, total int) {
			progress = append(progress, [2]int{done, total})
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 5 || res.Filled != 3 || res.NoText != 1 || res.Missing != 1 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	if len(progress) != 5 || progress[0] != [2]int{1, 5} || progress[4] != [2]int{5, 5} {
		t.Fatalf("progress = %v", progress)
	}
	epub := res.ByType["epub"]
	if epub == nil || epub.Filled != 1 || epub.Missing != 1 || epub.Pages != 2 {
		t.Fatalf("epub stats = %+v", res.ByType)
	}
	if s := res.ByType["html"]; s == nil || s.Filled != 1 {
		t.Fatalf("html stats = %+v", res.ByType)
	}
	if s := res.ByType["text"]; s == nil || s.Filled != 1 {
		t.Fatalf("text stats = %+v", res.ByType)
	}
	if s := res.ByType["pdf"]; s == nil || s.NoText != 1 {
		t.Fatalf("pdf stats = %+v", res.ByType)
	}
	if s := res.ByType["png"]; s != nil {
		t.Fatalf("png should not be a target: %+v", res.ByType)
	}
	text, _, ok, err := st.GetFullText(context.Background(), attLibrary(), "ATT00002")
	if err != nil || !ok || !strings.Contains(text, "陆怀川") || !strings.Contains(text, "风停了") {
		t.Fatalf("epub text = %q ok=%v err=%v", text, ok, err)
	}
	if text, _, _, _ := st.GetFullText(context.Background(), attLibrary(), "ATT00002"); strings.Count(text, "\n") < 1 {
		t.Fatalf("chapters not separated: %q", text)
	}
	if text, _, _, _ := st.GetFullText(context.Background(), attLibrary(), "ATT00003"); !strings.Contains(text, "网页快照里的正文") {
		t.Fatalf("snapshot text = %q", text)
	}
	if text, _, _, _ := st.GetFullText(context.Background(), attLibrary(), "ATT00005"); text != "旧的文字" {
		t.Fatalf("existing text overwritten: %q", text)
	}
}

func TestBackfillCancelStops(t *testing.T) {
	st := typedBackfillStore(t, typedItems(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	steps := 0
	res, err := BackfillText(ctx, st, EngineFileTextSource(nil), BackfillOptions{
		Apply: true,
		Progress: func(done, total int) {
			steps++
			if done == 1 {
				cancel()
			}
		},
	})
	if err == nil {
		t.Fatalf("err = nil, res = %+v", res)
	}
	if res.Candidates != 6 {
		t.Fatalf("candidates = %+v", res)
	}
	if steps != 1 {
		t.Fatalf("cancel did not stop early: steps=%d", steps)
	}
}

func TestBackfillUnsupportedSourceCountsNoText(t *testing.T) {
	st := typedBackfillStore(t, typedItems(t)[1:2])
	res, err := BackfillText(context.Background(), st, EngineFileTextSource(nil), BackfillOptions{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Candidates != 1 || res.Filled != 1 || res.NoText != 0 {
		t.Fatalf("res = %+v", res)
	}
	if ok, _ := st.HasFullText(1); ok {
		t.Fatal("Apply=false wrote text")
	}
}

func TestBackfillCoversDOCX(t *testing.T) {
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 32)...)
	st := typedBackfillStore(t, []backfillItem{
		{key: "ATT00001", title: "a.docx", contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", path: "storage:a.docx", file: makeDOCX(t, "Word 文档里的文字。")},
		{key: "ATT00002", title: "broken.docx", contentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", path: "storage:broken.docx", file: []byte("not a zip")},
		{key: "ATT00003", title: "old.doc", contentType: "application/msword", path: "storage:old.doc", file: ole},
	})
	n, err := FullTextCandidates(st, 0)
	if err != nil || n != 3 {
		t.Fatalf("candidates = %d %v", n, err)
	}
	res, err := BackfillText(context.Background(), st, EngineFileTextSource(nil), BackfillOptions{Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Filled != 1 || res.NoText != 2 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	s := res.ByType["docx"]
	if s == nil || s.Filled != 1 || s.NoText != 2 {
		t.Fatalf("docx stats = %+v", s)
	}
}
