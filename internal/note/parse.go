package note

import (
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	hrID         = "hr"
	mathBlockID  = "math"
	tableStartID = "tbl"
)

type htmlParser struct {
	note     *Note
	paras    []richtext.Paragraph
	cur      richtext.Paragraph
	started  bool
	space    bool
	style    richtext.ParagraphStyle
	lists    []richtext.ListKind
	pre      int
	inCell   bool
	cellRuns []richtext.Run
	cellSep  bool
}

func (n *Note) parseNodes(nodes []*xhtml.Node) richtext.Text {
	p := &htmlParser{note: n, space: true}
	p.walkNodes(nodes, richtext.Attributes{})
	p.flush()
	if len(p.paras) == 0 {
		return richtext.Text{}
	}
	return richtext.TextOf(p.paras...)
}

func (p *htmlParser) walkNodes(nodes []*xhtml.Node, a richtext.Attributes) {
	for i := 0; i < len(nodes); {
		if p.pre == 0 && !p.inCell {
			if latex, end, ok := matchMultiParaBlockMath(nodes, i); ok {
				p.note.hasDelimMath = true
				p.addBlockMathAtom(newMathAtom(latex, true, ""))
				i = end
				continue
			}
			if latex, ok := extractSingleParaBlockMath(nodes[i]); ok {
				p.note.hasDelimMath = true
				p.addBlockMathAtom(newMathAtom(latex, true, ""))
				i++
				continue
			}
		}
		p.walk(nodes[i], a)
		i++
	}
}

func (p *htmlParser) begin() {
	if !p.started {
		p.cur = richtext.Paragraph{Style: p.style}
		p.started = true
	}
}

func (p *htmlParser) flush() {
	if !p.started {
		return
	}
	if p.pre == 0 {
		trimEnd(&p.cur)
	}
	p.paras = append(p.paras, p.cur)
	p.cur, p.started, p.space = richtext.Paragraph{}, false, true
}

func (p *htmlParser) appendRun(r richtext.Run) {
	if p.inCell {
		if r.Text == "" {
			return
		}
		if n := len(p.cellRuns); n > 0 && r.Attributes.Attachment == nil && p.cellRuns[n-1].Attributes == r.Attributes {
			p.cellRuns[n-1].Text += r.Text
			return
		}
		p.cellRuns = append(p.cellRuns, r)
		return
	}
	p.begin()
	if r.Text == "" {
		return
	}
	if n := len(p.cur.Runs); n > 0 && r.Attributes.Attachment == nil && p.cur.Runs[n-1].Attributes == r.Attributes {
		p.cur.Runs[n-1].Text += r.Text
		return
	}
	p.cur.Runs = append(p.cur.Runs, r)
}

func (p *htmlParser) addText(s string, a richtext.Attributes) {
	if p.pre > 0 {
		for i, line := range strings.Split(s, "\n") {
			if i > 0 {
				p.begin()
				p.flush()
			}
			p.begin()
			if line != "" {
				p.appendRun(richtext.Run{Text: line, Attributes: a})
			}
		}
		return
	}
	var b strings.Builder
	for _, r := range s {
		if isSpace(r) {
			if !p.space {
				b.WriteByte(' ')
				p.space = true
			}
			continue
		}
		b.WriteRune(r)
		p.space = false
	}
	if b.Len() == 0 {
		return
	}
	txt := b.String()
	endSpace := p.space
	if p.pre == 0 && !a.Code {
		tokens := SplitMathTokens(txt)
		hasMath := false
		for _, tok := range tokens {
			if tok.Math {
				hasMath = true
				break
			}
		}
		if hasMath {
			p.note.hasDelimMath = true
			lastPlain := false
			for _, tok := range tokens {
				if !tok.Math {
					p.appendPlainText(tok.Text, a)
					lastPlain = true
					continue
				}
				lastPlain = false
				if tok.Block && !p.inCell {
					p.addBlockMathAtom(newMathAtom(tok.Text, true, ""))
					continue
				}
				p.addAtom(newMathAtom(tok.Text, tok.Block, ""), a)
			}
			if lastPlain {
				p.space = endSpace
			}
			return
		}
	}
	p.appendPlainText(txt, a)
}

