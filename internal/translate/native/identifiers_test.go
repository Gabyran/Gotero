package native_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/search/adsbibcode"
	_ "gotero/internal/translate/native/search/arxiv"
	_ "gotero/internal/translate/native/search/bnfisbn"
	_ "gotero/internal/translate/native/search/crossref"
	_ "gotero/internal/translate/native/search/doicn"
	_ "gotero/internal/translate/native/search/k10plusisbn"
	_ "gotero/internal/translate/native/search/locisbn"
	_ "gotero/internal/translate/native/search/pubmed"
)

func TestExtractIdentifiers(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []map[string]string
	}{
		{"doi prefix", "doi: 10.1000/xyz", []map[string]string{{"DOI": "10.1000/xyz"}}},
		{"doi url", "https://doi.org/10.1000/xyz", []map[string]string{{"DOI": "10.1000/xyz"}}},
		{"doi trailing punctuation", "See 10.1038/s41586-020-2649-2.", []map[string]string{{"DOI": "10.1038/s41586-020-2649-2"}}},
		{"isbn 13 dashes", "ISBN 978-0-13-110362-7", []map[string]string{{"ISBN": "9780131103627"}}},
		{"isbn 10 dashes", "ISBN 0-13-110362-8", []map[string]string{{"ISBN": "0131103628"}}},
		{"isbn 10 x", "0471958697", []map[string]string{{"ISBN": "0471958697"}}},
		{"isbn spaces", "978 0 306 40615 7", []map[string]string{{"ISBN": "9780306406157"}}},
		{"isbn bad checksum", "9780306406158", nil},
		{"arxiv new", "arXiv:2301.01234", []map[string]string{{"arXiv": "2301.01234"}}},
		{"arxiv new version", "0706.0044v1", []map[string]string{{"arXiv": "0706.0044"}}},
		{"arxiv old", "hep-th/9901001", []map[string]string{{"arXiv": "hep-th/9901001"}}},
		{"multiple dois", "10.1000/abc and 10.1000/def", []map[string]string{{"DOI": "10.1000/abc"}, {"DOI": "10.1000/def"}}},
		{"multiple isbns", "9780306406157 9780470059029", []map[string]string{{"ISBN": "9780306406157"}, {"ISBN": "9780470059029"}}},
		{"doi wins over isbn", "10.1000/xyz 9780306406157", []map[string]string{{"DOI": "10.1000/xyz"}}},
		{"ads bibcode", "1998ApJ...500..525S", []map[string]string{{"adsBibcode": "1998ApJ...500..525S"}}},
		{"pmid", "12345678", []map[string]string{{"PMID": "12345678"}}},
		{"nothing", "no identifiers here at all", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := native.ExtractIdentifiers(c.text)
			if len(got) != len(c.want) {
				t.Fatalf("%q: got %v want %v", c.text, got, c.want)
			}
			for i := range c.want {
				if !reflect.DeepEqual(got[i], c.want[i]) {
					t.Fatalf("%q: got %v want %v", c.text, got, c.want)
				}
			}
		})
	}
}

type lookupFetcher struct {
	t               *testing.T
	crossrefMissing bool
}

const emptySRU = `<?xml version="1.0"?><zs:searchRetrieveResponse xmlns:zs="http://www.loc.gov/zing/srw/"><zs:numberOfRecords>0</zs:numberOfRecords><zs:records/></zs:searchRetrieveResponse>`

