package sync

import (
	"context"
	"testing"
)

func TestFullTextDownloadAndUpload(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	data := []byte("PDF")
	m.addObject(lib, TypeItem, "FT000001", makeAttachment("paper.pdf", md5hex(data), 1000))
	m.setFullText(lib, "FT000001", "indexed text v1")

	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	ft := &FullTextSyncer{Client: m.client(), Store: store, Library: store}
	report, err := ft.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("fulltext sync: %v", err)
	}
	if report.Downloaded != 1 {
		t.Fatalf("downloaded = %d", report.Downloaded)
	}
	content, version, ok, err := store.GetFullText(ctx, lib, "FT000001")
	if err != nil || !ok || content != "indexed text v1" || version == 0 {
		t.Fatalf("content = %q version = %d ok=%v err=%v", content, version, ok, err)
	}

	if err := store.SetUnsyncedFullText(ctx, lib, "FT000001", "indexed text v2"); err != nil {
		t.Fatal(err)
	}
	report, err = ft.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("fulltext upload: %v", err)
	}
	if report.Uploaded != 1 {
		t.Fatalf("uploaded = %d", report.Uploaded)
	}
	m.mu.Lock()
	remote := m.lib(lib).fulltext["FT000001"]
	m.mu.Unlock()
	if remote == nil || remote.content != "indexed text v2" {
		t.Fatalf("remote fulltext = %#v", remote)
	}
	content, _, _, _ = store.GetFullText(ctx, lib, "FT000001")
	if content != "indexed text v2" {
		t.Fatalf("local content = %q", content)
	}
}
