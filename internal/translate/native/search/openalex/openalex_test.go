package openalex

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
	if parsed.Host != "api.openalex.org" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	filter := parsed.Query().Get("filter")
	name := strings.TrimPrefix(filter, "openalex:")
	if strings.HasPrefix(filter, "doi:") {
		switch filter {
		case "doi:10.7717/peerj.4375":
			name = "W2741809807"
		default:
			f.t.Fatalf("unexpected doi filter %s", filter)
		}
	}
	raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		return nil, err
	}
	status := f.status
	if status == 0 {
		status = 200
	}
	return &translate.HTTPResponse{Status: status, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, identifier map[string]string) []translate.Item {
	t.Helper()
	items, err := Lookup(context.Background(), fakeFetcher{t: t}, identifier)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%v: no items", identifier)
	}
	return items
}

func TestJournalArticle(t *testing.T) {
	item := lookup(t, map[string]string{"openAlex": "W2029394297"})[0]
	checks := map[string]any{
		"itemType":         "journalArticle",
		"title":            "Male-Female Wage Differentials in Urban Labor Markets",
		"date":             "1973-10-01",
		"DOI":              "10.2307/2525981",
		"ISSN":             "0020-6598",
		"volume":           "14",
		"issue":            "3",
		"pages":            "693",
		"publicationTitle": "International Economic Review",
		"publisher":        "Wiley",
		"language":         "en",
		"extra":            "OpenAlex: https://openalex.org/W2029394297",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["firstName"] != "Ronald L." || first["lastName"] != "Oaxaca" || first["creatorType"] != "author" {
		t.Errorf("creator = %v", first)
	}
	tags, _ := item["tags"].([]any)
	if len(tags) != 7 {
		t.Errorf("tags = %v", tags)
	}
}

func TestSecondArticle(t *testing.T) {
	item := lookup(t, map[string]string{"openAlex": "W2741809807"})[0]
	checks := map[string]any{
		"itemType":         "journalArticle",
		"date":             "2018-02-13",
		"DOI":              "10.7717/peerj.4375",
		"volume":           "6",
		"pages":            "e4375",
		"publisher":        "PeerJ, Inc.",
		"publicationTitle": "PeerJ",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 9 {
		t.Fatalf("creators = %v", creators)
	}
	second, _ := creators[1].(map[string]any)
	if second["firstName"] != "Jason R" || second["lastName"] != "Priem" {
		t.Errorf("creator = %v", second)
	}
	if item["issue"] != nil {
		t.Errorf("issue = %v", item["issue"])
	}
}

func TestPageRange(t *testing.T) {
	item := lookup(t, map[string]string{"openAlex": "https://openalex.org/W2079444800"})[0]
	if item["pages"] != "1377-1384" || item["volume"] != "401" || item["issue"] != "4" {
		t.Errorf("biblio = %v %v %v", item["volume"], item["issue"], item["pages"])
	}
	if item["publicationTitle"] != "Analytical and Bioanalytical Chemistry" {
		t.Errorf("publicationTitle = %v", item["publicationTitle"])
	}
	if item["date"] != "2011-06-27" {
		t.Errorf("date = %v", item["date"])
	}
}

func TestDOIFallback(t *testing.T) {
	item := lookup(t, map[string]string{"DOI": "https://doi.org/10.7717/peerj.4375"})[0]
	if item["DOI"] != "10.7717/peerj.4375" || item["itemType"] != "journalArticle" {
		t.Errorf("item = %v", item)
	}
}

func TestWorkID(t *testing.T) {
	for input, want := range map[string]string{
		"W2029394297":                      "W2029394297",
		"w2029394297":                      "W2029394297",
		"https://openalex.org/W2029394297": "W2029394297",
		"not-a-work":                       "",
		"W12x":                             "",
	} {
		if got := workID(input); got != want {
			t.Errorf("workID(%q) = %q want %q", input, got, want)
		}
	}
}

func TestErrorStatus(t *testing.T) {
	if _, err := Lookup(context.Background(), fakeFetcher{t: t, status: 500}, map[string]string{"openAlex": "W2029394297"}); err == nil {
		t.Fatal("want error")
	}
	if items, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"arXiv": "2301.01234"}); err != nil || items != nil {
		t.Errorf("unexpected: %v %v", items, err)
	}
}

func TestRegistered(t *testing.T) {
	for _, s := range native.Searches() {
		if s.ID == id {
			if s.Priority != 100 || s.Label != "OpenAlex" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"openAlex": "W1"}) || !s.Accepts(map[string]string{"DOI": "10.1000/x"}) {
				t.Error("should accept")
			}
			if s.Accepts(map[string]string{"arXiv": "2301.01234"}) {
				t.Error("should not accept arXiv")
			}
			return
		}
	}
	t.Fatal("openalex not registered")
}
