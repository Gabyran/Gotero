package mdhtml

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type specCase struct {
	Section  string `json:"section"`
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
	Example  int    `json:"example"`
}

func normalizeHTML(src string) string {
	nodes, err := html.ParseFragment(strings.NewReader(src), &html.Node{
		Type:     html.ElementNode,
		Data:     "body",
		DataAtom: atom.Body,
	})
	if err != nil {
		return strings.TrimSpace(src)
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) == "" {
			continue
		}
		normalizeNode(n)
		html.Render(&buf, n)
	}
	return buf.String()
}

func normalizeNode(n *html.Node) {
	if n.Type == html.ElementNode && n.Data == "li" {
		n.Attr = dropAttr(n.Attr, "class")
		c := n.FirstChild
		for c != nil && c.Type == html.TextNode && strings.TrimSpace(c.Data) == "" {
			c = c.NextSibling
		}
		if c != nil && c.Type == html.ElementNode && c.Data == "p" {
			at := c.NextSibling
			n.RemoveChild(c)
			for k := c.FirstChild; k != nil; {
				next := k.NextSibling
				c.RemoveChild(k)
				if at != nil {
					n.InsertBefore(k, at)
				} else {
					n.AppendChild(k)
				}
				k = next
			}
		}
	}
	if n.Type == html.ElementNode && n.Data != "pre" && n.Data != "code" {
		for c := n.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == html.TextNode {
				text := collapseSpaces(c.Data)
				if c.PrevSibling == nil || isBlockNode(c.PrevSibling) {
					text = strings.TrimLeft(text, " ")
				}
				if c.NextSibling == nil || isBlockNode(c.NextSibling) {
					text = strings.TrimRight(text, " ")
				}
				if text == "" {
					n.RemoveChild(c)
				} else {
					c.Data = text
				}
			}
			c = next
		}
	}
	if n.Type == html.ElementNode && (n.Data == "h1" || n.Data == "h2" || n.Data == "h3" || n.Data == "h4" || n.Data == "h5" || n.Data == "h6") {
		n.Attr = dropAttr(n.Attr, "id")
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		normalizeNode(c)
	}
}

func collapseSpaces(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	if space && b.Len() > 0 {
		b.WriteByte(' ')
	}
	return b.String()
}

func isBlockNode(n *html.Node) bool {
	if n == nil || n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "p", "ul", "ol", "li", "blockquote", "pre", "div", "section", "table", "thead", "tbody", "tr", "td", "th", "hr", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return false
}

func dropAttr(attrs []html.Attribute, key string) []html.Attribute {
	out := attrs[:0]
	for _, a := range attrs {
		if a.Key == key {
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func TestCommonMarkSpec(t *testing.T) {
	data, err := os.ReadFile("testdata/spec_selected.json")
	if err != nil {
		t.Skip("sin testdata de CommonMark")
	}
	var cases []specCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	required := map[string]bool{
		"Paragraphs": true, "ATX headings": true, "Setext headings": true,
		"Lists": true, "Emphasis and strong emphasis": true, "Links": true,
		"Code spans": true, "Indented code blocks": true, "Fenced code blocks": true,
		"Block quotes": true, "List items": true,
	}
	type stat struct{ pass, total int }
	stats := map[string]*stat{}
	var failed []string
	for _, tc := range cases {
		s := stats[tc.Section]
		if s == nil {
			s = &stat{}
			stats[tc.Section] = s
		}
		res := Parse([]byte(tc.Markdown), Options{})
		got := normalizeHTML(renderResults(t, res))
		want := normalizeHTML(tc.HTML)
		s.total++
		if got == want {
			s.pass++
			continue
		}
		if required[tc.Section] && len(failed) < 400 {
			failed = append(failed, tc.Section+" #"+itoa(tc.Example)+"\nmd: "+strings.ReplaceAll(tc.Markdown, "\n", "\\n")+"\n got: "+got+"\nwant: "+want)
		}
	}
	sections := make([]string, 0, len(stats))
	for name := range stats {
		sections = append(sections, name)
	}
	sort.Strings(sections)
	for _, name := range sections {
		s := stats[name]
		t.Logf("%-40s %3d/%3d %5.1f%%", name, s.pass, s.total, float64(s.pass)/float64(s.total)*100)
	}
	for _, f := range failed {
		t.Logf("FAIL %s", f)
	}
	for name := range required {
		s := stats[name]
		if s == nil {
			continue
		}
		if rate := float64(s.pass) / float64(s.total); rate < 0.90 {
			t.Errorf("%s: %.1f%% (%d/%d), want >= 90%%", name, rate*100, s.pass, s.total)
		}
	}
}
