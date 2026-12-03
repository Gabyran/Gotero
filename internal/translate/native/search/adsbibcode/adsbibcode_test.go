package adsbibcode

import (
	"context"
	"os"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

type fakeFetcher struct {
	t            *testing.T
	bibcode      string
	bootstrap    string
	bootstrapErr int
	exportStatus int
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	if req.Method == "GET" {
		if req.URL != bootstrapURL {
			f.t.Fatalf("unexpected url %s", req.URL)
		}
		if f.bootstrap != "" {
			return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: f.bootstrap}, nil
		}
		if f.bootstrapErr > 0 {
			return &translate.HTTPResponse{Status: f.bootstrapErr, StatusText: "error", URL: req.URL}, nil
		}
		return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: `{"access_token":"token"}`}, nil
	}
	if req.Method != "POST" || req.URL != exportURL {
		f.t.Fatalf("unexpected request %s %s", req.Method, req.URL)
	}
	if req.Headers["Authorization"] != "Bearer token" || req.Headers["Content-Type"] != "application/json" {
		f.t.Fatalf("unexpected headers %v", req.Headers)
	}
	if req.Body == nil || !strings.Contains(*req.Body, f.bibcode) {
		f.t.Fatalf("unexpected body %v", req.Body)
	}
	if f.exportStatus > 0 {
		return &translate.HTTPResponse{Status: f.exportStatus, StatusText: "error", URL: req.URL}, nil
	}
	raw, err := os.ReadFile("testdata/" + f.bibcode + ".json")
	if err != nil {
		return nil, err
	}
	return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func lookup(t *testing.T, bibcode string) []translate.Item {
	t.Helper()
	items, err := Lookup(context.Background(), fakeFetcher{t: t, bibcode: bibcode}, map[string]string{"adsBibcode": bibcode})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", bibcode)
	}
	return items
}

func TestDustMaps(t *testing.T) {
	item := lookup(t, "1998ApJ...500..525S")[0]
	checks := map[string]any{
		"itemType":         "journalArticle",
		"title":            "Maps of Dust Infrared Emission for Use in Estimation of Reddening and Cosmic Microwave Background Radiation Foregrounds",
		"date":             "1998-06-01",
		"DOI":              "10.1086/305772",
		"publicationTitle": "The Astrophysical Journal",
		"volume":           "500",
		"pages":            "525-553",
		"extra":            "ADS Bibcode: 1998ApJ...500..525S",
		"libraryCatalog":   "NASA ADS",
		"url":              "https://ui.adsabs.harvard.edu/abs/1998ApJ...500..525S",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 3 {
		t.Fatalf("creators = %d", len(creators))
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Schlegel" || first["creatorType"] != "author" {
		t.Errorf("creator = %v", first)
	}
}

func TestGravitationalWaves(t *testing.T) {
	item := lookup(t, "2016PhRvL.116f1102A")[0]
	checks := map[string]any{
		"itemType":         "journalArticle",
		"title":            "Observation of Gravitational Waves from a Binary Black Hole Merger",
		"date":             "2016-02-01",
		"DOI":              "10.1103/PhysRevLett.116.061102",
		"volume":           "116",
		"pages":            "061102",
		"publicationTitle": "Physical Review Letters",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 200 {
		t.Errorf("creators = %d", len(creators))
	}
}

func TestThesis(t *testing.T) {
	item := lookup(t, "2021PhDT.........5C")[0]
	if item["itemType"] != "thesis" || item["thesisType"] != "Ph.D. thesis" {
		t.Errorf("item = %v", item)
	}
	if _, ok := item["publicationTitle"]; ok {
		t.Errorf("publicationTitle = %v", item["publicationTitle"])
	}
	if _, ok := item["journalAbbreviation"]; ok {
		t.Errorf("journalAbbreviation = %v", item["journalAbbreviation"])
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 1 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Callister" || first["firstName"] != "Thomas A." {
		t.Errorf("creator = %v", first)
	}
}

func TestAcceptsAndRegistration(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if s.Priority != 100 || s.Label != "ADS Bibcode" {
				t.Errorf("search = %+v", s)
			}
			if !s.Accepts(map[string]string{"adsBibcode": "1998ApJ...500..525S"}) {
				t.Error("bibcode not accepted")
			}
			if s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
				t.Error("DOI accepted")
			}
			if s.Accepts(map[string]string{"adsBibcode": "1998ApJ"}) {
				t.Error("invalid bibcode accepted")
			}
		}
	}
	if !found {
		t.Fatal("ads bibcode not registered")
	}
	if _, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"DOI": "x"}); err != nil {
		t.Errorf("empty lookup: %v", err)
	}
}

func TestBootstrapWithoutToken(t *testing.T) {
	f := fakeFetcher{t: t, bibcode: "1998ApJ...500..525S", bootstrap: `{"access_token":""}`}
	if _, err := Lookup(context.Background(), f, map[string]string{"adsBibcode": "1998ApJ...500..525S"}); err == nil {
		t.Fatal("want error")
	}
}

func TestErrorStatus(t *testing.T) {
	f := fakeFetcher{t: t, bibcode: "1998ApJ...500..525S", exportStatus: 500}
	if _, err := Lookup(context.Background(), f, map[string]string{"adsBibcode": "1998ApJ...500..525S"}); err == nil {
		t.Fatal("want error")
	}
}

func TestStrToISO(t *testing.T) {
	if got := strToISO("1998/06/1"); got != "1998-06-01" {
		t.Errorf("strToISO = %q", got)
	}
	if got := strToISO("1998-06-01"); got != "1998-06-01" {
		t.Errorf("strToISO = %q", got)
	}
}

func TestRealType(t *testing.T) {
	if got := realType("PhDT.........5C", "journalArticle"); got != "thesis" {
		t.Errorf("realType = %q", got)
	}
	if got := realType("ApJ...500..525S", "journalArticle"); got != "journalArticle" {
		t.Errorf("realType = %q", got)
	}
}
