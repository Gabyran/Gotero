package notemd

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"gotero/internal/translate/native"
)

const (
	id       = "1412e9e2-51e1-42ec-aa35-e036a895534b"
	label    = "Note Markdown"
	target   = "md"
	priority = 50
)

var (
	blankLineRe  = regexp.MustCompile(`\n{3,}`)
	escapeRules  = []*regexp.Regexp{regexp.MustCompile(`\*`), regexp.MustCompile("`")}
	anchorEscape = []struct {
		re          *regexp.Regexp
		replacement string
	}{
		{regexp.MustCompile(`^-`), `\-`},
		{regexp.MustCompile(`^\+ `), `\+ `},
		{regexp.MustCompile(`^(=+)`), `\$1`},
		{regexp.MustCompile(`^(#{1,6}) `), `\$1 `},
		{regexp.MustCompile(`^~~~`), `\~~~`},
		{regexp.MustCompile(`^>`), `\>`},
		{regexp.MustCompile(`^(\d+)\. `), `${1}\. `},
		{regexp.MustCompile("\\\\`\\\\`\\\\`"), "```"},
	}
)

func init() {
	native.Register(native.Format{
		ID:             id,
		Label:          label,
		Target:         target,
		Priority:       priority,
		DisplayOptions: map[string]any{"includeAppLinks": true},
		Export:         exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	var parts []string
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType != "note" && itemType != "attachment" {
			continue
		}
		note, _ := item["note"].(string)
		if strings.TrimSpace(textContent(note)) == "" {
			continue
		}
		parts = append(parts, convert(note))
	}
	return strings.Join(parts, "\n\n---\n\n"), nil
}

func parse(body string) *html.Node {
	node, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	return node
}

func convert(note string) string {
	doc := parse(note)
	if doc == nil {
		return ""
	}
	container := findBody(doc)
	if container == nil {
		return ""
	}
	var buf strings.Builder
	renderChildren(container, &buf)
	text := buf.String()
	text = blankLineRe.ReplaceAllString(text, "\n\n")
	text = strings.Trim(text, "\n")
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line == "  " {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func findBody(node *html.Node) *html.Node {
	if node.Type == html.ElementNode && node.Data == "body" {
		return node
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := findBody(child); found != nil {
			return found
		}
	}
	return nil
}

func textContent(note string) string {
	var buf strings.Builder
	node := parse(note)
	if node == nil {
		return ""
	}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return buf.String()
}

func renderChildren(node *html.Node, out *strings.Builder) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		renderBlock(child, out)
	}
}

func isBlock(node *html.Node) bool {
	if node.Type != html.ElementNode {
		return false
	}
	switch node.Data {
	case "p", "div", "section", "article", "ul", "ol", "li", "blockquote",
		"h1", "h2", "h3", "h4", "h5", "h6", "pre", "hr", "table", "figure":
		return true
	}
	return false
}

func attr(node *html.Node, name string) (string, bool) {
	for _, attribute := range node.Attr {
		if attribute.Key == name {
			return attribute.Val, true
		}
	}
	return "", false
}

func renderBlock(node *html.Node, out *strings.Builder) {
	if node.Type == html.TextNode {
		text := escapeText(node.Data)
		if strings.TrimSpace(text) != "" {
			out.WriteString(text)
		}
		return
	}
	if node.Type != html.ElementNode {
		return
	}
	switch node.Data {
	case "p":
		out.WriteString("\n\n")
		renderInlineChildren(node, out)
		out.WriteString("\n\n")
	case "div", "section", "article", "figure":
		out.WriteString("\n")
		renderChildren(node, out)
		out.WriteString("\n")
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level, _ := strconv.Atoi(string(node.Data[1]))
		out.WriteString("\n\n")
		out.WriteString(strings.Repeat("#", level))
		out.WriteString(" ")
		renderInlineChildren(node, out)
		out.WriteString("\n\n")
	case "ul", "ol":
		out.WriteString("\n\n")
		renderList(node, out)
		out.WriteString("\n")
	case "li":
		renderList(node.Parent, out)
	case "blockquote":
		var inner strings.Builder
		renderChildren(node, &inner)
		text := strings.Trim(inner.String(), "\n")
		out.WriteString("\n\n")
		for _, line := range strings.Split(text, "\n") {
			out.WriteString("> " + line + "\n")
		}
		out.WriteString("\n")
	case "pre":
		out.WriteString("\n\n```\n")
		out.WriteString(rawText(node))
		out.WriteString("\n```\n\n")
	case "hr":
		out.WriteString("\n\n* * *\n\n")
	case "table":
		out.WriteString("\n\n")
		renderTable(node, out)
		out.WriteString("\n\n")
	default:
		renderInline(node, out)
	}
}

func renderList(list *html.Node, out *strings.Builder) {
	if list == nil {
		return
	}
	index := 1
	if start, ok := attr(list, "start"); ok {
		if parsed, err := strconv.Atoi(start); err == nil {
			index = parsed
		}
	}
	for child := list.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" {
			continue
		}
		marker := "- "
		if list.Data == "ol" {
			marker = strconv.Itoa(index) + ". "
			index++
		}
		var inner strings.Builder
		renderChildren(child, &inner)
		text := strings.Trim(inner.String(), "\n")
		lines := strings.Split(text, "\n")
		out.WriteString(marker + lines[0] + "\n")
		for _, line := range lines[1:] {
			out.WriteString("    " + line + "\n")
		}
	}
}

