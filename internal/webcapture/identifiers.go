package webcapture

import (
	"net/url"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

type Identifiers struct {
	DOI   string `json:"doi,omitempty"`
	ArXiv string `json:"arxiv,omitempty"`
	ISBN  string `json:"isbn,omitempty"`
	PMID  string `json:"pmid,omitempty"`
}

func (id Identifiers) Primary() string {
	switch {
	case id.DOI != "":
		return id.DOI
	case id.ArXiv != "":
		return id.ArXiv
	case id.PMID != "":
		return id.PMID
	case id.ISBN != "":
		return id.ISBN
	default:
		return ""
	}
}

func (id Identifiers) Empty() bool {
	return id.DOI == "" && id.ArXiv == "" && id.ISBN == "" && id.PMID == ""
}

var (
	doiURLRe        = regexp.MustCompile(`(?i)https?://(?:dx\.)?doi\.org/(10\.[0-9]{4,}/[^\s"'<>#?]+)`)
	doiInlineRe     = regexp.MustCompile(`(?i)\b(?:doi\s*[:=]\s*|https?://(?:dx\.)?doi\.org/)?(10\.[0-9]{4,}/[^\s"'<>\]\),;]+)`)
	arxivURLRe      = regexp.MustCompile(`(?i)https?://(?:[a-z]+\.)?arxiv\.org/(?:abs|pdf|html)/([a-z-]+/[0-9]{7}|[0-9]{4}\.[0-9]{4,5})(?:v[0-9]+)?(?:\.pdf)?`)
	arxivPrefixedRe = regexp.MustCompile(`(?i)\barxiv\s*:\s*([a-z-]+/[0-9]{7}|[0-9]{4}\.[0-9]{4,5})(?:v[0-9]+)?\b`)
	pmidURLRe       = regexp.MustCompile(`(?i)https?://(?:pubmed\.ncbi\.nlm\.nih\.gov|www\.ncbi\.nlm\.nih\.gov/pubmed)/([0-9]{4,9})`)
	pmidLabeledRe   = regexp.MustCompile(`(?i)\bpmid\s*[:#]?\s*([0-9]{4,9})\b`)
	digitsOnlyRe    = regexp.MustCompile(`^[0-9]{4,9}$`)
)

func extractIdentifiers(pageURL string, pm *pageMeta) Identifiers {
	var out Identifiers

	// 1. Structured metadata tags first.
	for _, raw := range pm.all("citation_doi", "prism.doi") {
		if d := extractDOI(raw); d != "" && out.DOI == "" {
			out.DOI = d
		}
	}
	for _, raw := range pm.all("citation_arxiv_id") {
		if a := extractArXiv(raw); a != "" && out.ArXiv == "" {
			out.ArXiv = a
		}
	}
	for _, raw := range pm.all("citation_pmid") {
		if p := extractPMID(raw, true); p != "" && out.PMID == "" {
			out.PMID = p
		}
	}
	for _, raw := range pm.all("citation_isbn", "book:isbn", "books:isbn") {
		if isbn := extractISBN(raw); isbn != "" && out.ISBN == "" {
			out.ISBN = isbn
		}
	}

	// Dublin Core identifiers (often prefixed with doi:, isbn:, pmid:, arxiv:)
	for _, raw := range pm.all("dc.identifier", "dcterms.identifier") {
		assignPrefixedIdentifier(&out, raw)
	}

	// JSON-LD identifiers
	for _, obj := range pm.JSONLD {
		extractJSONLDIdentifiers(&out, obj)
	}

	// 2. Page URL & canonical URL.
	for _, u := range []string{pm.CanonicalURL, pageURL} {
		if u == "" {
			continue
		}
		if out.DOI == "" {
			if m := doiURLRe.FindStringSubmatch(u); len(m) > 1 {
				out.DOI = strings.TrimRight(m[1], ".,;")
			}
		}
		if out.ArXiv == "" {
			if m := arxivURLRe.FindStringSubmatch(u); len(m) > 1 {
				out.ArXiv = m[1]
			}
		}
		if out.PMID == "" {
			if m := pmidURLRe.FindStringSubmatch(u); len(m) > 1 {
				out.PMID = m[1]
			}
		}
	}

	// 3. Fallback scan of visible page text.
	if pm.VisibleText != "" {
		if out.DOI == "" {
			if m := doiInlineRe.FindStringSubmatch(pm.VisibleText); len(m) > 1 {
				out.DOI = strings.TrimRight(m[1], ".,;")
			}
		}
		if out.ArXiv == "" {
			if m := arxivPrefixedRe.FindStringSubmatch(pm.VisibleText); len(m) > 1 {
				out.ArXiv = m[1]
			} else if m := arxivURLRe.FindStringSubmatch(pm.VisibleText); len(m) > 1 {
				out.ArXiv = m[1]
			}
		}
		if out.PMID == "" {
			if m := pmidLabeledRe.FindStringSubmatch(pm.VisibleText); len(m) > 1 {
				out.PMID = m[1]
			}
		}
		if out.ISBN == "" {
			for _, id := range native.ExtractIdentifiers(pm.VisibleText) {
				if v := id["ISBN"]; v != "" {
					out.ISBN = v
					break
				}
			}
		}
	}

	return out
}

func assignPrefixedIdentifier(out *Identifiers, raw string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "doi:"):
		if out.DOI == "" {
			out.DOI = extractDOI(strings.TrimSpace(s[4:]))
		}
	case strings.HasPrefix(lower, "isbn:"):
		if out.ISBN == "" {
			out.ISBN = extractISBN(strings.TrimSpace(s[5:]))
		}
	case strings.HasPrefix(lower, "pmid:"):
		if out.PMID == "" {
			out.PMID = extractPMID(strings.TrimSpace(s[5:]), true)
		}
	case strings.HasPrefix(lower, "arxiv:"):
		if out.ArXiv == "" {
			out.ArXiv = extractArXiv(strings.TrimSpace(s[6:]))
		}
	default:
		if out.DOI == "" {
			if d := extractDOI(s); d != "" {
				out.DOI = d
				return
			}
		}
		if out.ArXiv == "" {
			if a := extractArXiv(s); a != "" {
				out.ArXiv = a
				return
			}
		}
		if out.ISBN == "" {
			if isbn := extractISBN(s); isbn != "" {
				out.ISBN = isbn
			}
		}
	}
}

