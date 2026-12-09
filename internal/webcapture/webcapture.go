package webcapture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"gotero/internal/connector"
	"gotero/internal/translate"
)

type IdentifierLookup interface {
	Lookup(ctx context.Context, identifier string) ([]connector.ItemData, error)
}

type LookupFunc func(ctx context.Context, identifier string) ([]connector.ItemData, error)

func (f LookupFunc) Lookup(ctx context.Context, identifier string) ([]connector.ItemData, error) {
	return f(ctx, identifier)
}

type TranslateLookup struct {
	Service *translate.Service
}

func (l TranslateLookup) Lookup(ctx context.Context, identifier string) ([]connector.ItemData, error) {
	if l.Service == nil {
		return nil, errors.New("webcapture: nil translate service")
	}
	res, err := l.Service.Lookup(ctx, identifier)
	if err != nil {
		return nil, err
	}
	out := make([]connector.ItemData, 0, len(res.Items))
	for _, it := range res.Items {
		itemData, err := translateItemToConnector(it)
		if err != nil {
			continue
		}
		if itemData.ItemType == connector.ItemTypeNote || itemData.ItemType == connector.ItemTypeAttachment {
			continue
		}
		out = append(out, itemData)
	}
	return out, nil
}

func translateItemToConnector(item translate.Item) (connector.ItemData, error) {
	normalized := make(map[string]any, len(item))
	for k, v := range item {
		if k == "key" || k == "version" {
			continue
		}
		if k == "tags" {
			if rawTags, ok := v.([]any); ok {
				tags := make([]connector.Tag, 0, len(rawTags))
				for _, rt := range rawTags {
					switch tv := rt.(type) {
					case string:
						if s := strings.TrimSpace(tv); s != "" {
							tags = append(tags, connector.Tag{Tag: s, Type: 1})
						}
					case map[string]any:
						if s, _ := tv["tag"].(string); strings.TrimSpace(s) != "" {
							typ, _ := tv["type"].(float64)
							tags = append(tags, connector.Tag{Tag: strings.TrimSpace(s), Type: int(typ)})
						}
					}
				}
				normalized[k] = tags
				continue
			}
		}
		normalized[k] = v
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return connector.ItemData{}, err
	}
	var data connector.ItemData
	if err := json.Unmarshal(raw, &data); err != nil {
		return connector.ItemData{}, err
	}
	return data, nil
}

type Capturer struct {
	Lookup IdentifierLookup
	Now    func() time.Time
	Rules  *RuleStore
}

func New(lookup IdentifierLookup) *Capturer {
	return &Capturer{
		Lookup: lookup,
		Now:    time.Now,
	}
}

func (c *Capturer) Capture(ctx context.Context, pageURL, htmlContent string) (connector.ItemData, error) {
	data, ids, titleFromFallback, err := extractWithSource(pageURL, htmlContent, c.now())
	if err != nil {
		return connector.ItemData{}, err
	}

	var ruleItemType string
	if c != nil && c.Rules != nil {
		if match, ok := c.Rules.Extract(pageURL, htmlContent); ok {
			applyRuleMatch(&data, &ids, match, &titleFromFallback)
			ruleItemType = match.ItemType
		}
	}

	if c != nil && c.Lookup != nil && !ids.Empty() {
		candidates := lookupCandidates(ids)
		for _, id := range candidates {
			found, err := c.Lookup.Lookup(ctx, id)
			if err != nil || len(found) == 0 {
				continue
			}
			mergeLookup(&data, found[0], titleFromFallback)
			break
		}
	}

	if ruleItemType != "" {
		data.ItemType = ruleItemType
	}
	if data.ItemType == "" {
		data.ItemType = "webpage"
	}
	if data.Title == "" {
		data.Title = pageURL
	}
	if data.URL == "" {
		data.URL = pageURL
	}
	return data, nil
}

