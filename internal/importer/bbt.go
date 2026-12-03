package importer

import (
	"encoding/json"
	"os"
	"path/filepath"

	"gotero/internal/store"
)

type bbtEntry struct {
	Library int64
	Key     string
	Cite    string
}

func ImportBetterBibTeX(db *store.Store, zoteroDir string) (int, error) {
	if db == nil {
		return 0, nil
	}
	entries, err := bbtSQLiteEntries(zoteroDir)
	if err != nil {
		return 0, err
	}
	entries = append(entries, bbtReadOnlyEntries(zoteroDir)...)
	if len(entries) == 0 {
		return 0, nil
	}

	done := map[int64]bool{}
	n := 0
	for _, e := range entries {
		id, ok := bbtItemID(db, e.Library, e.Key)
		if !ok || done[id] {
			continue
		}
		if bbtHasKey(db, id) {
			continue
		}
		if err := db.SetCitationKeyQuiet(id, e.Cite); err != nil {
			continue
		}
		done[id] = true
		n++
	}
	return n, nil
}

func bbtHasCitationKeyTable(db *store.Store) bool {
	r, err := db.Query(`PRAGMA table_info(citationkey)`)
	if err != nil {
		return false
	}
	cols := map[string]bool{}
	for r.Next() {
		cols[r.Str("name")] = true
	}
	for _, c := range []string{"itemKey", "libraryID", "citationKey"} {
		if !cols[c] {
			return false
		}
	}
	return true
}

func bbtHasKey(db *store.Store, id int64) bool {
	r, err := db.Query(`SELECT 1 AS x FROM fields WHERE item=? AND name='citationKey' AND val<>''`, id)
	return err == nil && r.Next()
}

func bbtItemID(db *store.Store, library int64, key string) (int64, bool) {
	r, err := db.Query(`SELECT id FROM items WHERE library=? AND key=?`, library, key)
	if err != nil || !r.Next() {
		return 0, false
	}
	return r.Int("id"), true
}

func openBBTSource(src string) (*store.Store, func(), error) {
	tmp, err := os.MkdirTemp("", "gotero-bbt-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	dst := filepath.Join(tmp, "better-bibtex.sqlite")
	if err := copyFile(src, dst); err != nil {
		cleanup()
		return nil, nil, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(src + suffix); err != nil {
			continue
		}
		if err := copyFile(src+suffix, dst+suffix); err != nil {
			cleanup()
			return nil, nil, err
		}
	}
	db, err := store.OpenRO(dst)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return db, func() { db.Close(); cleanup() }, nil
}

func bbtSQLiteEntries(zoteroDir string) ([]bbtEntry, error) {
	src := filepath.Join(zoteroDir, "better-bibtex.sqlite")
	if _, err := os.Stat(src); err != nil {
		return nil, nil
	}
	srcDB, cleanup, err := openBBTSource(src)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	if !bbtHasCitationKeyTable(srcDB) {
		return nil, nil
	}
	r, err := srcDB.Query(`SELECT libraryID AS libraryID, itemKey AS itemKey, citationKey AS citationKey FROM citationkey`)
	if err != nil {
		return nil, nil
	}
	var entries []bbtEntry
	for r.Next() {
		e := bbtEntry{Library: r.Int("libraryID"), Key: r.Str("itemKey"), Cite: r.Str("citationKey")}
		if e.Key == "" || e.Cite == "" {
			continue
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func bbtReadOnlyEntries(zoteroDir string) []bbtEntry {
	raw, err := os.ReadFile(filepath.Join(zoteroDir, "better-bibtex", "read-only.json"))
	if err != nil {
		return nil
	}
	var rows []struct {
		ItemKey     string `json:"itemKey"`
		LibraryID   int64  `json:"libraryID"`
		CitationKey string `json:"citationKey"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	var out []bbtEntry
	for _, r := range rows {
		if r.ItemKey == "" || r.CitationKey == "" || r.LibraryID == 0 {
			continue
		}
		out = append(out, bbtEntry{Library: r.LibraryID, Key: r.ItemKey, Cite: r.CitationKey})
	}
	return out
}
