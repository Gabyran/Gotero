package store

import (
	"strconv"
	"strings"
)

const ImportedAnnotationsPref = "reader.importedAnnotations."

func ImportedAnnotationsMarker(attachmentKey string) string {
	return ImportedAnnotationsPref + attachmentKey
}

func (s *Store) Pref(key, fallback string) string {
	r, err := s.Query(`SELECT v FROM prefs WHERE k=?`, key)
	if err != nil {
		return fallback
	}
	if r.Next() {
		return r.Str("v")
	}
	return fallback
}

func (s *Store) SetPref(key, value string) error {
	return s.Exec(`INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, key, value)
}

func (s *Store) PrefInt(key string, fallback int) int {
	v := strings.TrimSpace(s.Pref(key, ""))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
