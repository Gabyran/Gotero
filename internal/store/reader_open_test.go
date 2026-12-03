package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func attachmentText(t *testing.T, st *Store, key string) string {
	t.Helper()
	f, err := st.OpenAttachment(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOpenAttachmentFollowsAbsolutePath(t *testing.T) {
	st, _ := libStore(t)
	src := filepath.Join(t.TempDir(), "enlace.pdf")
	if err := os.WriteFile(src, []byte("%PDF-1.4 absoluto"), 0o644); err != nil {
		t.Fatal(err)
	}
	attStoreItem(t, st, "", "ATTENL01", "PDF", src)
	if got := attachmentText(t, st, "ATTENL01"); got != "%PDF-1.4 absoluto" {
		t.Fatalf("contents = %q", got)
	}
}

func TestOpenAttachmentFollowsBaseDirPath(t *testing.T) {
	st, _ := libStore(t)
	base := t.TempDir()
	if err := st.SetPref(BaseAttachmentPathPref, base); err != nil {
		t.Fatal(err)
	}
	file := writeBaseFile(t, base, "papeles/enlace.pdf")
	attStoreItem(t, st, "", "ATTENL02", "PDF", "attachments:papeles/enlace.pdf")
	if got := attachmentText(t, st, "ATTENL02"); got != "%PDF-1.4" {
		t.Fatalf("contents = %q", got)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := st.OpenAttachment(context.Background(), "ATTENL02"); err == nil ||
		!strings.Contains(err.Error(), "找不到文件") || !strings.Contains(err.Error(), "基础目录") {
		t.Fatalf("missing file error = %v", err)
	}
}

func TestOpenAttachmentKeepsStoragePaths(t *testing.T) {
	st, dbPath := libStore(t)
	attStoreItem(t, st, filepath.Dir(dbPath), "ATTENL04", "PDF", "storage:viejo.pdf")
	if got := attachmentText(t, st, "ATTENL04"); got != "%PDF-1.4 test" {
		t.Fatalf("contents = %q", got)
	}
}
