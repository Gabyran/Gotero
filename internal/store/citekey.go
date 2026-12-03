package store

import (
	"strings"

	"gotero/internal/sync"
)

type MissingCitationKey struct {
	ID      int64
	Library int64
	Key     string
}

func (s *Store) ItemsMissingCitationKey() ([]MissingCitationKey, error) {
	r, err := s.Query(`SELECT i.id AS id, i.library AS library, i.key AS key FROM items i
		LEFT JOIN fields f ON f.item=i.id AND f.name='citationKey'
		WHERE i.deleted=0 AND i.parent=0 AND i.type NOT IN ('attachment','note','annotation')
		AND (f.item IS NULL OR f.val='')
		ORDER BY i.id`)
	if err != nil {
		return nil, err
	}
	out := make([]MissingCitationKey, 0, r.Len())
	for r.Next() {
		out = append(out, MissingCitationKey{ID: r.Int("id"), Library: r.Int("library"), Key: r.Str("key")})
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