func applyRuleMatch(dst *connector.ItemData, ids *Identifiers, match RuleMatch, titleFromFallback *bool) {
	if match.ItemType != "" {
		dst.ItemType = match.ItemType
	}
	if match.Title != "" {
		dst.Title = match.Title
		*titleFromFallback = false
	}
	if len(match.Creators) > 0 {
		dst.Creators = append([]connector.Creator(nil), match.Creators...)
	}
	if len(match.Tags) > 0 {
		names := make([]string, 0, len(match.Tags))
		for _, tg := range match.Tags {
			names = append(names, tg.Tag)
		}
		dst.Tags = appendTags(dst.Tags, names)
	}
	if match.URL != "" {
		dst.URL = match.URL
	}
	for k, v := range match.Fields {
		if v == "" {
			continue
		}
		dst.SetField(k, v)
		if ids != nil {
			switch k {
			case "DOI":
				if d := extractDOI(v); d != "" {
					ids.DOI = d
				} else if ids.DOI == "" {
					ids.DOI = v
				}
			case "ISBN":
				if isbn := extractISBN(v); isbn != "" {
					ids.ISBN = isbn
				}
			case "PMID":
				if pmid := extractPMID(v, true); pmid != "" {
					ids.PMID = pmid
				}
			}
		}
	}
}

