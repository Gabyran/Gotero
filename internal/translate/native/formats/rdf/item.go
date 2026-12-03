package rdf

import (
	"strings"

	"gotero/internal/translate/native/formats/rdfcore"
)

func (p *importer) handleCreators(newItem map[string]any, creators []rdfcore.Term, creatorType string) {
	if len(creators) == 0 {
		return
	}
	if creators[0].Kind() != rdfcore.KindLiteral {
		if elems := p.store.ContainerElements(creators[0]); len(elems) > 0 {
			creators = elems
		}
	}
	for _, creator := range creators {
		if info := p.extractCreatorInfo(creator, creatorType); info != nil {
			newItem["creators"] = append(newItem["creators"].([]any), info)
		}
	}
}

func (p *importer) extractCreatorInfo(obj rdfcore.Term, creatorType string) any {
	if obj.Kind() == rdfcore.KindLiteral {
		value := obj.Text()
		a := cleanAuthor(value, creatorType, strings.Contains(value, ","))
		return map[string]any{
			"firstName":   a.firstName,
			"lastName":    a.lastName,
			"creatorType": a.creatorType,
		}
	}
	last := p.firstString([]rdfcore.Term{obj}, []string{
		nsFoaf + "familyName", nsFoaf + "lastName", nsFoaf + "surname",
		nsFoaf + "family_name", nsSchema + "familyName",
	})
	first := p.firstString([]rdfcore.Term{obj}, []string{
		nsFoaf + "givenName", nsFoaf + "firstName", nsFoaf + "givenname", nsSchema + "givenName",
	})
	if last != "" || first != "" {
		c := map[string]any{"creatorType": creatorType, "lastName": last, "firstName": first}
		if first == "" {
			c["fieldMode"] = 1
		}
		return c
	}
	if name := p.firstString([]rdfcore.Term{obj}, []string{nsSchema + "name"}); name != "" {
		a := cleanAuthor(name, creatorType, strings.Contains(name, ","))
		return map[string]any{
			"firstName":   a.firstName,
			"lastName":    a.lastName,
			"creatorType": a.creatorType,
		}
	}
	return nil
}

func (p *importer) processTags(node rdfcore.Term, newItem map[string]any) {
	newItem["tags"] = []any{}
	subjects := p.first([]rdfcore.Term{node}, []string{nsDC + "subject", nsDC10 + "subject", nsDCTerm + "subject"})
	for _, subject := range subjects {
		if subject.Kind() == rdfcore.KindLiteral {
			newItem["tags"] = append(newItem["tags"].([]any), subject.Text())
			continue
		}
		if p.nodeType(subject) == nsZ+"AutomaticTag" {
			if value := p.firstString([]rdfcore.Term{subject}, []string{nsRDF + "value"}); value != "" {
				newItem["tags"] = append(newItem["tags"].([]any), map[string]any{"tag": value, "type": 1})
			}
		}
	}
}

func (p *importer) itemTags(node rdfcore.Term, newItem map[string]any) {
	newItem["tags"] = []any{}
	subjects := p.first([]rdfcore.Term{node}, []string{
		nsDC + "subject", nsDC10 + "subject", nsDCTerm + "subject",
		nsArticle + "tag", nsPrism20 + "keyword", nsPrism21 + "keyword",
		nsPrism20 + "object", nsPrism21 + "object",
		nsPrism20 + "organization", nsPrism21 + "organization",
		nsPrism20 + "person", nsPrism21 + "person",
		nsSchema + "keywords", nsSchema + "about",
	})
	for _, subject := range subjects {
		if subject.Kind() == rdfcore.KindLiteral {
			newItem["tags"] = append(newItem["tags"].([]any), subject.Text())
			continue
		}
		typ := p.nodeType(subject)
		for _, callNumberType := range callNumberTypes {
			if typ == callNumberType {
				if value := p.firstString([]rdfcore.Term{subject}, []string{nsRDF + "value"}); value != "" {
					newItem["callNumber"] = value
				}
			}
		}
		if typ == nsZ+"AutomaticTag" {
			if value := p.firstString([]rdfcore.Term{subject}, []string{nsRDF + "value"}); value != "" {
				newItem["tags"] = append(newItem["tags"].([]any), map[string]any{"tag": value, "type": 1})
			}
		}
	}
}

