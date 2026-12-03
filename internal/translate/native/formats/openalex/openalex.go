package openalex

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate/native"
)

const (
	id       = "faa53754-fb55-4658-9094-ae8a7e0409a2"
	label    = "OpenAlex JSON"
	target   = "json"
	priority = 100
)

var pdfVersionMap = map[string]string{
	"submittedVersion": "Submitted Version PDF",
	"acceptedVersion":  "Accepted Version PDF",
	"publishedVersion": "Full Text PDF",
}

var mappingTypes = map[string]string{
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

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	var data map[string]any
	if json.Unmarshal([]byte(text), &data) != nil {
		return false
	}
	if ids, ok := data["ids"].(map[string]any); ok {
		if value, ok := ids["openalex"].(string); ok && value != "" {
			return true
		}
	}
	if results, ok := data["results"].([]any); ok && len(results) > 0 {
		if record, ok := results[0].(map[string]any); ok {
			if ids, ok := record["ids"].(map[string]any); ok {
				if value, ok := ids["openalex"].(string); ok && value != "" {
					return true
				}
			}
		}
	}
	return false
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(in.Text), &data); err != nil {
		return nil, err
	}
	out := &native.ImportOutput{}
	if _, ok := data["ids"]; ok {
		out.Items = native.APIJSON(parseIndividual(data))
		return out, nil
	}
	for _, raw := range list(data["results"]) {
		out.Items = append(out.Items, native.APIJSON(parseIndividual(object(raw)))...)
	}
	return out, nil
}

func parseIndividual(data map[string]any) map[string]any {
	itemType := mappingTypes[toText(data["type"])]
	if itemType == "" {
		itemType = "document"
	}
	item := map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
	}
	title := toText(data["title"])
	if title != "" && title == strings.ToUpper(title) {
		title = capitalizeTitle(title)
	}
	setString(item, "title", title)
	setString(item, "date", data["publication_date"])
	setString(item, "language", data["language"])
	if doi, ok := data["doi"].(string); ok && doi != "" {
		setString(item, "DOI", cleanDOI(doi))
	}

	location := object(data["primary_location"])
	if source := object(location["source"]); source != nil {
		sourceName := toText(source["display_name"])
		hostOrganization := toText(source["host_organization_name"])
		switch itemType {
		case "thesis", "dataset":
			setString(item, "publisher", sourceName)
		case "book":
			setString(item, "publisher", hostOrganization)
		default:
			setString(item, "publicationTitle", sourceName)
			setString(item, "publisher", hostOrganization)
		}
		switch issn := source["issn"].(type) {
		case string:
			setString(item, "ISSN", issn)
		case []any:
			if len(issn) > 0 {
				setString(item, "ISSN", issn[0])
			}
		}
		switch toText(source["type"]) {
		case "journal":
			itemType = "journalArticle"
			item["itemType"] = itemType
		case "conference":
			itemType = "conferencePaper"
			item["itemType"] = itemType
		}
		if toText(location["version"]) == "submittedVersion" {
			itemType = "preprint"
			item["itemType"] = itemType
		}
	}

	biblio := object(data["biblio"])
	setString(item, "issue", biblio["issue"])
	setString(item, "volume", biblio["volume"])
	firstPage := toText(biblio["first_page"])
	lastPage := toText(biblio["last_page"])
	if firstPage != "" && lastPage != "" && firstPage != lastPage {
		setString(item, "pages", firstPage+"-"+lastPage)
	} else if firstPage != "" {
		setString(item, "pages", firstPage)
	}

	authorships := list(data["authorships"])
	for _, raw := range authorships {
		author := object(object(raw)["author"])
		item["creators"] = append(item["creators"].([]any), cleanAuthor(toText(author["display_name"]), "author"))
	}
	if itemType == "thesis" && len(authorships) > 0 {
		if _, ok := item["publisher"]; !ok {
			setString(item, "university", object(authorships[0])["raw_affiliation_string"])
		}
	}

	bestOA := object(data["best_oa_location"])
	if bestOA != nil && toText(bestOA["pdf_url"]) != "" {
		versionName := "Submitted Version PDF"
		if versionNameFromMap, ok := pdfVersionMap[toText(bestOA["version"])]; ok {
			versionName = versionNameFromMap
		}
		attachments, _ := item["attachments"].([]any)
		item["attachments"] = append(attachments, map[string]any{
			"url":      toText(bestOA["pdf_url"]),
			"title":    versionName,
			"mimeType": "application/pdf",
		})
	}

	for _, raw := range list(data["keywords"]) {
		keyword := object(raw)
		tag := toText(keyword["display_name"])
		if tag == "" {
			tag = toText(keyword["keyword"])
		}
		if tag != "" {
			item["tags"] = append(item["tags"].([]any), tag)
		}
	}

	if ids := object(data["ids"]); ids != nil {
		setString(item, "extra", "OpenAlex: "+toText(ids["openalex"]))
	}
	return item
}

func setString(item map[string]any, key string, value any) {
	text := toText(value)
	if text == "" {
		return
	}
	table := native.Schema()
	itemType, _ := item["itemType"].(string)
	if specific := table.FieldForBase(itemType, key); specific != "" {
		key = specific
	}
	item[key] = text
}

func toText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}

func object(value any) map[string]any {
	entry, _ := value.(map[string]any)
	return entry
}

func list(value any) []any {
	entries, _ := value.([]any)
	return entries
}

var doiRe = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)

func cleanDOI(value string) string {
	if strings.HasPrefix(value, "http:") || strings.HasPrefix(value, "https:") {
		if decoded, err := url.PathUnescape(value); err == nil {
			value = decoded
		}
	}
	openingPos := strings.Index(value, "%3C")
	if openingPos != -1 && openingPos < strings.Index(value, "%3E") {
		value = strings.ReplaceAll(value, "%3C", "<")
		value = strings.ReplaceAll(value, "%3E", ">")
	}
	location := doiRe.FindStringIndex(value)
	if location == nil {
		return ""
	}
	result := value[location[0]:location[1]]
	trailing := result[len(result)-1:]
	brackets := map[string]string{"]": "[", ")": "(", "}": "{"}
	if opening, ok := brackets[trailing]; ok {
		before := value[:location[0]]
		if strings.LastIndex(before, opening) > strings.LastIndex(before, trailing) {
			result = result[:len(result)-1]
		}
	}
	return result
}
