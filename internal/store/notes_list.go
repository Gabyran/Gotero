package store

import (
	"strings"

	"gotero/tokenize"
)

type NoteRow struct {
	ID          int64
	Key         string
	Title       string
	Modified    string
	Parent      int64
	ParentTitle string
}

func (s *Store) ListNotes(lib int, query string, limit int) ([]NoteRow, error) {
	args := []any{lib}
	q := `SELECT i.id, i.key, i.modified, n.parent, COALESCE(n.title, '') AS title, COALESCE(p.title, '') AS ptitle
		FROM notes n JOIN items i ON i.id=n.item LEFT JOIN items p ON p.id=n.parent
		WHERE i.deleted=0 AND i.library=?`
	if text := strings.TrimSpace(query); text != "" {
		if expr, like := tokenize.Query(text); expr != "" {
			q += ` AND i.id IN (SELECT rowid FROM search WHERE search MATCH ?)`
			args = append(args, expr)
		} else {
			q += ` AND (n.title LIKE ? OR n.html LIKE ?)`
			args = append(args, like, like)
		}
	}
	q += ` ORDER BY i.modified DESC, i.id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	r, err := s.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var out []NoteRow
	for r.Next() {
		out = append(out, NoteRow{
			ID:          r.Int("id"),
			Key:         r.Str("key"),
			Title:       r.Str("title"),
			Modified:    r.Str("modified"),
			Parent:      r.Int("parent"),
			ParentTitle: r.Str("ptitle"),
		})
	}
	return out, nil
}
