package translate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var headerRe = regexp.MustCompile(`(?s)^\s*\{.*?\}\s*[\r\n]`)

type Info struct {
	TranslatorID   string `json:"translatorID"`
	Label          string `json:"label"`
	TranslatorType int    `json:"translatorType"`
	Target         string `json:"target"`
	Priority       int    `json:"priority"`
	LastUpdated    string `json:"lastUpdated"`
	Filename       string `json:"filename"`
}

type entry struct {
	info Info
	raw  json.RawMessage
	path string

	mu   sync.Mutex
	code string
	err  error
}

type Repo struct {
	dir string

	mu      sync.RWMutex
	entries map[string]*entry
	ids     []string
}

func OpenRepo(dir string) (*Repo, error) {
	if dir == "" {
		return nil, errors.New("translate: translator directory is empty")
	}
	r := &Repo{dir: dir}
	if err := r.Reload(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Repo) Dir() string {
	return r.dir
}

func (r *Repo) Reload() error {
	dirEntries, err := os.ReadDir(r.dir)
	if err != nil {
		return fmt.Errorf("translate: read translator directory: %w", err)
	}

	entries := make(map[string]*entry)
	buf := make([]byte, headerSize)

	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".js") || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(r.dir, name)
		match, ok := readHeader(path, buf)
		if !ok {
			continue
		}
		var info Info
		if err := json.Unmarshal([]byte(match), &info); err != nil {
			continue
		}
		if info.TranslatorID == "" {
			continue
		}
		info.Filename = name
		e := &entry{info: info, raw: json.RawMessage(strings.TrimSpace(match)), path: path}
		entries[info.TranslatorID] = e
	}

	ids := make([]string, 0, len(entries))
	for id := range entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	r.mu.Lock()
	r.entries = entries
	r.ids = ids
	r.mu.Unlock()
	return nil
}

func (r *Repo) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.ids)
}

func (r *Repo) IDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.ids))
	copy(out, r.ids)
	return out
}

func (r *Repo) List() []Metadata {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Metadata, 0, len(r.ids))
	for _, id := range r.ids {
		out = append(out, r.entries[id].raw)
	}
	return out
}

func (r *Repo) Code(id string) (string, error) {
	r.mu.RLock()
	e, ok := r.entries[id]
	r.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownTranslator, id)
	}
	return e.load()
}

func (e *entry) load() (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.code != "" || e.err != nil {
		return e.code, e.err
	}
	data, err := os.ReadFile(e.path)
	if err != nil {
		e.err = fmt.Errorf("translate: read translator %s: %w", e.info.TranslatorID, err)
		return "", e.err
	}
	e.code = string(data)
	return e.code, nil
}

func (r *Repo) Info(id string) (Info, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok {
		return Info{}, false
	}
	return e.info, true
}
