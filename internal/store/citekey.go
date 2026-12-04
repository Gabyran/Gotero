package store

import (
	"strings"

	"gotero/internal/connector"
	"gotero/internal/sync"
)

type MissingCitationKey struct {
	ID      int64
	Library int64
	Key     string
	Data    connector.ItemData
}

type CitationKeyUpdate struct {
	ID      int64
	Library int64
	Key     string
	CiteKey string
}

func (s *Store) ItemsMissingCitationKey() ([]MissingCitationKey, error) {
	r, err := s.Query(`SELECT i.id AS id, i.library AS library, i.key AS key, i.type AS type, i.title AS title, i.date AS date FROM items i
		LEFT JOIN fields f ON f.item=i.id AND f.name='citationKey'
		WHERE i.deleted=0 AND i.parent=0 AND i.type NOT IN ('attachment','note','annotation')
		AND (f.item IS NULL OR f.val='')
		ORDER BY i.id`)
	if err != nil {
		return nil, err
	}
	out := make([]MissingCitationKey, 0, r.Len())
	byID := make(map[int64]int, r.Len())
	ids := make([]int64, 0, r.Len())
	for r.Next() {
		id := r.Int("id")
		byID[id] = len(out)
		ids = append(ids, id)
		d := connector.ItemData{
			Key:      r.Str("key"),
			ItemType: r.Str("type"),
			Title:    r.Str("title"),
			Extra:    map[string]any{},
		}
		if dt := r.Str("date"); dt != "" {
			d.Extra["date"] = dt
		}
		out = append(out, MissingCitationKey{
			ID:      id,
			Library: r.Int("library"),
			Key:     r.Str("key"),
			Data:    d,
		})
	}
	if len(ids) == 0 {
		return out, nil
	}
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		end := min(start+chunk, len(ids))
		in := joinIDs(ids[start:end])
		fr, err := s.Query(`SELECT item, name, val FROM fields WHERE item IN (` + in + `) AND name IN ('title','date','extra','shortTitle','publicationTitle')`)
		if err != nil {
			return nil, err
		}
		for fr.Next() {
			idx, ok := byID[fr.Int("item")]
			if !ok {
				continue
			}
			name, val := fr.Str("name"), fr.Str("val")
			if name == "title" {
				out[idx].Data.Title = val
			} else {
				out[idx].Data.Extra[name] = val
			}
		}
		cr, err := s.Query(`SELECT item, first, last, mode, role FROM creators WHERE item IN (` + in + `) ORDER BY item, ord`)
		if err != nil {
			return nil, err
		}
		for cr.Next() {
			idx, ok := byID[cr.Int("item")]
			if !ok {
				continue
			}
			c := connector.Creator{CreatorType: cr.Str("role")}
			if cr.Int("mode") == 1 {
				c.Name = cr.Str("last")
			} else {
				c.FirstName = cr.Str("first")
				c.LastName = cr.Str("last")
			}
			out[idx].Data.Creators = append(out[idx].Data.Creators, c)
		}
	}
	return out, nil
}

func (s *Store) CitationKeys() (map[int64]map[string]bool, error) {
	r, err := s.Query(`SELECT i.library AS library, f.val AS val FROM items i
		JOIN fields f ON f.item=i.id AND f.name='citationKey'
		WHERE i.deleted=0 AND f.val<>''`)
	if err != nil {
		return nil, err
	}
	out := map[int64]map[string]bool{}
	for r.Next() {
		lib := r.Int("library")
		if out[lib] == nil {
			out[lib] = map[string]bool{}
		}
		out[lib][strings.ToLower(r.Str("val"))] = true
	}
	return out, nil
}

func (s *Store) SetCitationKeyQuiet(id int64, key string) error {
	lib, itemKey, err := s.itemLibKey(id)
	if err != nil {
		return err
	}
	return s.Batch([]Stmt{
		{SQL: `INSERT OR REPLACE INTO fields(item, name, val, val_fold) VALUES(?,?,?,?)`, Args: []any{id, "citationKey", key, Fold(key)}},
		{SQL: `UPDATE sync_object SET json=json_set(json,'$.citationKey',?) WHERE lib=? AND type=? AND key=?`, Args: []any{key, libKey(lib), string(sync.TypeItem), itemKey}},
	})
}

func (s *Store) SetCitationKeysQuiet(updates []CitationKeyUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	libCache := map[int64]string{}
	stmts := make([]Stmt, 0, len(updates)*2)
	for _, u := range updates {
		lk, ok := libCache[u.Library]
		if !ok {
			lk = libKey(s.libraryOf(u.Library))
			libCache[u.Library] = lk
		}
		stmts = append(stmts,
			Stmt{SQL: `INSERT OR REPLACE INTO fields(item, name, val, val_fold) VALUES(?,?,?,?)`, Args: []any{u.ID, "citationKey", u.CiteKey, Fold(u.CiteKey)}},
			Stmt{SQL: `UPDATE sync_object SET json=json_set(json,'$.citationKey',?) WHERE lib=? AND type=? AND key=?`, Args: []any{u.CiteKey, lk, string(sync.TypeItem), u.Key}},
		)
	}
	return s.Batch(stmts)
}
