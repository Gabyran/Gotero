package note

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

type seg struct {
	text  string
	marks string
	atom  bool
}

type canon struct {
	out  []string
	head string
	segs []seg
	open bool
	pre  int
}

func Canon(s string) string {
	nodes, attrs, _ := unwrap(s)
	var c canon
	for _, n := range nodes {
		c.block(n, "")
	}
	c.flush()
	var head []string
	for _, a := range attrs {
		head = append(head, a.Key+"="+a.Val)
	}
	sort.Strings(head)
	return norm.NFC.String(strings.Join(head, " ") + "\n" + strings.Join(c.out, "\n"))
}

func (c *canon) begin(head string) {
	c.flush()
	c.head, c.open = head, true
}

func (c *canon) flush() {
	if !c.open {
		return
	}
	segs := c.segs
	if c.pre == 0 {
		segs = tidy(segs)
	}
	var b strings.Builder
	b.WriteString(c.head + "|")
	for _, s := range segs {
		if s.atom {
			b.WriteString("{" + s.text + "}")
		} else {
			b.WriteString("[" + s.marks + "]" + s.text)
		}
	}
	c.out = append(c.out, b.String())
	c.head, c.segs, c.open = "", nil, false
}

func tidy(segs []seg) []seg {
	var out []seg
	for _, s := range segs {
		if s.atom {
			if s.text == "br" && len(out) > 0 && !out[len(out)-1].atom {
				out[len(out)-1].text = strings.TrimRight(out[len(out)-1].text, " ")
			}
			out = append(out, s)
			continue
		}
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.atom && last.text == "br" || !last.atom && strings.HasSuffix(last.text, " ") {
				s.text = strings.TrimLeft(s.text, " ")
			}
		} else {
			s.text = strings.TrimLeft(s.text, " ")
		}
		if s.text == "" {
			continue
		}
		if len(out) > 0 && !out[len(out)-1].atom && out[len(out)-1].marks == s.marks {
			out[len(out)-1].text += s.text
			continue
		}
		out = append(out, s)
	}
	for len(out) > 0 && !out[len(out)-1].atom {
		last := &out[len(out)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		out = out[:len(out)-1]
	}
	var keep []seg
	for _, s := range out {
		if s.atom || s.text != "" {
			keep = append(keep, s)
		}
	}
	return keep
}

func (c *canon) block(n *xhtml.Node, ctx string) {
	switch n.Type {
	case xhtml.TextNode:
		if !c.open && blank(n.Data) {
			return
		}
	case xhtml.ElementNode:
	default:
		return
	}
	if n.Type == xhtml.TextNode || inlineTag(n) {
		if !c.open {
			c.begin(ctx + "p")
		}
		c.inline(n, nil)
		return
	}
	switch n.DataAtom {
	case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		attrs, marks := blockAttrsAndMarks(n)
		c.begin(ctx + n.Data + attrs)
		c.inlines(n, marks)
		c.flush()
	case atom.Hr:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		c.out = append(c.out, ctx+"hr|")
	case atom.Table:
		if !c.table(n, ctx) {
			c.raw(n, ctx)
		}
	case atom.Pre:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		soleCode := soleElement(n, atom.Code)
		lang := ""
		useSoleCode := false
		if soleCode != nil {
			if len(soleCode.Attr) == 0 {
				useSoleCode = true
			} else if len(soleCode.Attr) == 1 && soleCode.Attr[0].Key == "class" {
				if l := codeLanguageOf(soleCode); l != "" {
					lang = l
					useSoleCode = true
				}
			}
		}
		if lang != "" {
			c.begin(ctx + "pre(" + lang + ")")
		} else {
			c.begin(ctx + "pre")
		}
		c.pre++
		if useSoleCode {
			c.inlines(soleCode, nil)
		} else {
			c.inlines(n, nil)
		}
		c.flush()
		c.pre--
	case atom.Blockquote:
		coKind := ""
		if len(n.Attr) == 1 && n.Attr[0].Key == "data-callout" {
			coKind = NormalizeCalloutKind(n.Attr[0].Val)
		}
		if len(n.Attr) > 0 && coKind == "" {
			c.raw(n, ctx)
			return
		}
		c.flush()
		prefix := ctx + "bq>"
		if coKind != "" {
			prefix = ctx + "bq(" + coKind + ")>"
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, prefix)
		}
		c.flush()
	case atom.Div:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, ctx)
		}
		c.flush()
	case atom.Ul, atom.Ol:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			c.block(k, ctx+n.Data+">")
		}
		c.flush()
	case atom.Li:
		if len(n.Attr) > 0 {
			c.raw(n, ctx)
			return
		}
		c.flush()
		start := len(c.out)
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			sub := ctx + "li>"
			if len(c.out) == start && !c.open {
				sub = ctx + "li^>"
			}
			c.block(k, sub)
		}
		c.flush()
		if len(c.out) == start {
			c.out = append(c.out, ctx+"li^>p|")
		}
	default:
		c.raw(n, ctx)
	}
}

