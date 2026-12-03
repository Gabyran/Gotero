package pubmedxml

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

const formatID = "fcf41bed-0cbc-3704-85c7-8062a0068a7a"

var (
	pageRangeRe        = regexp.MustCompile(`(\d+)-(\d+)`)
	placeSuffixRe      = regexp.MustCompile(` \(([^)]+)\)$`)
	acronymRe          = regexp.MustCompile(`\b[A-Z]{2}`)
	whitespaceRe       = regexp.MustCompile(`\s`)
	numericRe          = regexp.MustCompile(`\d+`)
	preprintSubjectTag = "D000076942"
)

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "PubMed XML",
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
	return strings.Contains(text, "<PubmedArticleSet>")
}

func newItem(itemType string) map[string]any {
	return map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}
}

func setString(item map[string]any, name, value string) {
	if value == "" {
		return
	}
	item[name] = value
}

func pushCreator(item map[string]any, creator map[string]any) {
	list, _ := item["creators"].([]any)
	item["creators"] = append(list, creator)
}

func pushTag(item map[string]any, tag string) {
	if tag == "" {
		return
	}
	list, _ := item["tags"].([]any)
	item["tags"] = append(list, tag)
}

func processAuthors(item map[string]any, lists []*node) {
	for _, list := range lists {
		creatorType := "author"
		if v, ok := list.attr("Type"); ok && v == "editors" {
			creatorType = "editor"
		}
		for _, author := range list.childrenNamed("Author") {
			lastName := text(author, "LastName")
			firstName := text(author, "FirstName")
			if firstName == "" {
				firstName = text(author, "ForeName")
			}
			suffix := text(author, "Suffix")
			if suffix != "" && firstName != "" {
				firstName += ", " + suffix
			}
			if firstName != "" || lastName != "" {
				creator := cleanAuthor(lastName+", "+firstName, creatorType, true)
				last, _ := creator["lastName"].(string)
				if strings.ToUpper(last) == last {
					creator["lastName"] = capitalizeTitle(last, true)
				}
				first, _ := creator["firstName"].(string)
				if strings.ToUpper(first) == first {
					creator["firstName"] = capitalizeTitle(first, true)
				}
				pushCreator(item, creator)
				continue
			}
			if collective := text(author, "CollectiveName"); collective != "" {
				pushCreator(item, map[string]any{
					"creatorType": creatorType,
					"lastName":    collective,
					"fieldMode":   1,
				})
			}
		}
	}
}

func expandPageRange(value string) string {
	out := value
	pos := 0
	for pos < len(out) {
		loc := pageRangeRe.FindStringSubmatchIndex(out[pos:])
		if loc == nil {
			break
		}
		start := out[pos+loc[2] : pos+loc[3]]
		end := out[pos+loc[4] : pos+loc[5]]
		if diff := len(start) - len(end); diff > 0 {
			newRange := start + "-" + start[:diff] + end
			begin := pos + loc[0]
			out = out[:begin] + newRange + out[pos+loc[1]:]
			pos = begin + len(newRange)
			continue
		}
		pos += loc[1]
	}
	return out
}

func abstractNoteOf(article *node) string {
	var out strings.Builder
	for _, section := range article.find("Abstract/AbstractText") {
		paragraph := strings.TrimSpace(section.textContent())
		if paragraph != "" {
			paragraph += "\n"
		}
		if label, ok := section.attr("Label"); ok && label != "" && label != "UNLABELLED" {
			paragraph = label + ": " + paragraph
		}
		out.WriteString(paragraph)
	}
	return strings.TrimSpace(out.String())
}

