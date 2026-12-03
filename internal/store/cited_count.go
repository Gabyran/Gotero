package store

type CitedCountRow struct {
	Key     string
	Data    string
	Fetched int64
}

func (s *Store) LoadCitedCounts() ([]CitedCountRow, error) {
	r, err := s.Query(`SELECT k, data, fetched FROM cited_count`)
	if err != nil {
		return nil, err
	}
	var out []CitedCountRow
	for r.Next() {
		out = append(out, CitedCountRow{
			Key:     r.Str("k"),
			Data:    r.Str("data"),
			Fetched: r.Int("fetched"),
		})
	}
	return out, nil
}

func (s *Store) SaveCitedCount(row CitedCountRow) error {
	return s.Exec(`INSERT OR REPLACE INTO cited_count(k, data, fetched) VALUES(?,?,?)`,
		row.Key, row.Data, row.Fetched)
}