func soleElement(parent *xhtml.Node, a atom.Atom) *xhtml.Node {
	var found *xhtml.Node
	for k := parent.FirstChild; k != nil; k = k.NextSibling {
		switch {
		case k.Type == xhtml.TextNode && blank(k.Data):
		case k.Type == xhtml.ElementNode && k.DataAtom == a && found == nil:
			found = k
		default:
			return nil
		}
	}
	return found
}

func (c *canon) table(tbl *xhtml.Node, ctx string) bool {
	if !tableAttrsSupported(tbl) {
		return false
	}
	var rows []tableRowData
	if !collectCanonTableRows(tbl, false, &rows) || len(rows) == 0 {
		return false
	}

	for _, r := range rows {
		for _, cell := range r.cells {
			if !cellSupported(cell) {
				return false
			}
		}
	}
	c.flush()
	for ri, r := range rows {
		kind := "td"
		if ri == 0 && r.header {
			kind = "th"
		}
		var parts []string
		for _, cell := range r.cells {
			var sub canon
			sub.open = true
			cellMarks := cellColorMarks(cell)
			sub.cellContent(cell, cellMarks)
			segs := tidy(sub.segs)
			var cb strings.Builder
			switch cellAlign(cell) {
			case richtext.AlignCenter:
				cb.WriteString("(c)")
			case richtext.AlignEnd:
				cb.WriteString("(r)")
			}
			for _, s := range segs {
				if s.atom {
					cb.WriteString("{" + s.text + "}")
				} else {
					cb.WriteString("[" + s.marks + "]" + s.text)
				}
			}
			parts = append(parts, cb.String())
		}
		c.out = append(c.out, ctx+"tbl:"+kind+"|"+strings.Join(parts, "\t"))
	}
	return true
}