func (c *Capturer) now() time.Time {
	if c != nil && c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func Extract(pageURL, htmlContent string) (connector.ItemData, Identifiers, error) {
	data, ids, _, err := extractWithSource(pageURL, htmlContent, time.Now())
	return data, ids, err
}

func lookupCandidates(ids Identifiers) []string {
	var out []string
	if ids.DOI != "" {
		out = append(out, ids.DOI)
	}
	if ids.ArXiv != "" {
		out = append(out, "arXiv:"+ids.ArXiv)
	}
	if ids.PMID != "" {
		out = append(out, "PMID:"+ids.PMID)
	}
	if ids.ISBN != "" {
		out = append(out, ids.ISBN)
	}
	return out
}

func extractWithSource(pageURL, htmlContent string, now time.Time) (connector.ItemData, Identifiers, bool, error) {
	pm, err := parseHTMLMeta(pageURL, htmlContent)
	if err != nil {
		return connector.ItemData{}, Identifiers{}, false, err
	}
	ids := extractIdentifiers(pageURL, pm)

	data := connector.ItemData{
		AccessDate: now.UTC().Format("2006-01-02 15:04:05"),
	}

	applyJSONLD(&data, pm.JSONLD)
	applyHighwire(&data, pm)
	applyDublinCore(&data, pm)
	applyOpenGraph(&data, pm)

	titleFromFallback := false
	if data.Title == "" {
		if pm.HTMLTitle != "" {
			data.Title = pm.HTMLTitle
			titleFromFallback = true
		} else if pageURL != "" {
			data.Title = pageURL
			titleFromFallback = true
		}
	}

	if data.URL == "" {
		if pm.CanonicalURL != "" {
			data.URL = pm.CanonicalURL
		} else {
			data.URL = pageURL
		}
	}

	if data.Field("language") == "" && pm.Language != "" {
		data.SetField("language", pm.Language)
	}

	if data.ItemType == "" {
		data.ItemType = inferItemType(pm, ids, data)
	}

	applyIdentifiers(&data, ids)

	return data, ids, titleFromFallback, nil
}

func applyJSONLD(data *connector.ItemData, blocks []map[string]any) {
	for _, obj := range blocks {
		itemType := mapSchemaOrgType(obj["@type"])
		if data.ItemType == "" && itemType != "" && itemType != "webpage" {
			data.ItemType = itemType
		} else if data.ItemType == "" && itemType != "" {
			data.ItemType = itemType
		}

		if data.Title == "" {
			if t, ok := jsonLDString(obj["headline"]); ok {
				data.Title = t
			} else if t, ok := jsonLDString(obj["name"]); ok {
				data.Title = t
			}
		}
		if len(data.Creators) == 0 {
			data.Creators = parseJSONLDAuthors(obj["author"])
		}
		if data.Field("date") == "" {
			if d, ok := jsonLDString(obj["datePublished"]); ok {
				data.SetField("date", d)
			} else if d, ok := jsonLDString(obj["dateCreated"]); ok {
				data.SetField("date", d)
			}
		}
		if data.Field("abstractNote") == "" {
			if abs, ok := jsonLDString(obj["abstract"]); ok {
				data.SetField("abstractNote", abs)
			} else if desc, ok := jsonLDString(obj["description"]); ok {
				data.SetField("abstractNote", desc)
			}
		}
		if data.Field("publisher") == "" {
			if pub := extractJSONLDName(obj["publisher"]); pub != "" {
				data.SetField("publisher", pub)
			}
		}
		if data.Field("language") == "" {
			if lang, ok := jsonLDString(obj["inLanguage"]); ok {
				data.SetField("language", lang)
			}
		}
		if data.URL == "" {
			if u, ok := jsonLDString(obj["url"]); ok {
				data.URL = u
			}
		}
		if len(data.Tags) == 0 {
			data.Tags = appendTags(data.Tags, parseJSONLDKeywords(obj["keywords"]))
		}
		applyJSONLDContainer(data, obj["isPartOf"])
		if data.Field("pages") == "" {
			if p, ok := jsonLDString(obj["pagination"]); ok {
				data.SetField("pages", p)
			} else {
				start, _ := jsonLDString(obj["pageStart"])
				end, _ := jsonLDString(obj["pageEnd"])
				if start != "" && end != "" {
					data.SetField("pages", start+"-"+end)
				} else if start != "" {
					data.SetField("pages", start)
				}
			}
		}
		if data.Field("volume") == "" {
			if v, ok := jsonLDString(obj["volumeNumber"]); ok {
				data.SetField("volume", v)
			}
		}
		if data.Field("issue") == "" {
			if v, ok := jsonLDString(obj["issueNumber"]); ok {
				data.SetField("issue", v)
			}
		}
		if data.Field("ISBN") == "" {
			if isbn, ok := jsonLDString(obj["isbn"]); ok {
				if clean := extractISBN(isbn); clean != "" {
					data.SetField("ISBN", clean)
				}
			}
		}
		if data.Field("ISSN") == "" {
			if issn, ok := jsonLDString(obj["issn"]); ok {
				data.SetField("ISSN", issn)
			}
		}
	}
}

func applyJSONLDContainer(data *connector.ItemData, part any) {
	m, ok := part.(map[string]any)
	if !ok {
		return
	}
	types := schemaTypes(m["@type"])
	if isType(types, "PublicationIssue") {
		if data.Field("issue") == "" {
			if v, ok := jsonLDString(m["issueNumber"]); ok {
				data.SetField("issue", v)
			}
		}
		if parent, ok := m["isPartOf"]; ok {
			applyJSONLDContainer(data, parent)
		}
		return
	}
	if isType(types, "PublicationVolume") {
		if data.Field("volume") == "" {
			if v, ok := jsonLDString(m["volumeNumber"]); ok {
				data.SetField("volume", v)
			}
		}
		if parent, ok := m["isPartOf"]; ok {
			applyJSONLDContainer(data, parent)
		}
		return
	}
	if name, ok := jsonLDString(m["name"]); ok {
		if data.ItemType == "webpage" || data.ItemType == "blogPost" {
			if data.Field("websiteTitle") == "" {
				data.SetField("websiteTitle", name)
			}
		} else if data.Field("publicationTitle") == "" {
			data.SetField("publicationTitle", name)
		}
	}
	if data.Field("ISSN") == "" {
		if issn, ok := jsonLDString(m["issn"]); ok {
			data.SetField("ISSN", issn)
		}
	}
}

func mapSchemaOrgType(raw any) string {
	types := schemaTypes(raw)
	for _, t := range types {
		switch t {
		case "ScholarlyArticle", "MedicalScholarlyArticle":
			return "journalArticle"
		case "Book":
			return "book"
		case "Thesis":
			return "thesis"
		case "Report":
			return "report"
		case "NewsArticle":
			return "newspaperArticle"
		case "BlogPosting":
			return "blogPost"
		case "Article":
			return "journalArticle"
		case "WebPage":
			return "webpage"
		}
	}
	return ""
}

func schemaTypes(raw any) []string {
	var out []string
	switch x := raw.(type) {
	case string:
		out = append(out, trimSchemaPrefix(x))
	case []any:
		for _, elem := range x {
			if s, ok := elem.(string); ok {
				out = append(out, trimSchemaPrefix(s))
			}
		}
	}
	return out
}

func trimSchemaPrefix(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https://schema.org/")
	s = strings.TrimPrefix(s, "http://schema.org/")
	s = strings.TrimPrefix(s, "schema:")
	return s
}

func isType(types []string, target string) bool {
	for _, t := range types {
		if strings.EqualFold(t, target) {
			return true
		}
	}
	return false
}

func parseJSONLDAuthors(raw any) []connector.Creator {
	var list []any
	switch x := raw.(type) {
	case []any:
		list = x
	case map[string]any, string:
		list = []any{x}
	default:
		return nil
	}
	var out []connector.Creator
	for _, entry := range list {
		switch a := entry.(type) {
		case string:
			if c, ok := parseCreatorName(a, "author"); ok {
				out = append(out, c)
			}
		case map[string]any:
			types := schemaTypes(a["@type"])
			given, _ := jsonLDString(a["givenName"])
			family, _ := jsonLDString(a["familyName"])
			if family != "" || given != "" {
				out = append(out, connector.Creator{
					CreatorType: "author",
					FirstName:   given,
					LastName:    family,
				})
				continue
			}
			name, _ := jsonLDString(a["name"])
			if name == "" {
				continue
			}
			if isType(types, "Organization") {
				out = append(out, connector.Creator{CreatorType: "author", Name: name})
				continue
			}
			if c, ok := parseCreatorName(name, "author"); ok {
				out = append(out, c)
			}
		}
	}
	return out
}

func extractJSONLDName(raw any) string {
	switch x := raw.(type) {
	case string:
		return strings.TrimSpace(x)
	case map[string]any:
		s, _ := jsonLDString(x["name"])
		return s
	case []any:
		for _, elem := range x {
			if s := extractJSONLDName(elem); s != "" {
				return s
			}
		}
	}
	return ""
}

func parseJSONLDKeywords(raw any) []string {
	switch x := raw.(type) {
	case string:
		return splitKeywords(x)
	case []any:
		var out []string
		for _, elem := range x {
			if s, ok := elem.(string); ok {
				out = append(out, splitKeywords(s)...)
			}
		}
		return out
	}
	return nil
}

func applyHighwire(data *connector.ItemData, pm *pageMeta) {
	if t := pm.first("citation_title"); t != "" && data.Title == "" {
		data.Title = t
	}
	if len(data.Creators) == 0 {
		for _, a := range pm.all("citation_author") {
			if c, ok := parseCreatorName(a, "author"); ok {
				data.Creators = append(data.Creators, c)
			}
		}
	}
	if data.Field("date") == "" {
		if d := pm.first("citation_publication_date", "citation_date", "citation_online_date", "citation_year"); d != "" {
			data.SetField("date", normalizeDate(d))
		}
	}
	if j := pm.first("citation_journal_title"); j != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "journalArticle"
		}
		if data.Field("publicationTitle") == "" {
			data.SetField("publicationTitle", j)
		}
	}
	if conf := pm.first("citation_conference_title"); conf != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "conferencePaper"
		}
		if data.Field("proceedingsTitle") == "" {
			data.SetField("proceedingsTitle", conf)
		}
	}
	if book := pm.first("citation_book_title"); book != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "bookSection"
		}
		if data.ItemType == "bookSection" {
			if data.Field("bookTitle") == "" {
				data.SetField("bookTitle", book)
			}
		} else if data.Field("publicationTitle") == "" {
			data.SetField("publicationTitle", book)
		}
	}
	for _, ed := range pm.all("citation_editor") {
		if c, ok := parseCreatorName(ed, "editor"); ok {
			data.Creators = append(data.Creators, c)
		}
	}
	if abbr := pm.first("citation_journal_abbrev"); abbr != "" && data.Field("journalAbbreviation") == "" {
		data.SetField("journalAbbreviation", abbr)
	}
	if v := pm.first("citation_volume"); v != "" && data.Field("volume") == "" {
		data.SetField("volume", v)
	}
	if iss := pm.first("citation_issue"); iss != "" && data.Field("issue") == "" {
		data.SetField("issue", iss)
	}
	if data.Field("pages") == "" {
		fp := pm.first("citation_firstpage")
		lp := pm.first("citation_lastpage")
		if fp != "" && lp != "" {
			data.SetField("pages", fp+"-"+lp)
		} else if fp != "" {
			data.SetField("pages", fp)
		}
	}
	if pub := pm.first("citation_publisher"); pub != "" && data.Field("publisher") == "" {
		data.SetField("publisher", pub)
	}
	if issn := pm.first("citation_issn", "citation_eissn"); issn != "" && data.Field("ISSN") == "" {
		data.SetField("ISSN", issn)
	}
	if abs := pm.first("citation_abstract", "citation_description"); abs != "" && data.Field("abstractNote") == "" {
		data.SetField("abstractNote", abs)
	}
	if lang := pm.first("citation_language"); lang != "" && data.Field("language") == "" {
		data.SetField("language", lang)
	}
	if kws := pm.all("citation_keywords"); len(kws) > 0 && len(data.Tags) == 0 {
		for _, kw := range kws {
			data.Tags = appendTags(data.Tags, splitKeywords(kw))
		}
	}
	if inst := pm.first("citation_dissertation_institution"); inst != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "thesis"
		}
		if data.Field("university") == "" {
			data.SetField("university", inst)
		}
	}
	if inst := pm.first("citation_technical_report_institution"); inst != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "report"
		}
		if data.Field("institution") == "" {
			data.SetField("institution", inst)
		}
	}
	if rnum := pm.first("citation_technical_report_number"); rnum != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "report"
		}
		if data.Field("reportNumber") == "" {
			data.SetField("reportNumber", rnum)
		}
	}
	if arxiv := pm.first("citation_arxiv_id"); arxiv != "" {
		if data.ItemType == "" || data.ItemType == "webpage" {
			data.ItemType = "preprint"
		}
	}
}

