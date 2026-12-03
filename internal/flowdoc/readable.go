package flowdoc

import (
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

func readableRoot(body *html.Node) *html.Node {
	if body == nil {
		return nil
	}
	if a := findDescendant(body, "article"); a != nil {
		return a
	}
	if m := findDescendant(body, "main"); m != nil {
		return m
	}
	var roleMain *html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if roleMain != nil {
			return
		}
		if n.Type == html.ElementNode {
			if role, ok := attrOf(n, "role"); ok && strings.EqualFold(strings.TrimSpace(role), "main") {
				roleMain = n
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(body)
	if roleMain != nil {
		return roleMain
	}
	return body
}

var readableDropTags = map[string]bool{
	"nav": true, "header": true, "footer": true, "aside": true, "form": true,
	"button": true, "iframe": true, "menu": true, "dialog": true,
}

var readableDropRoles = map[string]bool{
	"navigation": true, "banner": true, "contentinfo": true,
	"complementary": true, "search": true, "form": true, "menu": true,
	"menubar": true,
}

var readableDropWords = map[string]bool{
	"comment": true, "comments": true, "sidebar": true, "side": true,
	"advert": true, "advertisement": true, "advertisements": true,
	"ad": true, "ads": true, "share": true, "sharing": true,
	"social": true, "related": true, "recommend": true, "recommended": true,
	"promo": true, "promotion": true, "sponsor": true, "sponsored": true,
	"subscribe": true, "subscription": true, "newsletter": true,
	"cookie": true, "cookies": true, "breadcrumb": true, "breadcrumbs": true,
	"pagination": true, "pager": true, "toolbar": true, "popup": true,
	"modal": true, "footer": true, "header": true, "nav": true,
	"navigation": true, "navbar": true, "menu": true,
}

func isReadableDrop(n *html.Node, tag string) bool {
	if readableDropTags[tag] {
		return true
	}
	if role, ok := attrOf(n, "role"); ok && readableDropRoles[strings.ToLower(strings.TrimSpace(role))] {
		return true
	}
	if v, ok := attrOf(n, "aria-hidden"); ok && strings.EqualFold(strings.TrimSpace(v), "true") {
		return true
	}
	for _, key := range []string{"class", "id"} {
		v, ok := attrOf(n, key)
		if !ok {
			continue
		}
		for _, word := range splitWords(v) {
			if readableDropWords[word] {
				return true
			}
		}
	}
	return false
}

func splitWords(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	return fields
}
