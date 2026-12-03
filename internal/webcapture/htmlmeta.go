package webcapture

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

type pageMeta struct {
	HTMLTitle    string
	Language     string
	CanonicalURL string
	Meta         map[string][]string
	JSONLD       []map[string]any
	VisibleText  string
}

func parseHTMLMeta(pageURL, rawHTML string) (*pageMeta, error) {
	doc, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return nil, err
	}
	pm := &pageMeta{
		Meta: map[string][]string{},
	}
	var textBuf bytes.Buffer
	var walk func(*html.Node, int)
	walk = func(n *html.Node, skipDepth int) {
		if n.Type == html.ElementNode {
			tag := strings.ToLower(n.Data)
			switch tag {
			case "html":
				if lang := attrVal(n, "lang"); lang != "" && pm.Language == "" {
					pm.Language = strings.TrimSpace(lang)
				}
			case "title":
				if pm.HTMLTitle == "" {
					pm.HTMLTitle = normalizeSpace(nodeText(n))
				}
			case "link":
				if hasRelToken(attrVal(n, "rel"), "canonical") && pm.CanonicalURL == "" {
					if href := strings.TrimSpace(attrVal(n, "href")); href != "" {
						pm.CanonicalURL = resolveURL(pageURL, href)
					}
				}
			case "meta":
				collectMeta(pm, n)
			case "script":
				if strings.EqualFold(strings.TrimSpace(attrVal(n, "type")), "application/ld+json") {
					if items := parseJSONLD(nodeText(n)); len(items) > 0 {
						pm.JSONLD = append(pm.JSONLD, items...)
					}
				}
				skipDepth++
			case "style", "noscript", "template":
				skipDepth++
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, skipDepth)
			}
			return
		}
		if n.Type == html.TextNode && skipDepth == 0 {
			if textBuf.Len() < 64*1024 {
				textBuf.WriteString(n.Data)
				textBuf.WriteByte(' ')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, skipDepth)
		}
	}
	walk(doc, 0)
	pm.VisibleText = normalizeSpace(textBuf.String())
	return pm, nil
}

func collectMeta(pm *pageMeta, n *html.Node) {
	content := strings.TrimSpace(attrVal(n, "content"))
	if content == "" {
		return
	}
	if equiv := strings.ToLower(strings.TrimSpace(attrVal(n, "http-equiv"))); equiv == "content-language" {
		if pm.Language == "" {
			pm.Language = content
		}
		return
	}
	for _, keyAttr := range []string{"name", "property"} {
		k := strings.ToLower(strings.TrimSpace(attrVal(n, keyAttr)))
		if k == "" {
			continue
		}
		pm.Meta[k] = append(pm.Meta[k], content)
	}
}

func (pm *pageMeta) first(keys ...string) string {
	for _, k := range keys {
		vals := pm.Meta[strings.ToLower(k)]
		for _, v := range vals {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
	}
	return ""
}

func (pm *pageMeta) all(keys ...string) []string {
	var out []string
	for _, k := range keys {
		for _, v := range pm.Meta[strings.ToLower(k)] {
			if v = strings.TrimSpace(v); v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

func attrVal(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func hasRelToken(rel, token string) bool {
	for _, part := range strings.Fields(strings.ToLower(rel)) {
		if part == token {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var collect func(*html.Node)
	collect = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			b.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(n)
	return b.String()
}

var spaceCollapseRe = regexp.MustCompile(`\s+`)

func normalizeSpace(s string) string {
	return strings.TrimSpace(spaceCollapseRe.ReplaceAllString(s, " "))
}

func resolveURL(base, ref string) string {
	if ref == "" {
		return base
	}
	refU, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	if refU.IsAbs() {
		return ref
	}
	if base == "" {
		return ref
	}
	baseU, err := url.Parse(base)
	if err != nil {
		return ref
	}
	return baseU.ResolveReference(refU).String()
}

func parseJSONLD(raw string) []map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	raw = strings.TrimPrefix(raw, "/*<![CDATA[*/")
	raw = strings.TrimSuffix(raw, "/*]]>*/")
	raw = strings.TrimSpace(raw)

	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil
	}
	var out []map[string]any
	var flatten func(any)
	flatten = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, elem := range x {
				flatten(elem)
			}
		case map[string]any:
			if graph, ok := x["@graph"]; ok {
				flatten(graph)
			}
			if _, hasType := x["@type"]; hasType {
				out = append(out, x)
			}
		}
	}
	flatten(decoded)
	return out
}