func (p *htmlParser) appendPlainText(txt string, a richtext.Attributes) {
	if p.inCell {
		if len(p.cellRuns) == 0 || strings.HasSuffix(p.cellRuns[len(p.cellRuns)-1].Text, string(richtext.CellLineBreak)) {
			txt = strings.TrimLeft(txt, " ")
		}
		if txt == "" {
			return
		}
		p.appendRun(richtext.Run{Text: txt, Attributes: a})
		return
	}
	if !p.started || len(p.cur.Runs) == 0 {
		txt = strings.TrimLeft(txt, " ")
		if txt == "" {
			return
		}
	}
	p.begin()
	p.appendRun(richtext.Run{Text: txt, Attributes: a})
}

func (p *htmlParser) addBlockMathAtom(at *Atom) {
	if p.started && len(p.cur.Runs) == 0 {
		p.started = false
	} else {
		p.flush()
	}
	saved := p.style
	p.style = richtext.ParagraphStyle{ID: mathBlockID, Quote: saved.Quote, QuoteDepth: saved.QuoteDepth}
	p.begin()
	p.addAtom(at, richtext.Attributes{})
	p.flush()
	p.style = saved
	p.space = true
}

func (p *htmlParser) addAtom(at *Atom, a richtext.Attributes) {
	p.note.atoms = append(p.note.atoms, at)
	x := a
	x.Attachment = &richtext.Attachment{Name: at.Label, Width: at.Width, Height: at.Height, Data: at}
	p.appendRun(richtext.Run{Text: string(richtext.ObjectReplacement), Attributes: x})
	p.space = false
}

