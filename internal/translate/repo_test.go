package translate

import (
	"os"
	"path/filepath"
	"testing"
)

const sampleTranslator = `{
	"translatorID": "11111111-1111-1111-1111-111111111111",
	"label": "Sample Import",
	"creator": "Test",
	"target": "txt",
	"minVersion": "3.0",
	"priority": 100,
	"translatorType": 1,
	"lastUpdated": "2026-01-01 00:00:00"
}

function doImport() {}
`

const secondTranslator = `{
	"translatorID": "22222222-2222-2222-2222-222222222222",
	"label": "Sample Export",
	"creator": "Test",
	"target": "txt",
	"minVersion": "3.0",
	"priority": 100,
	"translatorType": 2,
	"lastUpdated": "2026-01-02 00:00:00"
}

function doExport() {}
`

func writeTranslators(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Sample Import.js"), []byte(sampleTranslator), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Sample Export.js"), []byte(secondTranslator), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deleted.txt"), []byte("ignore me"), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}
