package native

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

var repeatedSpaceRe = regexp.MustCompile(` {2,}`)

func UnescapeHTML(value string) string {
	if value == "" || !strings.ContainsAny(value, "<&") {
		return value
	}
	node, err := html.Parse(strings.NewReader(value))
	if err != nil {
		return value
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(node)
	return repeatedSpaceRe.ReplaceAllString(b.String(), " ")
}
