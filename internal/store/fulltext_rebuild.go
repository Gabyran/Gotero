package store

func (s *Store) RebuildFulltextIndex() (int, error) {
	s.fnd.mu.Lock()
	s.fnd.ftReady = false
	s.fnd.mu.Unlock()
	s.fnd.ftMu.Lock()
	for _, q := range []string{`DROP TABLE IF EXISTS fulltext_words`, `DROP TABLE IF EXISTS fulltext_words_state`} {
		if err := s.quietExec(q); err != nil {
			s.fnd.ftMu.Unlock()
			return 0, err
		}
	}
	s.fnd.ftMu.Unlock()
	if err := s.EnsureFulltextIndex(); err != nil {
		return 0, err
	}
	r, err := s.Query(`SELECT count(*) AS n FROM fulltext_words_state`)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("n")), nil
	}
	return 0, nil
}
