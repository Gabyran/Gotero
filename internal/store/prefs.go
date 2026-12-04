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
	for attempt := 0; attempt < 4; attempt++ {
		s.prefMu.RLock()
		if s.prefLoaded {
			v, ok := s.prefVals[key]
			s.prefMu.RUnlock()
			if ok {
				return v
			}
			return fallback
		}
		seq := s.prefSeq
		s.prefMu.RUnlock()

		r, err := s.Query(`SELECT k, v FROM prefs`)
		if err != nil {
			return fallback
		}
		vals := make(map[string]string, r.Len())
		for r.Next() {
			vals[r.Str("k")] = r.Str("v")
		}
		s.prefMu.Lock()
		if s.prefLoaded {
			v, ok := s.prefVals[key]
			s.prefMu.Unlock()
			if ok {
				return v
			}
			return fallback
		}
		if s.prefSeq == seq {
			s.prefVals = vals
			s.prefLoaded = true
			v, ok := s.prefVals[key]
			s.prefMu.Unlock()
			if ok {
				return v
			}
			return fallback
		}
		s.prefMu.Unlock()
	}
	// Fallback direct single-key lookup under sustained concurrent writes.
	r, err := s.Query(`SELECT v FROM prefs WHERE k=?`, key)
	if err == nil && r.Next() {
		return r.Str("v")
	}
	return fallback
}

func (s *Store) SetPref(key, value string) error {
	s.gen.Add(1)
	if _, err := s.db.Execute(s.ctx, `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, key, value); err != nil {
		return err
	}
	s.prefMu.Lock()
	s.prefSeq++
	if s.prefLoaded {
		s.prefVals[key] = value
	}
	s.prefMu.Unlock()
	return nil
}

func (s *Store) invalidatePrefs() {
	s.prefMu.Lock()
	s.prefSeq++
	s.prefLoaded = false
	s.prefVals = nil
	s.prefMu.Unlock()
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