func (p *htmlParser) walk(n *xhtml.Node, a richtext.Attributes) {
	switch n.Type {
	case xhtml.TextNode:
		if !p.inCell && !p.started && p.pre == 0 && blank(n.Data) {
			return
		}
		p.addText(n.Data, a)
		return
	case xhtml.ElementNode:
	default:
		return
	}

	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Head, atom.Title, atom.Template, atom.Noscript:
		return
	case atom.Hr:
		if p.inCell {
			p.cellBreak()
			return
		}
		p.flush()
		saved := p.style
		p.style = richtext.ParagraphStyle{ID: hrID, Quote: saved.Quote, QuoteDepth: saved.QuoteDepth}
		p.begin()
		p.addAtom(atomOf(n), richtext.Attributes{})
		p.flush()
		p.style = saved
		return
	case atom.Table:
		if p.inCell {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				p.walk(c, a)
			}
			return
		}
		p.parseTable(n, a)
		return
	}

	if at := atomOf(n); at != nil {
		if at.Kind == AtomMath && renderRaw(n) != at.HTML {
			p.note.hasDelimMath = true
		}
		if at.Kind == AtomMath && at.Block && !p.inCell {
			p.addBlockMathAtom(at)
			return
		}
		p.addAtom(at, a)
		return
	}

	if n.DataAtom == atom.Br {
		if p.inCell {
			p.cellBreak()
			return
		}
		p.begin()
		trimEnd(&p.cur)
		p.paras = append(p.paras, p.cur)
		st := p.cur.Style
		st.ID = brID
		p.cur = richtext.Paragraph{Style: st}
		p.started = true
		p.space = true
		return
	}

	if n.DataAtom == atom.Input {
		if strings.EqualFold(attrVal(n, "type"), "checkbox") && !p.inCell {
			p.begin()
			p.cur.Style.List = richtext.Tasks
			_, checked := attrOf(n, "checked")
			p.cur.Style.Checked = checked
			p.space = true
		}
		return
	}

	if p.inCell {
		p.walkInCell(n, a)
		return
	}

	saved := p.style
	switch n.DataAtom {
	case atom.B, atom.Strong:
		a.Weight = 700
	case atom.I, atom.Em, atom.Cite, atom.Dfn:
		a.Italic = true
	case atom.U, atom.Ins:
		a.Underline = true
	case atom.S, atom.Strike, atom.Del:
		a.Strikethrough = true
	case atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var:
		if p.pre == 0 {
			a.Code = true
		}
	case atom.Sup:
		a.Tag = TagSup
	case atom.Sub:
		a.Tag = TagSub
	case atom.A:
		if href, ok := attrOf(n, "href"); ok {
			a.Link = strings.TrimSpace(href)
		}
	case atom.Mark:
		if col, ok := parseCSSColor(defaultMarkColorHex); ok {
			a.Background = col
		}
		if st, ok := attrOf(n, "style"); ok {
			a = applyInlineStyle(st, a)
		}
	case atom.Font:
		if c, ok := attrOf(n, "color"); ok {
			if col, ok := parseCSSColor(c); ok {
				a.Color = col
			}
		}
	case atom.Span:
		if tag, ok := annotationSpan(n); ok {
			a.Tag = tag
		} else if st, ok := attrOf(n, "style"); ok {
			a = applyInlineStyle(st, a)
		}
	case atom.Ul, atom.Ol:
		p.flush()
		kind := richtext.Bullets
		if n.DataAtom == atom.Ol {
			kind = richtext.Numbers
		}
		p.lists = append(p.lists, kind)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		p.lists = p.lists[:len(p.lists)-1]
		p.flush()
		p.style = saved
		return
	case atom.Li:
		p.flush()
		kind := richtext.Bullets
		if k := len(p.lists); k > 0 {
			kind = p.lists[k-1]
		}
		p.style = richtext.ParagraphStyle{
			List:       kind,
			Indent:     max(len(p.lists)-1, 0),
			Align:      saved.Align,
			Quote:      saved.Quote,
			QuoteDepth: saved.QuoteDepth,
		}
		startCount := len(p.paras)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		if len(p.paras) == startCount && !p.started {
			p.begin()
		}
		p.flush()
		p.style = saved
		return
	case atom.Blockquote:
		p.flush()
		st := saved
		if st.Quote {
			d := st.QuoteDepth
			if d <= 0 {
				d = 1
			}
			st.QuoteDepth = d + 1
		}
		st.Quote = true
		if !saved.Quote {
			if co, ok := attrOf(n, "data-callout"); ok {
				if kind := NormalizeCalloutKind(co); kind != "" {
					st = WithCallout(st, kind)
				}
			}
		}
		p.style = st
		p.walkNodes(children(n), a)
		p.flush()
		p.style = saved
		return
	case atom.Pre:
		p.flush()
		lang := ""
		if soleCode := soleElement(n, atom.Code); soleCode != nil {
			lang = codeLanguageOf(soleCode)
		}
		p.style = richtext.ParagraphStyle{
			CodeBlock:  true,
			CodeInfo:   lang,
			Indent:     saved.Indent,
			Quote:      saved.Quote,
			QuoteDepth: saved.QuoteDepth,
		}
		p.pre++
		p.begin()
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		p.pre--
		p.flush()
		p.style = saved
		return
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		p.flush()
		st := richtext.ParagraphStyle{
			Heading:    int(n.Data[1] - '0'),
			Align:      saved.Align,
			Quote:      saved.Quote,
			QuoteDepth: saved.QuoteDepth,
		}
		st, a = applyBlockStyle(n, st, a)
		p.style = st
		p.begin()
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		p.flush()
		p.style = saved
		return
	case atom.P:
		p.flush()
		st := saved
		st, a = applyBlockStyle(n, st, a)
		p.style = st
		p.begin()
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		p.flush()
		p.style = saved
		return
	case atom.Div, atom.Section, atom.Article, atom.Header, atom.Footer, atom.Main, atom.Aside, atom.Nav, atom.Figure, atom.Figcaption:
		p.flush()
		st := saved
		st, a = applyBlockStyle(n, st, a)
		p.style = st
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		p.flush()
		p.style = saved
		return
	}

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		p.walk(c, a)
	}
}

