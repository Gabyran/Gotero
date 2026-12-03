package store

import "time"

const TrashAutoEmptyDaysPref = "trashAutoEmptyDays"

func (s *Store) setTrashDate(id int64, key string) error {
	return s.Exec(`INSERT INTO deleted(object,id,key,date) VALUES('item',?,?,?) ON CONFLICT(object,id) DO UPDATE SET key=excluded.key, date=excluded.date`,
		id, key, nowSQL())
}

func (s *Store) clearTrashDate(id int64) error {
	return s.Exec(`DELETE FROM deleted WHERE object='item' AND id=?`, id)
}

func (s *Store) PurgeTrash(days int) (int, error) {
	if days <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02 15:04:05")
	r, err := s.Query(`SELECT d.id AS id FROM deleted d JOIN items i ON i.id=d.id
		WHERE d.object='item' AND d.date<>'' AND d.date<=? AND i.deleted=1 ORDER BY d.id`, cutoff)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for r.Next() {
		ids = append(ids, r.Int("id"))
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), s.EraseItems(ids)
}
