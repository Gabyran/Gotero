package store

import (
	"os"
	"path/filepath"
	"testing"
)

func openBench(b *testing.B) *Store {
	b.Helper()
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		b.Skip("GOTERO_DATA not set")
	}
	path := filepath.Join(dir, "gotero.db")
	if _, err := os.Stat(path); err != nil {
		b.Skip("no gotero library in GOTERO_DATA")
	}
	s, err := Open(path)
	if err != nil {
		b.Skip("no library:", err)
	}
	return s
}

var queries = []string{
	"poética", "novela", "memoria", "traducción", "narrativa",
	"翻译", "叙述", "诗歌", "摘要", "ficción",
	"metaficción", "ensayo", "a", "la", "de",
}
