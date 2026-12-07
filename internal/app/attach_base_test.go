//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
)

func addRelativeAttachment(t *testing.T, a *App, parent connector.Item, ct, path string) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parent.Key,
		Title:       "PDF",
		LinkMode:    "linked_file",
		ContentType: ct,
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return savedItemID(t, a, saved[0].Key)
}

func writeBaseDirFile(t *testing.T, base, rel string) string {
	t.Helper()
	file := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAttachmentBaseDirResolvesRelativePaths(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro base", "Autora", "2004")
	att := addRelativeAttachment(t, a, book, "application/pdf", "attachments:papeles/muestra.pdf")
	if raw, _, err := a.st.AttachmentPath(att); err != nil || raw != "attachments:papeles/muestra.pdf" {
		t.Fatalf("path = %q %v", raw, err)
	}

	if _, err := a.filePathOf(att); err == nil || !strings.Contains(err.Error(), "基础目录") {
		t.Fatalf("without base dir: %v", err)
	}
	a.status = ""
	a.openFileExternal(att)
	if !strings.Contains(a.status, "基础目录") {
		t.Fatalf("status without base dir = %q", a.status)
	}

	base := t.TempDir()
	file := writeBaseDirFile(t, base, "papeles/muestra.pdf")
	if err := a.st.SetPref(prefBaseDir, base); err != nil {
		t.Fatal(err)
	}
	got, err := a.filePathOf(att)
	if err != nil || got != file {
		t.Fatalf("filePathOf = %q %v, want %q", got, err, file)
	}
	if target, ok := a.pdfExportTarget(att); !ok || target.path != file {
		t.Fatalf("export target %+v", target)
	}
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	a.openFileExternal(att)
	if len(opened) != 1 || opened[0] != file {
		t.Fatalf("opened %v, want %q", opened, file)
	}

	other := t.TempDir()
	if err := a.st.SetPref(prefBaseDir, other); err != nil {
		t.Fatal(err)
	}
	if _, err := a.filePathOf(att); err == nil || !strings.Contains(err.Error(), "找不到文件") || !strings.Contains(err.Error(), "基础目录") {
		t.Fatalf("base dir changed: %v", err)
	}
	a.status = ""
	a.openFileExternal(att)
	if !strings.Contains(a.status, "找不到文件") || !strings.Contains(a.status, "基础目录") {
		t.Fatalf("status after base dir change = %q", a.status)
	}
}

func TestAttachmentBaseDirKeepsAbsolutePaths(t *testing.T) {
	a, att, src := linkedFixture(t)
	if err := a.st.SetPref(prefBaseDir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got, err := a.filePathOf(att); err != nil || got != src {
		t.Fatalf("filePathOf = %q %v, want %q", got, err, src)
	}
	if err := a.st.SetPref(prefBaseDir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got, err := a.filePathOf(att); err != nil || got != src {
		t.Fatalf("after base dir change: %q %v, want %q", got, err, src)
	}
}
