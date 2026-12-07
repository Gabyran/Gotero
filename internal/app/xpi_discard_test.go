//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartXPIDiscardsBuiltinPlugins(t *testing.T) {
	a, _ := freshApp(t)
	ext := filepath.Join(a.dir, "extensions")
	if err := os.MkdirAll(filepath.Join(ext, "prefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(id, name string) string {
		src := writeAppXPI(t, id, name, "")
		dst := installedXPIPath(a.dir, id)
		raw, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	llm := put("zotero-llm@github.com.yilewang", "LLM for Zotero")
	market := put("zoteroAddons@ytshen.com", "Add-on Market for Zotero")
	keep := put("keep@example.com", "Keep Me")
	prefs := filepath.Join(ext, "prefs", "zotero-llm@github.com.yilewang.json")
	data := filepath.Join(ext, "data", "zotero-llm@github.com.yilewang")
	os.WriteFile(prefs, []byte("{}"), 0o644)
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, "zotero.sqlite"), []byte("x"), 0o644)

	a.startXPI()
	t.Cleanup(a.stopXPI)

	for _, p := range []string{llm, market, prefs, data} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s should be removed, stat err = %v", p, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("other plugin removed: %v", err)
	}
	a.mu.Lock()
	status := a.status
	a.mu.Unlock()
	if !strings.Contains(status, "LLM for Zotero") || !strings.Contains(status, "原插件已删除") {
		t.Fatalf("status = %q", status)
	}
}
