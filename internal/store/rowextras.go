package store

import (
	"strings"
)

type RowExtra struct {
	Fields      map[string]string
	Tags        []string
	Collections []string
	Notes       int
}

func (s *Store) RowCollections(ids []int64) (map[int64][]string, error) {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out, nil
	}
	r, err := s.Query(`SELECT ci.item AS item, c.name AS name FROM collection_items ci JOIN collections c ON c.id=ci.coll WHERE ci.item IN (` + joinIDs(ids) + `) ORDER BY ci.item, c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		id := r.Int("item")
		out[id] = append(out[id], r.Str("name"))
	}
	return out, nil
}

func (s *Store) RowExtras(ids []int64, fields []string, wantTags, wantKids bool) (map[int64]RowExtra, error) {
	out := map[int64]RowExtra{}
	if len(ids) == 0 {
		return out, nil
	}
	list := joinIDs(ids)
	if len(fields) > 0 {
		quoted := make([]string, len(fields))
		for i, f := range fields {
			quoted[i] = "'" + strings.ReplaceAll(f, "'", "''") + "'"
		}
		r, err := s.Query(`SELECT item, name, val FROM fields WHERE name IN (` + strings.Join(quoted, ",") + `) AND item IN (` + list + `)`)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			id := r.Int("item")
			e := out[id]
			if e.Fields == nil {
				e.Fields = map[string]string{}
			}
			e.Fields[r.Str("name")] = r.Str("val")
			out[id] = e
		}
	}
	if wantTags {
		r, err := s.Query(`SELECT item, name FROM tags WHERE item IN (` + list + `) ORDER BY item, name COLLATE NOCASE`)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			id := r.Int("item")
			e := out[id]
			e.Tags = append(e.Tags, r.Str("name"))
			out[id] = e
		}
	}
	if wantKids {
		r, err := s.Query(`SELECT parent AS p, count(*) AS n FROM items WHERE parent IN (` + list + `) AND type='note' AND deleted=0 GROUP BY parent`)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			id := r.Int("p")
			e := out[id]
			e.Notes = int(r.Int("n"))
			out[id] = e
		}
	}
	return out, nil
}