func (f lookupFetcher) Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	f.t.Helper()
	parsed, err := url.Parse(req.URL)
	if err != nil {
		f.t.Fatalf("bad url %s: %v", req.URL, err)
	}
	var path string
	switch parsed.Host {
	case "api.crossref.org":
		if f.crossrefMissing {
			return &translate.HTTPResponse{Status: 404, StatusText: "404 Not Found", URL: req.URL}, nil
		}
		doi := strings.TrimPrefix(parsed.Query().Get("filter"), "doi:")
		name := strings.ReplaceAll(doi, "/", "_")
		path = filepath.Join("search", "crossref", "testdata", name+".json")
	case "doi.org":
		doi, err := url.PathUnescape(strings.TrimPrefix(parsed.Path, "/"))
		if err != nil {
			f.t.Fatal(err)
		}
		switch doi {
		case "10.5281/zenodo.3727209":
			path = filepath.Join("search", "doicn", "testdata", "10.5281_zenodo.3727209.datacite.json")
		case "10.1143/PTP.101.1155":
			path = filepath.Join("search", "arxiv", "testdata", "10.1143_PTP.101.1155.unixref.xml")
		default:
			f.t.Fatalf("no doi fixture for %s", doi)
		}
	case "export.arxiv.org":
		name := strings.ReplaceAll(parsed.Query().Get("id_list"), "/", "_")
		path = filepath.Join("search", "arxiv", "testdata", name+".xml")
	case "eutils.ncbi.nlm.nih.gov":
		name := parsed.Query().Get("id")
		path = filepath.Join("search", "pubmed", "testdata", name+".xml")
	case "lx2.loc.gov":
		isbn := strings.TrimPrefix(parsed.Query().Get("query"), "bath.ISBN=^")
		path = filepath.Join("search", "locisbn", "testdata", isbn+".xml")
	case "sru.k10plus.de":
		isbn := strings.TrimPrefix(parsed.Query().Get("query"), "pica.isb=")
		path = filepath.Join("search", "k10plusisbn", "testdata", isbn+".xml")
	case "catalogue.bnf.fr":
		query := parsed.Query().Get("query")
		start := strings.Index(query, `"`)
		isbn := strings.Trim(query[start+1:], `"`)
		path = filepath.Join("search", "bnfisbn", "testdata", isbn+".xml")
	case "api.adsabs.harvard.edu":
		if req.Method == "GET" {
			return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: `{"access_token":"token"}`}, nil
		}
		bibcode := ""
		if req.Body != nil {
			var payload struct {
				Bibcode []string `json:"bibcode"`
			}
			if err := json.Unmarshal([]byte(*req.Body), &payload); err == nil && len(payload.Bibcode) > 0 {
				bibcode = payload.Bibcode[0]
			}
		}
		path = filepath.Join("search", "adsbibcode", "testdata", bibcode+".json")
	default:
		f.t.Fatalf("unexpected host %s", parsed.Host)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if parsed.Host == "lx2.loc.gov" || parsed.Host == "sru.k10plus.de" || parsed.Host == "catalogue.bnf.fr" {
			return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: emptySRU}, nil
		}
		return nil, err
	}
	return &translate.HTTPResponse{Status: 200, StatusText: "200 OK", URL: req.URL, Text: string(raw)}, nil
}

func TestServiceLookupDOI(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "10.1111/1574-6941.12040")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["DOI"] != "10.1111/1574-6941.12040" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Translators) != 1 || result.Translators[0].Label != "Crossref REST" {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items = %v", result.Items)
	}
	item := result.Items[0]
	if item["itemType"] != "journalArticle" || item["title"] == "" || item["DOI"] != "10.1111/1574-6941.12040" {
		t.Errorf("item = %v", item)
	}
	if item["publicationTitle"] != "FEMS Microbiology Ecology" || item["date"] != "04/2013" {
		t.Errorf("item = %v", item)
	}
}

func TestServiceLookupArXiv(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "arXiv:1706.03762v7")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["arXiv"] != "1706.03762" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Translators) != 1 || result.Translators[0].Label != "arXiv.org" {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items = %v", result.Items)
	}
	item := result.Items[0]
	if item["itemType"] != "preprint" || item["title"] != "Attention Is All You Need" {
		t.Errorf("item = %v", item)
	}
}

func TestServiceLookupUnknownIdentifier(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	if _, err := service.Lookup(context.Background(), "no identifier here"); !errors.Is(err, translate.ErrNoIdentifier) {
		t.Fatalf("want ErrNoIdentifier, got %v", err)
	}
	if _, err := service.Identify(context.Background(), "https://doi.org/10.1000/xyz"); err != nil {
		t.Fatal(err)
	}
	identified, err := service.Identify(context.Background(), "ISBN 978-0-13-110362-7")
	if err != nil {
		t.Fatal(err)
	}
	if identified["ISBN"] != "9780131103627" {
		t.Errorf("identified = %v", identified)
	}
}

