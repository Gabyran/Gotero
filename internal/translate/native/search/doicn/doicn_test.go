package doicn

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
	files  map[string]string
}

func (f fakeFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	if parsed.Host != "doi.org" {
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	if !req.FollowRedirects {
		f.t.Fatal("redirects must be followed")
	}
	accept := req.Headers["Accept"]
	if !strings.Contains(accept, "application/vnd.datacite.datacite+json") ||
		!strings.Contains(accept, "application/vnd.crossref.unixref+xml") ||
		!strings.Contains(accept, "application/vnd.citationstyles.csl+json") {
		f.t.Fatalf("unexpected accept header %q", accept)
	}
	doi, err := url.PathUnescape(strings.TrimPrefix(parsed.Path, "/"))
	if err != nil {
		f.t.Fatal(err)
	}
	name, ok := f.files[doi]
	if !ok {
		f.t.Fatalf("no fixture for %s", doi)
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

func fixtureName(doi string) string {
	return strings.ReplaceAll(strings.ReplaceAll(doi, "/", "_"), ":", "_")
}

func lookup(t *testing.T, doi, name string) []translate.Item {
	t.Helper()
	f := fakeFetcher{t: t, files: map[string]string{doi: name}}
	items, err := Lookup(context.Background(), f, map[string]string{"DOI": doi})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 {
		t.Fatalf("%s: no items", doi)
	}
	return items
}

func TestSoftwareCSL(t *testing.T) {
	item := lookup(t, "10.5281/zenodo.3727209", fixtureName("10.5281/zenodo.3727209")+".csl.json")[0]
	checks := map[string]any{
		"itemType":       "computerProgram",
		"title":          "Advanced Terrestrial Simulator (ATS) v0.88",
		"date":           "March 25, 2020",
		"DOI":            "10.5281/ZENODO.3727209",
		"company":        "Zenodo",
		"url":            "https://zenodo.org/record/3727209",
		"versionNumber":  "0.88",
		"libraryCatalog": "DOI.org (CSL JSON)",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) == 0 {
		t.Fatal("no creators")
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Coon" || first["firstName"] != "Ethan" || first["creatorType"] != "programmer" {
		t.Errorf("creator = %v", first)
	}
}

func TestJournalArticleCSL(t *testing.T) {
	item := lookup(t, "10.5281/zenodo.3930793", fixtureName("10.5281/zenodo.3930793")+".csl.json")[0]
	checks := map[string]any{
		"itemType":         "journalArticle",
		"title":            "LOGISTICAL SUPPLY CHAIN MANAGEMENT",
		"date":             "July 5, 2020",
		"publicationTitle": "Zenodo",
		"DOI":              "10.5281/ZENODO.3930793",
		"publisher":        "Zenodo",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 2 {
		t.Fatalf("creators = %v", creators)
	}
	second, _ := creators[1].(map[string]any)
	if second["name"] != "Drashko Atanasoski" || second["creatorType"] != "author" {
		t.Errorf("second creator = %v", second)
	}
}

func TestDatasetCSL(t *testing.T) {
	item := lookup(t, "10.7910/DVN/TJCLKP", fixtureName("10.7910/DVN/TJCLKP")+".csl.json")[0]
	checks := map[string]any{
		"itemType":      "dataset",
		"title":         "Open Source at Harvard",
		"date":          "2017",
		"DOI":           "10.7910/DVN/TJCLKP",
		"versionNumber": "5.0",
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
	if first["lastName"] != "Durbin" || first["firstName"] != "Philip" || first["creatorType"] != "author" {
		t.Errorf("creator = %v", first)
	}
}

func TestDatasetWithLanguage(t *testing.T) {
	item := lookup(t, "10.5061/dryad.8515", fixtureName("10.5061/dryad.8515")+".csl.json")[0]
	checks := map[string]any{
		"itemType": "dataset",
		"title":    "Data from: A new malaria agent in African hominids.",
		"date":     "February 1, 2011",
		"language": "en",
		"DOI":      "10.5061/DRYAD.8515",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
}

func TestUnixrefJournal(t *testing.T) {
	doi := "10.1103/PhysRevB.110.245108"
	item := lookup(t, doi, fixtureName(doi)+".unixref.xml")[0]
	checks := map[string]any{
		"itemType":            "journalArticle",
		"title":               "Floquet Schrieffer-Wolff transform based on Sylvester equations",
		"publicationTitle":    "Physical Review B",
		"journalAbbreviation": "Phys. Rev. B",
		"volume":              "110",
		"issue":               "24",
		"pages":               "245108",
		"ISSN":                "2469-9950, 2469-9969",
		"language":            "en",
		"DOI":                 doi,
		"libraryCatalog":      "DOI.org (Crossref)",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 4 {
		t.Fatalf("creators = %v", creators)
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Wang" || first["firstName"] != "Xiao" {
		t.Errorf("creator = %v", first)
	}
}

func TestUnixrefChapter(t *testing.T) {
	doi := "10.1017/CBO9780511813313.002"
	item := lookup(t, doi, fixtureName(doi)+".unixref.xml")[0]
	checks := map[string]any{
		"itemType":       "bookSection",
		"title":          "Preface",
		"bookTitle":      "Pragmatics",
		"pages":          "ix-xiii",
		"publisher":      "Cambridge University Press",
		"ISBN":           "9780521222358, 9780511813313, 9780521294140",
		"DOI":            doi,
		"libraryCatalog": "DOI.org (Crossref)",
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
	if first["lastName"] != "Levinson" || first["creatorType"] != "bookAuthor" {
		t.Errorf("creator = %v", first)
	}
}

func TestDataciteSoftware(t *testing.T) {
	doi := "10.5281/zenodo.3727209"
	item := lookup(t, doi, fixtureName(doi)+".datacite.json")[0]
	checks := map[string]any{
		"itemType":       "computerProgram",
		"title":          "Advanced Terrestrial Simulator (ATS) v0.88",
		"DOI":            "10.5281/ZENODO.3727209",
		"company":        "Zenodo",
		"versionNumber":  "0.88",
		"url":            "https://zenodo.org/record/3727209",
		"libraryCatalog": "DOI.org (Datacite)",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	creators, _ := item["creators"].([]any)
	if len(creators) != 17 {
		t.Fatalf("creators = %d", len(creators))
	}
	first, _ := creators[0].(map[string]any)
	if first["lastName"] != "Coon" || first["firstName"] != "Ethan" {
		t.Errorf("creator = %v", first)
	}
}

func TestDataciteDataset(t *testing.T) {
	doi := "10.7910/DVN/TJCLKP"
	item := lookup(t, doi, fixtureName(doi)+".datacite.json")[0]
	checks := map[string]any{
		"itemType":       "dataset",
		"title":          "Open Source at Harvard",
		"repository":     "Harvard Dataverse",
		"versionNumber":  "5.0",
		"DOI":            doi,
		"libraryCatalog": "DOI.org (Datacite)",
	}
	for key, want := range checks {
		if item[key] != want {
			t.Errorf("%s = %v want %v", key, item[key], want)
		}
	}
	if item["date"] != "2017" {
		t.Errorf("date = %v", item["date"])
	}
}

func TestAccepts(t *testing.T) {
	found := false
	for _, s := range native.Searches() {
		if s.ID == id {
			found = true
			if !s.Accepts(map[string]string{"DOI": "10.1000/xyz"}) {
				t.Error("DOI not accepted")
			}
			if s.Accepts(map[string]string{"arXiv": "2301.01234"}) {
				t.Error("arXiv accepted")
			}
		}
	}
	if !found {
		t.Fatal("doicn not registered")
	}
	if _, err := Lookup(context.Background(), fakeFetcher{t: t}, map[string]string{"arXiv": "x"}); err != nil {
		t.Errorf("empty lookup: %v", err)
	}
}

func TestErrorStatus(t *testing.T) {
	f := fakeFetcher{t: t, status: 404, files: map[string]string{"10.5281/zenodo.3727209": "10.5281_zenodo.3727209.csl.json"}}
	if _, err := Lookup(context.Background(), f, map[string]string{"DOI": "10.5281/zenodo.3727209"}); err == nil {
		t.Fatal("want error")
	}
}

func TestCSLStringArray(t *testing.T) {
	items := fromCSLJSONValue(t, `[{"type":"book","title":"Arr","issued":{"date-parts":[[2001]]}}]`)
	if items["title"] != "Arr" || items["date"] != "2001" {
		t.Errorf("unexpected item: %v", items)
	}
}

func fromCSLJSONValue(t *testing.T, text string) map[string]any {
	t.Helper()
	csl, err := parseCSL(text)
	if err != nil {
		t.Fatal(err)
	}
	item := fromCSLJSON(csl)
	if item == nil {
		t.Fatal("no item")
	}
	return item
}
