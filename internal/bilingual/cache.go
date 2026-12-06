package bilingual

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Entry struct {
	Text   string `json:"t"`
	Edited bool   `json:"e,omitempty"`
	Off    bool   `json:"off,omitempty"`
	Model  string `json:"m,omitempty"`
	At     int64  `json:"at,omitempty"`
}

type file struct {
	V       int              `json:"v"`
	Doc     string           `json:"doc"`
	Target  string           `json:"target"`
	Title   string           `json:"title,omitempty"`
	Entries map[string]Entry `json:"entries"`
}

type Store struct {
	Dir string
}

var saveMu sync.Mutex

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

func (s Store) path(doc, target string) string {
	return filepath.Join(s.Dir, safeName(doc)+"."+safeName(target)+".json")
}

func (s Store) Load(doc, target string) (map[string]Entry, error) {
	if s.Dir == "" {
		return map[string]Entry{}, nil
	}
	data, err := os.ReadFile(s.path(doc, target))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Entry{}, nil
	}
	if err != nil {
		return map[string]Entry{}, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return map[string]Entry{}, err
	}
	if f.Entries == nil {
		f.Entries = map[string]Entry{}
	}
	return f.Entries, nil
}

func (s Store) Save(doc, target, title string, entries map[string]Entry) error {
	if s.Dir == "" {
		return nil
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	p := s.path(doc, target)
	merged := make(map[string]Entry, len(entries))
	if raw, err := os.ReadFile(p); err == nil {
		var f file
		if err := json.Unmarshal(raw, &f); err == nil && f.Entries != nil {
			for k, v := range f.Entries {
				merged[k] = v
			}
		}
	}
	for k, v := range entries {
		if cur, ok := merged[k]; !ok || v.At >= cur.At {
			merged[k] = v
		}
	}
	data, err := json.Marshal(file{V: 1, Doc: doc, Target: target, Title: title, Entries: merged})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), p)
}

type Stats struct {
	Docs  int
	Bytes int64
}

func (s Store) Stats() Stats {
	var st Stats
	if s.Dir == "" {
		return st
	}
	docs := map[string]bool{}
	ents, err := os.ReadDir(s.Dir)
	if err != nil {
		return st
	}
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		if info, err := e.Info(); err == nil {
			st.Bytes += info.Size()
		}
		doc, _, _ := strings.Cut(name, ".")
		docs[doc] = true
	}
	st.Docs = len(docs)
	return st
}

func (s Store) Clear() error {
	if s.Dir == "" {
		return nil
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	ents, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var first error
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if err := os.Remove(filepath.Join(s.Dir, e.Name())); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func KeyOf(kind UnitKind, text string) string {
	h := sha1.Sum([]byte(string(rune('0'+int(kind))) + "\x00" + strings.TrimSpace(text)))
	return hex.EncodeToString(h[:8])
}

func now() int64 { return time.Now().Unix() }