func TestServiceLookupFallsBackToDOI(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t, crossrefMissing: true})
	result, err := service.Lookup(context.Background(), "10.5281/zenodo.3727209")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Translators) != 2 {
		t.Fatalf("translators = %v", result.Translators)
	}
	if result.Translators[0].Label != "Crossref REST" || result.Translators[1].Label != "DOI Content Negotiation" {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) != 1 || result.Items[0]["itemType"] != "computerProgram" {
		t.Fatalf("items = %v", result.Items)
	}
	if result.Items[0]["title"] != "Advanced Terrestrial Simulator (ATS) v0.88" {
		t.Errorf("title = %v", result.Items[0]["title"])
	}
}

func TestServiceLookupPMID(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "PMID: 20729678")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["PMID"] != "20729678" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Translators) != 1 || result.Translators[0].Label != "PubMed" {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) == 0 {
		t.Fatal("no items")
	}
	item := result.Items[0]
	if item["itemType"] != "journalArticle" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["title"] != "Zotero: harnessing the power of a personal bibliographic manager" {
		t.Errorf("title = %v", item["title"])
	}
	if item["journalAbbreviation"] != "Nurse Educ" || item["volume"] != "35" {
		t.Errorf("item = %v", item)
	}
}

func TestServiceLookupISBN13Chinese(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "978-7-101-00304-8")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["ISBN"] != "9787101003048" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	var labels []string
	for _, ref := range result.Translators {
		labels = append(labels, ref.Label)
	}
	if strings.Join(labels, "|") != "Library of Congress ISBN|BnF ISBN|K10plus ISBN" {
		t.Errorf("translators = %v", labels)
	}
	if len(result.Items) == 0 {
		t.Fatal("no items")
	}
	item := result.Items[0]
	if item["title"] != "Shi ji" || item["language"] != "chi" {
		t.Errorf("item = %v", item)
	}
	if item["libraryCatalog"] != "K10plus ISBN" {
		t.Errorf("libraryCatalog = %v", item["libraryCatalog"])
	}
}

func TestServiceLookupISBN10(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "ISBN 3-86688-240-8")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["ISBN"] != "3866882408" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Translators) != 3 {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) == 0 {
		t.Fatal("no items")
	}
	item := result.Items[0]
	if item["title"] != "Bilinguale Lexik" || item["DOI"] != "10.3726/b11976" {
		t.Errorf("item = %v", item)
	}
	if isbn, _ := item["ISBN"].(string); !strings.HasPrefix(isbn, "3866882408") {
		t.Errorf("ISBN = %v", item["ISBN"])
	}
}

func TestServiceLookupArXivWithDOI(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "hep-th/9901001")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["arXiv"] != "hep-th/9901001" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Items) == 0 {
		t.Fatal("no items")
	}
	item := result.Items[0]
	if item["itemType"] != "journalArticle" {
		t.Errorf("itemType = %v", item["itemType"])
	}
	if item["publicationTitle"] != "Progress of Theoretical Physics" || item["volume"] != "101" {
		t.Errorf("item = %v", item)
	}
	if item["pages"] != "1155-1164" || item["DOI"] != "10.1143/PTP.101.1155" {
		t.Errorf("item = %v", item)
	}
}

func TestServiceLookupADSBibcode(t *testing.T) {
	service := native.NewService(lookupFetcher{t: t})
	result, err := service.Lookup(context.Background(), "1998ApJ...500..525S")
	if err != nil {
		t.Fatal(err)
	}
	if result.Identifier["adsBibcode"] != "1998ApJ...500..525S" {
		t.Errorf("identifier = %v", result.Identifier)
	}
	if len(result.Translators) != 1 || result.Translators[0].Label != "ADS Bibcode" {
		t.Errorf("translators = %v", result.Translators)
	}
	if len(result.Items) == 0 {
		t.Fatal("no items")
	}
	item := result.Items[0]
	if item["title"] != "Maps of Dust Infrared Emission for Use in Estimation of Reddening and Cosmic Microwave Background Radiation Foregrounds" {
		t.Errorf("title = %v", item["title"])
	}
	if item["extra"] != "ADS Bibcode: 1998ApJ...500..525S" {
		t.Errorf("extra = %v", item["extra"])
	}
}
