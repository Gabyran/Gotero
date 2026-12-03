package docx

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type relationship struct {
	target   string
	external bool
}

type footRef struct {
	num    int
	id     string
	anchor string
	x      *xnode
}

type listCtx struct {
	el    *html.Node
	kind  string
	typ   string
	numID int
	last  *html.Node
}

type builder struct {
	d    *Document
	ss   *styleSheet
	nr   *numberer
	base int

	body   *html.Node
	parent *html.Node

	rels map[string]relationship

	footnotes map[string]*xnode
	endnotes  map[string]*xnode
	footOrder []footRef
	endOrder  []footRef

	headings int
	bookmark map[string]bool
	lists    []*listCtx
	fields   []bool

	pageBreak bool
	boxes     []*xnode
}

func (d *Document) build() error {
	docRoot, err := d.readXML("word/document.xml")
	if err != nil {
		return ErrCorrupt
	}
	stylesRoot, _ := d.readXML("word/styles.xml")
	numberRoot, _ := d.readXML("word/numbering.xml")
	propsRoot, _ := d.readXML("docProps/core.xml")
	b := &builder{
		d:         d,
		ss:        parseStyles(stylesRoot),
		rels:      d.readRels(),
		footnotes: map[string]*xnode{},
		endnotes:  map[string]*xnode{},
		bookmark:  map[string]bool{},
	}
	b.base = b.ss.baseSz
	b.nr = newNumberer(parseNumbering(numberRoot), b.ss)
	if footRoot, err := d.readXML("word/footnotes.xml"); err == nil {
		for _, fn := range footRoot.all("footnote") {
			b.footnotes[fn.attrOr("id", "")] = fn
		}
	}
	if endRoot, err := d.readXML("word/endnotes.xml"); err == nil {
		for _, en := range endRoot.all("endnote") {
			b.endnotes[en.attrOr("id", "")] = en
		}
	}

	root := element("html")
	head := element("head")
	body := element("body")
	root.AppendChild(head)
	root.AppendChild(body)
	if propsRoot != nil {
		if t := propsRoot.firstOf("title"); t != nil {
			d.Title = strings.TrimSpace(t.text)
		}
		if c := propsRoot.firstOf("creator"); c != nil {
			d.Author = strings.TrimSpace(c.text)
		}
	}
	if d.Title != "" {
		title := element("title")
		title.AppendChild(textNode(d.Title))
		head.AppendChild(title)
	}
	b.body = body
	b.parent = body
	if bodyNode := docRoot.firstOf("body"); bodyNode != nil {
		for _, k := range bodyNode.kids {
			b.block(k, b.parent)
		}
	}
	b.finishNotes()
	d.root = root
	return nil
}

func (d *Document) readRels() map[string]relationship {
	out := map[string]relationship{}
	root, err := d.readXML("word/_rels/document.xml.rels")
	if err != nil {
		return out
	}
	for _, rel := range root.all("Relationship") {
		id := rel.attrOr("Id", "")
		if id == "" {
			continue
		}
		target := rel.attrOr("Target", "")
		external := strings.EqualFold(rel.attrOr("TargetMode", ""), "External")
		if !external && target != "" {
			if strings.HasPrefix(target, "/") {
				target = strings.TrimPrefix(target, "/")
			} else {
				target = path.Clean(path.Join("word", target))
			}
		}
		out[id] = relationship{target: target, external: external}
	}
	return out
}

