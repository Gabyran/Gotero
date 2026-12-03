package store

const completeFoldMeta = "complete_fold"

func (s *Store) migrateCompleteFold() error {
	for _, c := range []struct{ table, col string }{
		{"fields", "val_fold"},
		{"creators", "last_fold"},
		{"creators", "first_fold"},
	} {
		has, err := s.hasColumn(c.table, c.col)
		if err != nil {
			return err
		}
		if has {
			continue
		}
		if err := s.Exec(`ALTER TABLE ` + c.table + ` ADD COLUMN ` + c.col + ` TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	for _, q := range []string{
		`DROP INDEX IF EXISTS fields_name_val`,
		`DROP INDEX IF EXISTS creators_mode_last`,
		`DROP INDEX IF EXISTS creators_mode_first`,
		`CREATE INDEX IF NOT EXISTS fields_name_fold ON fields(name, val_fold)`,
		`CREATE INDEX IF NOT EXISTS creators_mode_last_fold ON creators(mode, last_fold)`,
		`CREATE INDEX IF NOT EXISTS creators_mode_first_fold ON creators(mode, first_fold)`,
	} {
		if err := s.Exec(q); err != nil {
			return err
		}
	}
	return s.backfillCompleteFold()
}

func (s *Store) hasColumn(table, col string) (bool, error) {
	r, err := s.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	for r.Next() {
		if r.Str("name") == col {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) backfillCompleteFold() error {
	r, err := s.Query(`SELECT v FROM meta WHERE k=?`, completeFoldMeta)
	if err != nil {
		return err
	}
	if r.Next() && r.Str("v") == "1" {
		return nil
	}
	if err := s.backfillFieldFold(); err != nil {
		return err
	}
	if err := s.backfillCreatorFold(); err != nil {
		return err
	}
	return s.Exec(`INSERT OR REPLACE INTO meta(k, v) VALUES(?, '1')`, completeFoldMeta)
}

func (s *Store) backfillFieldFold() error {
	last := int64(0)
	for {
		r, err := s.Query(`SELECT rowid AS rid, item, name, val, val_fold FROM fields WHERE rowid > ? ORDER BY rowid LIMIT 2000`, last)
		if err != nil {
			return err
		}
		if r.Len() == 0 {
			return nil
		}
		var stmts []Stmt
		for r.Next() {
			last = r.Int("rid")
			fold := Fold(r.Str("val"))
			if fold == r.Str("val_fold") {
				continue
			}
			stmts = append(stmts, Stmt{SQL: `UPDATE fields SET val_fold=? WHERE item=? AND name=?`, Args: []any{fold, r.Int("item"), r.Str("name")}})
		}
		if err := s.Batch(stmts); err != nil {
			return err
		}
	}
}

func (s *Store) backfillCreatorFold() error {
	last := int64(0)
	for {
		r, err := s.Query(`SELECT rowid AS rid, item, ord, last, first, last_fold, first_fold FROM creators WHERE rowid > ? ORDER BY rowid LIMIT 2000`, last)
		if err != nil {
			return err
		}
		if r.Len() == 0 {
			return nil
		}
		var stmts []Stmt
		for r.Next() {
			last = r.Int("rid")
			lastFold, firstFold := Fold(r.Str("last")), Fold(r.Str("first"))
			if lastFold == r.Str("last_fold") && firstFold == r.Str("first_fold") {
				continue
			}
			stmts = append(stmts, Stmt{SQL: `UPDATE creators SET last_fold=?, first_fold=? WHERE item=? AND ord=?`, Args: []any{lastFold, firstFold, r.Int("item"), r.Int("ord")}})
		}
		if err := s.Batch(stmts); err != nil {
			return err
		}
	}
}
