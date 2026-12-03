package importer

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"gotero/model"
)

func cloneTestData(t *testing.T, zoteroDir string) *srcData {
	t.Helper()
	return &srcData{
		items: []model.Item{{ID: 1, Key: "KEY00001"}},
		attachments: []model.Attachment{{
			ItemID: 1,
			Path:   "storage:paper.pdf",
			Hash:   mustMD5(t, []byte("hash target")),
		}},
	}
}

func mustMD5(t *testing.T, data []byte) string {
	t.Helper()
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCloneFilesByName(t *testing.T) {
	zoteroDir := t.TempDir()
	dataDir := t.TempDir()
	writeFile(t, filepath.Join(zoteroDir, "storage", "KEY00001", "paper.pdf"), []byte("by name"))
	src := cloneTestData(t, zoteroDir)
	src.attachments[0].Hash = mustMD5(t, []byte("by name"))

	cloned, failed, err := cloneFiles(context.Background(), zoteroDir, dataDir, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cloned != 1 || failed != 0 {
		t.Fatalf("cloned=%d failed=%d", cloned, failed)
	}
	if got := readFile(t, filepath.Join(dataDir, "storage", "KEY00001", "paper.pdf")); got != "by name" {
		t.Fatalf("copied content %q", got)
	}
}
