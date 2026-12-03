package nativetest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

type importCase struct {
	Input       string                 `json:"input"`
	Detect      []string               `json:"detect"`
	Items       []map[string]any       `json:"items"`
	Collections []translate.Collection `json:"collections"`
	Error       string                 `json:"error"`
	Source      string                 `json:"source"`
}

type importGolden struct {
	TranslatorID string       `json:"translatorID"`
	Label        string       `json:"label"`
	Cases        []importCase `json:"cases"`
}

type exportGolden struct {
	TranslatorID   string         `json:"translatorID"`
	Label          string         `json:"label"`
	DisplayOptions map[string]any `json:"displayOptions"`
	Data           string         `json:"data"`
	Error          string         `json:"error"`
}

func TestdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

func readJSON(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func ExportItems(t *testing.T) []translate.Item {
	t.Helper()
	var items []translate.Item
	readJSON(t, filepath.Join(TestdataDir(), "export_items.json"), &items)
	return items
}

func normalize(t *testing.T, items any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for i, item := range out {
		if k, ok := item["key"].(string); ok {
			keys[k] = fmt.Sprintf("K%d", i)
			item["key"] = keys[k]
		}
	}
	for _, item := range out {
		if p, ok := item["parentItem"].(string); ok {
			if mapped, found := keys[p]; found {
				item["parentItem"] = mapped
			} else {
				item["parentItem"] = "UNKNOWN:" + p
			}
		}
	}
	return out
}

func loosen(items []map[string]any) {
	for _, item := range items {
		delete(item, "accessDate")
		tags, ok := item["tags"].([]any)
		if !ok {
			continue
		}
		sort.SliceStable(tags, func(i, j int) bool {
			a, _ := tags[i].(map[string]any)
			b, _ := tags[j].(map[string]any)
			at, _ := a["tag"].(string)
			bt, _ := b["tag"].(string)
			return at < bt
		})
	}
}

func drift(got, want map[string]any) {
	values := map[string]bool{}
	for _, v := range got {
		if text, ok := v.(string); ok {
			values[text] = true
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok && k != "extra" {
			delete(got, k)
		}
	}
	wantExtra, _ := want["extra"].(string)
	gotExtra, _ := got["extra"].(string)
	gotLines := map[string]bool{}
	for _, line := range strings.Split(gotExtra, "\n") {
		gotLines[strings.TrimSpace(line)] = true
	}
	for _, line := range strings.Split(wantExtra, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || gotLines[line] {
			continue
		}
		if i := strings.Index(line, ": "); i > 0 && values[line[i+2:]] {
			continue
		}
		return
	}
	delete(got, "extra")
	delete(want, "extra")
}

func rekey(items []map[string]any) []map[string]any {
	keys := map[string]string{}
	for i, item := range items {
		if k, ok := item["key"].(string); ok {
			keys[k] = fmt.Sprintf("K%d", i)
			item["key"] = keys[k]
		}
	}
	for _, item := range items {
		if p, ok := item["parentItem"].(string); ok {
			if mapped, found := keys[p]; found {
				item["parentItem"] = mapped
			}
		}
	}
	return items
}

func dropLeftoverNotes(items []map[string]any) []map[string]any {
	out := items[:0:0]
	for _, item := range items {
		note, _ := item["note"].(string)
		if item["itemType"] == "note" && strings.HasPrefix(note, "The following values have no corresponding Zotero field") {
			continue
		}
		out = append(out, item)
	}
	return out
}

func pretty(v any) string {
	raw, _ := json.MarshalIndent(v, "", " ")
	return string(raw)
}

func RunImportGolden(t *testing.T, name string) {
	t.Helper()
	var golden importGolden
	readJSON(t, filepath.Join(TestdataDir(), "golden", "import", name+".json"), &golden)
	format, ok := native.FormatByID(golden.TranslatorID)
	if !ok || format.Import == nil {
		t.Fatalf("format %s (%s) is not registered for import", golden.Label, golden.TranslatorID)
	}
	for i, c := range golden.Cases {
		c := c
		t.Run(fmt.Sprintf("%s/import/%d", name, i), func(t *testing.T) {
			if c.Error != "" {
				t.Skip("golden has no answer for this case: " + c.Error)
			}
			if format.Detect == nil || !format.Detect(c.Input) {
				t.Errorf("Detect returned false for an input this format must accept")
			}
			out, err := format.Import(context.Background(), native.ImportInput{Text: c.Input})
			if err != nil {
				t.Fatalf("import: %v", err)
			}
			got := normalize(t, out.Items)
			want := normalize(t, c.Items)
			if c.Source == "upstream-testcase" {
				got = rekey(dropLeftoverNotes(got))
				want = rekey(dropLeftoverNotes(want))
				loosen(got)
				loosen(want)
				if len(got) == len(want) {
					for j := range want {
						drift(got[j], want[j])
					}
				}
			}
			if len(got) != len(want) {
				t.Fatalf("item count: got %d want %d\n got: %s\nwant: %s", len(got), len(want), pretty(got), pretty(want))
			}
			for j := range want {
				if !reflect.DeepEqual(got[j], want[j]) {
					t.Fatalf("item %d differs\n got: %s\nwant: %s", j, pretty(got[j]), pretty(want[j]))
				}
			}
		})
	}
}

func RunExportGolden(t *testing.T, name string) {
	t.Helper()
	var golden exportGolden
	readJSON(t, filepath.Join(TestdataDir(), "golden", "export", name+".json"), &golden)
	t.Run(name+"/export", func(t *testing.T) {
		if golden.Error != "" {
			t.Skip("golden has no answer: " + golden.Error)
		}
		format, ok := native.FormatByID(golden.TranslatorID)
		if !ok || format.Export == nil {
			t.Fatalf("format %s (%s) is not registered for export", golden.Label, golden.TranslatorID)
		}
		options := map[string]any{}
		for k, v := range golden.DisplayOptions {
			options[k] = v
		}
		got, err := format.Export(context.Background(), native.ExportInput{Items: ExportItems(t), Options: options})
		if err != nil {
			t.Fatalf("export: %v", err)
		}
		if got != golden.Data {
			at := 0
			for at < len(got) && at < len(golden.Data) && got[at] == golden.Data[at] {
				at++
			}
			from := at - 200
			if from < 0 {
				from = 0
			}
			end := func(s string) int {
				if at+200 < len(s) {
					return at + 200
				}
				return len(s)
			}
			t.Fatalf("export differs at byte %d (got %d bytes, want %d)\n--- got ---\n%s\n--- want ---\n%s", at, len(got), len(golden.Data), got[from:end(got)], golden.Data[from:end(golden.Data)])
		}
	})
}
