package store

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/tokenize"
)

func (s *Store) quietExec(q string, args ...any) error {
	_, err := s.db.Execute(s.ctx, q, args...)
	return err
}

func (s *Store) EnsureFulltextIndex() error {
	f := &s.fnd
	f.ftMu.Lock()
	defer f.ftMu.Unlock()
	for _, q := range []string{
		`CREATE VIRTUAL TABLE IF NOT EXISTS fulltext_words USING fts5(uni, bi, tokenize='unicode61')`,
		`CREATE TABLE IF NOT EXISTS fulltext_words_state(item INTEGER PRIMARY KEY, sig INTEGER NOT NULL)`,
	} {
		if err := s.quietExec(q); err != nil {
			return err
		}
	}
	if err := s.quietExec(`DELETE FROM fulltext_words WHERE rowid NOT IN (SELECT item FROM fulltext_doc)`); err != nil {
		return err
	}
	if err := s.quietExec(`DELETE FROM fulltext_words_state WHERE item NOT IN (SELECT item FROM fulltext_doc)`); err != nil {
		return err
	}
	r, err := s.Query(`SELECT f.item AS item FROM fulltext_doc f LEFT JOIN fulltext_words_state s ON s.item=f.item
		WHERE s.sig IS NULL OR s.sig<>f.total_chars`)
	if err != nil {
		return err
	}
	var ids []int64
	for r.Next() {
		ids = append(ids, r.Int("item"))
	}
	for len(ids) > 0 {
		n := min(len(ids), 16)
		if err := s.indexFulltext(ids[:n]); err != nil {
			return err
		}
		ids = ids[n:]
	}
	s.ShrinkMemory()
	f.mu.Lock()
	f.ftReady = true
	f.mu.Unlock()
	return nil
}

func (s *Store) indexFulltext(ids []int64) error {
	var stmts []sqlite.Statement
	for _, id := range ids {
		r, err := s.Query(`SELECT text, total_chars FROM fulltext_doc WHERE item=?`, id)
		if err != nil {
			return err
		}
		stmts = append(stmts,
			sqlite.Statement{SQL: `DELETE FROM fulltext_words WHERE rowid=?`, Args: []any{id}},
			sqlite.Statement{SQL: `DELETE FROM fulltext_words_state WHERE item=?`, Args: []any{id}})
		if !r.Next() {
			continue
		}
		uni, bi := tokenize.Grams(r.Str("text"))
		stmts = append(stmts,
			sqlite.Statement{SQL: `INSERT INTO fulltext_words(rowid, uni, bi) VALUES(?,?,?)`, Args: []any{id, uni, bi}},
			sqlite.Statement{SQL: `INSERT INTO fulltext_words_state(item, sig) VALUES(?,?)`, Args: []any{id, r.Int("total_chars")}})
	}
	s.opMu.RLock()
	defer s.opMu.RUnlock()
	_, err := s.db.Transaction(s.ctx, stmts)
	return err
}

func (s *Store) refreshFulltext(id int64) error {
	s.fnd.mu.Lock()
	ready := s.fnd.ftReady
	s.fnd.mu.Unlock()
	if !ready {
		return nil
	}
	r, err := s.Query(`SELECT f.total_chars AS n, ifnull(s.sig, -1) AS sig FROM fulltext_doc f LEFT JOIN fulltext_words_state s ON s.item=f.item WHERE f.item=?`, id)
	if err != nil {
		return err
	}
	if r.Next() && r.Int("n") == r.Int("sig") {
		return nil
	}
	return s.indexFulltext([]int64{id})
}

func (s *Store) fulltextIDs(word string) (map[int64]bool, error) {
	out := map[int64]bool{}
	s.fnd.mu.Lock()
	ready := s.fnd.ftReady
	s.fnd.mu.Unlock()
	var r *Rows
	var err error
	if ready {
		q := tokenize.GramQuery(word)
		if q == "" {
			return out, nil
		}
		r, err = s.Query(`SELECT rowid AS id FROM fulltext_words WHERE fulltext_words MATCH ?`, q)
	} else {
		r, err = s.Query(`SELECT item AS id FROM fulltext_doc WHERE text LIKE ?`, "%"+word+"%")
	}
	if err != nil {
		return nil, err
	}
	for r.Next() {
		out[r.Int("id")] = true
	}
	return out, nil
}

func (s *Store) fulltextSets(conds []Condition) (map[string]map[int64]bool, error) {
	out := map[string]map[int64]bool{}
	add := func(key, word string) error {
		if _, ok := out[key]; ok {
			return nil
		}
		set, err := s.fulltextIDs(word)
		if err != nil {
			return err
		}
		out[key] = set
		return nil
	}
	for _, cd := range conds {
		switch cd.Condition {
		case "quicksearch-everything":
			for _, w := range SplitWords(cd.Value) {
				if r := []rune(w); len(r) == 1 && !unicode.Is(unicode.Han, r[0]) {
					continue
				}
				if err := add("q:"+w, strings.TrimPrefix(w, `"`)); err != nil {
					return nil, err
				}
			}
		case "fulltextContent", "fulltextWord":
			if strings.TrimSpace(cd.Value) == "" {
				continue
			}
			if err := add("c:"+cd.Value, strings.TrimSpace(cd.Value)); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
