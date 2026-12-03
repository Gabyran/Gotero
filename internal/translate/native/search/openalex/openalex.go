package openalex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id    = "432d79fe-79e1-4791-b3e1-baf700710163"
	label = "OpenAlex"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
		Accepts: func(identifier map[string]string) bool {
			return identifier["openAlex"] != "" || identifier["DOI"] != ""
		},
		Lookup: Lookup,
	})
}

type response struct {
	Results []work `json:"results"`
}

type work struct {
	Type            string `json:"type"`
	Title           string `json:"title"`
	PublicationDate string `json:"publication_date"`
	Language        string `json:"language"`
	DOI             string `json:"doi"`
	IDs             struct {
		OpenAlex string `json:"openalex"`
	} `json:"ids"`
	PrimaryLocation struct {
		Version string `json:"version"`
		Source  *struct {
			DisplayName          string `json:"display_name"`
			HostOrganizationName string `json:"host_organization_name"`
			Type                 string `json:"type"`
			ISSN                 any    `json:"issn"`
		} `json:"source"`
	} `json:"primary_location"`
	Biblio struct {
		Volume    string `json:"volume"`
		Issue     string `json:"issue"`
		FirstPage string `json:"first_page"`
		LastPage  string `json:"last_page"`
	} `json:"biblio"`
	Authorships []struct {
		Author struct {
			DisplayName string `json:"display_name"`
		} `json:"author"`
		RawAffiliationString string `json:"raw_affiliation_string"`
	} `json:"authorships"`
	Keywords []struct {
		DisplayName string `json:"display_name"`
		Keyword     string `json:"keyword"`
	} `json:"keywords"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	filter := ""
	if value := strings.TrimSpace(identifier["openAlex"]); value != "" {
		var ids []string
		for _, part := range strings.Split(value, "|") {
			if work := workID(part); work != "" {
				ids = append(ids, work)
			}
		}
		if len(ids) == 0 {
			return nil, nil
		}
		filter = "openalex:" + strings.Join(ids, "|")
	} else if doi := cleanDOI(identifier["DOI"]); doi != "" {
		filter = "doi:" + doi
	} else {
		return nil, nil
	}
	res, err := fetch.Do(ctx, translate.HTTPRequest{
		Method:  "GET",
		URL:     "https://api.openalex.org/works?filter=" + url.QueryEscape(filter),
		Headers: map[string]string{"Accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("openalex: unexpected status %d", res.Status)
	}
	var payload response
	if err := json.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("openalex: %w", err)
	}
	var items []translate.Item
	for _, w := range payload.Results {
		items = append(items, native.APIJSON(toItem(w))...)
	}
	return items, nil
}

func toItem(w work) map[string]any {
	itemType := typeMap[w.Type]
	if itemType == "" {
		itemType = "document"
	}
	item := map[string]any{
		"itemType": itemType,
		"title":    w.Title,
	}
	setField(item, "date", w.PublicationDate)
	setField(item, "language", w.Language)
	if doi := cleanDOI(w.DOI); doi != "" {
		item["DOI"] = doi
	}

	if source := w.PrimaryLocation.Source; source != nil {
		switch itemType {
		case "thesis", "dataset":
			setField(item, "publisher", source.DisplayName)
		case "book":
			setField(item, "publisher", source.HostOrganizationName)
		default:
			setField(item, "publicationTitle", source.DisplayName)
			setField(item, "publisher", source.HostOrganizationName)
		}
		switch issn := source.ISSN.(type) {
		case string:
			setField(item, "ISSN", issn)
		case []any:
			for _, entry := range issn {
				if text, ok := entry.(string); ok {
					setField(item, "ISSN", text)
					break
				}
			}
		}
		switch source.Type {
		case "journal":
			itemType = "journalArticle"
		case "conference":
			itemType = "conferencePaper"
		}
		if w.PrimaryLocation.Version == "submittedVersion" {
			itemType = "preprint"
		}
		item["itemType"] = itemType
	}

	setField(item, "volume", w.Biblio.Volume)
	setField(item, "issue", w.Biblio.Issue)
	if w.Biblio.FirstPage != "" {
		if w.Biblio.LastPage != "" && w.Biblio.LastPage != w.Biblio.FirstPage {
			item["pages"] = w.Biblio.FirstPage + "-" + w.Biblio.LastPage
		} else {
			item["pages"] = w.Biblio.FirstPage
		}
	}

	creators := []any{}
	for _, authorship := range w.Authorships {
		if creator := cleanAuthor(authorship.Author.DisplayName); creator != nil {
			creators = append(creators, creator)
		}
	}
	item["creators"] = creators

	if itemType == "thesis" && item["publisher"] == nil && len(w.Authorships) > 0 {
		setField(item, "university", w.Authorships[0].RawAffiliationString)
	}

	tags := []any{}
	for _, keyword := range w.Keywords {
		tag := keyword.DisplayName
		if tag == "" {
			tag = keyword.Keyword
		}
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	item["tags"] = tags

	if w.IDs.OpenAlex != "" {
		item["extra"] = "OpenAlex: " + w.IDs.OpenAlex
	}
	return item
}

var typeMap = map[string]string{
	"article":                 "journalArticle",
	"book":                    "book",
	"book-chapter":            "bookSection",
	"dissertation":            "thesis",
	"other":                   "document",
	"report":                  "report",
	"paratext":                "document",
	"dataset":                 "dataset",
	"reference-entry":         "encyclopediaArticle",
	"standard":                "standard",
	"editorial":               "journalArticle",
	"letter":                  "journalArticle",
	"peer-review":             "document",
	"erratum":                 "journalArticle",
	"grant":                   "manuscript",
	"preprint":                "preprint",
	"review":                  "journalArticle",
	"libguides":               "encyclopediaArticle",
	"supplementary-materials": "journalArticle",
	"retraction":              "journalArticle",
}

func setField(item map[string]any, key, value string) {
	if value != "" {
		item[key] = value
	}
}

func workID(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if idx := strings.LastIndex(value, "/"); idx >= 0 {
		value = value[idx+1:]
	}
	value = strings.ToUpper(value)
	if !strings.HasPrefix(value, "W") {
		return ""
	}
	for _, r := range value[1:] {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return value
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
	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": "author"}
}

func cleanDOI(x string) string {
	if x == "" {
		return ""
	}
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.PathUnescape(x); err == nil {
			x = decoded
		}
	}
	loc := doiPattern.FindStringIndex(x)
	if loc == nil {
		return ""
	}
	return x[loc[0]:loc[1]]
}

var doiPattern = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s\.,]`)
