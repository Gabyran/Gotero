package arxiv

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/doicn"
)

const (
	id    = "ecddda2e-4fc6-4aea-9f17-ef3b56d7377a"
	label = "arXiv.org"
)

const atomNS = "http://arxiv.org/schemas/atom"

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
		Accepts: func(identifier map[string]string) bool {
			return identifier["arXiv"] != ""
		},
		Lookup: Lookup,
	})
}

type feed struct {
	Entries []entry `xml:"entry"`
}

type entry struct {
	ID      string `xml:"id"`
	Title   string `xml:"title"`
	Updated string `xml:"updated"`
	Summary string `xml:"summary"`
	Authors []struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Categories []struct {
		Term string `xml:"term,attr"`
	} `xml:"category"`
	Comment         string `xml:"http://arxiv.org/schemas/atom comment"`
	PrimaryCategory struct {
		Term string `xml:"term,attr"`
	} `xml:"http://arxiv.org/schemas/atom primary_category"`
	DOI string `xml:"http://arxiv.org/schemas/atom doi"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	arxivID := strings.TrimSpace(identifier["arXiv"])
	if arxivID == "" {
		return nil, nil
	}
	url := "https://export.arxiv.org/api/query?id_list=" + url.PathEscape(arxivID) + "&max_results=1"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("arxiv: unexpected status %d", res.Status)
	}
	var parsed feed
	if err := xml.Unmarshal([]byte(res.Text), &parsed); err != nil {
		return nil, fmt.Errorf("arxiv: %w", err)
	}
	var items []translate.Item
	for _, e := range parsed.Entries {
		item := toItem(e)
		if doi, _ := item["DOI"].(string); doi != "" && e.DOI != "" {
			completeFromDOI(ctx, fetch, item, doi)
		}
		items = append(items, native.APIJSON(item)...)
	}
	return items, nil
}

func toItem(e entry) map[string]any {
	item := map[string]any{
		"itemType": "preprint",
		"title":    trimInternal(e.Title),
		"date":     strToISO(e.Updated),
	}

	creators := []any{}
	for _, a := range e.Authors {
		if c := cleanAuthor(a.Name); c != nil {
			creators = append(creators, c)
		}
	}
	item["creators"] = creators
	item["abstractNote"] = trimInternal(e.Summary)

	if comment := trimInternal(e.Comment); comment != "" {
		item["notes"] = []any{"Comment: " + comment}
	}

	tags := []any{}
	for _, c := range e.Categories {
		if tag := categoryName(c.Term); tag != "" {
			tags = append(tags, tag)
		}
	}
	item["tags"] = tags

	versioned := e.ID
	arxivURL := versionPattern.ReplaceAllString(versioned, "")
	item["url"] = arxivURL
	articleID := articlePattern.FindStringSubmatch(arxivURL)
	article := ""
	if len(articleID) > 1 {
		article = articleID[1]
	}

	if e.DOI != "" {
		item["DOI"] = strings.TrimSpace(e.DOI)
	} else {
		item["publisher"] = "arXiv"
		item["number"] = "arXiv:" + article
		item["DOI"] = "10.48550/arXiv." + article
		item["archiveID"] = "arXiv:" + article
	}

	if article != "" {
		if strings.Contains(article, "/") {
			item["extra"] = "arXiv:" + article
		} else if e.PrimaryCategory.Term != "" {
			item["extra"] = "arXiv:" + article + " [" + e.PrimaryCategory.Term + "]"
		} else {
			item["extra"] = "arXiv:" + article
		}
	}
	return item
}

func completeFromDOI(ctx context.Context, fetch native.Fetcher, item map[string]any, doi string) {
	published, err := doicn.Lookup(ctx, fetch, map[string]string{"DOI": doi})
	if err != nil || len(published) == 0 {
		return
	}
	record := published[0]
	if itemType, ok := record["itemType"].(string); ok && itemType != "" && itemType != "note" {
		item["itemType"] = itemType
	}
	for _, field := range []string{"volume", "issue", "pages", "date", "ISSN"} {
		if value, ok := record[field].(string); ok && value != "" {
			item[field] = value
		}
	}
	if title, ok := record["publicationTitle"].(string); ok && title != "" {
		item["publicationTitle"] = title
		if abbreviation, ok := record["journalAbbreviation"].(string); ok {
			item["journalAbbreviation"] = abbreviation
		}
	}
	if date, ok := record["date"].(string); ok && date != "" {
		item["date"] = date
	}
}

func categoryName(term string) string {
	main := strings.SplitN(term, ".", 2)[0]
	if main != term && categories[main] != "" {
		if sub := categories[term]; sub != "" {
			return categories[main] + " - " + sub
		}
	}
	return categories[term]
}

func strToISO(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 10 && value[4] == '-' && value[7] == '-' {
		return value[:10]
	}
	return value
}

func trimInternal(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimSpace(s)
}

func cleanAuthor(name string) map[string]any {
	name = strings.Trim(name, " \u00A0.,/[]:")
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return nil
	}
	space := strings.LastIndexByte(name, ' ')
	lastName := name[space+1:]
	firstName := ""
	if space > 0 {
		firstName = name[:space]
	}
	if firstName != "" && allCapsPattern.MatchString(firstName) && len(firstName) < 4 &&
		(len(firstName) == 1 || strings.ToUpper(lastName) != lastName) {
		var spaced []string
		for _, r := range firstName {
			spaced = append(spaced, string(r)+".")
		}
		firstName = strings.Join(spaced, " ")
	}
	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": "author"}
}

var (
	versionPattern = regexp.MustCompile(`v[0-9]+`)
	articlePattern = regexp.MustCompile(`/abs/(.+)$`)
	allCapsPattern = regexp.MustCompile(`^[A-Z\x{400}-\x{42F}]+$`)
)