func applyDublinCore(data *connector.ItemData, pm *pageMeta) {
	if t := pm.first("dc.title", "dcterms.title"); t != "" && data.Title == "" {
		data.Title = t
	}
	if len(data.Creators) == 0 {
		for _, a := range pm.all("dc.creator", "dcterms.creator") {
			if c, ok := parseCreatorName(a, "author"); ok {
				data.Creators = append(data.Creators, c)
			}
		}
	}
	if d := pm.first("dc.date", "dcterms.issued", "dcterms.created"); d != "" && data.Field("date") == "" {
		data.SetField("date", normalizeDate(d))
	}
	if pub := pm.first("dc.publisher", "dcterms.publisher"); pub != "" && data.Field("publisher") == "" {
		data.SetField("publisher", pub)
	}
	if abs := pm.first("dc.description", "dcterms.abstract", "dcterms.description"); abs != "" && data.Field("abstractNote") == "" {
		data.SetField("abstractNote", abs)
	}
	if src := pm.first("dc.source", "dcterms.ispartof"); src != "" && data.Field("publicationTitle") == "" {
		data.SetField("publicationTitle", src)
	}
	if lang := pm.first("dc.language", "dcterms.language"); lang != "" && data.Field("language") == "" {
		data.SetField("language", lang)
	}
	if subs := pm.all("dc.subject", "dcterms.subject"); len(subs) > 0 && len(data.Tags) == 0 {
		for _, s := range subs {
			data.Tags = appendTags(data.Tags, splitKeywords(s))
		}
	}
	if data.ItemType == "" {
		switch strings.ToLower(pm.first("dc.type", "dcterms.type")) {
		case "article", "journalarticle", "research-article":
			data.ItemType = "journalArticle"
		case "book":
			data.ItemType = "book"
		case "preprint":
			data.ItemType = "preprint"
		case "thesis", "dissertation":
			data.ItemType = "thesis"
		case "report":
			data.ItemType = "report"
		}
	}
}

