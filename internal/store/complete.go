package store

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	CompleteLimit = 10
	completeFetch = 200
)

const (
	fieldPrefixSQL  = `SELECT f.val AS val FROM fields f JOIN items i ON i.id = f.item WHERE f.name = ? AND f.val_fold >= ? AND f.val_fold < ? AND i.library = ? ORDER BY f.val_fold LIMIT ?`
	creatorLastSQL  = `SELECT c.last AS last, c.first AS first FROM creators c JOIN items i ON i.id = c.item WHERE c.mode = 0 AND c.last <> '' AND c.last_fold >= ? AND c.last_fold < ? AND i.library = ? AND NOT EXISTS (SELECT 1 FROM creators x WHERE x.item = ? AND x.role IS ? AND x.last = c.last AND x.first IS c.first) ORDER BY c.last_fold, c.first_fold LIMIT ?`
	creatorFirstSQL = `SELECT c.first AS v FROM creators c JOIN items i ON i.id = c.item WHERE c.mode = 0 AND c.first <> '' AND c.first_fold >= ? AND c.first_fold < ? AND i.library = ? AND NOT EXISTS (SELECT 1 FROM creators x WHERE x.item = ? AND x.role IS ? AND x.last IS c.last AND x.first = c.first) ORDER BY c.first_fold LIMIT ?`
	creatorFullSQL  = `SELECT c.last AS v FROM creators c JOIN items i ON i.id = c.item WHERE c.mode = 1 AND c.last <> '' AND c.last_fold >= ? AND c.last_fold < ? AND i.library = ? AND NOT EXISTS (SELECT 1 FROM creators x WHERE x.item = ? AND x.role IS ? AND x.last = c.last AND x.first IS c.first) ORDER BY c.last_fold LIMIT ?`
)

type CreatorMatch struct {
	Last  string
	First string
}

func (s *Store) FieldValuePrefix(lib int, base, prefix string, limit int) ([]string, error) {
	lo, hi, ok := prefixBounds(prefix, limit)
	if !ok {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, name := range mappedFields(base) {
		rows, err := s.Query(fieldPrefixSQL, name, lo, hi, lib, completeFetch)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			v := rows.Str("val")
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
		}
	}
	sortFolded(out)
	return trimLimit(out, limit), nil
}

func (s *Store) CreatorLastPrefix(lib int, item int64, role, prefix string, limit int) ([]CreatorMatch, error) {
	lo, hi, ok := prefixBounds(prefix, limit)
	if !ok {
		return nil, nil
	}
	rows, err := s.Query(creatorLastSQL, lo, hi, lib, item, role, completeFetch)
	if err != nil {
		return nil, err
	}
	out := make([]CreatorMatch, 0, limit)
	seen := map[string]bool{}
	for rows.Next() {
		m := CreatorMatch{Last: rows.Str("last"), First: rows.Str("first")}
		k := m.Last + "\x00" + m.First
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := Fold(out[i].Last), Fold(out[j].Last)
		if a != b {
			return a < b
		}
		return Fold(out[i].First) < Fold(out[j].First)
	})
	return out[:min(len(out), limit)], nil
}

func (s *Store) CreatorFirstPrefix(lib int, item int64, role, prefix string, limit int) ([]string, error) {
	lo, hi, ok := prefixBounds(prefix, limit)
	if !ok {
		return nil, nil
	}
	return s.columnPrefix(creatorFirstSQL, []any{lo, hi, lib, item, role}, limit)
}

func (s *Store) CreatorFullPrefix(lib int, item int64, role, prefix string, limit int) ([]string, error) {
	lo, hi, ok := prefixBounds(prefix, limit)
	if !ok {
		return nil, nil
	}
	return s.columnPrefix(creatorFullSQL, []any{lo, hi, lib, item, role}, limit)
}

func (s *Store) columnPrefix(q string, args []any, limit int) ([]string, error) {
	rows, err := s.Query(q, append(args, completeFetch)...)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, limit)
	seen := map[string]bool{}
	for rows.Next() {
		v := rows.Str("v")
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sortFolded(out)
	return trimLimit(out, limit), nil
}

func prefixBounds(prefix string, limit int) (string, string, bool) {
	if !utf8.ValidString(prefix) {
		return "", "", false
	}
	prefix = Fold(strings.TrimSpace(prefix))
	if prefix == "" || limit <= 0 {
		return "", "", false
	}
	r := []rune(prefix)
	last := r[len(r)-1]
	if last == unicode.MaxRune {
		return "", "", false
	}
	r[len(r)-1] = last + 1
	return prefix, string(r), true
}

func sortFolded(vals []string) {
	keys := make(map[string]string, len(vals))
	for _, v := range vals {
		keys[v] = Fold(v)
	}
	sort.SliceStable(vals, func(i, j int) bool { return keys[vals[i]] < keys[vals[j]] })
}

func trimLimit(vals []string, limit int) []string {
	if len(vals) > limit {
		return vals[:limit]
	}
	return vals
}
