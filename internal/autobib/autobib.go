package autobib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"gotero/internal/bibfields"
	"gotero/internal/bibtex"
	"gotero/internal/connector"
	"gotero/internal/store"
)

const (
	FormatBibTeX   = "bibtex"
	FormatBibLaTeX = "biblatex"
	PrefKey        = "autobib.targets"
)

type Target struct {
	ID            string `json:"id"`
	Path          string `json:"path"`
	Format        string `json:"format"`
	LibraryID     int    `json:"libraryID"`
	CollectionKey string `json:"collectionKey,omitempty"`
	ScopeName     string `json:"scopeName"`
	Omit          string `json:"omit,omitempty"`
}

type Result struct {
	Target  Target
	Count   int
	Changed bool
	Err     error
}

func Load(st *store.Store) ([]Target, error) {
	raw := st.Pref(PrefKey, "")
	if raw == "" {
		return []Target{}, nil
	}
	var out []Target
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []Target{}
	}
	return out, nil
}

func Save(st *store.Store, targets []Target) error {
	if targets == nil {
		targets = []Target{}
	}
	b, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	return st.SetPref(PrefKey, string(b))
}

func Build(ctx context.Context, st *store.Store, t Target) ([]byte, int, error) {
	var allowed map[string]bool
	if t.CollectionKey != "" {
		cols, err := st.Collections(ctx, t.LibraryID)
		if err != nil {
			return nil, 0, err
		}
		allowed = collectDescendants(cols, t.CollectionKey)
		if len(allowed) == 0 {
			return nil, 0, errors.New("分类不存在了")
		}
	}
	items, err := st.Items(ctx, t.LibraryID)
	if err != nil {
		return nil, 0, err
	}
	filtered := make([]connector.Item, 0, len(items))
	for _, it := range items {
		if !isBibItem(it) {
			continue
		}
		if allowed != nil && !inAllowedCollections(it.Data.Collections, allowed) {
			continue
		}
		filtered = append(filtered, it)
	}
	data := bibtex.Render(filtered, bibtex.Options{BibLaTeX: t.Format == FormatBibLaTeX, Omit: []string{bibfields.Resolve(t.Omit, st.Pref)}})
	return data, len(filtered), nil
}

func collectDescendants(cols []connector.Collection, root string) map[string]bool {
	found := false
	children := make(map[string][]string, len(cols))
	for _, c := range cols {
		if c.Key == root {
			found = true
		}
		if c.ParentKey != "" {
			children[c.ParentKey] = append(children[c.ParentKey], c.Key)
		}
	}
	if !found {
		return nil
	}
	allowed := map[string]bool{root: true}
	queue := []string{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range children[cur] {
			if !allowed[ch] {
				allowed[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return allowed
}

func isBibItem(it connector.Item) bool {
	if it.Data.ParentItem != "" {
		return false
	}
	switch it.Data.ItemType {
	case "attachment", "note", "annotation":
		return false
	}
	return true
}

func inAllowedCollections(keys []string, allowed map[string]bool) bool {
	for _, k := range keys {
		if allowed[k] {
			return true
		}
	}
	return false
}

func Write(path string, data []byte) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return false, nil
	}
	dir := filepath.Dir(path)
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, errors.New("文件夹不存在")
		}
		if errors.Is(err, fs.ErrPermission) {
			return false, errors.New("写不进去：没有权限")
		}
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("文件夹不存在")
	}
	f, err := os.CreateTemp(dir, ".autobib-*")
	if err != nil {
		return false, mapWriteErr(err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil {
		_ = os.Remove(tmp)
		return false, mapWriteErr(werr)
	}
	if cerr != nil {
		_ = os.Remove(tmp)
		return false, mapWriteErr(cerr)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, mapWriteErr(err)
	}
	return true, nil
}

func mapWriteErr(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("文件夹不存在")
	}
	if errors.Is(err, fs.ErrPermission) {
		return errors.New("写不进去：没有权限")
	}
	return err
}

func SyncOne(ctx context.Context, st *store.Store, t Target) Result {
	data, count, err := Build(ctx, st, t)
	if err != nil {
		return Result{Target: t, Err: err}
	}
	changed, err := Write(t.Path, data)
	return Result{Target: t, Count: count, Changed: changed, Err: err}
}

func SyncAll(ctx context.Context, st *store.Store) []Result {
	targets, err := Load(st)
	if err != nil {
		return nil
	}
	out := make([]Result, len(targets))
	for i, t := range targets {
		out[i] = SyncOne(ctx, st, t)
	}
	return out
}