func importArticles(doc *node) []map[string]any {
	items := []map[string]any{}
	for _, articleNode := range doc.find("/PubmedArticleSet/PubmedArticle") {
		citation := articleNode.findOne("MedlineCitation")
		if citation == nil {
			continue
		}
		article := citation.findOne("Article")
		if article == nil {
			continue
		}
		itemType := "journalArticle"
		if len(article.find(`PublicationTypeList/PublicationType[@UI="`+preprintSubjectTag+`"]`)) > 0 {
			itemType = "preprint"
		}
		item := newItem(itemType)

		title := text(article, "ArticleTitle")
		if title == "" {
			title = text(article, "VernacularTitle")
		}
		if title != "" {
			title = strings.TrimSuffix(title, ".")
			item["title"] = title
		}

		if fullPageRange := text(article, "Pagination/MedlinePgn"); fullPageRange != "" {
			item["pages"] = expandPageRange(fullPageRange)
		}
		if itemType == "journalArticle" {
			if _, ok := item["pages"]; !ok {
				setString(item, "pages", text(article, `ELocationID[@EIdType="pii"]`))
			}
		} else {
			setString(item, "archiveID", text(article, `ELocationID[@EIdType="pii"]`))
		}

		if journal := article.findOne("Journal"); journal != nil {
			setString(item, "ISSN", text(journal, "ISSN"))
			if abbreviation := text(journal, "ISOAbbreviation"); abbreviation != "" {
				item["journalAbbreviation"] = abbreviation
			} else if abbreviation := text(doc, "//MedlineTA"); abbreviation != "" {
				item["journalAbbreviation"] = abbreviation
			}
			if journalTitle := text(journal, "Title"); journalTitle != "" {
				journalTitle = trimInternal(journalTitle)
				if m := placeSuffixRe.FindStringSubmatch(journalTitle); m != nil {
					item["place"] = m[1]
					journalTitle = placeSuffixRe.ReplaceAllString(journalTitle, "")
				}
				if !(acronymRe.MatchString(journalTitle) &&
					(strings.ToUpper(journalTitle) != journalTitle || !whitespaceRe.MatchString(journalTitle))) {
					journalTitle = capitalizeTitle(journalTitle, true)
				}
				item["publicationTitle"] = journalTitle
			} else if abbreviation, _ := item["journalAbbreviation"].(string); abbreviation != "" {
				item["publicationTitle"] = abbreviation
			}
			if publicationTitle, _ := item["publicationTitle"].(string); publicationTitle != "" {
				item["publicationTitle"] = capitalizeTitle(publicationTitle, false)
			}
			if itemType == "preprint" {
				if publicationTitle, _ := item["publicationTitle"].(string); publicationTitle != "" {
					item["repository"] = publicationTitle
				}
				delete(item, "publicationTitle")
				delete(item, "journalAbbreviation")
			}

			if journalIssue := journal.findOne("JournalIssue"); journalIssue != nil {
				setString(item, "volume", text(journalIssue, "Volume"))
				setString(item, "issue", text(journalIssue, "Issue"))
				if pubDate := journalIssue.findOne("PubDate"); pubDate != nil {
					day := text(pubDate, "Day")
					month := text(pubDate, "Month")
					year := text(pubDate, "Year")
					switch {
					case day != "":
						if month != "" && numericRe.MatchString(month) {
							item["date"] = strToISO(year + "-" + month + "-" + day)
						} else {
							item["date"] = strToISO(month + " " + day + ", " + year)
						}
					case month != "":
						item["date"] = strToISO(month + "/" + year)
					case year != "":
						item["date"] = year
					default:
						item["date"] = text(pubDate, "MedlineDate")
					}
					if v, _ := item["date"].(string); v == "" {
						delete(item, "date")
					}
				}
			}
		}

		processAuthors(item, article.find("AuthorList"))
		setString(item, "language", text(article, "Language"))

		for _, keyword := range citation.find("MeshHeadingList/MeshHeading") {
			pushTag(item, text(keyword, "DescriptorName"))
		}
		for _, keyword := range citation.find("KeywordList/Keyword") {
			pushTag(item, keyword.textContent())
		}

		if abstractNote := abstractNoteOf(article); abstractNote != "" {
			item["abstractNote"] = abstractNote
		}

		setString(item, "DOI", text(articleNode, `PubmedData/ArticleIdList/ArticleId[@IdType="doi"]`))
		if pmid := text(citation, "PMID"); pmid != "" {
			item["PMID"] = pmid
		}
		setString(item, "PMCID", text(articleNode, `PubmedData/ArticleIdList/ArticleId[@IdType="pmc"]`))

		items = append(items, item)
	}
	return items
}

func importBooks(doc *node) []map[string]any {
	items := []map[string]any{}
	for _, bookNode := range doc.find("/PubmedArticleSet/PubmedBookArticle") {
		citation := bookNode.findOne("BookDocument")
		if citation == nil {
			continue
		}
		sectionTitle := text(citation, "ArticleTitle")
		isBookSection := sectionTitle != ""
		itemType := "book"
		if isBookSection {
			itemType = "bookSection"
		}
		item := newItem(itemType)
		if isBookSection {
			item["title"] = sectionTitle
		}

		book := citation.findOne("Book")
		if title := text(book, "BookTitle"); title != "" {
			title = strings.TrimSuffix(title, ".")
			if isBookSection {
				item["publicationTitle"] = title
			} else {
				item["title"] = title
			}
		}

		setString(item, "date", text(book, "PubDate/Year"))
		setString(item, "edition", text(book, "Edition"))
		setString(item, "series", text(book, "CollectionTitle"))
		setString(item, "volume", text(book, "Volume"))
		setString(item, "place", text(book, "Publisher/PublisherLocation"))
		setString(item, "publisher", text(book, "Publisher/PublisherName"))

		if isBookSection {
			processAuthors(item, citation.find("AuthorList"))
		}
		processAuthors(item, book.find("AuthorList"))

		setString(item, "language", text(citation, "Language"))
		setString(item, "abstractNote", text(citation, "Abstract/AbstractText"))
		setString(item, "rights", text(citation, "Abstract/CopyrightInformation"))
		setString(item, "ISBN", text(book, "Isbn"))

		pmid := text(citation, "PMID")
		if pmid != "" {
			item["extra"] = "PMID: " + pmid
		}

		if callNumber := text(citation, `ArticleIdList/ArticleId[@IdType="bookaccession"]`); callNumber != "" {
			item["callNumber"] = callNumber
			bookshelfURL := "http://www.ncbi.nlm.nih.gov/books/" + callNumber + "/"
			attachments, _ := item["attachments"].([]any)
			if pmid != "" {
				item["url"] = bookshelfURL
				if itemType == "bookSection" {
					attachments = append(attachments, map[string]any{
						"title":    "Printable HTML",
						"url":      bookshelfURL + "?report=printable",
						"mimeType": "text/html",
						"snapshot": true,
					})
				}
			} else {
				attachments = append(attachments, map[string]any{
					"title":    "NCBI Bookshelf entry",
					"url":      bookshelfURL,
					"mimeType": "text/html",
					"snapshot": false,
				})
			}
			item["attachments"] = attachments
		}

		items = append(items, item)
	}
	return items
}

func Parse(text string) ([]map[string]any, error) {
	doc, err := parseXML(text)
	if err != nil {
		return nil, err
	}
	items := importArticles(doc)
	items = append(items, importBooks(doc)...)
	return items, nil
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	its, atts := native.APIJSONAllWithAttachments(items)
	return &native.ImportOutput{Items: its, Attachments: atts}, nil
}
