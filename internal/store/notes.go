package store

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
	"gotero/internal/sync"
)

const noteTitleMax = 120

var (
	noteBlockEnd = regexp.MustCompile(`(</(h\d|p|div)+>)`)
	noteBreak    = regexp.MustCompile(`<br\s*/?>`)
	noteFirstTag = regexp.MustCompile(`^<[^>\n]+[^/]>\n`)
)

func NoteTitle(html string) string {
	text := strings.TrimSpace(html)
	text = noteBlockEnd.ReplaceAllString(text, "$1\n")
	text = noteBreak.ReplaceAllString(text, " ")
	text = unescapeNote(text)
	if noteFirstTag.MatchString(html) {
		text = strings.TrimSpace(text)
	}
	rs := []rune(text)
	if len(rs) > noteTitleMax {
		rs = rs[:noteTitleMax]
	}
	text = string(rs)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		text = text[:i]
	}
	return text
}

func unescapeNote(s string) string {
	if !strings.ContainsAny(s, "<&") {
		return s
	}
	z := xhtml.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return b.String()
		case xhtml.TextToken:
			b.Write(z.Text())
		}
	}
}

type Note struct {
	ID     int64
	Key    string
	Parent int64
	HTML   string
}

func (s *Store) Note(id int64) (*Note, error) {
	r, err := s.Query(`SELECT i.key, n.parent, n.html FROM notes n JOIN items i ON i.id=n.item WHERE n.item=?`, id)
	if err != nil {
		return nil, err
	}
	if !r.Next() {
		return nil, fmt.Errorf("store: note %d not found", id)
	}
	return &Note{ID: id, Key: r.Str("key"), Parent: r.Int("parent"), HTML: r.Str("html")}, nil
}

func (s *Store) itemLibrary(id int64) (sync.Library, string, error) {
	r, err := s.Query(`SELECT key, library FROM items WHERE id=?`, id)
	if err != nil {
		return sync.Library{}, "", err
	}
	if !r.Next() {
		return sync.Library{}, "", fmt.Errorf("store: item %d not found", id)
	}
	lib, err := s.noteLibrary(int(r.Int("library")))
	return lib, r.Str("key"), err
}

func (s *Store) SaveNote(id int64, html string) error {
	lib, key, err := s.itemLibrary(id)
	if err != nil {
		return err
	}
	rec, _, version, err := s.readItem(lib, key)
	if err != nil {
		return err
	}
	if rec == nil || rec.Type != "note" {
		return fmt.Errorf("store: item %d is not a note", id)
	}
	rec.DateModified = nowSQL()
	data := rec.Data()
	delete(data, "title")
	data["note"] = html
	return s.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: key, Version: version, Synced: false, Data: data})
}

func (s *Store) NewNote(parent, coll int64) (int64, error) {
	return s.NewNoteWithHTML(parent, coll, "")
}

func (s *Store) NewNoteWithHTML(parent, coll int64, html string) (int64, error) {
	var lib sync.Library
	var err error
	data := map[string]any{"itemType": "note", "note": html}
	switch {
	case parent != 0:
		var pkey string
		if lib, pkey, err = s.itemLibrary(parent); err != nil {
			return 0, err
		}
		data["parentItem"] = pkey
	case coll != 0:
		r, err := s.Query(`SELECT key, library FROM collections WHERE id=?`, coll)
		if err != nil {
			return 0, err
		}
		if !r.Next() {
			return 0, fmt.Errorf("store: collection %d not found", coll)
		}
		data["collections"] = []any{r.Str("key")}
		if lib, err = s.noteLibrary(int(r.Int("library"))); err != nil {
			return 0, err
		}
	default:
		r, err := s.Query(`SELECT id FROM libraries WHERE type='user' ORDER BY id LIMIT 1`)
		if err != nil {
			return 0, err
		}
		id := 1
		if r.Next() {
			id = int(r.Int("id"))
		}
		if lib, err = s.noteLibrary(id); err != nil {
			return 0, err
		}
	}
	key, err := s.uniqueKey(int(lib.ID))
	if err != nil {
		return 0, err
	}
	now := nowSQL()
	data["dateAdded"], data["dateModified"] = now, now
	if err := s.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	return s.itemID(lib, key)
}

func (s *Store) noteLibrary(id int) (sync.Library, error) {
	typ, err := s.libraryType(id)
	if err != nil {
		return sync.Library{}, err
	}
	return syncLibrary(id, typ), nil
}
