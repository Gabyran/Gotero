package store

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gotero/internal/platform"
	"gotero/internal/sync"
)

var (
	_ sync.FileStorage   = (*Store)(nil)
	_ sync.FullTextStore = (*Store)(nil)
)

func (s *Store) attachmentPath(key string) (string, error) {
	r, err := s.Query(`SELECT a.path FROM attachments a JOIN items i ON i.id=a.item WHERE i.key=?`, key)
	if err != nil {
		return "", err
	}
	if !r.Next() {
		return "", nil
	}
	return r.Str("path"), nil
}

func (s *Store) filePath(key string) string {
	name := ""
	if path, err := s.attachmentPath(key); err == nil {
		name = strings.TrimPrefix(path, "storage:")
	}
	if name == "" {
		name = "file"
	}
	return filepath.Join(s.dir, "storage", key, filepath.Base(name))
}

func (s *Store) Stat(ctx context.Context, key string) (sync.FileInfo, error) {
	st, err := os.Stat(s.filePath(key))
	if err != nil {
		if os.IsNotExist(err) {
			return sync.FileInfo{}, nil
		}
		return sync.FileInfo{}, err
	}
	return sync.FileInfo{Exists: true, Size: st.Size(), ModTime: st.ModTime().UnixMilli()}, nil
}

func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	return os.Open(s.filePath(key))
}

func (s *Store) Create(ctx context.Context, key string) (io.WriteCloser, error) {
	path := s.filePath(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	return os.Create(path)
}

func (s *Store) SetModTime(ctx context.Context, key string, mtime int64) error {
	t := time.UnixMilli(mtime)
	return os.Chtimes(s.filePath(key), t, t)
}

func (s *Store) Remove(ctx context.Context, key string) error {
	return platform.Remove(runtime.GOOS, s.filePath(key))
}

func (s *Store) FullTextVersion(ctx context.Context, lib sync.Library) (int, error) {
	r, err := s.Query(`SELECT fulltext_version FROM sync_library WHERE lib=?`, libKey(lib))
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("fulltext_version")), nil
	}
	return 0, nil
}

func (s *Store) SetFullTextVersion(ctx context.Context, lib sync.Library, version int) error {
	return s.syncLibField(lib, "fulltext_version", version)
}

func (s *Store) GetFullText(ctx context.Context, lib sync.Library, itemKey string) (string, int, bool, error) {
	id, err := s.itemID(lib, itemKey)
	if err != nil {
		return "", 0, false, err
	}
	if id == 0 {
		return "", 0, false, nil
	}
	r, err := s.Query(`SELECT text, version FROM fulltext_doc WHERE item=?`, id)
	if err != nil {
		return "", 0, false, err
	}
	if !r.Next() {
		return "", 0, false, nil
	}
	return r.Str("text"), int(r.Int("version")), true, nil
}

func (s *Store) PutFullText(ctx context.Context, lib sync.Library, itemKey string, content string, version int) error {
	id, err := s.itemID(lib, itemKey)
	if err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("store: full text for unknown item %s", itemKey)
	}
	chars := len([]rune(content))
	if err := s.Exec(`INSERT INTO fulltext_doc(item, version, synced, indexed_chars, total_chars, indexed_pages, total_pages, text) VALUES(?,?,0,?,?,0,0,?)
		ON CONFLICT(item) DO UPDATE SET version=excluded.version, synced=0, indexed_chars=excluded.indexed_chars, total_chars=excluded.total_chars, text=excluded.text`,
		id, version, chars, chars, content); err != nil {
		return err
	}
	if err := s.rebuildSearch(id); err != nil {
		return err
	}
	r, err := s.Query(`SELECT parent FROM items WHERE id=?`, id)
	if err != nil {
		return err
	}
	if r.Next() {
		if parent := r.Int("parent"); parent != 0 {
			return s.rebuildSearch(parent)
		}
	}
	return nil
}

func (s *Store) UnsyncedFullText(ctx context.Context, lib sync.Library, maxItems int, maxBytes int) ([]sync.FullTextItem, error) {
	r, err := s.Query(`SELECT i.key, f.text, f.indexed_chars, f.total_chars, f.indexed_pages, f.total_pages
		FROM fulltext_doc f JOIN items i ON i.id=f.item
		WHERE i.library=? AND f.synced=0 AND f.text<>'' ORDER BY i.key LIMIT ?`, int(lib.ID), maxItems)
	if err != nil {
		return nil, err
	}
	out := make([]sync.FullTextItem, 0, r.Len())
	total := 0
	for r.Next() {
		text := r.Str("text")
		if total > 0 && total+len(text) > maxBytes {
			break
		}
		total += len(text)
		out = append(out, sync.FullTextItem{
			Key:          r.Str("key"),
			Content:      text,
			IndexedChars: int(r.Int("indexed_chars")),
			TotalChars:   int(r.Int("total_chars")),
			IndexedPages: int(r.Int("indexed_pages")),
			TotalPages:   int(r.Int("total_pages")),
		})
	}
	return out, nil
}

func (s *Store) MarkFullTextSynced(ctx context.Context, lib sync.Library, keys []string, version int) error {
	for _, key := range keys {
		id, err := s.itemID(lib, key)
		if err != nil {
			return err
		}
		if id == 0 {
			continue
		}
		if err := s.Exec(`UPDATE fulltext_doc SET synced=1, version=? WHERE item=?`, version, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SetItemFullText(itemID int64, text string) error {
	chars := len([]rune(text))
	if err := s.Exec(`INSERT INTO fulltext_doc(item, version, synced, indexed_chars, total_chars, indexed_pages, total_pages, text) VALUES(?,0,0,?,?,0,0,?)
		ON CONFLICT(item) DO UPDATE SET indexed_chars=excluded.indexed_chars, total_chars=excluded.total_chars, text=excluded.text`,
		itemID, chars, chars, text); err != nil {
		return err
	}
	if err := s.rebuildSearch(itemID); err != nil {
		return err
	}
	r, err := s.Query(`SELECT parent FROM items WHERE id=?`, itemID)
	if err != nil {
		return err
	}
	if r.Next() {
		if parent := r.Int("parent"); parent != 0 {
			return s.rebuildSearch(parent)
		}
	}
	return nil
}

func (s *Store) HasFullText(itemID int64) (bool, error) {
	r, err := s.Query(`SELECT 1 FROM fulltext_doc WHERE item=? AND text<>''`, itemID)
	if err != nil {
		return false, err
	}
	return r.Next(), nil
}
