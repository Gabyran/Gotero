package store

import "strings"

func (s *Store) CountRelativeAttachments() (int, error) {
	r, err := s.Query(`SELECT count(*) AS n FROM attachments WHERE path LIKE 'attachments:%'`)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("n")), nil
	}
	return 0, nil
}

func (s *Store) FulltextIndexedCount() (int, error) {
	r, err := s.Query(`SELECT count(*) AS n FROM fulltext_words_state`)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("n")), nil
	}
	return 0, nil
}

func (s *Store) IntegrityCheck() (string, error) {
	r, err := s.Query(`PRAGMA integrity_check`)
	if err != nil {
		return "", err
	}
	var lines []string
	for r.Next() {
		lines = append(lines, r.Str("integrity_check"))
	}
	return strings.Join(lines, "\n"), nil
}