func (p *htmlParser) walkInCell(n *xhtml.Node, a richtext.Attributes) {
	switch n.DataAtom {
	case atom.B, atom.Strong:
		a.Weight = 700
	case atom.I, atom.Em, atom.Cite, atom.Dfn:
		a.Italic = true
	case atom.U, atom.Ins:
		a.Underline = true
	case atom.S, atom.Strike, atom.Del:
		a.Strikethrough = true
	case atom.Code, atom.Tt, atom.Kbd, atom.Samp, atom.Var:
		a.Code = true
	case atom.Sup:
		a.Tag = TagSup
	case atom.Sub:
		a.Tag = TagSub
	case atom.A:
		if href, ok := attrOf(n, "href"); ok {
			a.Link = strings.TrimSpace(href)
		}
	case atom.Mark:
		if col, ok := parseCSSColor(defaultMarkColorHex); ok {
			a.Background = col
		}
		if st, ok := attrOf(n, "style"); ok {
			a = applyInlineStyle(st, a)
		}
	case atom.Font:
		if c, ok := attrOf(n, "color"); ok {
			if col, ok := parseCSSColor(c); ok {
				a.Color = col
			}
		}
	case atom.Span:
		if tag, ok := annotationSpan(n); ok {
			a.Tag = tag
		} else if st, ok := attrOf(n, "style"); ok {
			a = applyInlineStyle(st, a)
		}
	case atom.P, atom.Div, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Li, atom.Blockquote:
		if len(p.cellRuns) > 0 && !p.cellSep {
			p.cellBreak()
		}
		if st, ok := attrOf(n, "style"); ok {
			a = applyInlineStyle(st, a)
		}
		p.cellSep = false
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			p.walk(c, a)
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		p.walk(c, a)
	}
}

func (p *htmlParser) cellBreak() {
	trimRunsEnd(&p.cellRuns)
	p.cellRuns = append(p.cellRuns, richtext.Run{Text: string(richtext.CellLineBreak)})
	p.space = true
	p.cellSep = true
}

func trimRunsEnd(runs *[]richtext.Run) {
	for n := len(*runs); n > 0; n = len(*runs) {
		r := &(*runs)[n-1]
		if r.Attributes.Attachment != nil || r.Text == string(richtext.CellLineBreak) {
			return
		}
		r.Text = strings.TrimRight(r.Text, " ")
		if r.Text != "" {
			return
		}
		*runs = (*runs)[:n-1]
	}
}

type tableRowData struct {
	header bool
	cells  []*xhtml.Node
}

func collectTableRows(n *xhtml.Node, inThead bool, out *[]tableRowData) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.Thead:
			collectTableRows(c, true, out)
		case atom.Tbody, atom.Tfoot:
			collectTableRows(c, false, out)
		case atom.Tr:
			var cells []*xhtml.Node
			allTH := true
			for td := c.FirstChild; td != nil; td = td.NextSibling {
				if td.Type == xhtml.ElementNode && (td.DataAtom == atom.Td || td.DataAtom == atom.Th) {
					cells = append(cells, td)
					if td.DataAtom != atom.Th {
						allTH = false
					}
				}
			}
			if len(cells) > 0 {
				*out = append(*out, tableRowData{header: inThead || allTH, cells: cells})
			}
		}
	}
}