func applyOpenGraph(data *connector.ItemData, pm *pageMeta) {
	if t := pm.first("og:title"); t != "" && data.Title == "" {
		data.Title = t
	}
	if abs := pm.first("og:description", "description"); abs != "" && data.Field("abstractNote") == "" {
		data.SetField("abstractNote", abs)
	}
	if u := pm.first("og:url"); u != "" && data.URL == "" {
		data.URL = u
	}
	if d := pm.first("article:published_time", "book:release_date", "date", "pubdate"); d != "" && data.Field("date") == "" {
		data.SetField("date", normalizeDate(d))
	}
	if len(data.Creators) == 0 {
		for _, a := range pm.all("article:author", "book:author", "author") {
			if strings.HasPrefix(strings.ToLower(a), "http://") || strings.HasPrefix(strings.ToLower(a), "https://") {
				continue
			}
			if c, ok := parseCreatorName(a, "author"); ok {
				data.Creators = append(data.Creators, c)
			}
		}
	}
	if len(data.Tags) == 0 {
		for _, k := range pm.all("article:tag", "keywords") {
			data.Tags = appendTags(data.Tags, splitKeywords(k))
		}
	}
	if site := pm.first("og:site_name"); site != "" {
		if data.ItemType == "book" || data.ItemType == "journalArticle" || data.ItemType == "conferencePaper" {

		} else if data.Field("websiteTitle") == "" {
			data.SetField("websiteTitle", site)
		}
	}
	if data.ItemType == "" {
		switch strings.ToLower(pm.first("og:type")) {
		case "book":
			data.ItemType = "book"
		case "article":
			if data.Field("publicationTitle") != "" {
				data.ItemType = "journalArticle"
			} else {
				data.ItemType = "webpage"
			}
		}
	}
}

