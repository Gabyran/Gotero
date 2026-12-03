package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const fakeManifest = `{
  "name": "fake",
  "version": "0.1.0",
  "description": "test plugin",
  "commands": [{"id": "run", "title": "Run fake"}],
  "events": ["itemSelected"],
  "settings": [
    {"key": "style", "type": "enum", "label": "Style", "options": ["a", "b"], "default": "a"},
    {"key": "verbose", "type": "bool", "label": "Verbose", "default": false}
  ]
}`

func newFake(t *testing.T) (*Host, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "plugins", "fake")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(fakeManifest), 0o644)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "plugins.toml")
	os.WriteFile(cfg, []byte(fmt.Sprintf("[plugins.fake]\nenabled = true\ncommand = [%q, %q]\n", exe, fakePluginArg)), 0o644)
	h, err := NewHost(cfg, filepath.Join(root, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, cfg
}

func TestDefaultConfigCreated(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "plugins.toml")
	h, err := NewHost(cfg, filepath.Join(root, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := os.Stat(cfg); err != nil {
		t.Fatal("config not created")
	}
	ps := h.Plugins()
	if len(ps) != 1 || ps[0].Name != "cite" {
		t.Fatalf("default plugins %+v", ps)
	}
}

func TestRealCitePlugin(t *testing.T) {
	home, _ := os.UserHomeDir()
	bin := filepath.Join(home, "Gotero", "plugins", "cite", "cite")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("cite plugin not built")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "plugins", "cite")
	os.MkdirAll(dir, 0o755)
	manifest, err := os.ReadFile(filepath.Join(home, "Gotero", "plugins", "cite", "manifest.json"))
	if err != nil {
		t.Skip("no manifest")
	}
	os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o644)
	cfg := filepath.Join(root, "plugins.toml")
	os.WriteFile(cfg, []byte("[plugins.cite]\nenabled = true\ncommand = [\""+bin+"\"]\n\n[plugins.cite.settings]\nstyle = \"author-date\"\n"), 0o644)
	h, err := NewHost(cfg, filepath.Join(root, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	item := map[string]any{
		"title": "El lado del sosiego", "date": "1992", "type": "book",
		"creators": []any{map[string]any{"last": "Ondarre", "first": "Bruno", "role": "author"}},
		"fields":   map[string]any{"publisher": "Vallmar", "place": "Barcelona", "title": "El lado del sosiego"},
	}
	out, err := h.RunCommand("cite", "copy", item)
	if err != nil {
		t.Fatal(err)
	}
	if !contains(out, "Ondarre") || !contains(out, "1992") || !contains(out, "Vallmar") {
		t.Fatalf("citation %q", out)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

var _ = time.Second
