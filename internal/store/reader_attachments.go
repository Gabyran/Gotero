package store

import "context"

type ReaderAttachment struct {
	ID          int64
	Key         string
	Title       string
	ContentType string
	Path        string
	Pages       int
}

func (s *Store) ReaderAttachments(ctx context.Context, attachmentKey string) ([]ReaderAttachment, error) {
	pr, err := s.Query(`SELECT a.parent AS parent FROM attachments a JOIN items i ON i.id=a.item WHERE i.key=?`, attachmentKey)
	if err != nil {
		return nil, err
	}
	if !pr.Next() {
		return nil, nil
	}
	parent := pr.Int("parent")
	if parent == 0 {
		return nil, nil
	}
	r, err := s.Query(`SELECT i.id AS id, i.key AS key, i.title AS title, a.content_type AS content_type,
			ifnull(a.path,'') AS path, ifnull(f.total_pages,0) AS pages
		FROM attachments a JOIN items i ON i.id=a.item
		LEFT JOIN fulltext_doc f ON f.item=i.id
		WHERE a.parent=? AND i.deleted=0 AND a.content_type IN ('application/pdf','application/epub+zip','application/caj')
		ORDER BY i.id`, parent)
	if err != nil {
		return nil, err
	}
	var out []ReaderAttachment
	for r.Next() {
		out = append(out, ReaderAttachment{
			ID:          r.Int("id"),
			Key:         r.Str("key"),
			Title:       r.Str("title"),
			ContentType: r.Str("content_type"),
			Path:        r.Str("path"),
			Pages:       int(r.Int("pages")),
		})
	}
	return out, nil
}
