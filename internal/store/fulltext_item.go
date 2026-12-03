package store

func (s *Store) ReindexFulltextItem(id int64) error {
	if err := s.EnsureFulltextIndex(); err != nil {
		return err
	}
	return s.indexFulltext([]int64{id})
}
