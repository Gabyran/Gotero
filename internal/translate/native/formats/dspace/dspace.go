package dspace

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

const formatID = "2c05e2d1-a533-448f-aa20-e919584864cb"

var (
	pagePrefixRe    = regexp.MustCompile(`(?i)pp?\.`)
	numPagePrefixRe = regexp.MustCompile(`(?i)pp?\.?`)
)

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "DSpace Intermediate Metadata",
		Target:   "xml",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	if len(text) > 1000 {
		text = text[:1000]
	}
	return strings.Contains(text, "http://www.dspace.org/xmlns/dspace/dim")
}

func getType(value string) string {
	lower := strings.ToLower(value)
	switch {
	case strings.Contains(lower, "book_section"), strings.Contains(lower, "chapter"):
		return "bookSection"
	case strings.Contains(lower, "book"), strings.Contains(lower, "monograph"):
		return "book"
	case strings.Contains(lower, "report"):
		return "report"
	case strings.Contains(lower, "proceedings"), strings.Contains(lower, "conference"):
		return "conferencePaper"
	}
	return "journalArticle"
}

func setString(item map[string]any, name, value string) {
	if value == "" {
		return
	}
	item[name] = value
}

func Parse(text string) ([]map[string]any, error) {
	doc, err := parseXML(text)
	if err != nil {
		return nil, err
	}
	itemType := "journalArticle"
	if typeValue := valueOf(doc, `//dim:field[@element="type"]`); typeValue != "" {
		itemType = getType(typeValue)
	}
	item := map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}

	item["title"] = trimInternal(valueOf(doc, `//dim:field[@element="title"]`))
	if abstract := doc.find(`//dim:field[@qualifier="abstract"]`); len(abstract) > 0 {
		item["abstractNote"] = strings.TrimSpace(abstract[0].textContent())
	}
	setString(item, "date", valueOf(doc, `//dim:field[@element="date" and @qualifier="issued"]`))
	setString(item, "language", valueOf(doc, `//dim:field[@element="language"]`))
	setString(item, "issue", valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="issue"]`))
	setString(item, "volume", valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="volume"]`))
	setString(item, "publicationTitle", valueOf(doc, `//dim:field[@element="title" and @qualifier="parent"]`))
	if title, _ := item["publicationTitle"].(string); title == "" {
		setString(item, "publicationTitle", valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="title"]`))
	}
	setString(item, "conferenceName", valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="conferencename"]`))
	setString(item, "publisher", valueOf(doc, `//dim:field[@element="publisher" and not(@qualifier="place")]`))
	setString(item, "place", valueOf(doc, `//dim:field[@element="publisher" and @qualifier="place"]`))
	setString(item, "series", valueOf(doc, `//dim:field[@element="relation" and @qualifier="ispartofseries"]`))
	setString(item, "ISSN", valueOf(doc, `//dim:field[@element="identifier" and @qualifier="issn"]`))

	if pages := valueOf(doc, `//dim:field[@element="format" and @qualifier="pagerange"]`); pages != "" {
		item["pages"] = pagePrefixRe.ReplaceAllString(pages, "")
	} else if valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="stpage"]`) != "" {
		item["pages"] = valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="stpage"]`) +
			"-" + valueOf(doc, `//dim:field[@element="bibliographicCitation" and @qualifier="endpage"]`)
	}
	if numPages := valueOf(doc, `//dim:field[@element="format" and @qualifier="pages"]`); numPages != "" {
		item["numPages"] = numPagePrefixRe.ReplaceAllString(numPages, "")
	}
	setString(item, "url", valueOf(doc, `//dim:field[@element="identifier" and @qualifier="uri"]`))

	for _, author := range doc.find(`//dim:field[@element="contributor" and @qualifier="author"]`) {
		creator := cleanAuthor(strings.TrimSpace(author.textContent()), "author", true)
		list, _ := item["creators"].([]any)
		item["creators"] = append(list, creator)
	}
	for _, tag := range doc.find(`//dim:field[@element="subject"]`) {
		list, _ := item["tags"].([]any)
		item["tags"] = append(list, strings.TrimSpace(tag.textContent()))
	}

	if pdfURL := valueOf(doc, `//mets:file[@MIMETYPE="application/pdf"][1]/mets:FLocat/@xlink:href`); pdfURL != "" {
		attachments, _ := item["attachments"].([]any)
		item["attachments"] = append(attachments, map[string]any{
			"url":      pdfURL,
			"title":    "Full Text PDF",
			"mimeType": "application/pdf",
		})
	}

	return []map[string]any{item}, nil
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	its, atts := native.APIJSONAllWithAttachments(items)
	return &native.ImportOutput{Items: its, Attachments: atts}, nil
}
