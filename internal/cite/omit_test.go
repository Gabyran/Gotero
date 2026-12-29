package cite

import (
	"context"
	"testing"

	"gotero/internal/csl"
)

const omitStyle = `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="en-US">
  <info><id>http://example.org/omit</id><title>omit</title><updated>2020-01-01T00:00:00+00:00</updated></info>
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography><layout><group delimiter=" | "><text variable="title"/><text variable="DOI"/><text variable="URL"/><date variable="accessed"><date-part name="year"/></date><text variable="PMID"/></group></layout></bibliography>
</style>`

func omitService(t *testing.T) *Service {
	t.Helper()
	style, err := ParseStyle(omitStyle)
	if err != nil {
		t.Fatal(err)
	}
	store := NewMemoryStyleStore()
	if err := store.Put(context.Background(), style); err != nil {
		t.Fatal(err)
	}
	return NewService(NewStyleManager(store), EmbeddedLocales{}, csl.New())
}

func omitRender(t *testing.T, service *Service, item map[string]any) string {
	t.Helper()
	ctx := context.Background()
	engine, err := service.Acquire(ctx, "http://example.org/omit", "en-US", "text")
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Put(ctx, item); err != nil {
		t.Fatal(err)
	}
	result, err := engine.Bibliography(ctx, []string{"A"}, "text")
	if err != nil {
		t.Fatal(err)
	}
	return result.Output
}

func omitItem(typ string) map[string]any {
	return map[string]any{
		"id": "A", "type": typ, "title": "Study", "DOI": "10.1000/study", "URL": "https://example.org/study",
		"accessed": map[string]any{"date-parts": []any{[]any{2020}}},
		"note":     "PMID: 42",
	}
}

func TestServiceLeavesOutVariablesChosenForAStyle(t *testing.T) {
	service := omitService(t)
	item := omitItem("article-journal")
	if got, want := omitRender(t, service, item), "Study | 10.1000/study | https://example.org/study | 2020 | 42\n"; got != want {
		t.Fatalf("default: got %q want %q", got, want)
	}
	var asked string
	omit := []string{"DOI", "URL"}
	service.OmitVariables = func(styleID string) []string {
		asked = styleID
		return omit
	}
	if got, want := omitRender(t, service, item), "Study | 42\n"; got != want {
		t.Fatalf("without DOI and URL: got %q want %q", got, want)
	}
	if asked != "http://example.org/omit" {
		t.Fatalf("asked for style %q", asked)
	}
	if item["DOI"] != "10.1000/study" || item["URL"] != "https://example.org/study" {
		t.Fatalf("caller's item was changed: %v", item)
	}
	omit = nil
	if got, want := omitRender(t, service, item), "Study | 10.1000/study | https://example.org/study | 2020 | 42\n"; got != want {
		t.Fatalf("restored: got %q want %q", got, want)
	}
}

func TestServiceLeavesOutVariablesTypedIntoTheNote(t *testing.T) {
	service := omitService(t)
	service.OmitVariables = func(string) []string { return []string{"DOI", "URL"} }
	item := map[string]any{"id": "A", "type": "article-journal", "title": "Study", "note": "DOI: 10.1000/study\nPMID: 42"}
	if got, want := omitRender(t, service, item), "Study | 42\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestServiceKeepsTheAddressOfWebPages(t *testing.T) {
	service := omitService(t)
	service.OmitVariables = func(string) []string { return []string{"DOI", "URL"} }
	for _, typ := range []string{"webpage", "post", "post-weblog"} {
		if got, want := omitRender(t, service, omitItem(typ)), "Study | https://example.org/study | 2020 | 42\n"; got != want {
			t.Errorf("%s: got %q want %q", typ, got, want)
		}
	}
}