func tableAttrsSupported(n *xhtml.Node) bool {
	for _, a := range n.Attr {
		switch a.Key {
		case "border", "cellpadding", "cellspacing", "width":
		case "style":
			for _, d := range strings.Split(normStyle(a.Val), "; ") {
				if d == "" {
					continue
				}
				name, _, _ := strings.Cut(d, ":")
				switch strings.TrimSpace(name) {
				case "border-collapse", "width", "border", "border-spacing", "table-layout":
				default:
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func collectCanonTableRows(n *xhtml.Node, inThead bool, out *[]tableRowData) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == xhtml.TextNode && blank(ch.Data) {
			continue
		}
		if ch.Type != xhtml.ElementNode {
			return false
		}
		switch ch.DataAtom {
		case atom.Thead:
			if len(ch.Attr) > 0 || !collectCanonTableRows(ch, true, out) {
				return false
			}
		case atom.Tbody, atom.Tfoot:
			if len(ch.Attr) > 0 || !collectCanonTableRows(ch, false, out) {
				return false
			}
		case atom.Colgroup, atom.Col:
			continue
		case atom.Tr:
			if len(ch.Attr) > 0 {
				return false
			}
			var cells []*xhtml.Node
			allTH := true
			for td := ch.FirstChild; td != nil; td = td.NextSibling {
				if td.Type == xhtml.TextNode && blank(td.Data) {
					continue
				}
				if td.Type != xhtml.ElementNode || (td.DataAtom != atom.Td && td.DataAtom != atom.Th) {
					return false
				}
				cells = append(cells, td)
				if td.DataAtom != atom.Th {
					allTH = false
				}
			}
			if len(cells) > 0 {
				*out = append(*out, tableRowData{header: inThead || allTH, cells: cells})
			}
		default:
			return false
		}
	}
	return true
}

func cellSupported(cell *xhtml.Node) bool {
	for _, a := range cell.Attr {
		switch a.Key {
		case "colspan", "rowspan":
			if strings.TrimSpace(a.Val) != "" && strings.TrimSpace(a.Val) != "1" {
				return false
			}
		case "width", "align":
		case "style":
			for _, d := range strings.Split(normStyle(a.Val), "; ") {
				if d == "" {
					continue
				}
				name, val, _ := strings.Cut(d, ":")
				name = strings.TrimSpace(name)
				val = strings.TrimSpace(val)
				switch name {
				case "text-align", "width", "vertical-align":
				case "color", "background-color", "background":
					if _, ok := parseCSSColor(val); !ok {
						return false
					}
				default:
					return false
				}
			}
		default:
			return false
		}
	}

	var walk func(*xhtml.Node) bool
	walk = func(x *xhtml.Node) bool {
		for ch := x.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type == xhtml.ElementNode {
				switch ch.DataAtom {
				case atom.Table, atom.Ul, atom.Ol, atom.Blockquote, atom.Pre:
					return false
				}
				if !walk(ch) {
					return false
				}
			}
		}
		return true
	}
	return walk(cell)
}

func cellColorMarks(cell *xhtml.Node) []string {
	var marks []string
	if st, ok := attrOf(cell, "style"); ok {
		for _, d := range strings.Split(normStyle(st), "; ") {
			switch {
			case strings.HasPrefix(d, "color: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
					marks = append(marks, "color="+formatCSSColor(col))
				}
			case strings.HasPrefix(d, "background-color: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
					marks = append(marks, "bg="+formatCSSColor(col))
				}
			case strings.HasPrefix(d, "background: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
					marks = append(marks, "bg="+formatCSSColor(col))
				}
			}
		}
	}
	return marks
}

func (c *canon) cellContent(n *xhtml.Node, marks []string) {
	hadBlock := false
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == xhtml.ElementNode && (ch.DataAtom == atom.P || ch.DataAtom == atom.Div) && len(ch.Attr) == 0 {
			if hadBlock || len(c.segs) > 0 {
				c.segs = append(c.segs, seg{text: "br", atom: true})
			}
			c.inlines(ch, marks)
			hadBlock = true
			continue
		}
		c.inline(ch, marks)
	}
}

func (c *canon) raw(n *xhtml.Node, ctx string) {
	c.flush()
	var b strings.Builder
	xhtml.Render(&b, n)
	c.out = append(c.out, ctx+"raw|"+b.String())
}

func blockAttrsAndMarks(n *xhtml.Node) (string, []string) {
	var parts []string
	var marks []string
	hasContent := hasVisibleText(n)
	for _, a := range n.Attr {
		v := a.Val
		if a.Key == "style" {
			var kept []string
			for _, d := range strings.Split(normStyle(v), "; ") {
				switch {
				case d == "", d == "text-align: left", d == "text-align: start":
				case hasContent && strings.HasPrefix(d, "color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
						marks = append(marks, "color="+formatCSSColor(col))
					} else {
						kept = append(kept, d)
					}
				case hasContent && strings.HasPrefix(d, "background-color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
					} else {
						kept = append(kept, d)
					}
				case hasContent && strings.HasPrefix(d, "background: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
					} else {
						kept = append(kept, d)
					}
				default:
					kept = append(kept, d)
				}
			}
			if len(kept) == 0 {
				continue
			}
			v = strings.Join(kept, "; ")
		}
		parts = append(parts, a.Key+"="+v)
	}
	if len(parts) == 0 {
		return "", marks
	}
	sort.Strings(parts)
	return "(" + strings.Join(parts, " ") + ")", marks
}

func hasVisibleText(n *xhtml.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == xhtml.TextNode && !blank(ch.Data) {
			return true
		}
		if ch.Type == xhtml.ElementNode && hasVisibleText(ch) {
			return true
		}
	}
	return false
}

func normStyle(s string) string {
	var out []string
	for _, d := range strings.Split(s, ";") {
		name, val, ok := strings.Cut(d, ":")
		if !ok {
			continue
		}
		out = append(out, strings.ToLower(strings.TrimSpace(name))+": "+strings.ToLower(strings.TrimSpace(val)))
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}

func inlineTag(n *xhtml.Node) bool {
	switch n.DataAtom {
	case atom.B, atom.Strong, atom.I, atom.Em, atom.Cite, atom.Dfn, atom.U, atom.Ins, atom.S, atom.Strike, atom.Del,
		atom.Sup, atom.Sub, atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var, atom.A, atom.Span, atom.Mark, atom.Font, atom.Br, atom.Img, atom.Input:
		return true
	}
	return false
}

func (c *canon) inlines(n *xhtml.Node, marks []string) {
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		c.inline(k, marks)
	}
}