func renderTable(node *html.Node, out *strings.Builder) {
	var rows [][]string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var cells []string
			for cell := n.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type != html.ElementNode || (cell.Data != "td" && cell.Data != "th") {
					continue
				}
				cells = append(cells, strings.TrimSpace(inlineText(cell)))
			}
			rows = append(rows, cells)
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	for i, row := range rows {
		out.WriteString("| " + strings.Join(row, " | ") + " |\n")
		if i == 0 {
			separators := make([]string, len(row))
			for j := range separators {
				separators[j] = "---"
			}
			out.WriteString("| " + strings.Join(separators, " | ") + " |\n")
		}
	}
}

func inlineText(node *html.Node) string {
	var buf strings.Builder
	renderInlineChildren(node, &buf)
	return buf.String()
}

func renderInlineChildren(node *html.Node, out *strings.Builder) {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if isBlock(child) {
			renderBlock(child, out)
			continue
		}
		renderInline(child, out)
	}
}

func renderInline(node *html.Node, out *strings.Builder) {
	switch node.Type {
	case html.TextNode:
		out.WriteString(escapeText(node.Data))
		return
	case html.ElementNode:
	default:
		renderInlineChildren(node, out)
		return
	}
	switch node.Data {
	case "br":
		out.WriteString("\n")
	case "strong", "b":
		out.WriteString("**")
		renderInlineChildren(node, out)
		out.WriteString("**")
	case "em", "i":
		out.WriteString("*")
		renderInlineChildren(node, out)
		out.WriteString("*")
	case "s", "del", "strike":
		out.WriteString("~~")
		renderInlineChildren(node, out)
		out.WriteString("~~")
	case "code":
		out.WriteString("`")
		out.WriteString(strings.TrimSpace(rawText(node)))
		out.WriteString("`")
	case "a":
		href, _ := attr(node, "href")
		out.WriteString("[")
		renderInlineChildren(node, out)
		out.WriteString("](" + href)
		if title, ok := attr(node, "title"); ok && title != "" {
			out.WriteString(" \"" + title + "\"")
		}
		out.WriteString(")")
	case "img":
		if _, ok := attr(node, "data-attachment-key"); ok {
			out.WriteString("[image]")
			return
		}
		src, _ := attr(node, "src")
		alt, _ := attr(node, "alt")
		out.WriteString("![" + alt + "](" + src + ")")
	default:
		renderInlineChildren(node, out)
	}
}

func rawText(node *html.Node) string {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			buf.WriteString(n.Data)
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return buf.String()
}

func escapeText(text string) string {
	for _, re := range escapeRules {
		text = re.ReplaceAllString(text, `\$0`)
	}
	for _, rule := range anchorEscape {
		text = rule.re.ReplaceAllString(text, rule.replacement)
	}
	return text
}
