package bookmarks

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "4e7119e0-02be-4848-86ef-79a64185aad8"
	label    = "Bookmarks"
	target   = "html"
	priority = 100
)

var (
	bookmarkStartRe    = regexp.MustCompile(`(?i)<DT>[\s\r\n]*<A`)
	anchorEndRe        = regexp.MustCompile(`(?i)</A>`)
	hrefRe             = regexp.MustCompile(`(?i)[\s\r\n]HREF[\s\r\n]*=[\s\r\n]*(['"])`)
	detailRe           = regexp.MustCompile(`(?i)[\s\r\n](HREF|TAGS|ADD_DATE|SHORTCUTURL|DESCRIPTION)[s\r\n]*=[s\r\n]*(['"])`)
	collectionRE       = regexp.MustCompile(`(?i)<DT>[\s\r\n]*<H3[^>]*>([^<]+?)</H3>`)
	collectionEndRe    = regexp.MustCompile(`(?i)</DL>`)
	descriptionStartRe = regexp.MustCompile(`(?i)<DD>`)
	descriptionEndRe   = regexp.MustCompile(`(?i)<(?:DT|/DL|HR)>`)
	htmlEscapeRe       = regexp.MustCompile(`&(#[0-9]+|#[xX][0-9a-fA-F]+|[a-zA-Z][a-zA-Z0-9]*);`)
	tagSeparatorRe     = regexp.MustCompile(`[\s\r\n]*,[\s\r\n]*`)
)

const (
	maxDetectLines = 150
	placePrefix    = "PLACE:"
	header         = "<!DOCTYPE NETSCAPE-Bookmark-file-1>\n" +
		"<!-- This is an automatically generated file.\n" +
		"     It will be read and overwritten.\n" +
		"     DO NOT EDIT! -->\n" +
		"<META HTTP-EQUIV=\"Content-Type\" CONTENT=\"text/html; charset=UTF-8\">\n" +
		"<TITLE>Bookmarks</TITLE>\n" +
		"<H1>Bookmarks Menu</H1>\n" +
		"<DL>\n"
	footer = "</DL>"
)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importData,
		Export:   exportData,
	})
}

func detect(text string) bool {
	lines := strings.Split(text, "\n")
	if len(lines) > maxDetectLines {
		text = strings.Join(lines[:maxDetectLines], "\n")
	}
	position := 0
	for {
		found := findBookmark(text, position)
		if found == nil {
			return false
		}
		if !strings.HasPrefix(strings.ToUpper(found.href), placePrefix) {
			return true
		}
		position = found.end
	}
}

type bookmarkMatch struct {
	start int
	end   int
	href  string
	title string
	text  string
}

type detail struct {
	name  string
	value string
}

func splitQuote(value string, from int) (string, int, bool) {
	if from >= len(value) {
		return "", from, false
	}
	quote := value[from]
	if quote != '"' && quote != '\'' {
		return "", from, false
	}
	index := strings.IndexByte(value[from+1:], quote)
	if index < 0 {
		return "", from, false
	}
	end := from + 1 + index
	return value[from+1 : end], end + 1, true
}

func tagEnd(text string, from int) int {
	quote := byte(0)
	for i := from; i < len(text); i++ {
		char := text[i]
		if quote != 0 {
			if char == quote {
				quote = 0
			}
			continue
		}
		switch char {
		case '"', '\'':
			quote = char
		case '>':
			return i
		}
	}
	return -1
}