func (p *htmlParser) parseTable(tbl *xhtml.Node, base richtext.Attributes) {
	p.flush()
	var rows []tableRowData
	collectTableRows(tbl, false, &rows)
	if len(rows) == 0 {
		return
	}
	ncols := 0
	for _, r := range rows {
		if len(r.cells) > ncols {
			ncols = len(r.cells)
		}
	}
	aligns := make([]byte, ncols)
	for i := range aligns {
		aligns[i] = '-'
	}
	for _, r := range rows {
		for ci, cell := range r.cells {
			if aligns[ci] != '-' {
				continue
			}
			switch cellAlign(cell) {
			case richtext.AlignCenter:
				aligns[ci] = 'c'
			case richtext.AlignEnd:
				aligns[ci] = 'r'
			}
		}
	}
	cols := string(aligns)
	saved := p.style
	for ri, r := range rows {
		rowKind := richtext.BodyRow
		rowID := ""
		if ri == 0 {
			if r.header {
				rowKind = richtext.HeaderRow
			} else {
				rowID = tableStartID
			}
		}
		var rowRuns []richtext.Run
		for ci := 0; ci < ncols; ci++ {
			if ci > 0 {
				rowRuns = append(rowRuns, richtext.Run{Text: string(richtext.CellSeparator)})
			}
			if ci >= len(r.cells) {
				continue
			}
			cell := r.cells[ci]
			cellAttr := base
			if st, ok := attrOf(cell, "style"); ok {
				cellAttr = applyInlineStyle(st, cellAttr)
			}
			p.inCell = true
			p.cellRuns = nil
			p.cellSep = true
			p.space = true
			for ch := cell.FirstChild; ch != nil; ch = ch.NextSibling {
				p.walk(ch, cellAttr)
			}
			trimRunsEnd(&p.cellRuns)
			rowRuns = append(rowRuns, p.cellRuns...)
			p.inCell = false
			p.cellRuns = nil
		}
		st := richtext.ParagraphStyle{
			Row:        rowKind,
			Columns:    cols,
			Quote:      saved.Quote,
			QuoteDepth: saved.QuoteDepth,
			Indent:     saved.Indent,
			ID:         rowID,
		}
		p.paras = append(p.paras, richtext.Paragraph{Style: st, Runs: rowRuns})
	}
	p.space = true
}

func cellAlign(n *xhtml.Node) richtext.Alignment {
	if st, ok := attrOf(n, "style"); ok {
		for _, d := range strings.Split(normStyle(st), "; ") {
			switch d {
			case "text-align: center":
				return richtext.AlignCenter
			case "text-align: right", "text-align: end":
				return richtext.AlignEnd
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(attrVal(n, "align"))) {
	case "center":
		return richtext.AlignCenter
	case "right":
		return richtext.AlignEnd
	}
	return richtext.AlignStart
}

func attrVal(n *xhtml.Node, key string) string {
	v, _ := attrOf(n, key)
	return v
}

func applyInlineStyle(style string, a richtext.Attributes) richtext.Attributes {
	for _, d := range strings.Split(normStyle(style), "; ") {
		switch {
		case d == "":
		case d == "text-decoration: line-through":
			a.Strikethrough = true
		case d == "text-decoration: underline":
			a.Underline = true
		case d == "font-weight: bold", d == "font-weight: 700":
			a.Weight = 700
		case d == "font-style: italic":
			a.Italic = true
		case strings.HasPrefix(d, "color: "):
			if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
				a.Color = col
			}
		case strings.HasPrefix(d, "background-color: "):
			if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
				a.Background = col
			}
		case strings.HasPrefix(d, "background: "):
			if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
				a.Background = col
			}
		}
	}
	return a
}

func applyBlockStyle(n *xhtml.Node, st richtext.ParagraphStyle, a richtext.Attributes) (richtext.ParagraphStyle, richtext.Attributes) {
	if raw, ok := attrOf(n, "style"); ok {
		for _, d := range strings.Split(normStyle(raw), "; ") {
			switch {
			case d == "text-align: center":
				st.Align = richtext.AlignCenter
			case d == "text-align: right", d == "text-align: end":
				st.Align = richtext.AlignEnd
			case strings.HasPrefix(d, "color: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "color: ")); ok {
					a.Color = col
				}
			case strings.HasPrefix(d, "background-color: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "background-color: ")); ok {
					a.Background = col
				}
			case strings.HasPrefix(d, "background: "):
				if col, ok := parseCSSColor(strings.TrimPrefix(d, "background: ")); ok {
					a.Background = col
				}
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(attrVal(n, "align"))) {
	case "center":
		st.Align = richtext.AlignCenter
	case "right":
		st.Align = richtext.AlignEnd
	}
	return st, a
}
