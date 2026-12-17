package store

import "github.com/egoist/mygo/plugins/sqlite"

type ItemStamp struct {
	Modified string
	Version  int64
	Deleted  bool
	Color    string
}

func (s *Store) ChangeCounter() (int64, error) {
	if s == nil || s.db == nil || s.closed.Load() {
		return 0, sqlite.ErrClosed
	}
	return s.gen.Load(), nil
}

func (s *Store) ItemStamps() (map[int64]ItemStamp, error) {
	r, err := s.Query(`SELECT i.id AS id, i.modified AS modified, i.version AS version, i.deleted AS deleted, ifnull(a.color, '') AS color FROM items i LEFT JOIN annotations a ON a.item=i.id`)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]ItemStamp, r.Len())
	for r.Next() {
		out[r.Int("id")] = ItemStamp{
			Modified: r.Str("modified"),
			Version:  r.Int("version"),
			Deleted:  r.Int("deleted") != 0,
			Color:    r.Str("color"),
		}
	}
	return out, nil
}

func (s *Store) CollectionStamps() (map[int64]string, error) {
	r, err := s.Query(`SELECT c.id AS id, c.name AS name, ifnull(p.name, '') AS parent FROM collections c LEFT JOIN collections p ON p.id=c.parent`)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, r.Len())
	for r.Next() {
		name := r.Str("name")
		if parent := r.Str("parent"); parent != "" {
			name += " / " + parent
		}
		out[r.Int("id")] = name
	}
	return out, nil
}
