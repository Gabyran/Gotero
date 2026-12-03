package cite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConformanceWithZotero(t *testing.T) {
	conv, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	conv.IncludeJournalArticleURL = true
	files, err := filepath.Glob("testdata/items/*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, file := range files {
		file := file
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var item map[string]any
			if err := json.Unmarshal(raw, &item); err != nil {
				t.Fatal(err)
			}
			got, err := conv.ItemToCSL(item)
			if err != nil {
				t.Fatal(err)
			}
			reference, err := os.ReadFile(filepath.Join("testdata/conformance", filepath.Base(file)))
			if err != nil {
				t.Fatalf("missing reference answer: %v", err)
			}
			var want map[string]any
			if err := json.Unmarshal(reference, &want); err != nil {
				t.Fatalf("reference answer: %v", err)
			}
			gotCanonical, _ := json.Marshal(got)
			wantCanonical, _ := json.Marshal(want)
			if string(gotCanonical) != string(wantCanonical) {
				gotJSON, _ := json.MarshalIndent(got, "", "  ")
				wantJSON, _ := json.MarshalIndent(want, "", "  ")
				t.Errorf("differs from Zotero\n got: %s\nwant: %s", gotJSON, wantJSON)
			}
		})
	}
}
