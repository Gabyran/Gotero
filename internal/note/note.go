package note

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

const (
	SchemaVersion = "9"
	maxVersion    = 10

	TagSup = "sup"
	TagSub = "sub"

	brID = "br"
)

type Note struct {
	Text         richtext.Text
	ReadOnly     bool
	Newer        bool
	attrs        []xhtml.Attribute
	version      string
	atoms        []*Atom
	hasDelimMath bool
}

func Parse(stored string) *Note {
	nodes, attrs, version := unwrap(stored)
	n := &Note{attrs: attrs, version: version}
	if v, err := strconv.Atoi(version); err == nil && v > maxVersion {
		n.ReadOnly, n.Newer = true, true
	}
	n.Text = n.parseNodes(nodes)
	if !n.ReadOnly && Canon(stored) != Canon(n.HTML(n.Text)) {
		if !n.hasDelimMath || Canon(normalizeMathHTML(stored)) != Canon(n.HTML(n.Text)) {
			n.ReadOnly = true
		}
	}
	return n
}

func unwrap(s string) ([]*xhtml.Node, []xhtml.Attribute, string) {
	body := &xhtml.Node{Type: xhtml.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := xhtml.ParseFragment(strings.NewReader(s), body)
	if err != nil {
		return nil, nil, ""
	}
	for {
		el := sole(nodes)
		if el == nil || el.DataAtom != atom.Div {
			return nodes, nil, ""
		}
		if v, ok := attrOf(el, "data-schema-version"); ok {
			var attrs []xhtml.Attribute
			for _, a := range el.Attr {
				if a.Key != "data-schema-version" {
					attrs = append(attrs, a)
				}
			}
			return children(el), attrs, v
		}
		if !hasClass(el, "zotero-note") {
			return nodes, nil, ""
		}
		nodes = children(el)
	}
}

func sole(nodes []*xhtml.Node) *xhtml.Node {
	var el *xhtml.Node
	for _, n := range nodes {
		switch {
		case n.Type == xhtml.TextNode && blank(n.Data):
		case n.Type == xhtml.ElementNode && el == nil:
			el = n
		default:
			return nil
		}
	}
	return el
}

func children(n *xhtml.Node) []*xhtml.Node {
	var out []*xhtml.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func attrOf(n *xhtml.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func hasClass(n *xhtml.Node, class string) bool {
	v, _ := attrOf(n, "class")
	for _, c := range strings.Fields(v) {
		if c == class {
			return true
		}
	}
	return false
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f'
}

func blank(s string) bool {
	return strings.TrimFunc(s, isSpace) == ""
}

func trimEnd(p *richtext.Paragraph) {
	for n := len(p.Runs); n > 0; n = len(p.Runs) {
		p.Runs[n-1].Text = strings.TrimRight(p.Runs[n-1].Text, " ")
		if p.Runs[n-1].Text != "" {
			return
		}
		p.Runs = p.Runs[:n-1]
	}
}

func (n *Note) HTML(t richtext.Text) string {
	var ps []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		ps = append(ps, p)
	}
	if len(ps) == 0 || len(ps) == 1 && len(ps[0].Runs) == 0 && plain(ps[0].Style) {
		return ""
	}
	attrs := append([]xhtml.Attribute{}, n.attrs...)
	version := n.version
	if version == "" {
		version = SchemaVersion
	}
	attrs = append(attrs, xhtml.Attribute{Key: "data-schema-version", Val: version})
	sort.SliceStable(attrs, func(i, j int) bool { return attrs[i].Key < attrs[j].Key })
	var b strings.Builder
	b.WriteString("<div")
	for _, a := range attrs {
		fmt.Fprintf(&b, ` %s="%s"`, a.Key, escAttr(a.Val))
	}
	b.WriteString(">")
	writeBlocks(&b, ps)
	b.WriteString("</div>")
	return norm.NFC.String(b.String())
}

func plain(st richtext.ParagraphStyle) bool {
	st.ID = ""
	return st == richtext.ParagraphStyle{}
}

func same(a, b richtext.ParagraphStyle) bool {
	a.ID, b.ID = "", ""
	return a == b
}

func isHRParagraph(p richtext.Paragraph) bool {
	if len(p.Runs) != 1 {
		return false
	}
	a, ok := AtomOf(p.Runs[0].Attributes.Attachment)
	return ok && a.Kind == AtomHR
}

func isBlockMathParagraph(p richtext.Paragraph) bool {
	if len(p.Runs) != 1 {
		return false
	}
	a, ok := AtomOf(p.Runs[0].Attributes.Attachment)
	return ok && a.Kind == AtomMath && a.Block
}

func sameTableBlock(a, b richtext.ParagraphStyle) bool {
	if a.Row == richtext.NoRow || b.Row != richtext.BodyRow {
		return false
	}
	if b.ID == tableStartID {
		return false
	}
	return a.Quote == b.Quote && a.QuoteDepth == b.QuoteDepth && a.Indent == b.Indent
}

func writeBlocks(b *strings.Builder, ps []richtext.Paragraph) {
	for i := 0; i < len(ps); {
		st := ps[i].Style
		j := i + 1
		switch {
		case st.Quote:
			coKind := CalloutOf(st)
			for j < len(ps) && ps[j].Style.Quote && CalloutOf(ps[j].Style) == coKind {
				j++
			}
			inner := make([]richtext.Paragraph, j-i)
			for k := range inner {
				inner[k] = ps[i+k]
				d := inner[k].Style.QuoteDepth
				if d > 1 {
					inner[k].Style.QuoteDepth = d - 1
				} else {
					inner[k].Style.Quote = false
					inner[k].Style.QuoteDepth = 0
				}
				if coKind != "" {
					inner[k].Style = WithCallout(inner[k].Style, "")
				}
			}
			if coKind != "" {
				b.WriteString(`<blockquote data-callout="` + escAttr(coKind) + `">` + "\n")
			} else {
				b.WriteString("<blockquote>\n")
			}
			writeBlocks(b, inner)
			b.WriteString("</blockquote>\n")
		case st.Row != richtext.NoRow:
			for j < len(ps) && sameTableBlock(st, ps[j].Style) {
				j++
			}
			writeTable(b, ps[i:j])
		case st.List != richtext.NoList:
			for j < len(ps) && ps[j].Style.List != richtext.NoList {
				j++
			}
			for k := i; k < j; {
				k += writeList(b, ps[k:j])
			}
		case st.CodeBlock:
			lang := sanitizeCodeLang(st.CodeInfo)
			for j < len(ps) && ps[j].Style.CodeBlock && sanitizeCodeLang(ps[j].Style.CodeInfo) == lang && ps[j].Style.List == richtext.NoList && ps[j].Style.Quote == st.Quote {
				j++
			}
			if lang != "" {
				b.WriteString(`<pre><code class="language-` + escAttr(lang) + `">`)
			} else {
				b.WriteString("<pre>")
			}
			for k := i; k < j; k++ {
				if k > i {
					b.WriteString("\n")
				}
				for _, r := range ps[k].Runs {
					escText(b, r.Text)
				}
			}
			if lang != "" {
				b.WriteString("</code></pre>\n")
			} else {
				b.WriteString("</pre>\n")
			}
		case isHRParagraph(ps[i]):
			b.WriteString("<hr>\n")
		case isBlockMathParagraph(ps[i]):
			a, _ := AtomOf(ps[i].Runs[0].Attributes.Attachment)
			b.WriteString(a.HTML)
			b.WriteByte('\n')
		default:
			for j < len(ps) && ps[j].Style.ID == brID && same(ps[j].Style, st) {
				j++
			}
			tag := "p"
			if st.Heading > 0 {
				tag = fmt.Sprintf("h%d", min(st.Heading, 6))
			}
			b.WriteString("<" + tag + alignAttr(st.Align) + ">")
			writeSegments(b, ps[i:j])
			b.WriteString("</" + tag + ">\n")
		}
		i = j
	}
}

func splitRunsByRune(runs []richtext.Run, sep rune) [][]richtext.Run {
	parts := [][]richtext.Run{nil}
	ssep := string(sep)
	for _, r := range runs {
		if r.Attributes.Attachment != nil {
			parts[len(parts)-1] = append(parts[len(parts)-1], r)
			continue
		}
		for {
			part, rest, cut := strings.Cut(r.Text, ssep)
			if part != "" {
				parts[len(parts)-1] = append(parts[len(parts)-1], richtext.Run{Text: part, Attributes: r.Attributes})
			}
			if !cut {
				break
			}
			parts = append(parts, nil)
			r.Text = rest
		}
	}
	return parts
}

func tableColAlignAttr(cols string, idx int) string {
	if idx < len(cols) {
		switch cols[idx] {
		case 'c':
			return ` style="text-align: center"`
		case 'r':
			return ` style="text-align: right"`
		}
	}
	return ""
}

func writeTableRow(b *strings.Builder, p richtext.Paragraph, cellTag string, ncols int, cols string) {
	cells := splitRunsByRune(p.Runs, richtext.CellSeparator)
	b.WriteString("<tr>\n")
	for ci := 0; ci < ncols; ci++ {
		b.WriteString("<" + cellTag + tableColAlignAttr(cols, ci) + ">")
		if ci < len(cells) {
			lines := splitRunsByRune(cells[ci], richtext.CellLineBreak)
			for li, line := range lines {
				if li > 0 {
					b.WriteString("<br>")
				}
				writeRuns(b, line)
			}
		}
		b.WriteString("</" + cellTag + ">\n")
	}
	b.WriteString("</tr>\n")
}

func writeTable(b *strings.Builder, rows []richtext.Paragraph) {
	if len(rows) == 0 {
		return
	}
	cols := rows[0].Style.Columns
	ncols := len(cols)
	for _, r := range rows {
		if n := len(splitRunsByRune(r.Runs, richtext.CellSeparator)); n > ncols {
			ncols = n
		}
	}
	if ncols == 0 {
		ncols = 1
	}
	b.WriteString("<table>\n")
	startBody := 0
	if rows[0].Style.Row == richtext.HeaderRow {
		b.WriteString("<thead>\n")
		writeTableRow(b, rows[0], "th", ncols, cols)
		b.WriteString("</thead>\n")
		startBody = 1
	}
	if startBody < len(rows) {
		b.WriteString("<tbody>\n")
		for _, r := range rows[startBody:] {
			writeTableRow(b, r, "td", ncols, cols)
		}
		b.WriteString("</tbody>\n")
	}
	b.WriteString("</table>\n")
}

func alignAttr(a richtext.Alignment) string {
	switch a {
	case richtext.AlignCenter:
		return ` style="text-align: center"`
	case richtext.AlignEnd:
		return ` style="text-align: right"`
	}
	return ""
}

func listKind(st richtext.ParagraphStyle) richtext.ListKind {
	if st.List == richtext.Numbers {
		return richtext.Numbers
	}
	return richtext.Bullets
}

func writeList(b *strings.Builder, ps []richtext.Paragraph) int {
	base, kind := ps[0].Style.Indent, listKind(ps[0].Style)
	tag := "ul"
	if kind == richtext.Numbers {
		tag = "ol"
	}
	b.WriteString("<" + tag + ">\n")
	i := 0
	for i < len(ps) && ps[i].Style.Indent >= base {
		if i > 0 && (ps[i].Style.Indent == base && listKind(ps[i].Style) != kind) {
			break
		}
		start := i
		i++
		for i < len(ps) && ps[i].Style.ID == brID && same(ps[i].Style, ps[start].Style) {
			i++
		}
		b.WriteString("<li>\n")
		checkbox := ""
		if ps[start].Style.List == richtext.Tasks {
			if ps[start].Style.Checked {
				checkbox = `<input type="checkbox" checked> `
			} else {
				checkbox = `<input type="checkbox"> `
			}
		}
		if i < len(ps) && ps[i].Style.Indent > base {
			b.WriteString("<p>")
			b.WriteString(checkbox)
			writeSegments(b, ps[start:i])
			b.WriteString("</p>\n")
			for i < len(ps) && ps[i].Style.Indent > base {
				i += writeList(b, ps[i:])
			}
		} else {
			b.WriteString(checkbox)
			writeSegments(b, ps[start:i])
			b.WriteString("\n")
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</" + tag + ">\n")
	return i
}

func writeSegments(b *strings.Builder, ps []richtext.Paragraph) {
	for k, p := range ps {
		if k > 0 {
			b.WriteString("<br>")
		}
		writeRuns(b, p.Runs)
	}
}

type mark struct{ open, close string }

func marksOf(a richtext.Attributes) []mark {
	var ms []mark
	if class, data, ok := ParseAnnotationTag(a.Tag); ok {
		ms = append(ms, mark{`<span class="` + escAttr(class) + `" data-annotation="` + escAttr(data) + `">`, "</span>"})
	}
	if a.Color.A > 0 || a.Background.A > 0 {
		var parts []string
		if a.Color.A > 0 {
			parts = append(parts, "color: "+formatCSSColor(a.Color))
		}
		if a.Background.A > 0 {
			parts = append(parts, "background-color: "+formatCSSColor(a.Background))
		}
		ms = append(ms, mark{`<span style="` + strings.Join(parts, "; ") + `">`, "</span>"})
	}
	if a.Bold() {
		ms = append(ms, mark{"<strong>", "</strong>"})
	}
	if a.Italic {
		ms = append(ms, mark{"<em>", "</em>"})
	}
	if a.Underline {
		ms = append(ms, mark{"<u>", "</u>"})
	}
	if a.Strikethrough {
		ms = append(ms, mark{`<span style="text-decoration: line-through">`, "</span>"})
	}
	switch a.Tag {
	case TagSup:
		ms = append(ms, mark{"<sup>", "</sup>"})
	case TagSub:
		ms = append(ms, mark{"<sub>", "</sub>"})
	}
	if a.Link != "" {
		ms = append(ms, mark{`<a href="` + escAttr(a.Link) + `" rel="noopener noreferrer nofollow">`, "</a>"})
	}
	if a.Code {
		ms = append(ms, mark{"<code>", "</code>"})
	}
	return ms
}

func writeRuns(b *strings.Builder, runs []richtext.Run) {
	var open []mark
	for _, r := range runs {
		ms := marksOf(r.Attributes)
		_, isAtom := AtomOf(r.Attributes.Attachment)
		if r.Attributes.Attachment != nil && !isAtom {
			ms = nil
		}
		k := 0
		for k < len(open) && k < len(ms) && open[k] == ms[k] {
			k++
		}
		for j := len(open) - 1; j >= k; j-- {
			b.WriteString(open[j].close)
		}
		for _, m := range ms[k:] {
			b.WriteString(m.open)
		}
		open = ms
		if x, ok := AtomOf(r.Attributes.Attachment); ok {
			b.WriteString(x.HTML)
			continue
		}
		if at := r.Attributes.Attachment; at != nil {
			fmt.Fprintf(b, `<img alt="%s" src="%s">`, escAttr(at.Name), escAttr(at.URL))
			continue
		}
		escText(b, r.Text)
	}
	for j := len(open) - 1; j >= 0; j-- {
		b.WriteString(open[j].close)
	}
}

func escText(b *strings.Builder, s string) {
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '\u00a0':
			b.WriteString("&nbsp;")
		default:
			b.WriteRune(r)
		}
	}
}

func escAttr(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		case '\u00a0':
			b.WriteString("&nbsp;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
