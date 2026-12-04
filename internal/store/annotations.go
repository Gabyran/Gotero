package store

import "fmt"

// AnnotationSources returns the parent item of id and the keys of the PDF
// attachments whose annotations belong to it: id itself when it is an
// attachment, its PDF attachments otherwise.
func (s *Store) AnnotationSources(id int64) (int64, []string, error) {
	r, err := s.Query(`SELECT type, parent, key FROM items WHERE id=?`, id)
	if err != nil {
		return 0, nil, err
	}
	if !r.Next() {
		return 0, nil, fmt.Errorf("store: item %d not found", id)
	}
	typ, parent, key := r.Str("type"), r.Int("parent"), r.Str("key")
	if typ == "attachment" {
		return parent, []string{key}, nil
	}
	ar, err := s.Query(`SELECT i.key FROM items i JOIN attachments a ON a.item=i.id
		WHERE i.deleted=0 AND a.parent=? AND a.content_type IN ('application/pdf','application/caj') ORDER BY a.item`, id)
	if err != nil {
		return 0, nil, err
	}
	var keys []string
	for ar.Next() {
		keys = append(keys, ar.Str("key"))
	}
	return id, keys, nil
}

// CountAnnotations counts the annotations of an item and of its PDF
// attachments.
func (s *Store) CountAnnotations(id int64) (int, error) {
	r, err := s.Query(`SELECT count(*) AS n FROM annotations a
		JOIN items i ON i.id=a.item JOIN items p ON p.id=a.parent
		WHERE i.deleted=0 AND (p.id=? OR p.parent=?)`, id, id)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return int(r.Int("n")), nil
}
