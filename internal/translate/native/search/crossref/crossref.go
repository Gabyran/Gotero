package crossref

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id    = "0a61e167-de9a-4f93-a68a-628b48855909"
	label = "Crossref REST"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 90,
		Accepts: func(identifier map[string]string) bool {
			return identifier["DOI"] != ""
		},
		Lookup: Lookup,
	})
}

type response struct {
	Message struct {
		Items []work `json:"items"`
	} `json:"message"`
}

type date struct {
	DateParts [][]int `json:"date-parts"`
}

type creator struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	Name   string `json:"name"`
}

type work struct {
	Type                string    `json:"type"`
	Subtype             string    `json:"subtype"`
	Title               []string  `json:"title"`
	Subtitle            []string  `json:"subtitle"`
	ContainerTitle      []string  `json:"container-title"`
	ShortContainerTitle []string  `json:"short-container-title"`
	Author              []creator `json:"author"`
	Editor              []creator `json:"editor"`
	Chair               []creator `json:"chair"`
	Translator          []creator `json:"translator"`
	Abstract            string    `json:"abstract"`
	Description         string    `json:"description"`
	Page                string    `json:"page"`
	ArticleNumber       string    `json:"article-number"`
	ISBN                []string  `json:"ISBN"`
	ISSN                []string  `json:"ISSN"`
	Issue               string    `json:"issue"`
	Volume              string    `json:"volume"`
	Language            string    `json:"language"`
	EditionNumber       string    `json:"edition-number"`
	Publisher           string    `json:"publisher"`
	PublisherLocation   string    `json:"publisher-location"`
	DOI                 string    `json:"DOI"`
	GroupTitle          string    `json:"group-title"`
	Degree              []string  `json:"degree"`
	Issued              *date     `json:"issued"`
	PublishedPrint      *date     `json:"published-print"`
	Approved            *date     `json:"approved"`
	Event               *struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	} `json:"event"`
	Institution []struct {
		Name  string   `json:"name"`
		Place []string `json:"place"`
	} `json:"institution"`
	Resource *struct {
		Primary struct {
			URL string `json:"URL"`
		} `json:"primary"`
	} `json:"resource"`
	License []struct {
		URL string `json:"URL"`
	} `json:"license"`
	Relation map[string][]struct {
		ID     string `json:"id"`
		IDType string `json:"id-type"`
	} `json:"relation"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	doi := cleanDOI(identifier["DOI"])
	if doi == "" {
		return nil, nil
	}
	res, err := fetch.Do(ctx, translate.HTTPRequest{
		Method:  "GET",
		URL:     "https://api.crossref.org/works/?filter=doi:" + doi,
		Headers: map[string]string{"Accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("crossref: unexpected status %d", res.Status)
	}
	var payload response
	if err := json.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("crossref: %w", err)
	}
	var items []translate.Item
	for _, entry := range payload.Message.Items {
		items = append(items, native.APIJSON(toItem(entry))...)
	}
	return items, nil
}

func toItem(w work) map[string]any {
	itemType, overrides := itemTypeFor(w)
	item := map[string]any{
		"itemType":       itemType,
		"libraryCatalog": "Crossref",
	}

	if itemType == "thesis" && len(w.Degree) > 0 && w.Degree[0] != "" {
		item["thesisType"] = regexp.MustCompile(`\(.+\)`).ReplaceAllString(w.Degree[0], "")
	}
	if itemType == "preprint" && w.GroupTitle != "" {
		item["repository"] = w.GroupTitle
	}
	if itemType == "blogPost" && len(w.Institution) > 0 && w.Institution[0].Name != "" {
		item["blogTitle"] = w.Institution[0].Name
	}
	if w.Type == "peer-review" {
		item["type"] = "peer review"
	}

	creators := []any{}
	for _, kind := range []string{"author", "editor", "chair", "translator"} {
		list := creatorsOf(w, kind)
		if len(list) == 0 {
			continue
		}
		creatorType := overrides[kind]
		if _, ok := overrides[kind]; !ok {
			switch kind {
			case "chair":
				creatorType = "contributor"
			default:
				creatorType = kind
			}
		}
		if creatorType == "" {
			continue
		}
		for _, c := range list {
			out := map[string]any{"creatorType": creatorType}
			if c.Name != "" {
				out["fieldMode"] = 1
				out["lastName"] = c.Name
			} else {
				out["firstName"] = capitalizeName(c.Given)
				out["lastName"] = capitalizeName(c.Family)
				if out["firstName"] == "" {
					out["fieldMode"] = 1
				}
			}
			creators = append(creators, out)
		}
	}
	if w.Type == "peer-review" && len(creators) == 0 {
		creators = append(creators, map[string]any{"lastName": "Anonymous Reviewer", "fieldMode": 1, "creatorType": "author"})
	}
	item["creators"] = creators

	notes := []any{}
	if w.Description != "" {
		notes = append(notes, w.Description)
	}
	if reviews := w.Relation["is-review-of"]; len(reviews) > 0 {
		review := reviews[0]
		identifier := review.ID
		switch review.IDType {
		case "doi":
			identifier = `<a href="https://doi.org/` + review.ID + `">https://doi.org/` + review.ID + `</a>`
		case "url":
			identifier = `<a href="` + review.ID + `">` + review.ID + `</a>`
		}
		notes = append(notes, "Review of "+identifier)
	}
	if len(notes) > 0 {
		item["notes"] = notes
	}
	if w.Abstract != "" {
		item["abstractNote"] = removeUnsupportedMarkup(w.Abstract)
	}
	if pages := firstNonEmpty(w.Page, w.ArticleNumber); pages != "" {
		item["pages"] = pages
	}
	if len(w.ISBN) > 0 {
		item["ISBN"] = strings.Join(w.ISBN, ", ")
	}
	if len(w.ISSN) > 0 {
		item["ISSN"] = strings.Join(w.ISSN, ", ")
	}
	setField(item, "issue", w.Issue)
	setField(item, "volume", w.Volume)
	setField(item, "language", w.Language)
	setField(item, "edition", w.EditionNumber)
	setField(item, "university", w.Publisher)
	setField(item, "institution", w.Publisher)
	setField(item, "publisher", w.Publisher)

	if len(w.ContainerTitle) > 0 && w.ContainerTitle[0] != "" {
		switch itemType {
		case "journalArticle":
			item["publicationTitle"] = w.ContainerTitle[0]
		case "conferencePaper":
			item["proceedingsTitle"] = w.ContainerTitle[0]
		case "book":
			item["series"] = w.ContainerTitle[0]
		case "bookSection":
			item["bookTitle"] = w.ContainerTitle[0]
		default:
			item["seriesTitle"] = w.ContainerTitle[0]
		}
	}

	if w.Event != nil {
		setField(item, "conferenceName", w.Event.Name)
	}
	if len(w.ShortContainerTitle) > 0 && w.ShortContainerTitle[0] != "" &&
		(len(w.ContainerTitle) == 0 || w.ShortContainerTitle[0] != w.ContainerTitle[0]) {
		item["journalAbbreviation"] = w.ShortContainerTitle[0]
	}

	switch {
	case w.Event != nil && w.Event.Location != "":
		item["place"] = w.Event.Location
	case len(w.Institution) > 0 && len(w.Institution[0].Place) > 0:
		item["place"] = strings.Join(w.Institution[0].Place, ", ")
	default:
		setField(item, "place", w.PublisherLocation)
	}
	if len(w.Institution) > 0 {
		setField(item, "institution", w.Institution[0].Name)
		setField(item, "university", w.Institution[0].Name)
	}

	if d := parseDate(w.PublishedPrint); d != "" {
		item["date"] = d
	} else if d := parseDate(w.Issued); d != "" {
		item["date"] = d
	} else if d := parseDate(w.Approved); d != "" {
		item["date"] = d
	}

	setField(item, "DOI", w.DOI)

	if w.Resource != nil {
		setField(item, "url", w.Resource.Primary.URL)
	}
	if len(w.License) > 0 {
		setField(item, "rights", w.License[0].URL)
	}

	title := ""
	if len(w.Title) > 0 {
		title = w.Title[0]
	}
	if len(w.Subtitle) > 0 && w.Subtitle[0] != "" && !strings.Contains(strings.ToLower(title), strings.ToLower(w.Subtitle[0])) {
		if !strings.HasSuffix(title, ":") {
			title += ":"
		}
		title += " " + w.Subtitle[0]
	}
	title = removeUnsupportedMarkup(title)
	if title == "" {
		title = "[No title found]"
	}
	item["title"] = title

	for key, value := range item {
		if text, ok := value.(string); ok {
			item[key] = decodeEntities(fixEncoding(text))
		}
	}
	return item
}

