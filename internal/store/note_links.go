package store

import (
	"strings"

	xhtml "golang.org/x/net/html"
)

const goteroItemScheme = "gotero://item/"

func noteRefKeys(html string) []string {
	z := xhtml.NewTokenizer(strings.NewReader(html))
	seen := map[string]bool{}
	var out []string
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return out
		}
		if tt != xhtml.StartTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		if string(name) != "a" || !hasAttr {
			continue
		}
		for {
			k, v, more := z.TagAttr()
			if string(k) == "href" {
				if key, ok := noteRefKey(string(v)); ok && !seen[key] {
					seen[key] = true
					out = append(out, key)
				}
			}
			if !more {
				break
			}
		}
	}
}

func noteRefKey(href string) (string, bool) {
	h := strings.TrimSpace(href)
	if h == "" {
		return "", false
	}
	low := strings.ToLower(h)
	switch {
	case strings.HasPrefix(low, goteroItemScheme):
		return noteRefTail(h[len(goteroItemScheme):])
	case strings.HasPrefix(low, "gotero:item:"):
		return noteRefTail(h[len("gotero:item:"):])
	case strings.HasPrefix(low, "zotero://select/"), strings.HasPrefix(low, "zotero://open-pdf/"):
		return noteRefAfter(h, "/items/")
	case strings.HasPrefix(low, "http://zotero.org/"), strings.HasPrefix(low, "https://zotero.org/"):
		return noteRefAfter(h, "/items/")
	}
	return "", false
}

func noteRefAfter(href, marker string) (string, bool) {
	i := strings.LastIndex(strings.ToLower(href), marker)
	if i < 0 {
		return "", false
	}
	return noteRefTail(href[i+len(marker):])
}

func noteRefTail(tail string) (string, bool) {
	if i := strings.IndexAny(tail, "?#/"); i >= 0 {
		tail = tail[:i]
	}
	tail = strings.TrimSpace(tail)
	if tail == "" || len(tail) > 32 {
		return "", false
	}
	for i := 0; i < len(tail); i++ {
		ch := tail[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			continue
		}
		return "", false
	}
	return tail, true
}

const noteLinksMeta = "note_links_backfilled"

type NoteRef struct {
	ID          int64
	Key         string
	Title       string
	Parent      int64
	ParentTitle string
	Modified    string
}

func (s *Store) indexNoteLinks(noteID int64, library int, html string) error {
	if err := s.Exec(`DELETE FROM note_links WHERE note=?`, noteID); err != nil {
		return err
	}
	keys := noteRefKeys(html)
	if len(keys) == 0 {
		return nil
	}
	stmts := make([]Stmt, 0, len(keys))
	for _, key := range keys {
		id, err := s.ItemIDByKey(library, key)
		if err != nil {
			return err
		}
		if id == 0 || id == noteID {
			continue
		}
		stmts = append(stmts, Stmt{SQL: `INSERT OR REPLACE INTO note_links(note, item) VALUES(?,?)`, Args: []any{noteID, id}})
	}
	return s.Batch(stmts)
}

func (s *Store) Backlinks(item int64) ([]NoteRef, error) {
	r, err := s.Query(`SELECT l.note AS note, i.key AS key, i.modified AS modified,
		COALESCE(n.title, '') AS title, n.parent AS parent, COALESCE(p.title, '') AS ptitle
		FROM note_links l
		JOIN items i ON i.id=l.note AND i.deleted=0
		JOIN notes n ON n.item=l.note
		LEFT JOIN items p ON p.id=n.parent
		WHERE l.item=?
		ORDER BY i.modified DESC, l.note DESC`, item)
	if err != nil {
		return nil, err
	}
	out := make([]NoteRef, 0, r.Len())
	for r.Next() {
		out = append(out, NoteRef{
			ID:          r.Int("note"),
			Key:         r.Str("key"),
			Title:       r.Str("title"),
			Parent:      r.Int("parent"),
			ParentTitle: r.Str("ptitle"),
			Modified:    r.Str("modified"),
		})
	}
	return out, nil
}

func (s *Store) BackfillNoteLinks() (int, error) {
	r, err := s.Query(`SELECT n.item AS item, i.library AS library, n.html AS html
		FROM notes n JOIN items i ON i.id=n.item WHERE i.deleted=0`)
	if err != nil {
		return 0, err
	}
	type row struct {
		id   int64
		lib  int
		html string
	}
	var rows []row
	for r.Next() {
		rows = append(rows, row{id: r.Int("item"), lib: int(r.Int("library")), html: r.Str("html")})
	}
	for _, x := range rows {
		if err := s.indexNoteLinks(x.id, x.lib, x.html); err != nil {
			return 0, err
		}
	}
	if err := s.Exec(`INSERT OR REPLACE INTO meta(k, v) VALUES(?, '1')`, noteLinksMeta); err != nil {
		return 0, err
	}
	return len(rows), nil
}

func (s *Store) NoteLinksBackfilled() bool {
	r, err := s.Query(`SELECT v FROM meta WHERE k=?`, noteLinksMeta)
	return err == nil && r.Next() && r.Str("v") == "1"
}

func (s *Store) EnsureNoteLinks() error {
	if s.NoteLinksBackfilled() {
		return nil
	}
	_, err := s.BackfillNoteLinks()
	return err
}