func (c *canon) inline(n *xhtml.Node, marks []string) {
	switch n.Type {
	case xhtml.TextNode:
		text := n.Data
		if c.pre == 0 {
			text = collapse(text)
		}
		c.segs = append(c.segs, seg{text: text, marks: markKey(marks)})
		return
	case xhtml.ElementNode:
	default:
		return
	}
	if !inlineTag(n) {
		var b strings.Builder
		xhtml.Render(&b, n)
		c.segs = append(c.segs, seg{text: b.String(), atom: true})
		return
	}
	extra := func(allowed ...string) {
		for _, a := range n.Attr {
			ok := false
			for _, k := range allowed {
				ok = ok || a.Key == k
			}
			if !ok {
				marks = append(marks, n.Data+"["+a.Key+"="+a.Val+"]")
			}
		}
	}
	switch n.DataAtom {
	case atom.Br:
		c.segs = append(c.segs, seg{text: "br", atom: true})
		return
	case atom.Input:
		if strings.EqualFold(attrVal(n, "type"), "checkbox") {
			_, checked := attrOf(n, "checked")
			if checked {
				c.segs = append(c.segs, seg{text: "cb:1", atom: true})
			} else {
				c.segs = append(c.segs, seg{text: "cb:0", atom: true})
			}
			return
		}
		var b strings.Builder
		xhtml.Render(&b, n)
		c.segs = append(c.segs, seg{text: b.String(), atom: true})
		return
	case atom.Img:
		var parts []string
		for _, a := range n.Attr {
			parts = append(parts, a.Key+"="+a.Val)
		}
		sort.Strings(parts)
		c.segs = append(c.segs, seg{text: "img " + strings.Join(parts, " "), atom: true})
		return
	case atom.B, atom.Strong:
		marks = append(marks, "strong")
		extra()
	case atom.I, atom.Em, atom.Cite, atom.Dfn:
		marks = append(marks, "em")
		extra()
	case atom.U, atom.Ins:
		marks = append(marks, "u")
		extra()
	case atom.S, atom.Strike, atom.Del:
		marks = append(marks, "strike")
		extra()
	case atom.Sup, atom.Sub, atom.Code:
		marks = append(marks, n.Data)
		extra()
	case atom.Tt, atom.Kbd, atom.Samp, atom.Var:
		marks = append(marks, "code")
		extra()
	case atom.A:
		href, _ := attrOf(n, "href")
		marks = append(marks, "a="+strings.TrimSpace(href))
		extra("href", "rel", "target")
	case atom.Mark:
		hasBg := false
		for _, a := range n.Attr {
			if a.Key != "style" {
				marks = append(marks, "mark["+a.Key+"="+a.Val+"]")
				continue
			}
			for _, d := range strings.Split(normStyle(a.Val), "; ") {
				switch {
				case d == "":
				case strings.HasPrefix(d, "color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
						marks = append(marks, "color="+formatCSSColor(col))
					} else {
						marks = append(marks, "style["+d+"]")
					}
				case strings.HasPrefix(d, "background-color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
						hasBg = true
					} else {
						marks = append(marks, "style["+d+"]")
					}
				case strings.HasPrefix(d, "background: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
						hasBg = true
					} else {
						marks = append(marks, "style["+d+"]")
					}
				default:
					marks = append(marks, "style["+d+"]")
				}
			}
		}
		if !hasBg {
			marks = append(marks, "bg="+defaultMarkColorHex)
		}
	case atom.Font:
		for _, a := range n.Attr {
			if a.Key == "color" {
				if col, ok := parseCSSColor(a.Val); ok {
					marks = append(marks, "color="+formatCSSColor(col))
					continue
				}
			}
			marks = append(marks, "font["+a.Key+"="+a.Val+"]")
		}
	case atom.Span:
		for _, a := range n.Attr {
			if a.Key != "style" {
				marks = append(marks, "span["+a.Key+"="+a.Val+"]")
				continue
			}
			for _, d := range strings.Split(normStyle(a.Val), "; ") {
				switch {
				case d == "":
				case d == "text-decoration: line-through":
					marks = append(marks, "strike")
				case d == "text-decoration: underline":
					marks = append(marks, "u")
				case d == "font-weight: bold", d == "font-weight: 700":
					marks = append(marks, "strong")
				case d == "font-style: italic":
					marks = append(marks, "em")
				case strings.HasPrefix(d, "color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
						marks = append(marks, "color="+formatCSSColor(col))
					} else {
						marks = append(marks, "style["+d+"]")
					}
				case strings.HasPrefix(d, "background-color: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
					} else {
						marks = append(marks, "style["+d+"]")
					}
				case strings.HasPrefix(d, "background: "):
					if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
						marks = append(marks, "bg="+formatCSSColor(col))
					} else {
						marks = append(marks, "style["+d+"]")
					}
				default:
					marks = append(marks, "style["+d+"]")
				}
			}
		}
	}
	c.inlines(n, marks)
}

func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if isSpace(r) {
			if !space {
				b.WriteByte(' ')
			}
			space = true
			continue
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

func markKey(marks []string) string {
	set := map[string]bool{}
	for _, m := range marks {
		set[m] = true
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