func itemTypeFor(w work) (string, map[string]string) {
	bookSection := map[string]string{"author": "bookAuthor"}
	switch w.Type {
	case "journal", "journal-article", "journal-volume", "journal-issue":
		return "journalArticle", nil
	case "report", "report-series", "report-component":
		return "report", nil
	case "book", "book-series", "book-set", "book-track", "monograph", "reference-book", "edited-book":
		return "book", nil
	case "book-chapter", "book-part", "book-section", "reference-entry":
		return "bookSection", bookSection
	case "other":
		if len(w.ISBN) > 0 && len(w.ContainerTitle) > 0 {
			return "bookSection", bookSection
		}
	case "standard":
		return "standard", nil
	case "dataset", "database":
		return "dataset", nil
	case "proceedings", "proceedings-article", "proceedings-series":
		return "conferencePaper", nil
	case "dissertation":
		return "thesis", nil
	case "posted-content":
		if w.Subtype == "preprint" {
			return "preprint", nil
		}
		return "blogPost", nil
	case "peer-review":
		return "manuscript", nil
	}
	return "document", nil
}

func creatorsOf(w work, kind string) []creator {
	switch kind {
	case "author":
		return w.Author
	case "editor":
		return w.Editor
	case "chair":
		return w.Chair
	case "translator":
		return w.Translator
	}
	return nil
}

