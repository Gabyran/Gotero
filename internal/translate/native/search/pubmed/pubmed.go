package pubmed

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/pubmedxml"
)

const (
	id    = "3d0231ce-fd4b-478c-b1d3-840389e5b68c"
	label = "PubMed"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
		Accepts: func(identifier map[string]string) bool {
			return identifier["PMID"] != ""
		},
		Lookup: Lookup,
	})
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	pmid := strings.TrimSpace(identifier["PMID"])
	if pmid == "" {
		return nil, nil
	}
	ids := splitIDs(pmid)
	if len(ids) == 0 {
		return nil, nil
	}
	url := "https://eutils.ncbi.nlm.nih.gov/entrez/eutils/efetch.fcgi?db=PubMed&tool=Zotero&retmode=xml&rettype=citation&id=" + strings.Join(ids, ",")
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("pubmed: unexpected status %d", res.Status)
	}
	if !strings.Contains(res.Text, "PubmedArticle") && !strings.Contains(res.Text, "PubmedBookArticle") {
		return nil, fmt.Errorf("pubmed: no pubmed data found")
	}
	items, err := pubmedxml.Parse(res.Text)
	if err != nil {
		return nil, fmt.Errorf("pubmed: %w", err)
	}
	for _, item := range items {
		item["libraryCatalog"] = label
	}
	return native.APIJSONAll(items), nil
}

func splitIDs(value string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