func findBookmark(text string, position int) *bookmarkMatch {
	start := bookmarkStartRe.FindStringIndex(text[position:])
	if start == nil {
		return nil
	}
	begin := position + start[0]
	open := position + start[1]
	end := tagEnd(text, open)
	if end < 0 {
		return nil
	}
	location := hrefRe.FindStringSubmatchIndex(text[open:end])
	if location == nil {
		return nil
	}
	valueStart := open + location[3] - 1
	href, afterHref, ok := splitQuote(text, valueStart)
	if !ok {
		return nil
	}
	close := anchorEndRe.FindStringIndex(text[afterHref:])
	if close == nil {
		return nil
	}
	title := text[end+1 : afterHref+close[0]]
	if title == "" || strings.ContainsAny(title, "<\n") {
		return nil
	}
	return &bookmarkMatch{
		start: begin,
		end:   afterHref + close[1],
		href:  href,
		title: title,
		text:  text[begin : afterHref+close[1]],
	}
}

func details(text string) []detail {
	var out []detail
	position := 0
	for {
		location := detailRe.FindStringSubmatchIndex(text[position:])
		if location == nil {
			return out
		}
		valueStart := position + location[5] - 1
		value, next, ok := splitQuote(text, valueStart)
		if !ok {
			position = position + location[1]
			continue
		}
		out = append(out, detail{name: text[position+location[2] : position+location[3]], value: value})
		position = next
	}
}

type match struct {
	kind  string
	start int
	end   int
	name  string
	text  string
}

type collectionNode struct {
	name     string
	children []*collectionNode
	items    []int
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	var items []translate.Item
	var roots []*collectionNode
	var current *collectionNode
	var stack []*collectionNode
	open := false

	text := in.Text
	position := 0
	for {
		found := findMatch(text, position, open)
		if found == nil {
			break
		}
		position = found.end
		switch found.kind {
		case "bookmark":
			bookmark := findBookmark(text, found.start)
			if bookmark == nil {
				break
			}
			position = bookmark.end
			open = false
			title := strings.TrimSpace(bookmark.title)
			if title == "" || strings.HasPrefix(strings.ToUpper(bookmark.href), placePrefix) {
				continue
			}
			item := translate.Item{
				"itemType": "webpage",
				"title":    unescapeHTML(title),
				"creators": []any{},
				"tags":     []any{},
			}
			for _, entry := range details(bookmark.text) {
				switch strings.ToUpper(entry.name) {
				case "HREF":
					item["url"] = entry.value
				case "DESCRIPTION":
					item["abstractNote"] = entry.value
				case "TAGS", "SHORTCUTURL":
					var tags []any
					tags, _ = item["tags"].([]any)
					for _, tag := range tagSeparatorRe.Split(entry.value, -1) {
						if tag != "" {
							tags = append(tags, tag)
						}
					}
					item["tags"] = tags
				case "ADD_DATE":
					item["accessDate"] = convertDate(entry.value)
				}
			}
			items = append(items, item)
			open = true
			if current != nil {
				current.items = append(current.items, len(items)-1)
			}
		case "collection":
			open = false
			if current != nil {
				stack = append(stack, current)
			}
			current = &collectionNode{name: unescapeHTML(found.name)}
		case "collectionEnd":
			open = false
			var parent *collectionNode
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
			current = attachCollection(current, parent, &roots)
		case "description":
			if open {
				location := descriptionStartRe.FindStringIndex(text[found.start:])
				if location != nil {
					begin := found.start + location[1]
					end := descriptionEndRe.FindStringIndex(text[begin:])
					if end != nil {
						items[len(items)-1]["abstractNote"] = trimInternal(text[begin : begin+end[0]])
						position = begin + end[1]
					}
				}
				open = false
			}
		}
	}
	for len(stack) > 0 {
		parent := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		current = attachCollection(current, parent, &roots)
	}
	if current != nil {
		attachCollection(current, nil, &roots)
	}

	out := &native.ImportOutput{}
	keys := make([]string, 0, len(items))
	for _, item := range items {
		converted := native.APIJSON(map[string]any(item))
		keys = append(keys, fmt.Sprint(converted[0]["key"]))
		out.Items = append(out.Items, converted...)
	}
	for _, root := range roots {
		out.Collections = append(out.Collections, buildCollection(root, keys))
	}
	return out, nil
}

