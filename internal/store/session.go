package store

// ItemDeleted reports whether an item is in the trash, or gone.
func (s *Store) ItemDeleted(id int64) (bool, error) {
	r, err := s.Query(`SELECT deleted FROM items WHERE id=?`, id)
	if err != nil {
		return false, err
	}
	if !r.Next() {
		return true, nil
	}
	return r.Int("deleted") != 0, nil
}
