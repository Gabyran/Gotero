package translate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type reloadRef struct {
	info Info
	raw  string
}

func refReload(dir string) map[string]reloadRef {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := map[string]reloadRef{}
	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".js") || strings.HasPrefix(name, ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		text := string(data)
		idx := strings.Index(text, `"lastUpdated"`)
		if idx == -1 {
			continue
		}
		end := idx + 50
		if end > len(text) {
			end = len(text)
		}
		match := headerRe.FindString(text[:end])
		if match == "" {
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
		out[info.TranslatorID] = reloadRef{info: info, raw: strings.TrimSpace(match)}
	}
	return out
}

func rawOf(r *Repo, id string) (json.RawMessage, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[id]
	if !ok {
		return nil, false
	}
	return e.raw, true
}

func cloneDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		t.Skip("GOTERO_DATA not set")
	}
	dir = filepath.Join(dir, "translators")
	if _, err := os.Stat(dir); err != nil {
		t.Skip("no translators:", err)
	}
	return dir
}

func TestRepoReloadMatchesFullRead(t *testing.T) {
	dir := cloneDir(t)
	want := refReload(dir)
	if len(want) == 0 {
		t.Fatal("reference reload found no translators")
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if repo.Len() != len(want) {
		t.Fatalf("count: got %d want %d", repo.Len(), len(want))
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		info, ok := repo.Info(id)
		if !ok {
			t.Fatalf("%s missing", id)
		}
		if info != want[id].info {
			t.Fatalf("%s info: got %+v want %+v", id, info, want[id].info)
		}
		got, ok := rawOf(repo, id)
		if !ok {
			t.Fatalf("%s raw missing", id)
		}
		if string(got) != want[id].raw {
			t.Fatalf("%s raw: got %q want %q", id, got, want[id].raw)
		}
	}
}