func parseDate(d *date) string {
	if d == nil || len(d.DateParts) == 0 || len(d.DateParts[0]) == 0 {
		return ""
	}
	parts := d.DateParts[0]
	year := parts[0]
	if year == 0 {
		return ""
	}
	if len(parts) > 1 && parts[1] != 0 {
		if len(parts) > 2 && parts[2] != 0 {
			return fmt.Sprintf("%04d-%02d-%02d", year, parts[1], parts[2])
		}
		return fmt.Sprintf("%02d/%04d", parts[1], year)
	}
	return strconv.Itoa(year)
}

func setField(item map[string]any, key, value string) {
	if value != "" {
		item[key] = value
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

var (
	markupPattern = regexp.MustCompile(`<(/?)(\w+)[^<>]*>`)
	cdataPattern  = regexp.MustCompile(`<!\[CDATA\[([\s\S]*?)\]\]>`)
)

func removeUnsupportedMarkup(text string) string {
	text = cdataPattern.ReplaceAllString(text, "$1")
	return markupPattern.ReplaceAllStringFunc(text, func(tag string) string {
		m := markupPattern.FindStringSubmatch(tag)
		closeTag := m[1] == "/"
		name := strings.ToLower(m[2])
		switch name {
		case "i", "b", "sub", "sup", "span", "sc":
			if closeTag {
				return "</" + name + ">"
			}
			return "<" + name + ">"
		case "scp":
			if closeTag {
				return "</span>"
			}
			return `<span style="font-variant:small-caps;">`
		}
		return ""
	})
}

func decodeEntities(text string) string {
	text = strings.ReplaceAll(text, "\n", "")
	replacer := strings.NewReplacer("&quot;", `"`, "&lt;", "<", "&gt;", ">", "&amp;", "&")
	return replacer.Replace(text)
}

func fixEncoding(text string) string {
	hasControl := false
	for _, r := range text {
		if r >= 0x7F && r <= 0x9F {
			hasControl = true
			break
		}
	}
	if !hasControl {
		return text
	}
	raw := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xFF {
			raw = nil
			break
		}
		raw = append(raw, byte(r))
	}
	if raw != nil && utf8.Valid(raw) {
		return string(raw)
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7F && r <= 0x9F {
			return -1
		}
		return r
	}, text)
}

func capitalizeName(name string) string {
	if name == "" {
		return name
	}
	parts := strings.Split(name, " ")
	for i, part := range parts {
		if part == strings.ToUpper(part) || part == strings.ToLower(part) {
			lower := []rune(strings.ToLower(part))
			for j := range lower {
				if j == 0 || !unicode.IsLetter(lower[j-1]) {
					lower[j] = unicode.ToUpper(lower[j])
				}
			}
			parts[i] = string(lower)
		}
	}
	return strings.Join(parts, " ")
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
	result := x[loc[0]:loc[1]]
	if n := len(result); n > 0 {
		var opening byte
		switch result[n-1] {
		case ']':
			opening = '['
		case ')':
			opening = '('
		case '}':
			opening = '{'
		}
		if opening != 0 {
			before := x[:loc[0]]
			if strings.LastIndexByte(before, opening) > strings.LastIndexByte(before, result[n-1]) {
				result = result[:n-1]
			}
		}
	}
	return result
}

var doiPattern = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s\.,]`)
