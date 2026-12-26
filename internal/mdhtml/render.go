package mdhtml

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type renderer struct {
	st *state
}

var taskRe = regexp.MustCompile(`^\[([ xX])\][ \t]+`)

func (r *renderer) blocks(parent *html.Node, bs []*block) {
	for _, b := range bs {
		r.block(parent, b)
	}
}

func (r *renderer) block(parent *html.Node, b *block) {
	switch b.kind {
	case "p":
		p := element("p")
		parent.AppendChild(p)
		r.inline(p, b.text)
	case "h":
		level := b.level
		if level < 1 {
			level = 1
		}
		if level > 6 {
			level = 6
		}
		h := element("h"+itoa(level), "id", r.slug(b.text))
		parent.AppendChild(h)
		r.inline(h, b.text)
	case "code":
		pre := element("pre")
		code := element("code")
		if b.lang != "" {
			code.Attr = append(code.Attr, html.Attribute{Key: "class", Val: "language-" + b.lang})
		}
		text := strings.Join(b.code, "\n")
		if text != "" {
			text += "\n"
		}
		code.AppendChild(&html.Node{Type: html.TextNode, Data: text})
		pre.AppendChild(code)
		parent.AppendChild(pre)
	case "math":
		if r.st.opts.Math {
			div := element("div", "class", "math-block")
			div.AppendChild(&html.Node{Type: html.TextNode, Data: strings.TrimSpace(strings.Join(b.code, "\n"))})
			parent.AppendChild(div)
			return
		}
		pre := element("pre")
		code := element("code", "class", "language-math")
		code.AppendChild(&html.Node{Type: html.TextNode, Data: strings.Join(b.code, "\n")})
		pre.AppendChild(code)
		parent.AppendChild(pre)
	case "hr":
		parent.AppendChild(element("hr"))
	case "quote":
		q := element("blockquote")
		parent.AppendChild(q)
		r.blocks(q, b.children)
	case "list":
		r.list(parent, b)
	case "table":
		r.table(parent, b)
	case "html":
		r.htmlBlock(parent, b.html)
	case "item":
		r.blocks(parent, b.children)
	}
}

func (r *renderer) list(parent *html.Node, b *block) {
	tag := "ul"
	if b.ordered {
		tag = "ol"
	}
	el := element(tag)
	if b.ordered && b.start != 1 {
		el.Attr = append(el.Attr, html.Attribute{Key: "start", Val: itoa(b.start)})
	}
	parent.AppendChild(el)
	for _, item := range b.items {
		li := element("li")
		el.AppendChild(li)
		first := true
		for _, c := range item.children {
			if first && c.kind == "p" {
				text := c.text
				if m := taskRe.FindStringSubmatch(text); m != nil {
					if m[1] == " " {
						r.inline(li, "☐ ")
					} else {
						r.inline(li, "☑ ")
					}
					text = text[len(m[0]):]
					li.Attr = append(li.Attr, html.Attribute{Key: "class", Val: "task-list-item"})
				}
				r.inline(li, text)
				first = false
				continue
			}
			r.block(li, c)
			first = false
		}
	}
}

func (r *renderer) table(parent *html.Node, b *block) {
	tbl := element("table")
	parent.AppendChild(tbl)
	if len(b.header) > 0 {
		thead := element("thead")
		tbl.AppendChild(thead)
		tr := element("tr")
		thead.AppendChild(tr)
		for i, cell := range b.header {
			th := element("th")
			if align := cellAlign(b.aligns, i); align != "" {
				th.Attr = append(th.Attr, html.Attribute{Key: "style", Val: "text-align:" + align})
			}
			tr.AppendChild(th)
			r.inline(th, cell)
		}
	}
	tbody := element("tbody")
	tbl.AppendChild(tbody)
	for _, row := range b.rows {
		tr := element("tr")
		tbody.AppendChild(tr)
		for i := 0; i < len(b.header); i++ {
			td := element("td")
			if align := cellAlign(b.aligns, i); align != "" {
				td.Attr = append(td.Attr, html.Attribute{Key: "style", Val: "text-align:" + align})
			}
			tr.AppendChild(td)
			if i < len(row) {
				r.inline(td, row[i])
			}
		}
	}
}

func cellAlign(aligns []string, i int) string {
	if i < len(aligns) {
		return aligns[i]
	}
	return ""
}

func (r *renderer) htmlBlock(parent *html.Node, src string) {
	nodes, err := html.ParseFragment(strings.NewReader(src), &html.Node{
		Type:     html.ElementNode,
		Data:     "body",
		DataAtom: atom.Body,
	})
	if err != nil {
		p := element("p")
		parent.AppendChild(p)
		p.AppendChild(&html.Node{Type: html.TextNode, Data: src})
		return
	}
	for _, n := range nodes {
		if !cleanInlineHTML(n) {
			continue
		}
		parent.AppendChild(n)
	}
}

func (r *renderer) footnotes(parent *html.Node) {
	if len(r.st.footUsed) == 0 {
		return
	}
	parent.AppendChild(element("hr"))
	for i, label := range r.st.footUsed {
		num := i + 1
		lines := r.st.footDefs[label]
		p := element("p", "id", "fn-"+itoa(num))
		sup := element("sup")
		sup.AppendChild(&html.Node{Type: html.TextNode, Data: itoa(num)})
		p.AppendChild(sup)
		if text := strings.TrimSpace(strings.Join(lines, " ")); text != "" {
			p.AppendChild(&html.Node{Type: html.TextNode, Data: " "})
			r.inline(p, text)
		}
		parent.AppendChild(p)
	}
}

func (r *renderer) slug(text string) string {
	base := slugify(text)
	if base == "" {
		base = "section"
	}
	n := r.st.slugs[base]
	if n == 0 {
		r.st.slugs[base] = 1
		return base
	}
	for {
		candidate := base + "-" + itoa(n)
		if _, used := r.st.slugs[candidate]; !used {
			r.st.slugs[base] = n + 1
			r.st.slugs[candidate] = 1
			return candidate
		}
		n++
	}
}

func slugify(text string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(plainText(text)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			if space && b.Len() > 0 {
				b.WriteByte('-')
			}
			space = false
			b.WriteRune(r)
		case unicode.IsSpace(r):
			space = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *state) footNumber(label string) int {
	if n, ok := s.footNum[label]; ok {
		return n
	}
	n := len(s.footUsed) + 1
	s.footNum[label] = n
	s.footUsed = append(s.footUsed, label)
	s.usedFoot[label] = true
	return n
}