func attachCollection(node, parent *collectionNode, roots *[]*collectionNode) *collectionNode {
	if node == nil {
		return parent
	}
	empty := len(node.items) == 0 && len(node.children) == 0
	if parent != nil {
		if !empty {
			parent.children = append(parent.children, node)
		}
		return parent
	}
	if !empty {
		*roots = append(*roots, node)
	}
	return nil
}

func buildCollection(node *collectionNode, keys []string) translate.Collection {
	out := translate.Collection{Name: node.name}
	for _, index := range node.items {
		if index >= 0 && index < len(keys) {
			out.Items = append(out.Items, keys[index])
		}
	}
	for _, child := range node.children {
		out.Children = append(out.Children, buildCollection(child, keys))
	}
	return out
}

func findMatch(text string, position int, open bool) *match {
	var best *match
	consider := func(found *match) {
		if found == nil {
			return
		}
		if best == nil || found.start < best.start {
			best = found
		}
	}
	if bookmark := findBookmark(text, position); bookmark != nil {
		consider(&match{kind: "bookmark", start: bookmark.start, end: bookmark.end})
	}
	if location := collectionRE.FindStringSubmatchIndex(text[position:]); location != nil {
		consider(&match{
			kind:  "collection",
			start: position + location[0],
			end:   position + location[1],
			name:  text[position+location[2] : position+location[3]],
		})
	}
	if location := collectionEndRe.FindStringIndex(text[position:]); location != nil {
		consider(&match{kind: "collectionEnd", start: position + location[0], end: position + location[1]})
	}
	if open {
		if location := descriptionStartRe.FindStringIndex(text[position:]); location != nil {
			consider(&match{kind: "description", start: position + location[0], end: position + location[1]})
		}
	}
	return best
}

func convertDate(timestamp string) string {
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ""
	}
	return time.Unix(seconds, 0).UTC().Format("2006-01-02 15:04:05")
}

func trimInternal(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func unescapeHTML(value string) string {
	return htmlEscapeRe.ReplaceAllStringFunc(value, func(entity string) string {
		body := entity[1 : len(entity)-1]
		switch body {
		case "amp":
			return "&"
		case "lt":
			return "<"
		case "gt":
			return ">"
		case "quot":
			return "\""
		case "apos":
			return "'"
		case "nbsp":
			return "\u00a0"
		}
		if strings.HasPrefix(body, "#x") || strings.HasPrefix(body, "#X") {
			if code, err := strconv.ParseInt(body[2:], 16, 32); err == nil {
				return string(rune(code))
			}
		}
		if strings.HasPrefix(body, "#") {
			if code, err := strconv.ParseInt(body[1:], 10, 32); err == nil {
				return string(rune(code))
			}
		}
		return entity
	})
}

func titleValue(item translate.Item) string {
	if title, _ := item["title"].(string); title != "" {
		return title
	}
	itemType, _ := item["itemType"].(string)
	table := native.Schema()
	for _, field := range table.Fields(itemType) {
		if field == "title" || table.BaseField(itemType, field) != "title" {
			continue
		}
		if value, _ := item[field].(string); value != "" {
			return value
		}
	}
	return ""
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	var out strings.Builder
	out.WriteString(header)
	for _, item := range in.Items {
		var tags []string
		if list, ok := item["tags"].([]any); ok {
			for _, raw := range list {
				tag, _ := raw.(map[string]any)
				name, _ := tag["tag"].(string)
				if name != "" {
					tags = append(tags, name)
				}
			}
		}
		url, _ := item["url"].(string)
		if url == "" {
			continue
		}
		out.WriteString("    <DT><A HREF=\"" + url + "\"")
		joined := strings.Join(tags, ",")
		if joined != "" {
			out.WriteString(" TAGS=\"" + joined + "\"")
		}
		out.WriteString(">" + titleValue(item) + "</A>\n")
	}
	out.WriteString(footer)
	return out.String(), nil
}