func element(tag string, attrs ...string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: tag}
	if a := atom.Lookup([]byte(tag)); a != 0 {
		n.DataAtom = a
	}
	for i := 0; i+1 < len(attrs); i += 2 {
		if attrs[i+1] == "" {
			continue
		}
		n.Attr = append(n.Attr, html.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func textNode(s string) *html.Node {
	return &html.Node{Type: html.TextNode, Data: s}
}

func addText(parent *html.Node, s string) {
	if s == "" {
		return
	}
	if last := parent.LastChild; last != nil && last.Type == html.TextNode {
		last.Data += s
		return
	}
	parent.AppendChild(textNode(s))
}

func (b *builder) block(n *xnode, parent *html.Node) {
	if n == nil {
		return
	}
	switch n.local() {
	case "p":
		b.paragraph(n, parent)
	case "tbl":
		b.table(n, parent)
	case "sdt":
		if c := n.child("sdtContent"); c != nil {
			for _, k := range c.kids {
				b.block(k, parent)
			}
		}
	case "customXml", "ins", "moveTo", "smartTag", "dir", "bdo":
		for _, k := range n.kids {
			b.block(k, parent)
		}
	case "bookmarkStart":
		if a := b.anchorFor(n); a != "" {
			parent.AppendChild(element("a", "id", a))
		}
	}
}

func (b *builder) paragraph(n *xnode, parent *html.Node) {
	pPr := n.child("pPr")
	pf := readParaFmt(pPr)
	if pf.style == "" {
		if st := n.child("pStyle"); st != nil {
			pf.style = st.val()
		}
	}
	styleID := pf.style
	stylePf, styleRf := b.ss.para(styleID)
	var pfMerged paraFmt
	pfMerged.merge(stylePf)
	pfMerged.merge(pf)
	if pfMerged.hasNum && pfMerged.numID == 0 {
		pfMerged.hasNum = false
	}
	if !pfMerged.hasNum {
		b.closeLists(0)
	}
	level := headingLevelOf(b.ss, styleID, pfMerged)
	marker := markerInfo{}
	if pfMerged.hasNum && pfMerged.numID > 0 {
		marker = b.nr.marker(pfMerged.numID, pfMerged.numLevel)
		applyLevelIndent(&pfMerged, marker.pFmt)
	}

	if level > 0 {
		b.closeLists(0)
		prefix := markerPrefix(marker)
		tag := "h" + strconv.Itoa(clampInt(level, 1, 6))
		b.headings++
		el := element(tag, "id", fmt.Sprintf("doc-heading-%d", b.headings))
		css := pfMerged.css(b.base)
		if b.pageBreak {
			if css != "" {
				css += ";"
			}
			css += "break-before:page"
			b.pageBreak = false
		}
		if css != "" {
			el.Attr = append(el.Attr, html.Attribute{Key: "style", Val: css})
		}
		parent.AppendChild(el)
		if prefix != "" {
			addText(el, prefix)
		}
		b.inline(el, n, styleRf)
		b.afterParagraph(parent)
		return
	}

	if marker.kind == "bullet" || marker.kind == "ol" {
		li := b.listItem(marker, pfMerged)
		b.inline(li, n, styleRf)
		b.afterParagraph(parent)
		return
	}
	b.closeLists(0)
	el := element("p")
	css := pfMerged.css(b.base)
	if b.pageBreak {
		if css != "" {
			css += ";"
		}
		css += "break-before:page"
		b.pageBreak = false
	}
	if css != "" {
		el.Attr = append(el.Attr, html.Attribute{Key: "style", Val: css})
	}
	parent.AppendChild(el)
	if marker.kind == "literal" {
		addText(el, marker.text)
	}
	b.inline(el, n, styleRf)
	b.afterParagraph(parent)
}

func applyLevelIndent(p *paraFmt, level paraFmt) {
	if !p.hasLeft && level.hasLeft {
		p.left, p.hasLeft = level.left, true
	}
	if !p.hasHanging && level.hasHanging {
		p.hanging, p.hasHanging = level.hanging, true
	}
	if !p.hasFirst && level.hasFirst {
		p.first, p.hasFirst = level.first, true
	}
}

func markerPrefix(m markerInfo) string {
	switch m.kind {
	case "ol":
		if m.text == "" {
			return ""
		}
		return m.text + " "
	case "literal":
		return m.text
	}
	return ""
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (b *builder) afterParagraph(parent *html.Node) {
	if len(b.boxes) > 0 {
		boxes := b.boxes
		b.boxes = nil
		for _, box := range boxes {
			for _, k := range box.kids {
				b.block(k, parent)
			}
		}
	}
}

func (b *builder) listItem(m markerInfo, pf paraFmt) *html.Node {
	level := pf.numLevel
	if level < 0 {
		level = 0
	}
	if level > 8 {
		level = 8
	}
	list := b.listFor(m, pf.numID, level)
	li := element("li")
	if list.kind == "ol" {
		li.Attr = append(li.Attr, html.Attribute{Key: "value", Val: strconv.Itoa(m.value)})
	}
	var css []string
	if pf.align != "" {
		css = append(css, "text-align:"+pf.align)
	}
	indent := pf.left - level*360
	if indent > 0 {
		css = append(css, fmt.Sprintf("margin-left:%.2fem", float64(indent)/240))
	}
	if len(css) > 0 {
		li.Attr = append(li.Attr, html.Attribute{Key: "style", Val: strings.Join(css, ";")})
	}
	ctx := b.lists[len(b.lists)-1]
	ctx.el.AppendChild(li)
	ctx.last = li
	return li
}

func (b *builder) listFor(m markerInfo, numID, level int) *listCtx {
	for len(b.lists) > level+1 {
		b.lists = b.lists[:len(b.lists)-1]
	}
	if len(b.lists) == level+1 {
		top := b.lists[len(b.lists)-1]
		sameKind := top.kind == m.kind && (m.kind == "bullet" || top.typ == m.typ)
		if sameKind && top.numID == numID {
			return top
		}
		b.lists = b.lists[:len(b.lists)-1]
	}
	for len(b.lists) < level {
		var container *html.Node
		if len(b.lists) == 0 {
			container = b.parent
		} else {
			container = b.lists[len(b.lists)-1].last
		}
		el := element(b.listTag(m))
		if container == nil {
			container = b.parent
		}
		container.AppendChild(el)
		ctx := &listCtx{el: el, kind: m.kind, typ: m.typ, numID: numID}
		b.lists = append(b.lists, ctx)
		filler := element("li")
		el.AppendChild(filler)
		ctx.last = filler
	}
	var container *html.Node
	if len(b.lists) == 0 {
		container = b.parent
	} else {
		container = b.lists[len(b.lists)-1].last
	}
	if container == nil {
		container = b.parent
	}
	el := element(b.listTag(m), tagAttrs(m)...)
	container.AppendChild(el)
	ctx := &listCtx{el: el, kind: m.kind, typ: m.typ, numID: numID}
	b.lists = append(b.lists, ctx)
	return ctx
}

func (b *builder) listTag(m markerInfo) string {
	if m.kind == "bullet" {
		return "ul"
	}
	return "ol"
}

func tagAttrs(m markerInfo) []string {
	if m.kind == "ol" && m.typ != "" && m.typ != "1" {
		return []string{"type", m.typ}
	}
	return nil
}

func (b *builder) closeLists(to int) {
	if len(b.lists) > to {
		b.lists = b.lists[:to]
	}
}

func (b *builder) inline(parent *html.Node, p *xnode, inherited runFmt) {
	for _, k := range p.kids {
		b.inlineNode(parent, k, inherited)
	}
}

func (b *builder) inlineNode(parent *html.Node, n *xnode, inherited runFmt) {
	switch n.local() {
	case "r":
		b.run(parent, n, inherited)
	case "hyperlink":
		b.hyperlink(parent, n, inherited)
	case "ins", "moveTo", "smartTag", "customXml", "dir", "bdo":
		for _, k := range n.kids {
			b.inlineNode(parent, k, inherited)
		}
	case "del", "moveFrom", "delText", "pPr", "rPr", "proofErr", "commentRangeStart", "commentRangeEnd", "commentReference", "lastRenderedPageBreak":
	case "sdt":
		if c := n.child("sdtContent"); c != nil {
			for _, k := range c.kids {
				b.inlineNode(parent, k, inherited)
			}
		}
	case "fldSimple":
		for _, k := range n.kids {
			b.inlineNode(parent, k, inherited)
		}
	case "bookmarkStart":
		if a := b.anchorFor(n); a != "" {
			parent.AppendChild(element("a", "id", a))
		}
	case "oMath", "oMathPara":
		if s := mathText(n); s != "" {
			parent.AppendChild(element("span", "class", "math"))
			addText(parent.LastChild, s)
		}
	}
}

func (b *builder) hyperlink(parent *html.Node, n *xnode, inherited runFmt) {
	href := ""
	if id, ok := n.attr("id"); ok && id != "" {
		if rel, ok := b.rels[id]; ok {
			href = rel.target
		}
	}
	if anchor := n.attrOr("anchor", ""); anchor != "" {
		href = "#" + sanitizeAnchor(anchor)
	}
	el := parent
	if href != "" {
		el = element("a", "href", href)
		parent.AppendChild(el)
	}
	for _, k := range n.kids {
		b.inlineNode(el, k, inherited)
	}
}

func (b *builder) run(parent *html.Node, n *xnode, inherited runFmt) {
	rf := inherited
	rf.merge(readRunFmt(n.child("rPr")))
	if rf.vanish == triYes {
		return
	}
	target := parent
	if css := rf.css(b.base); css != "" {
		sp := element("span", "style", css)
		parent.AppendChild(sp)
		target = sp
	}
	for _, k := range n.kids {
		switch k.local() {
		case "rPr":
		case "t":
			if b.inFieldResult() {
				addText(target, k.text)
			}
		case "tab", "ptab":
			if b.inFieldResult() {
				addText(target, "\t")
			}
		case "br", "cr":
			if strings.EqualFold(k.attrOr("type", ""), "page") {
				b.pageBreak = true
				continue
			}
			target.AppendChild(element("br"))
		case "noBreakHyphen":
			addText(target, "\u2011")
		case "softHyphen":
		case "sym":
			if v, ok := k.attr("char"); ok {
				if ch := symFromHex(v); ch != "" {
					addText(target, ch)
				}
			}
		case "fldChar":
			switch strings.ToLower(k.attrOr("fldCharType", "")) {
			case "begin":
				b.fields = append(b.fields, false)
			case "separate":
				if len(b.fields) > 0 {
					b.fields[len(b.fields)-1] = true
				}
			case "end":
				if len(b.fields) > 0 {
					b.fields = b.fields[:len(b.fields)-1]
				}
			}
		case "instrText", "delInstrText":
		case "drawing", "pict", "object":
			b.graphic(target, k)
		case "footnoteReference":
			b.noteRef(target, k, false)
		case "endnoteReference":
			b.noteRef(target, k, true)
		case "txbxContent":
			b.boxes = append(b.boxes, k)
		case "AlternateContent":
			for _, c := range k.kids {
				if c.local() == "Choice" || c.local() == "Fallback" {
					b.inlineNode(target, c, rf)
				}
			}
		}
	}
}

func (b *builder) inFieldResult() bool {
	if len(b.fields) == 0 {
		return true
	}
	return b.fields[len(b.fields)-1]
}

func symFromHex(v string) string {
	v = strings.TrimSpace(v)
	n, err := strconv.ParseInt(v, 16, 32)
	if err != nil {
		return ""
	}
	return symbolRune(int(n))
}

func mathText(n *xnode) string {
	var b strings.Builder
	for _, t := range n.descendants("t") {
		b.WriteString(t.text)
	}
	return strings.TrimSpace(b.String())
}

func (b *builder) noteRef(parent *html.Node, n *xnode, end bool) {
	notes := b.footnotes
	prefix := "fn"
	order := &b.footOrder
	if end {
		notes = b.endnotes
		prefix = "en"
		order = &b.endOrder
	}
	id := n.attrOr("id", "")
	x := notes[id]
	if x == nil {
		return
	}
	num := len(*order) + 1
	anchor := prefix + "-" + strconv.Itoa(num)
	*order = append(*order, footRef{num: num, id: id, anchor: anchor, x: x})
	a := element("a", "href", "#"+anchor)
	a.AppendChild(element("sup"))
	addText(a.LastChild, strconv.Itoa(num))
	parent.AppendChild(a)
}

func (b *builder) finishNotes() {
	if len(b.footOrder) > 0 {
		b.body.AppendChild(element("hr"))
		for _, ref := range b.footOrder {
			b.noteBlock(ref, "fn")
		}
	}
	if len(b.endOrder) > 0 {
		b.body.AppendChild(element("hr"))
		for _, ref := range b.endOrder {
			b.noteBlock(ref, "en")
		}
	}
}

func (b *builder) noteBlock(ref footRef, prefix string) {
	p := element("p", "id", prefix+"-"+strconv.Itoa(ref.num))
	sup := element("sup")
	addText(sup, strconv.Itoa(ref.num))
	p.AppendChild(sup)
	addText(p, " ")
	first := true
	for _, para := range ref.x.all("p") {
		if !first {
			addText(p, " ")
		}
		first = false
		b.inline(p, para, runFmt{})
	}
	b.body.AppendChild(p)
}

func (b *builder) graphic(parent *html.Node, n *xnode) {
	blip := n.firstOf("blip")
	var relID string
	if blip != nil {
		relID = blip.attrOr("embed", "")
		if relID == "" {
			relID = blip.attrOr("link", "")
		}
	}
	var alt string
	if docPr := n.firstOf("docPr"); docPr != nil {
		alt = docPr.attrOr("descr", "")
		if alt == "" {
			alt = docPr.attrOr("name", "")
		}
	}
	if imgdata := n.firstOf("imagedata"); imgdata != nil {
		if relID == "" {
			relID = imgdata.attrOr("id", "")
		}
		if alt == "" {
			alt = imgdata.attrOr("title", "")
		}
	}
	if relID == "" {
		if txbx := n.firstOf("txbxContent"); txbx != nil {
			b.boxes = append(b.boxes, txbx)
		}
		return
	}
	rel, ok := b.rels[relID]
	if !ok || rel.target == "" {
		return
	}
	switch strings.ToLower(path.Ext(rel.target)) {
	case ".emf", ".wmf":
		name := alt
		if name == "" {
			name = path.Base(rel.target)
		}
		addText(parent, "［图："+name+"］")
		return
	}
	w, h := b.imageSize(n)
	floating := n.firstOf("anchor") != nil
	imgParent := parent
	if floating && parent.Type == html.ElementNode && parent.Data != "td" && parent.Data != "th" {
		p := element("p")
		b.parent.AppendChild(p)
		imgParent = p
	}
	img := element("img", "src", rel.target, "alt", alt)
	if w > 0 {
		img.Attr = append(img.Attr, html.Attribute{Key: "width", Val: strconv.Itoa(w)})
	}
	if h > 0 {
		img.Attr = append(img.Attr, html.Attribute{Key: "height", Val: strconv.Itoa(h)})
	}
	imgParent.AppendChild(img)
}

func (b *builder) imageSize(n *xnode) (int, int) {
	ext := n.firstOf("extent")
	if ext == nil {
		ext = n.firstOf("ext")
	}
	if ext == nil {
		return 0, 0
	}
	cx, _ := strconv.Atoi(strings.TrimSpace(ext.attrOr("cx", "0")))
	cy, _ := strconv.Atoi(strings.TrimSpace(ext.attrOr("cy", "0")))
	return int(float64(cx)/9525 + 0.5), int(float64(cy)/9525 + 0.5)
}

func (b *builder) table(n *xnode, parent *html.Node) {
	rows := n.all("tr")
	if len(rows) == 0 {
		return
	}
	b.closeLists(0)
	tbl := element("table")
	parent.AppendChild(tbl)
	var thead, tbody *html.Node
	headerSeen := false
	for _, r := range rows {
		if hasHeaderFlag(r) {
			headerSeen = true
		}
	}
	for i, r := range rows {
		head := hasHeaderFlag(r) || (!headerSeen && i == 0)
		section := tbody
		cellTag := "td"
		if head {
			cellTag = "th"
			if thead == nil {
				thead = element("thead")
				tbl.AppendChild(thead)
			}
			section = thead
		} else if tbody == nil {
			tbody = element("tbody")
			tbl.AppendChild(tbody)
			section = tbody
		}
		if section == nil {
			section = tbl
		}
		tr := element("tr")
		section.AppendChild(tr)
		for _, c := range r.all("tc") {
			b.cell(tr, c, cellTag, head)
		}
	}
}

func hasHeaderFlag(tr *xnode) bool {
	if trPr := tr.child("trPr"); trPr != nil {
		if h := trPr.child("tblHeader"); h != nil {
			if on, ok := isOnOff(h); ok && on {
				return true
			}
		}
	}
	return false
}

func (b *builder) cell(tr *html.Node, c *xnode, tag string, head bool) {
	tcPr := c.child("tcPr")
	span := 1
	align := ""
	merge := ""
	if tcPr != nil {
		if gs := tcPr.child("gridSpan"); gs != nil {
			if v, err := strconv.Atoi(strings.TrimSpace(gs.val())); err == nil && v > 1 {
				span = v
			}
		}
		if jc := tcPr.child("jc"); jc != nil {
			switch strings.ToLower(jc.val()) {
			case "center":
				align = "center"
			case "right", "end":
				align = "right"
			}
		}
		if vm := tcPr.child("vMerge"); vm != nil {
			merge = strings.ToLower(strings.TrimSpace(vm.val()))
			if merge == "" {
				merge = "continue"
			}
		}
	}
	td := element(tag)
	if span > 1 {
		td.Attr = append(td.Attr, html.Attribute{Key: "colspan", Val: strconv.Itoa(span)})
	}
	if align != "" {
		td.Attr = append(td.Attr, html.Attribute{Key: "style", Val: "text-align:" + align})
	}
	if merge == "continue" {
		td.Attr = append(td.Attr, html.Attribute{Key: "class", Val: "vmerge"})
	}
	tr.AppendChild(td)
	if merge == "continue" {
		return
	}
	prev := b.parent
	b.parent = td
	for _, k := range c.kids {
		switch k.local() {
		case "p", "tbl", "sdt":
			b.block(k, td)
		case "txbxContent":
			b.boxes = append(b.boxes, k)
		}
	}
	b.parent = prev
}

func (b *builder) anchorFor(n *xnode) string {
	name := n.attrOr("name", "")
	if name == "" {
		return ""
	}
	return sanitizeAnchor(name)
}

func sanitizeAnchor(name string) string {
	var sb strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == ':':
			sb.WriteRune(r)
		case r > 127:
			sb.WriteRune(r)
		default:
			sb.WriteByte('-')
		}
	}
	out := sb.String()
	if out == "" {
		return ""
	}
	return out
}
