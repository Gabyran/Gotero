package xpi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type memLibrary struct {
	mu    sync.Mutex
	items map[int64]*ItemData
	saved []*ItemData
}

func newMemLibrary(items ...*ItemData) *memLibrary {
	l := &memLibrary{items: map[int64]*ItemData{}}
	for _, it := range items {
		l.items[it.ID] = it
	}
	return l
}

func (l *memLibrary) Item(id int64) (*ItemData, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	it, ok := l.items[id]
	return it, ok
}

func (l *memLibrary) ItemIDs() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]int64, 0, len(l.items))
	for id := range l.items {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (l *memLibrary) SaveItem(d *ItemData) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	clone := *d
	clone.Fields = map[string]string{}
	for k, v := range d.Fields {
		clone.Fields[k] = v
	}
	clone.Tags = append([]string{}, d.Tags...)
	clone.TagsAdded = append([]string{}, d.TagsAdded...)
	clone.TagsRemoved = append([]string{}, d.TagsRemoved...)
	l.saved = append(l.saved, &clone)
	it, ok := l.items[d.ID]
	if !ok {
		l.items[d.ID] = &clone
		return nil
	}
	if it.Fields == nil {
		it.Fields = map[string]string{}
	}
	for k, v := range d.Fields {
		it.Fields[k] = v
	}
	it.Tags = applyTagChanges(it.Tags, d.TagsAdded, d.TagsRemoved)
	if d.ItemType != "" {
		it.ItemType = d.ItemType
	}
	it.Deleted = d.Deleted
	return nil
}

func xpiDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GOTERO_XPI_DIR")
	if dir == "" {
		t.Skip("GOTERO_XPI_DIR 未设置")
	}
	return dir
}

func openPlugin(t *testing.T, name string, lib Library) *Plugin {
	t.Helper()
	p, err := Open(filepath.Join(xpiDir(t), name, "plugin.xpi"), lib, filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	return p
}

func startupCtx(t *testing.T) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func TestReadingList(t *testing.T) {
	lib := newMemLibrary(&ItemData{
		ID:        1,
		Key:       "AAAA1111",
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields: map[string]string{
			"title": "A paper",
			"extra": "Read_Status: To Read",
		},
	})
	prefsPath := filepath.Join(t.TempDir(), "prefs.json")
	p, err := Open(filepath.Join(xpiDir(t), "reading-list", "plugin.xpi"), lib, prefsPath)
	if err != nil {
		t.Fatalf("open reading-list: %v", err)
	}
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup: %v\nmissing: %v", err, p.Missing())
	}
	t.Logf("logs: %v", p.Logs())
	t.Logf("registrations: %+v", p.Registrations())
	t.Logf("missing: %v", p.Missing())

	reg := p.Registrations()
	if reg.PrefPanes < 1 {
		t.Errorf("pref panes = %d, want >= 1", reg.PrefPanes)
	}
	if reg.Columns < 1 {
		t.Errorf("columns = %d, want >= 1", reg.Columns)
	}

	dataKey, value := p.Column(0)
	if dataKey == "" {
		t.Fatal("column 0 has no dataKey")
	}
	t.Logf("column dataKey: %s", dataKey)
	got, err := value(1)
	if err != nil {
		t.Fatalf("column value: %v", err)
	}
	if got != "To Read" {
		t.Errorf("column value = %q, want %q", got, "To Read")
	}
	if empty, err := value(999); err != nil || empty != "" {
		t.Errorf("column value for missing item = %q, %v", empty, err)
	}

	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}

	raw, err := os.ReadFile(prefsPath)
	if err != nil {
		t.Fatalf("read prefs: %v", err)
	}
	saved := map[string]any{}
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("parse prefs: %v", err)
	}
	found := false
	for k := range saved {
		if strings.HasPrefix(k, "extensions.zotero.zotero-reading-list.") {
			found = true
		}
	}
	if !found {
		t.Errorf("prefs file has no plugin defaults: %v", saved)
	}
}

func TestShortDOI(t *testing.T) {
	p := openPlugin(t, "shortdoi", newMemLibrary())
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup: %v\nmissing: %v", err, p.Missing())
	}
	t.Logf("registrations: %+v", p.Registrations())
	t.Logf("missing: %v", p.Missing())
	if reg := p.Registrations(); reg.PrefPanes < 1 {
		t.Errorf("pref panes = %d, want >= 1", reg.PrefPanes)
	}
	err := p.Shutdown(ctx)
	if err == nil {
		t.Log("shutdown returned no error")
		return
	}
	if !strings.Contains(err.Error(), "removeFromAllWindows") {
		t.Errorf("shutdown returned unexpected error: %v", err)
	}
	t.Logf("shutdown error (plugin bug): %v", err)
}

func TestNoteroLoads(t *testing.T) {
	p := openPlugin(t, "notero", newMemLibrary())
	ctx, cancel := startupCtx(t)
	defer cancel()
	err := p.Startup(ctx)
	t.Logf("notero startup error: %v", err)
	t.Logf("notero missing: %v", p.Missing())
	if err != nil && strings.Contains(err.Error(), "Async generators are not supported") {
		t.Errorf("notero still hits unsupported async generators: %v", err)
	}
}
func TestPrefsDefaults(t *testing.T) {
	a, err := openArchive(filepath.Join(xpiDir(t), "shortdoi", "plugin.xpi"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := a.read("prefs.js")
	if err != nil {
		t.Fatal(err)
	}
	prefs := parsePrefs(src)
	if got := prefs["extensions.shortdoi.autoretrieve"]; got != "long" {
		t.Errorf("autoretrieve = %v, want long", got)
	}
	if got := prefs["extensions.shortdoi.tag_invalid"]; got != "\u26a0\ufe0f Invalid DOI" {
		t.Errorf("tag_invalid = %q", got)
	}
	t.Logf("defaults: %v", prefs)
}

func TestParsePrefsJSONStringify(t *testing.T) {
	src := `pref("a", JSON.stringify({"x": 1, "y": [2, 3]}));
pref("b", JSON.stringify({s: "a)b(c", q: 'x\"y'}), 0);
pref("c", JSON.stringify(bad syntax));
pref("d", "after");
pref("e", JSON.stringify({n: {m: [1, "2"]}}));`
	got := parsePrefs(src)
	if got["a"] != `{"x":1,"y":[2,3]}` {
		t.Errorf("a = %v", got["a"])
	}
	if got["b"] != `{"s":"a)b(c","q":"x\"y"}` {
		t.Errorf("b = %v", got["b"])
	}
	if _, ok := got["c"]; ok {
		t.Errorf("c must be skipped: %v", got["c"])
	}
	if got["d"] != "after" {
		t.Errorf("d = %v", got["d"])
	}
	if got["e"] != `{"n":{"m":[1,"2"]}}` {
		t.Errorf("e = %v", got["e"])
	}
}
