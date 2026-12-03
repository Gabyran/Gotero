package cite

import (
	"context"
	"strings"
	"testing"
)

func citedocEngine(t *testing.T) (*Engine, []testFixture) {
	t.Helper()
	service := newTestService(t)
	converter, err := NewConverter("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := loadFixtures(t)
	if len(fixtures) < 3 {
		t.Fatalf("need at least three fixtures, got %d", len(fixtures))
	}
	styles := styleIDs(t)
	styleID, ok := styles["china-national-standard-gb-t-7714-2015-numeric"]
	if !ok {
		t.Skip("numeric fixture style not available")
	}
	return prepareEngine(t, service, converter, styleID, "zh-CN", fixtures), fixtures
}

func TestCitedocNumbersClustersInDocumentOrder(t *testing.T) {
	engine, fixtures := citedocEngine(t)
	ctx := context.Background()
	first, second, third := fixtures[0].Key, fixtures[1].Key, fixtures[2].Key
	result, err := engine.RenderDocument(ctx, DocumentRequest{
		Format: "text",
		Clusters: []DocumentCluster{
			{ID: "c1", Items: []CitationItem{{ID: second}}},
			{ID: "c2", Items: []CitationItem{{ID: first}}},
			{ID: "c3", Items: []CitationItem{{ID: first}, {ID: second}}},
		},
		Uncited:      []string{third},
		Bibliography: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{"c1": "[1]", "c2": "[2]", "c3": "[1,2]"}
	for id, want := range cases {
		if got := result.Clusters[id]; got != want {
			t.Fatalf("%s: got %q want %q (all %v)", id, got, want, result.Clusters)
		}
	}
	if !result.HasBib {
		t.Fatal("bibliography expected")
	}
	if len(result.Entries) != 3 {
		t.Fatalf("entries %v", result.Entries)
	}
	wantIDs := []string{second, first, third}
	for i, want := range wantIDs {
		if result.Entries[i].ID != want {
			t.Fatalf("entry %d: got %q want %q", i, result.Entries[i].ID, want)
		}
	}
	for i, want := range []string{"[1]", "[2]", "[3]"} {
		if !strings.HasPrefix(result.Entries[i].Text, want) {
			t.Fatalf("entry %d text %q", i, result.Entries[i].Text)
		}
	}
	if _, ok := result.Params["entry_ids"]; ok {
		t.Fatal("params still carry entry_ids")
	}
	if _, ok := result.Params["maxoffset"]; !ok {
		t.Fatalf("params not passed through: %v", result.Params)
	}
}

func TestCitedocUncitedDoesNotNumberClusters(t *testing.T) {
	engine, fixtures := citedocEngine(t)
	ctx := context.Background()
	first, second := fixtures[0].Key, fixtures[1].Key
	result, err := engine.RenderDocument(ctx, DocumentRequest{
		Format:       "text",
		Clusters:     []DocumentCluster{{ID: "only", Items: []CitationItem{{ID: first}}}},
		Uncited:      []string{second},
		Bibliography: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Clusters["only"]; got != "[1]" {
		t.Fatalf("cluster %q", got)
	}
	if len(result.Entries) != 2 {
		t.Fatalf("entries %v", result.Entries)
	}
	if result.Entries[0].ID != first || result.Entries[1].ID != second {
		t.Fatalf("entries %v", result.Entries)
	}
	if !strings.HasPrefix(result.Entries[1].Text, "[2]") {
		t.Fatalf("uncited entry %q", result.Entries[1].Text)
	}
}

func TestCitedocNoBibliographyStyle(t *testing.T) {
	engine, fixtures := citedocEngine(t)
	result, err := engine.RenderDocument(context.Background(), DocumentRequest{
		Format:   "text",
		Clusters: []DocumentCluster{{ID: "c1", Items: []CitationItem{{ID: fixtures[0].Key}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.HasBib || len(result.Entries) != 0 {
		t.Fatalf("unexpected bibliography %v", result)
	}
}

func TestCitedocCitationAfterRender(t *testing.T) {
	engine, fixtures := citedocEngine(t)
	ctx := context.Background()
	first := fixtures[0].Key
	if _, err := engine.RenderDocument(ctx, DocumentRequest{
		Format: "text",
		Clusters: []DocumentCluster{
			{ID: "c1", Items: []CitationItem{{ID: fixtures[1].Key}}},
			{ID: "c2", Items: []CitationItem{{ID: first}}},
		},
		Uncited:      []string{fixtures[2].Key},
		Bibliography: true,
	}); err != nil {
		t.Fatal(err)
	}
	plain, err := engine.Citation(ctx, []CitationItem{{ID: first}}, "text")
	if err != nil {
		t.Fatal(err)
	}
	if plain != "[1]" {
		t.Fatalf("citation after render: %q", plain)
	}
	bib, err := engine.Bibliography(ctx, []string{first}, "text")
	if err != nil {
		t.Fatal(err)
	}
	if bib.Kind != "bibliography" || !strings.HasPrefix(bib.Output, "[1]") {
		t.Fatalf("bibliography after render: %v", bib)
	}
}

func TestCitedocUnregisteredItem(t *testing.T) {
	engine, fixtures := citedocEngine(t)
	ctx := context.Background()
	_, err := engine.RenderDocument(ctx, DocumentRequest{
		Format:   "text",
		Clusters: []DocumentCluster{{ID: "c1", Items: []CitationItem{{ID: "MISSING1"}}}},
	})
	if err == nil || !strings.Contains(err.Error(), "cite: item not registered: MISSING1") {
		t.Fatalf("cluster error: %v", err)
	}
	_, err = engine.RenderDocument(ctx, DocumentRequest{
		Format:   "text",
		Clusters: []DocumentCluster{{ID: "c1", Items: []CitationItem{{ID: fixtures[0].Key}}}},
		Uncited:  []string{"MISSING2"},
	})
	if err == nil || !strings.Contains(err.Error(), "cite: item not registered: MISSING2") {
		t.Fatalf("uncited error: %v", err)
	}
}
