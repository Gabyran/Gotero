package mdhtml

import (
	"bytes"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

type Options struct {
	ResolveImage func(src string) (string, int, int, bool)
	Math         bool
}

type Result struct {
	Root  *html.Node
	Title string
	Meta  map[string]string
}

type linkRef struct {
	dest  string
	title string
}

type state struct {
	opts      Options
	refs      map[string]linkRef
	footDefs  map[string][]string
	footOrder []string
	footNum   map[string]int
	usedFoot  map[string]bool
	footUsed  []string
	title     string
	heading   int
	slugs     map[string]int
}

func Parse(src []byte, opts Options) *Result {
	text := decode(src)
	st := &state{
		opts:     opts,
		refs:     map[string]linkRef{},
		footDefs: map[string][]string{},
		footNum:  map[string]int{},
		usedFoot: map[string]bool{},
		slugs:    map[string]int{},
	}
	lines := splitLines(text)
	meta, body := splitFrontMatter(lines)
	st.refs = map[string]linkRef{}
	p := &blockParser{st: st}
	blocks := p.parse(body)
	st.title = strings.TrimSpace(meta["title"])
	if st.title == "" {
		st.title = firstHeadingText(blocks)
	}
	root := &html.Node{Type: html.DocumentNode}
	head := &html.Node{Type: html.ElementNode, Data: "head"}
	title := &html.Node{Type: html.ElementNode, Data: "title"}
	if st.title != "" {
		title.AppendChild(&html.Node{Type: html.TextNode, Data: st.title})
	}
	head.AppendChild(title)
	root.AppendChild(head)
	bodyNode := &html.Node{Type: html.ElementNode, Data: "body"}
	root.AppendChild(bodyNode)
	r := &renderer{st: st}
	r.blocks(bodyNode, blocks)
	r.footnotes(bodyNode)
	return &Result{Root: root, Title: st.title, Meta: meta}
}

func decode(src []byte) string {
	src = bytes.TrimPrefix(src, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(src) {
		return string(src)
	}
	if out, _, err := transform.Bytes(simplifiedchinese.GBK.NewDecoder(), src); err == nil && utf8.Valid(out) {
		return string(out)
	}
	return strings.ToValidUTF8(string(src), "")
}

func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

func splitFrontMatter(lines []string) (map[string]string, []string) {
	meta := map[string]string{}
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return meta, lines
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		v := strings.TrimSpace(lines[i])
		if v == "---" || v == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return meta, lines
	}
	for _, line := range lines[1:end] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			return map[string]string{}, lines
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if key != "" {
			meta[key] = val
		}
	}
	if len(meta) == 0 {
		return meta, lines
	}
	return meta, lines[end+1:]
}

func firstHeadingText(blocks []*block) string {
	for _, b := range blocks {
		if b.kind == "h" && b.level == 1 {
			return plainText(b.text)
		}
		if b.kind == "quote" || b.kind == "list" {
			for _, item := range b.items {
				if t := firstHeadingText(item.children); t != "" {
					return t
				}
			}
			if t := firstHeadingText(b.children); t != "" {
				return t
			}
		}
	}
	return ""
}

func plainText(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "*", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "==", "")
	return strings.TrimSpace(s)
}
