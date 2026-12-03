package store

import (
	"context"

	"gotero/internal/reader"
)

const AnnotationMergeSkip = "skip"

func (s *Store) AnnotationMerges(ctx context.Context, attachmentKey string) (map[string]string, error) {
	out := map[string]string{}
	r, err := s.Query(`SELECT i.key AS key, m.grp AS grp FROM annotation_merge m
		JOIN items i ON i.id=m.item JOIN items p ON p.id=i.parent
		WHERE p.key=? AND i.deleted=0`, attachmentKey)
	if err != nil {
		return out, err
	}
	for r.Next() {
		out[r.Str("key")] = r.Str("grp")
	}
	return out, nil
}

func (s *Store) SetAnnotationMerge(ctx context.Context, attachmentKey string, keys []string, group string) error {
	attID, err := s.annotationItemID(attachmentKey)
	if err != nil {
		return err
	}
	if attID == 0 {
		return reader.ErrNotFound
	}
	for _, key := range keys {
		qr, err := s.Query(`SELECT i.id AS id FROM items i JOIN items p ON p.id=i.parent WHERE i.key=? AND p.key=?`, key, attachmentKey)
		if err != nil {
			return err
		}
		id := int64(0)
		if qr.Next() {
			id = qr.Int("id")
		}
		if id == 0 {
			continue
		}
		if err := s.Exec(`DELETE FROM annotation_merge WHERE item=?`, id); err != nil {
			return err
		}
		if group == "" {
			continue
		}
		if err := s.Exec(`INSERT OR REPLACE INTO annotation_merge(item, grp) VALUES(?,?)`, id, group); err != nil {
			return err
		}
	}
	return nil
}
