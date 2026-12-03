package arxiv

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

type fakeFetcher struct {
	t      *testing.T
	status int
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	var name string
	switch parsed.Host {
	case "export.arxiv.org":
		name = strings.ReplaceAll(parsed.Query().Get("id_list"), "/", "_") + ".xml"
	case "doi.org":
		doi, err := url.PathUnescape(strings.TrimPrefix(parsed.Path, "/"))
		if err != nil {
			f.t.Fatal(err)
		}
		name = strings.ReplaceAll(doi, "/", "_") + ".unixref.xml"
	default:
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		return nil, err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &translate.HTTPResponse{Status: status, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, id string) []translate.Item {
	t.Helper()
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"arXiv": id})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", id)
	}
	return items
}

func TestNewStyle(t *testing.T) {
	items := lookup(t, "1706.03762")
	item := items[0]
	checks := map[string]any{
		"itemType":  "preprint",
		"title":     "Attention Is All You Need",
		"date":      "2023-08-02",
		"archiveID": "arXiv:1706.03762",
		"DOI":       "10.48550/arXiv.1706.03762",
		"url":       "http://arxiv.org/abs/1706.03762",
		"extra":     "arXiv:1706.03762 [cs.CL]",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 8 {
		t.Fatalf("creators = %d", len(creators))
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] == "" || first["creatorType"] != "author" || first["firstName"] == "" {
		t.Errorf("first creator = %v", first)
	}
	abstract, _ := item["abstractNote"].(string)
	if !strings.HasPrefix(abstract, "The dominant sequence transduction models") {
		t.Errorf("abstract = %.60s", abstract)
	}
	if len(items) != 2 || items[1]["itemType"] != "note" || items[1]["note"] != "Comment: 15 pages, 5 figures" {
		t.Errorf("notes = %v", items[1:])
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 2 {
		t.Fatalf("tags = %v", tags)
	}
	for i, want := range []string{"Computer Science - Computation and Language", "Computer Science - Machine Learning"} {
		tag, _ := tags[i].(map[string]any)
		if tag["tag"] != want {
			t.Errorf("tag %d = %v", i, tag)
		}
	}
}

func TestPublishedVersion(t *testing.T) {
	item := lookup(t, "hep-th/9901001")[0]
	checks := map[string]any{
		"itemType":            "journalArticle",
		"title":               "String Junctions and Their Duals in Heterotic String Theory",
		"date":                "1999-05-01",
		"DOI":                 "10.1143/PTP.101.1155",
		"url":                 "http://arxiv.org/abs/hep-th/9901001",
		"extra":               "arXiv:hep-th/9901001",
		"publicationTitle":    "Progress of Theoretical Physics",
		"journalAbbreviation": "Progress of Theoretical Physics",
		"volume":              "101",
		"issue":               "5",
		"pages":               "1155-1164",
		"ISSN":                "0033-068X, 1347-4081",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 1 {
		t.Fatalf("tags = %v", tags)
	}
	tag, _ := tags[0].(map[string]any)
	if tag["tag"] != "High Energy Physics - Theory" {
		t.Errorf("tag = %v", tag)
	}
}

func TestScalingLaws(t *testing.T) {
	item := lookup(t, "2001.08361")[0]
	if item["title"] != "Scaling Laws for Neural Language Models" || item["date"] != "2020-01-23" {
		t.Errorf("unexpected item: %v", item)
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 2 {
		t.Fatalf("tags = %v", tags)
	}
	tag, _ := tags[1].(map[string]any)
	if tag["tag"] != "Statistics - Machine Learning" {
		t.Errorf("tag = %v", tag)
	}
	if item["archiveID"] != "arXiv:2001.08361" {
		t.Errorf("archiveID = %v", item["archiveID"])
	}
}

func TestAccepts(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if !s.Accepts(map[string]string{"arXiv": "2301.01234"}) {
				t.Error("arXiv not accepted")
			}
			if s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
				t.Error("DOI accepted")
			}
		}
	}
	if !found {
		t.Fatal("arxiv not registered")
	}
	if _, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"DOI": "x"}); err != nil {
		t.Errorf("empty lookup: %v", err)
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 503}, map[string]string{"arXiv": "1706.03762"}); err == nil {
		t.Fatal("want error")
	}
}
