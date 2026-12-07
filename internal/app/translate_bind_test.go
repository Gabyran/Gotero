//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestTranslator(t *testing.T, dir, name, id string) {
	t.Helper()
	body := `{
	"translatorID": "` + id + `",
	"label": "` + name + `",
	"target": "txt",
	"priority": 100,
	"translatorType": 1,
	"lastUpdated": "2026-01-01 00:00:00"
}

function doImport() {}
`
	if err := os.WriteFile(filepath.Join(dir, name+".js"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func startTestApp(t *testing.T, dir string, names ...string) *App {
	t.Helper()
	tdir := filepath.Join(dir, "translators")
	if err := os.MkdirAll(tdir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		writeTestTranslator(t, tdir, n, "p7-"+n)
	}
	a := &App{dir: dir}
	a.startTranslators()
	select {
	case <-a.repoReady:
	case <-time.After(5 * time.Second):
		t.Fatal("translator repo never became ready")
	}
	return a
}
