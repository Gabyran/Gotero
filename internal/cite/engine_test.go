package cite

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"gotero/internal/csl"
)

var updateSnapshots = flag.Bool("update", false, "rewrite snapshot files")

type testFixture struct {
	Key  string
	Item map[string]any
}

func loadFixtures(t *testing.T) []testFixture {
	t.Helper()
	files, err := filepath.Glob("testdata/items/*.json")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := make([]testFixture, 0, len(files))
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var item map[string]any
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}
		key, _ := item["key"].(string)
		fixtures = append(fixtures, testFixture{Key: key, Item: item})
	}
	sort.Slice(fixtures, func(i, j int) bool { return fixtures[i].Key < fixtures[j].Key })
	return fixtures
}

func newTestService(t *testing.T) *Service {
	t.Helper()
	store := NewMemoryStyleStore()
	styles, err := filepath.Glob("testdata/styles/*.csl")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range styles {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		style, err := ParseStyle(string(raw))
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if err := store.Put(context.Background(), style); err != nil {
			t.Fatal(err)
		}
	}
	return NewService(NewStyleManager(store), EmbeddedLocales{}, csl.New())
}

func styleIDs(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	files, err := filepath.Glob("testdata/styles/*.csl")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		style, err := ParseStyle(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(file), ".csl")] = style.ID
	}
	return out
}

func prepareEngine(t *testing.T, service *Service, converter *Converter, styleID, locale string, fixtures []testFixture) *Engine {
	t.Helper()
	ctx := context.Background()
	engine, err := service.Acquire(ctx, styleID, locale, "text")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		csl, err := converter.ItemToCSL(fixture.Item)
		if err != nil {
			t.Fatalf("%s: %v", fixture.Key, err)
		}
		if err := engine.Put(ctx, csl); err != nil {
			t.Fatalf("%s: %v", fixture.Key, err)
		}
	}
	return engine
}

func TestBibliographySnapshots(t *testing.T) {
	service := newTestService(t)
	converter, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := loadFixtures(t)
	styles := styleIDs(t)
	ctx := context.Background()
	cases := []struct {
		Style  string
		Locale string
	}{
		{"apa", "en-US"},
		{"chicago-author-date", "en-US"},
		{"china-national-standard-gb-t-7714-2015-numeric", "zh-CN"},
		{"modern-language-association", "en-US"},
		{"apa", "es-ES"},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.Style+"-"+testCase.Locale, func(t *testing.T) {
			styleID, ok := styles[testCase.Style]
			if !ok {
				t.Fatalf("style %s not found", testCase.Style)
			}
			engine := prepareEngine(t, service, converter, styleID, testCase.Locale, fixtures)
			ids := engine.ItemIDs()
			var out strings.Builder
			for _, format := range []string{"text", "html", "rtf"} {
				result, err := engine.Bibliography(ctx, ids, format)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&out, "=== BIBLIOGRAPHY %s (%s) ===\n%s\n", strings.ToUpper(format), result.Kind, result.Output)
			}
			citationID := ids[0]
			for _, id := range ids {
				if id == "ENBOOK01" {
					citationID = id
				}
			}
			for _, format := range []string{"text", "html"} {
				citation, err := engine.Citation(ctx, []CitationItem{{ID: citationID, Locator: "12", Label: "page"}}, format)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&out, "=== CITATION %s ===\n%s\n", strings.ToUpper(format), citation)
			}
			path := filepath.Join("testdata/snapshots", testCase.Style, testCase.Locale+".txt")
			if *updateSnapshots {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("missing snapshot: %v", err)
			}
			if out.String() != string(want) {
				t.Errorf("snapshot mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", path, out.String(), want)
			}
		})
	}
}

func TestQuickCopy(t *testing.T) {
	service := newTestService(t)
	converter, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	styles := styleIDs(t)
	clipboard := &MemoryClipboard{}
	quick := NewQuickCopy(service, converter)
	quick.Clipboard = clipboard
	fixtures := loadFixtures(t)
	items := make([]map[string]any, 0, len(fixtures))
	for _, fixture := range fixtures {
		items = append(items, fixture.Item)
	}
	setting := "bibliography/html=" + styles["apa"]
	content, err := quick.Copy(context.Background(), setting, items, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content.Text, "<div class=\"csl-entry\"") {
		t.Fatalf("html content expected, got %q", content.Text)
	}
	if clipboard.Last.HTML == "" || clipboard.Last.HTML != content.HTML {
		t.Fatal("clipboard did not receive rich text")
	}
	plain, err := quick.Content(context.Background(), "bibliography="+styles["apa"], items, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.Text, "<div") {
		t.Fatalf("plain content has markup: %q", plain.Text)
	}
	modified, err := quick.Content(context.Background(), setting, items[:1], true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(modified.Text, "(") {
		t.Fatalf("citation expected, got %q", modified.Text)
	}
}

func TestCitationListFallback(t *testing.T) {
	service := newTestService(t)
	converter, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := loadFixtures(t)
	engine := prepareEngine(t, service, converter, "http://example.org/styles/note-no-bib", "en-US", fixtures[:2])
	for _, format := range []string{"text", "html", "rtf"} {
		result, err := engine.Bibliography(context.Background(), nil, format)
		if err != nil {
			t.Fatal(err)
		}
		if result.Kind != "citations" {
			t.Fatalf("%s: kind %q", format, result.Kind)
		}
		if strings.TrimSpace(result.Output) == "" {
			t.Fatalf("%s: empty output", format)
		}
	}
	citation, err := engine.Citation(context.Background(), []CitationItem{{ID: engine.ItemIDs()[0]}}, "rtf")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(citation, "{\\i") {
		t.Fatalf("unexpected rtf citation: %q", citation)
	}
}