func extractJSONLDIdentifiers(out *Identifiers, obj map[string]any) {
	if out.ISBN == "" {
		if s, ok := jsonLDString(obj["isbn"]); ok {
			out.ISBN = extractISBN(s)
		}
	}
	if out.DOI == "" {
		if s, ok := jsonLDString(obj["sameAs"]); ok {
			if d := extractDOI(s); d != "" {
				out.DOI = d
			}
		}
	}
	switch id := obj["identifier"].(type) {
	case string:
		assignPrefixedIdentifier(out, id)
	case map[string]any:
		extractIdentifierPropVal(out, id)
	case []any:
		for _, elem := range id {
			switch x := elem.(type) {
			case string:
				assignPrefixedIdentifier(out, x)
			case map[string]any:
				extractIdentifierPropVal(out, x)
			}
		}
	}
}

func extractIdentifierPropVal(out *Identifiers, m map[string]any) {
	propID, _ := m["propertyID"].(string)
	val, _ := m["value"].(string)
	if val == "" {
		val, _ = m["@id"].(string)
	}
	if val == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(propID)) {
	case "doi":
		if out.DOI == "" {
			out.DOI = extractDOI(val)
		}
	case "pmid":
		if out.PMID == "" {
			out.PMID = extractPMID(val, true)
		}
	case "isbn":
		if out.ISBN == "" {
			out.ISBN = extractISBN(val)
		}
	case "arxiv":
		if out.ArXiv == "" {
			out.ArXiv = extractArXiv(val)
		}
	default:
		assignPrefixedIdentifier(out, val)
	}
}

func extractDOI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if unescaped, err := url.PathUnescape(raw); err == nil {
		raw = unescaped
	}
	if m := doiInlineRe.FindStringSubmatch(raw); len(m) > 1 {
		return strings.TrimRight(m[1], ".,;")
	}
	for _, id := range native.ExtractIdentifiers(raw) {
		if d := id["DOI"]; d != "" {
			return d
		}
	}
	return ""
}

func extractArXiv(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if m := arxivURLRe.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	if m := arxivPrefixedRe.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	for _, id := range native.ExtractIdentifiers(raw) {
		if a := id["arXiv"]; a != "" {
			return a
		}
	}
	return ""
}

func extractISBN(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, id := range native.ExtractIdentifiers(raw) {
		if isbn := id["ISBN"]; isbn != "" {
			return isbn
		}
	}
	return ""
}

func extractPMID(raw string, allowBareDigits bool) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if m := pmidURLRe.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	if m := pmidLabeledRe.FindStringSubmatch(raw); len(m) > 1 {
		return m[1]
	}
	if allowBareDigits && digitsOnlyRe.MatchString(raw) {
		return raw
	}
	return ""
}

func jsonLDString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x), strings.TrimSpace(x) != ""
	case []any:
		for _, elem := range x {
			if s, ok := elem.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s), true
			}
		}
	}
	return "", false
}