func inferItemType(pm *pageMeta, ids Identifiers, data connector.ItemData) string {
	if ids.ArXiv != "" {
		return "preprint"
	}
	if ids.ISBN != "" && data.Field("publicationTitle") == "" {
		return "book"
	}
	if ids.DOI != "" || ids.PMID != "" || data.Field("publicationTitle") != "" || pm.first("citation_title") != "" {
		return "journalArticle"
	}
	return "webpage"
}

func applyIdentifiers(data *connector.ItemData, ids Identifiers) {
	if ids.DOI != "" && data.Field("DOI") == "" {
		data.SetField("DOI", ids.DOI)
	}
	if ids.ISBN != "" && data.Field("ISBN") == "" {
		data.SetField("ISBN", ids.ISBN)
	}
	if ids.PMID != "" && data.ItemType == "journalArticle" && data.Field("PMID") == "" {
		data.SetField("PMID", ids.PMID)
	}
	if ids.ArXiv != "" {
		if data.ItemType == "preprint" {
			if data.Field("repository") == "" {
				data.SetField("repository", "arXiv")
			}
			if data.Field("archiveID") == "" {
				data.SetField("archiveID", "arXiv:"+ids.ArXiv)
			}
		} else {
			extra := data.Field("extra")
			if extra == "" {
				data.SetField("extra", fmt.Sprintf("arXiv: %s", ids.ArXiv))
			} else if !strings.Contains(extra, ids.ArXiv) {
				data.SetField("extra", extra+"\narXiv: "+ids.ArXiv)
			}
		}
	}
}

func mergeLookup(dst *connector.ItemData, src connector.ItemData, titleFromFallback bool) {
	if (dst.ItemType == "" || dst.ItemType == "webpage") && src.ItemType != "" {
		dst.ItemType = src.ItemType
	}
	if (dst.Title == "" || titleFromFallback) && src.Title != "" {
		dst.Title = src.Title
	}
	if len(dst.Creators) == 0 && len(src.Creators) > 0 {
		dst.Creators = append([]connector.Creator(nil), src.Creators...)
	}
	if len(dst.Tags) == 0 && len(src.Tags) > 0 {
		dst.Tags = append([]connector.Tag(nil), src.Tags...)
	}
	if dst.URL == "" && src.URL != "" {
		dst.URL = src.URL
	}
	for k, v := range src.Extra {
		if dst.Field(k) == "" {
			if dst.Extra == nil {
				dst.Extra = map[string]any{}
			}
			dst.Extra[k] = v
		}
	}
}

func parseCreatorName(raw, creatorType string) (connector.Creator, bool) {
	s := normalizeSpace(raw)
	if s == "" {
		return connector.Creator{}, false
	}
	if creatorType == "" {
		creatorType = "author"
	}
	if idx := strings.Index(s, ","); idx >= 0 {
		last := strings.TrimSpace(s[:idx])
		first := strings.TrimSpace(s[idx+1:])
		if last != "" || first != "" {
			if first == "" {
				return connector.Creator{CreatorType: creatorType, Name: last}, true
			}
			return connector.Creator{CreatorType: creatorType, FirstName: first, LastName: last}, true
		}
	}
	fields := strings.Fields(s)
	if len(fields) == 1 {
		return connector.Creator{CreatorType: creatorType, Name: fields[0]}, true
	}

	if containsCJK(s) && !containsASCIIAlpha(s) {
		return connector.Creator{CreatorType: creatorType, Name: strings.Join(fields, "")}, true
	}
	last := fields[len(fields)-1]
	first := strings.Join(fields[:len(fields)-1], " ")
	return connector.Creator{CreatorType: creatorType, FirstName: first, LastName: last}, true
}

func containsCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func containsASCIIAlpha(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func splitKeywords(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '，' || r == '；' || r == '、'
	})
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func appendTags(existing []connector.Tag, names []string) []connector.Tag {
	seen := make(map[string]bool, len(existing))
	for _, t := range existing {
		seen[t.Tag] = true
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		existing = append(existing, connector.Tag{Tag: name, Type: 1})
	}
	return existing
}

func normalizeDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	if len(raw) >= 10 && raw[4] == '/' && raw[7] == '/' {
		return strings.ReplaceAll(raw[:10], "/", "-")
	}
	return raw
}