func (p *importer) importItem(newItem map[string]any, node rdfcore.Term) bool {
	ret := p.detectType(newItem, node)
	itemType := ret.itemType
	zoteroType := p.firstString([]rdfcore.Term{node}, []string{nsZ + "itemType", nsZ + "type"})
	isZoteroRDF := zoteroType != ""
	unknownItemType := ""
	if zoteroType != "" && !isNumericPrefix(zoteroType) && !itemTypeExists(zoteroType) {
		unknownItemType = zoteroType
	}
	newItem["itemType"] = itemType
	container := ret.container
	containerPeriodical := ret.containerPeriodical
	containerPublicationVolume := ret.containerPublicationVolume
	isPartOf := ret.isPartOf

	title := p.firstString([]rdfcore.Term{node}, []string{
		nsDC + "title", nsDC10 + "title", nsDCTerm + "title", nsEprints + "title",
		nsVcard2 + "fn", nsOG + "title", nsSchema + "headline",
	})
	if title != "" {
		newItem["title"] = title
	}

	if itemType == "" {
		if unknownItemType != "" {
			newItem["itemType"] = "document"
		} else if title == "" {
			return false
		} else {
			newItem["itemType"] = "journalArticle"
		}
	} else if title == "" {
		if name := p.firstString([]rdfcore.Term{node}, []string{nsSchema + "name"}); name != "" {
			newItem["title"] = name
		}
	}
	itemType, _ = newItem["itemType"].(string)

	for _, creatorType := range creatorsForType(itemType) {
		var props []string
		switch creatorType {
		case "author":
			props = []string{
				nsBib + "authors", nsSchema + "author", nsSchema + "creator",
				nsDC + "creator", nsDC + "creator.PersonalName", nsDC10 + "creator",
				nsDCTerm + "creator", nsEprints + "creators_name",
				nsDC + "contributor", nsDC10 + "contributor", nsDCTerm + "contributor",
			}
		case "editor", "contributor":
			props = []string{
				nsBib + creatorType + "s", nsEprints + creatorType + "s_name", nsSchema + creatorType,
			}
		case "presenter":
			props = []string{nsZ + creatorType + "s", nsEprints + "creators_name"}
		case "castMember":
			props = []string{nsVideo + "actor"}
		case "scriptwriter":
			props = []string{nsVideo + "writer"}
		case "producer":
			props = []string{nsSchema + "producer"}
		case "programmer":
			props = []string{nsZ + "programmers", nsSchema + "author", nsCodemeta + "maintainer"}
		default:
			props = []string{nsZ + creatorType + "s"}
		}
		if creators := p.first([]rdfcore.Term{node}, props); len(creators) > 0 {
			p.handleCreators(newItem, creators, creatorType)
		}
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsPrism + "publicationName", nsPrism20 + "publicationName", nsPrism21 + "publicationName",
		nsEprints + "publication", nsEprints + "book_title",
		nsDC + "source", nsDC10 + "source", nsDCTerm + "source",
	}); value != "" {
		newItem["publicationTitle"] = value
	}
	if container != nil {
		if value := p.firstString([]rdfcore.Term{container}, []string{
			nsDC + "title", nsDC10 + "title", nsDCTerm + "title", nsSchema + "name",
		}); value != "" {
			newItem["publicationTitle"] = value
			newItem["reporter"] = value
		}
	}
	if containerPeriodical != nil {
		if value := p.firstString([]rdfcore.Term{containerPeriodical, containerPublicationVolume}, []string{nsSchema + "name"}); value != "" {
			newItem["publicationTitle"] = value
		}
	}
	siteName := p.firstString([]rdfcore.Term{node}, []string{nsOG + "site_name"})
	if siteName != "" && newItem["publicationTitle"] == nil {
		switch itemType {
		case "blogPost", "webpage", "newspaperArticle":
			newItem["publicationTitle"] = siteName
		}
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsPrism + "copyright", nsPrism20 + "copyright", nsPrism21 + "copyright",
		nsDC + "rights", nsDC10 + "rights", nsDCTerm + "rights", nsSchema + "license",
	}); value != "" {
		newItem["rights"] = value
	}

	if section := p.getNodeByType(isPartOf, nsBib+"Part"); section != nil {
		if value := p.firstString([]rdfcore.Term{section}, []string{nsDC + "title", nsDC10 + "title", nsDCTerm + "title"}); value != "" {
			newItem["section"] = value
		}
	} else if value := p.firstString([]rdfcore.Term{node}, []string{nsArticle + "section", nsSchema + "genre"}); value != "" {
		newItem["section"] = value
	}

	if series := p.getNodeByType(isPartOf, nsBib+"Series"); series != nil {
		if value := p.firstString([]rdfcore.Term{series}, []string{nsDC + "title", nsDC10 + "title", nsDCTerm + "title"}); value != "" {
			newItem["series"] = value
		}
		if value := p.firstString([]rdfcore.Term{series}, []string{nsDCTerm + "alternative"}); value != "" {
			newItem["seriesTitle"] = value
		}
		if value := p.firstString([]rdfcore.Term{series}, []string{nsDC + "description", nsDC10 + "description", nsDCTerm + "description"}); value != "" {
			newItem["seriesText"] = value
		}
		if value := p.firstString([]rdfcore.Term{series}, []string{nsDC + "identifier", nsDC10 + "identifier", nsDCTerm + "description"}); value != "" {
			newItem["seriesNumber"] = value
		}
	}

	if value := p.firstString([]rdfcore.Term{container, node, containerPublicationVolume, containerPeriodical}, []string{
		nsPrism + "volume", nsPrism20 + "volume", nsPrism21 + "volume", nsEprints + "volume",
		nsBibo + "volume", nsDC + "source.Volume", nsDCTerm + "citation.volume", nsSchema + "volumeNumber",
	}); value != "" {
		newItem["volume"] = value
	}

	issueNodes := []rdfcore.Term{node}
	if container != nil {
		issueNodes = append([]rdfcore.Term{container}, issueNodes...)
	}
	if value := p.firstString(issueNodes, []string{
		nsPrism + "number", nsPrism20 + "number", nsPrism21 + "number", nsEprints + "number",
		nsBibo + "issue", nsDC + "source.Issue", nsDCTerm + "citation.issue", nsSchema + "issueNumber",
	}); value != "" {
		newItem["issue"] = value
	}
	if !fieldValidForType("issue", itemType) {
		if issue, ok := newItem["issue"]; ok {
			newItem["number"] = issue
			delete(newItem, "issue")
		}
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsPrism + "edition", nsPrism20 + "edition", nsPrism21 + "edition", nsBibo + "edition",
		nsSchema + "bookEdition", nsSchema + "version",
	}); value != "" {
		newItem["edition"] = value
		newItem["versionNumber"] = value
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsBib + "pages", nsEprints + "pagerange", nsPrism20 + "pageRange", nsPrism21 + "pageRange",
		nsBibo + "pages", nsDC + "identifier.pageNumber", nsSchema + "pagination",
	}); value != "" {
		newItem["pages"] = value
	}
	if _, ok := newItem["pages"]; !ok {
		start := p.firstString([]rdfcore.Term{node}, []string{
			nsPrism + "startingPage", nsPrism20 + "startingPage", nsPrism21 + "startingPage",
			nsBibo + "pageStart", nsDCTerm + "relation.spage", nsSchema + "pageStart",
		})
		end := p.firstString([]rdfcore.Term{node}, []string{
			nsPrism + "endingPage", nsPrism20 + "endingPage", nsPrism21 + "endingPage",
			nsBibo + "pageEnd", nsDCTerm + "relation.epage", nsSchema + "pageEnd",
		})
		var pages []string
		if start != "" {
			pages = append(pages, start)
		}
		if end != "" {
			pages = append(pages, end)
		}
		if len(pages) > 0 {
			newItem["pages"] = strings.Join(pages, "-")
		}
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{nsBibo + "numPages", nsEprints + "pages", nsSchema + "numberOfPages"}); value != "" {
		newItem["numPages"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsBibo + "numVolumes"}); value != "" {
		newItem["numberOfVolumes"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsBibo + "shortTitle"}); value != "" {
		newItem["shortTitle"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDCTerm + "medium"}); value != "" {
		newItem["artworkMedium"] = value
		newItem["interviewMedium"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsSchema + "programmingLanguage"}); value != "" {
		newItem["programmingLanguage"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsSchema + "operatingSystem"}); value != "" {
		newItem["system"] = value
	}

	publisher := p.first([]rdfcore.Term{node, containerPeriodical, containerPublicationVolume}, []string{
		nsDC + "publisher", nsDC10 + "publisher", nsDCTerm + "publisher", nsVcard2 + "org",
		nsEprints + "institution", nsSchema + "publisher", nsSchema + "publishedBy",
	})
	if len(publisher) > 0 {
		if publisher[0].Kind() == rdfcore.KindLiteral {
			newItem["publisher"] = publisher[0].Text()
		} else {
			switch p.nodeType(publisher[0]) {
			case nsFoaf + "Organization", nsFoaf + "Agent":
				if value := p.firstString([]rdfcore.Term{publisher[0]}, []string{nsFoaf + "name"}); value != "" {
					newItem["publisher"] = value
				}
				if place := p.first([]rdfcore.Term{publisher[0]}, []string{nsVcard + "adr"}); len(place) > 0 {
					if value := p.firstString([]rdfcore.Term{place[0]}, []string{nsVcard + "locality"}); value != "" {
						newItem["place"] = value
					}
				}
			case nsVcard2 + "Organization":
				if value := p.firstString([]rdfcore.Term{publisher[0]}, []string{nsVcard2 + "organization-name"}); value != "" {
					newItem["publisher"] = value
				}
			default:
				if value := p.firstString([]rdfcore.Term{publisher[0]}, []string{nsSchema + "name"}); value != "" {
					newItem["publisher"] = value
				}
				if value := p.firstString([]rdfcore.Term{publisher[0]}, []string{nsSchema + "location"}); value != "" {
					newItem["place"] = value
				}
			}
		}
	}
	if _, ok := newItem["place"]; !ok {
		if value := p.firstString([]rdfcore.Term{node}, []string{nsEprints + "place_of_pub", nsEprints + "event_location"}); value != "" {
			newItem["place"] = value
		}
	}
	if publisher, ok := newItem["publisher"]; ok {
		newItem["distributor"] = publisher
		newItem["label"] = publisher
		newItem["company"] = publisher
		newItem["institution"] = publisher
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsEprints + "date", nsPrism + "publicationDate", nsPrism20 + "publicationDate",
		nsPrism21 + "publicationDate", nsOG + "published_time", nsArticle + "published_time",
		nsBook + "release_date", nsMusic + "release_date", nsVideo + "release_date",
		nsDC + "date.issued", nsDCTerm + "date.issued", nsDCTerm + "issued", nsDC + "date",
		nsDC10 + "date", nsDCTerm + "date", nsDCTerm + "dateSubmitted", nsEprints + "datestamp",
		nsSchema + "datePublished",
	}); value != "" {
		newItem["date"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDCTerm + "dateSubmitted"}); value != "" {
		newItem["accessDate"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDCTerm + "modified", nsSchema + "dateModified"}); value != "" {
		newItem["lastModified"] = value
	}

	identifiers := p.first([]rdfcore.Term{node}, []string{nsDC + "identifier", nsDC10 + "identifier", nsDCTerm + "identifier"})
	if container != nil {
		if more := p.first([]rdfcore.Term{container}, []string{nsDC + "identifier", nsDC10 + "identifier", nsDCTerm + "identifier"}); len(more) > 0 {
			if identifiers == nil {
				identifiers = more
			} else {
				identifiers = append(identifiers, more...)
			}
		}
	}
	for _, identifier := range identifiers {
		if identifier.Kind() == rdfcore.KindLiteral {
			value := identifier.Text()
			beforeSpace := ""
			if idx := strings.Index(value, " "); idx >= 0 {
				beforeSpace = strings.ToUpper(value[:idx])
			} else {
				beforeSpace = strings.ToUpper(value[:0])
			}
			switch {
			case beforeSpace == "ISBN":
				newItem["ISBN"] = strings.ToUpper(substringFrom(value, 5))
			case beforeSpace == "ISSN":
				newItem["ISSN"] = strings.ToUpper(substringFrom(value, 5))
			case beforeSpace == "DOI":
				newItem["DOI"] = substringFrom(value, 4)
			default:
				if isbn := cleanISBN(value); isbn != "" {
					newItem["ISBN"] = isbn
				} else if issn := cleanISSN(value); issn != "" {
					newItem["ISSN"] = issn
				} else if doi := cleanDOI(value); doi != "" {
					newItem["DOI"] = doi
				}
			}
			continue
		}
		if p.nodeType(identifier) == nsDCTerm+"URI" {
			if value := p.firstString([]rdfcore.Term{identifier}, []string{nsRDF + "value"}); value != "" {
				newItem["url"] = value
			}
		}
	}

	if value := p.firstString([]rdfcore.Term{container, node, containerPeriodical, containerPublicationVolume}, []string{
		nsPrism + "issn", nsPrism20 + "issn", nsPrism21 + "issn", nsEprints + "issn", nsBibo + "issn",
		nsDC + "source.ISSN", nsPrism + "eIssn", nsPrism20 + "eIssn", nsPrism21 + "eIssn",
		nsBibo + "eissn", nsSchema + "issn",
	}); value != "" {
		newItem["ISSN"] = value
	}
	isbnNode := node
	if container != nil {
		isbnNode = container
	}
	if value := p.firstString([]rdfcore.Term{isbnNode}, []string{
		nsPrism21 + "isbn", nsBibo + "isbn", nsBibo + "isbn13", nsBibo + "isbn10", nsBook + "isbn", nsSchema + "isbn",
	}); value != "" {
		newItem["ISBN"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsEprints + "isbn"}); value != "" {
		newItem["ISBN"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "identifier.DOI", nsPrism20 + "doi", nsPrism21 + "doi", nsBibo + "doi"}); value != "" {
		newItem["DOI"] = value
	}

	if _, ok := newItem["url"]; !ok {
		url := p.first([]rdfcore.Term{node}, []string{
			nsEprints + "official_url", nsVcard2 + "url", nsOG + "url", nsPrism20 + "url",
			nsPrism21 + "url", nsBibo + "uri", nsSchema + "url", nsSchema + "sameAs",
		})
		if len(url) > 0 {
			newItem["url"] = rdfcore.ResourceURI(p.store, url[0])
		}
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "coverage", nsDC10 + "coverage", nsDCTerm + "coverage"}); value != "" {
		newItem["archiveLocation"] = value
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{
		nsEprints + "abstract", nsPrism + "teaser", nsPrism20 + "teaser", nsPrism21 + "teaser",
		nsOG + "description", nsBibo + "abstract", nsDCTerm + "abstract", nsDC + "description.abstract",
		nsDCTerm + "description.abstract", nsDC10 + "description", nsSchema + "description",
	}); value != "" {
		newItem["abstractNote"] = value
	}

	dcType := p.firstString([]rdfcore.Term{node}, []string{nsDC + "type", nsDC10 + "type", nsDCTerm + "type"})
	if datasetType != "dataset" && dcType != "" {
		lower := strings.ToLower(dcType)
		if lower == "dataset" || lower == "datacatalog" {
			if extra, ok := newItem["extra"].(string); ok && extra != "" {
				newItem["extra"] = extra + "\nType: dataset"
			} else {
				newItem["extra"] = "Type: dataset"
			}
		}
	}

	for _, property := range []string{
		"reportType", "letterType", "manuscriptType", "mapType", "thesisType",
		"websiteType", "presentationType", "postType", "audioFileType",
	} {
		if dcType != "" {
			newItem[property] = dcType
		}
	}
	if itemType == "thesis" {
		if thesisType := p.firstString([]rdfcore.Term{node}, []string{nsEprints + "thesis_type"}); thesisType != "" {
			newItem["thesisType"] = thesisType
		}
	}
	if itemType == "presentation" {
		if eventType := p.firstString([]rdfcore.Term{node}, []string{nsEprints + "event_type"}); eventType != "" {
			newItem["presentationType"] = eventType
		}
	}

	conference := p.first([]rdfcore.Term{node}, []string{nsBib + "presentedAt"})
	if len(conference) > 0 {
		if conference[0].Kind() == rdfcore.KindLiteral {
			newItem["conferenceName"] = conference[0].Text()
		} else if value := p.firstString([]rdfcore.Term{conference[0]}, []string{nsDC + "title", nsDC10 + "title", nsDCTerm + "title"}); value != "" {
			newItem["conferenceName"] = value
		}
	}
	if newItem["conferenceName"] == nil {
		if value := p.firstString([]rdfcore.Term{node}, []string{nsEprints + "event_title"}); value != "" {
			newItem["conferenceName"] = value
		}
	}
	if value, ok := newItem["conferenceName"]; ok {
		newItem["meetingName"] = value
	}

	abbrevNode := node
	if container != nil {
		abbrevNode = container
	}
	if value := p.firstString([]rdfcore.Term{abbrevNode}, []string{nsDCTerm + "alternative"}); value != "" {
		newItem["journalAbbreviation"] = value
	}

	if value := p.firstString([]rdfcore.Term{node}, []string{nsVideo + "duration", nsSchema + "duration"}); value != "" {
		newItem["runningTime"] = value
	}

	if adr := p.first([]rdfcore.Term{node}, []string{nsVcard2 + "adr"}); len(adr) > 0 {
		if value := p.firstString([]rdfcore.Term{adr[0]}, []string{nsVcard2 + "label"}); value != "" {
			newItem["address"] = value
		}
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsVcard2 + "tel"}); value != "" {
		newItem["telephone"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsVcard2 + "email"}); value != "" {
		newItem["email"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDCTerm + "dateAccepted"}); value != "" {
		newItem["accepted"] = value
	}
	if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "language", nsDC10 + "language", nsDCTerm + "language", nsSchema + "inLanguage"}); value != "" {
		newItem["language"] = value
	}

	newItem["itemID"] = rdfcore.ResourceURI(p.store, node)
	if relations := p.first([]rdfcore.Term{node}, []string{nsDC + "relation", nsDC10 + "relation", nsDCTerm + "relation"}); len(relations) > 0 {
		var seeAlso []any
		for _, relation := range relations {
			seeAlso = append(seeAlso, rdfcore.ResourceURI(p.store, relation))
		}
		newItem["seeAlso"] = seeAlso
	} else {
		newItem["seeAlso"] = []any{}
	}

	if itemType == "attachment" {
		if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "description", nsDC10 + "description", nsDCTerm + "description"}); value != "" {
			newItem["note"] = value
		}
	} else if isZoteroRDF {
		if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "description"}); value != "" {
			newItem["extra"] = value
		}
		if unknownItemType != "" {
			if extra, ok := newItem["extra"].(string); ok && extra != "" {
				newItem["extra"] = extra + "\nType: " + unknownItemType
			} else {
				newItem["extra"] = "Type: " + unknownItemType
			}
		}
	} else if newItem["abstractNote"] == nil {
		if value := p.firstString([]rdfcore.Term{node}, []string{nsDC + "description", nsDCTerm + "description"}); value != "" {
			newItem["abstractNote"] = value
		}
	}

	if referencedBy := p.store.Targets(node, nsDCTerm+"isReferencedBy"); len(referencedBy) > 0 {
		for _, referent := range referencedBy {
			if p.nodeType(referent) != nsBib+"Memo" {
				continue
			}
			note := map[string]any{}
			value := p.firstString([]rdfcore.Term{referent}, []string{
				nsRDF + "value", nsDC + "description", nsDC10 + "description", nsDCTerm + "description",
			})
			if value == "" {
				continue
			}
			note["note"] = value
			note["itemID"] = rdfcore.ResourceURI(p.store, referent)
			p.processTags(referent, note)
			newItem["notes"] = append(newItem["notes"].([]any), note)
		}
	}

	if itemType == "note" {
		note := p.firstString([]rdfcore.Term{node}, []string{
			nsRDF + "value", nsDC + "description", nsDC10 + "description", nsDCTerm + "description",
		})
		if note == "" {
			note = " "
		}
		newItem["note"] = note
	}

	p.itemTags(node, newItem)

	for _, relation := range p.store.Targets(node, nsLink+"link") {
		if p.nodeType(relation) == nsZ+"Attachment" {
			attachment := map[string]any{
				"creators": []any{},
				"tags":     []any{},
				"notes":    []any{},
			}
			newItem["attachments"] = append(asAnyList(newItem["attachments"]), attachment)
			p.importItem(attachment, relation)
		}
	}

	if pdfURL := p.first([]rdfcore.Term{node}, []string{nsEprints + "document_url"}); len(pdfURL) > 0 {
		newItem["attachments"] = append(asAnyList(newItem["attachments"]), map[string]any{
			"title":    "Full Text PDF",
			"mimeType": "application/pdf",
			"path":     pdfURL[0].Text(),
		})
	}

	for _, arc := range p.store.ArcsOut(node) {
		if !strings.HasPrefix(arc, nsZ) {
			continue
		}
		property := strings.TrimPrefix(arc, nsZ)
		switch property {
		case "path", "itemType", "creators":
			continue
		}
		if targets := p.store.Targets(node, arc); len(targets) > 0 {
			newItem[property] = targets[0].Text()
		}
	}

	return true
}

func asAnyList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return []any{}
}

func substringFrom(s string, n int) string {
	if len(s) <= n {
		return ""
	}
	return s[n:]
}
