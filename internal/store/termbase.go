package store

import (
	"strings"
	"time"

	"gotero/internal/termbase"
)

func (s *Store) Terms() ([]termbase.Term, error) {
	r, err := s.Query(`SELECT id, src, dst, pair, note FROM termbase ORDER BY src COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	var out []termbase.Term
	for r.Next() {
		out = append(out, termbase.Term{
			ID:   r.Int("id"),
			Src:  r.Str("src"),
			Dst:  r.Str("dst"),
			Pair: r.Str("pair"),
			Note: r.Str("note"),
		})
	}
	return out, nil
}

func (s *Store) AddTerm(t termbase.Term) (int64, error) {
	id, err := s.nextRowID("termbase")
	if err != nil {
		return 0, err
	}
	err = s.Exec(`INSERT INTO termbase(id, src, dst, pair, note, added) VALUES(?,?,?,?,?,?)`,
		id, strings.TrimSpace(t.Src), strings.TrimSpace(t.Dst), strings.TrimSpace(t.Pair),
		strings.TrimSpace(t.Note), time.Now().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) UpdateTerm(t termbase.Term) error {
	return s.Exec(`UPDATE termbase SET src=?, dst=?, pair=?, note=? WHERE id=?`,
		strings.TrimSpace(t.Src), strings.TrimSpace(t.Dst), strings.TrimSpace(t.Pair),
		strings.TrimSpace(t.Note), t.ID)
}

func (s *Store) DeleteTerm(id int64) error {
	return s.Exec(`DELETE FROM termbase WHERE id=?`, id)
}

func (s *Store) ImportTerms(list []termbase.Term) (int, error) {
	n := 0
	for _, t := range list {
		src := strings.TrimSpace(t.Src)
		dst := strings.TrimSpace(t.Dst)
		if src == "" || dst == "" {
			continue
		}
		pair := strings.TrimSpace(t.Pair)
		r, err := s.Query(`SELECT id, src, pair FROM termbase`)
		if err != nil {
			return n, err
		}
		var found int64
		for r.Next() {
			if strings.EqualFold(strings.TrimSpace(r.Str("src")), src) && strings.EqualFold(strings.TrimSpace(r.Str("pair")), pair) {
				found = r.Int("id")
				break
			}
		}
		if found != 0 {
			if err := s.Exec(`UPDATE termbase SET dst=?, note=? WHERE id=?`, dst, strings.TrimSpace(t.Note), found); err != nil {
				return n, err
			}
			n++
			continue
		}
		if _, err := s.AddTerm(t); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
