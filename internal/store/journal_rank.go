package store

type JournalRankRow struct {
	Key     string
	Name    string
	Data    string
	Found   bool
	Fetched int64
}

func (s *Store) LoadJournalRanks() ([]JournalRankRow, error) {
	r, err := s.Query(`SELECT k, name, data, found, fetched FROM journal_rank`)
	if err != nil {
		return nil, err
	}
	var out []JournalRankRow
	for r.Next() {
		out = append(out, JournalRankRow{
			Key:     r.Str("k"),
			Name:    r.Str("name"),
			Data:    r.Str("data"),
			Found:   r.Int("found") != 0,
			Fetched: r.Int("fetched"),
		})
	}
	return out, nil
}

func (s *Store) SaveJournalRank(row JournalRankRow) error {
	found := 0
	if row.Found {
		found = 1
	}
	return s.Exec(`INSERT OR REPLACE INTO journal_rank(k, name, data, found, fetched) VALUES(?,?,?,?,?)`,
		row.Key, row.Name, row.Data, found, row.Fetched)
}
