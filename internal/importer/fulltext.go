package importer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/store"
)

type FullTextResult struct {
	ZoteroIndexed int
	Imported      int
	Skipped       int
	Missing       int
	Chars         int
	Duration      time.Duration
}

type ftAttachment struct {
	item   int64
	key    string
	parent int64
	path   string
}

func ImportFullText(st *store.Store, zoteroDir string) (*FullTextResult, error) {
	start := time.Now()
	res := &FullTextResult{}
	indexed := map[int64]bool{}
	ftdb := filepath.Join(zoteroDir, "fulltext.sqlite")
	if _, err := os.Stat(ftdb); err == nil {
		db, err := sqlite.Open(context.Background(), ftdb, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5 * time.Second})
		if err != nil {
			return nil, fmt.Errorf("fulltext: open %s: %w", ftdb, err)
		}
		rows, err := db.Query(context.Background(), `SELECT itemID, version FROM fulltextIndexState WHERE version > 0`)
		if err == nil {
			for i := range rows.Values {
				if len(rows.Values[i]) == 0 {
					continue
				}
				if id, ok := rows.Values[i][0].(int64); ok {
					indexed[id] = true
				}
			}
		}
		db.Close()
	}
	res.ZoteroIndexed = len(indexed)

	atts, err := attachments(st)
	if err != nil {
		return nil, err
	}
	for _, att := range atts {
		if ok, err := st.HasFullText(att.item); err == nil && ok {
			res.Skipped++
			continue
		}
		text, err := readFTCache(zoteroDir, att)
		if err != nil || strings.TrimSpace(text) == "" {
			res.Missing++
			continue
		}
		if err := st.SetItemFullText(att.item, text); err != nil {
			return nil, err
		}
		res.Imported++
		res.Chars += len([]rune(text))
	}
	res.Duration = time.Since(start)
	return res, nil
}

func attachments(st *store.Store) ([]ftAttachment, error) {
	r, err := st.Query(`SELECT i.id AS item, i.key AS key, i.parent AS parent, a.path AS path
		FROM attachments a JOIN items i ON i.id=a.item WHERE i.deleted=0 ORDER BY i.id`)
	if err != nil {
		return nil, err
	}
	out := make([]ftAttachment, 0, r.Len())
	for r.Next() {
		out = append(out, ftAttachment{item: r.Int("item"), key: r.Str("key"), parent: r.Int("parent"), path: r.Str("path")})
	}
	return out, nil
}

func readFTCache(zoteroDir string, att ftAttachment) (string, error) {
	candidates := []string{filepath.Join(zoteroDir, "storage", att.key, ".zotero-ft-cache")}
	if att.path != "" {
		name := strings.TrimPrefix(att.path, "storage:")
		if name != "" && !strings.HasPrefix(name, "/") {
			candidates = append(candidates, filepath.Join(zoteroDir, "storage", att.key, filepath.Base(name)+".zotero-ft-cache"))
		}
	}
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		return normalizeText(string(raw)), nil
	}
	return "", os.ErrNotExist
}

func normalizeText(s string) string {
	s = strings.ReplaceAll(s, "\f", "\n")
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func ImportFullTextFrom(dbPath, zoteroDir string) (*FullTextResult, error) {
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", dbPath, err)
	}
	defer st.Close()
	return ImportFullText(st, zoteroDir)
}

func FullTextReport(dbPath, zoteroDir, query string, n int) (*FullTextResult, time.Duration, time.Duration, int, error) {
	st, err := store.Open(dbPath)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	defer st.Close()
	res, err := ImportFullText(st, zoteroDir)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	hits, err := st.Search(query, 50)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if n < 1 {
		n = 1
	}
	took := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		if _, err := st.Search(query, 50); err != nil {
			return nil, 0, 0, 0, err
		}
		took = append(took, time.Since(start))
	}
	sortDurations(took)
	return res, took[len(took)/2], took[len(took)-1-len(took)/100], len(hits), nil
}

func sortDurations(d []time.Duration) {
	for i := 1; i < len(d); i++ {
		for j := i; j > 0 && d[j] < d[j-1]; j-- {
			d[j], d[j-1] = d[j-1], d[j]
		}
	}
}
