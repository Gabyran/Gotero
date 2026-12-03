package sync

import (
	"context"
	"testing"
)

func TestSyncerEndToEnd(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	data := []byte("PDF V1")
	mtime := int64(1700000020000)
	m.addObject(lib, TypeItem, "E2E00001", makeAttachment("e2e.pdf", md5hex(data), mtime))
	m.addFile(lib, "E2E00001", data, mtime, "e2e.pdf")
	m.setFullText(lib, "E2E00001", "full text v1")

	files := NewMemoryFiles()
	syncer := &Syncer{
		Engine:   engine,
		Files:    &FileSyncer{Client: m.client(), Store: store, Files: files},
		FullText: &FullTextSyncer{Client: m.client(), Store: store, Library: store},
	}
	report, err := syncer.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if report.Files == nil || report.Files.Downloaded != 1 {
		t.Fatalf("files report = %#v", report.Files)
	}
	if report.FullText == nil || report.FullText.Downloaded != 1 {
		t.Fatalf("fulltext report = %#v", report.FullText)
	}
	if got, _ := files.Get("E2E00001"); string(got) != string(data) {
		t.Fatalf("file = %q", got)
	}

	newData := []byte("PDF V2 LONGER")
	files.Put("E2E00001", newData, mtime+1000)
	item, _, _ := store.GetObject(ctx, lib, TypeItem, "E2E00001")
	item.Synced = false
	store.PutObject(ctx, lib, TypeItem, item)
	store.SetUnsyncedFullText(ctx, lib, "E2E00001", "full text v2")

	report, err = syncer.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	if report.Files.Uploaded != 1 {
		t.Fatalf("files uploaded = %d", report.Files.Uploaded)
	}
	if report.FullText.Uploaded != 1 {
		t.Fatalf("fulltext uploaded = %d", report.FullText.Uploaded)
	}
	if remote := m.getFile(lib, "E2E00001"); string(remote.data) != string(newData) {
		t.Fatalf("remote file = %q", remote.data)
	}
	m.mu.Lock()
	ft := m.lib(lib).fulltext["E2E00001"]
	m.mu.Unlock()
	if ft == nil || ft.content != "full text v2" {
		t.Fatalf("remote fulltext = %#v", ft)
	}
}
