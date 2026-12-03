package flowdoc

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type pendingSpace struct {
	node     *html.Node
	rawStart int
	rawEnd   int
	st       spanStyle
}

type listState struct {
	ordered  bool
	reversed bool
	counter  int
	typ      string
}

type builder struct {
	opts  Options
	sheet *stylesheet
	doc   *Doc
	body  *html.Node

	buf      strings.Builder
	pos      int
	lastByte byte
	cur      *Block
	pending  *pendingSpace
	styles   map[*html.Node]*style

	pendingIDs   []string
	lists        []*listState
	quoteDepth   int
	pre          int
	preFirst     bool
	inCell       int
	hideDepth    int
	pendingBreak bool

	contentRoot *html.Node
	active      *style
	images      []*Image
	imageAt     map[*html.Node]int
	imageNode   map[int]*html.Node
}

func ParseHTML(r io.Reader, opts Options) (*Doc, error) {
	doc, _, err := ParseHTMLRoot(r, opts)
	return doc, err
}

func ParseHTMLRoot(r io.Reader, opts Options) (*Doc, *html.Node, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, err
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if cr, err := charset.NewReader(bytes.NewReader(data), ""); err == nil {
		if out, err := io.ReadAll(cr); err == nil {
			data = bytes.TrimPrefix(out, []byte{0xEF, 0xBB, 0xBF})
		}
	}
	root, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, nil, err
	}
	doc, err := Parse(root, opts)
	if err != nil {
		return nil, root, err
	}
	return doc, root, nil
}

func Parse(root *html.Node, opts Options) (*Doc, error) {
	if root == nil {
		return nil, errors.New("flowdoc: nil root")
	}
	doc := &Doc{
		nodes:    map[*html.Node]*textNode{},
		blockIDs: map[string]int{},
		readable: opts.Readable,
	}
	b := &builder{
		opts:      opts,
		doc:       doc,
		sheet:     newStylesheet(),
		styles:    map[*html.Node]*style{},
		imageAt:   map[*html.Node]int{},
		imageNode: map[int]*html.Node{},
	}
	b.collectCSS(root)
	doc.Title = findTitle(root)
	body := findBody(root)
	if body == nil {
		return doc, nil
	}
	b.body = body
	doc.root = body
	doc.RTL = documentRTL(body)
	if opts.Readable {
		b.contentRoot = readableRoot(body)
	}
	b.walkElement(body, nil)
	b.finish()
	if doc.Title == "" {
		for _, blk := range doc.Blocks {
			if blk.Kind == KindHeading {
				doc.Title = strings.TrimSpace(textOfSpans(blk.Spans))
				if doc.Title != "" {
					break
				}
			}
		}
	}
	return doc, nil
}

func (b *builder) finish() {
	b.flush()
	text := strings.TrimSuffix(b.buf.String(), "\n")
	b.doc.text = text
	if len(b.pendingIDs) > 0 && len(b.doc.Blocks) > 0 {
		last := &b.doc.Blocks[len(b.doc.Blocks)-1]
		last.IDs = append(last.IDs, b.pendingIDs...)
		b.pendingIDs = nil
	}
	if b.opts.Readable {
		kept := b.doc.Blocks[:0]
		for _, blk := range b.doc.Blocks {
			if !blk.hidden {
				kept = append(kept, blk)
			}
		}
		b.doc.Blocks = kept
	}
	for i := range b.doc.Blocks {
		for _, id := range b.doc.Blocks[i].IDs {
			if _, ok := b.doc.blockIDs[id]; !ok {
				b.doc.blockIDs[id] = i
			}
		}
	}
	b.doc.imageAt = b.imageAt
	b.doc.imageNode = b.imageNode
	if b.opts.Readable {
		keptImgs := b.images[:0]
		for _, img := range b.images {
			if !img.hidden {
				keptImgs = append(keptImgs, img)
			}
		}
		b.doc.images = keptImgs
	} else {
		b.doc.images = b.images
	}
}

func (b *builder) walkElement(n *html.Node, parent *style) {
	if n == nil {
		return
	}
	switch n.Type {
	case html.TextNode:
		b.appendTextNode(n, parent)
	case html.ElementNode:
		b.element(n, parent)
	}
}

func (b *builder) walkChildren(n *html.Node, st *style) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.walkElement(c, st)
	}
}

func (b *builder) element(n *html.Node, _ *style) {
	tag := strings.ToLower(n.Data)
	if skipTags[tag] {
		return
	}
	if _, ok := attrOf(n, "hidden"); ok {
		return
	}
	st := b.styleOf(n)
	if st.display == "none" {
		return
	}
	prev := b.active
	b.active = st
	if st.breakBefore && (blockTags[tag] || st.display == "block") {
		b.pendingBreak = true
	}
	hide := b.opts.Readable && (!b.withinContent(n) || isReadableDrop(n, tag))
	if hide {
		b.hideDepth++
	}
	b.elementFlow(n, tag, st)
	if hide {
		b.hideDepth--
	}
	b.active = prev
}

func (b *builder) withinContent(n *html.Node) bool {
	if b.contentRoot == nil {
		return true
	}
	for e := b.contentRoot; e != nil; e = e.Parent {
		if e == n {
			return true
		}
	}
	for e := n; e != nil; e = e.Parent {
		if e == b.contentRoot {
			return true
		}
	}
	return false
}

func (b *builder) elementFlow(n *html.Node, tag string, st *style) {
	b.recordAnchor(n, tag)
	if b.inCell > 0 && blockTags[tag] && tag != "br" && tag != "img" {
		b.walkChildren(n, st)
		return
	}
	if st.display == "inline" && tag != "body" && blockTags[tag] && tag != "br" {
		b.walkChildren(n, st)
		return
	}
	if st.display == "block" && inlineTags[tag] && tag != "br" && tag != "img" {
		if b.inCell > 0 {
			b.walkChildren(n, st)
			return
		}
		b.paragraph(n, st)
		return
	}
	switch tag {
	case "br":
		b.lineBreak()
	case "hr":
		b.rule(n, st)
	case "img":
		b.image(n, st)
	case "svg":
		b.svgImage(n, st)
	case "ruby":
		b.ruby(n, st)
	case "ul", "ol":
		b.list(n, st)
	case "li":
		b.listItem(n, st)
	case "blockquote":
		b.quote(n, st)
	case "pre":
		b.preBlock(n, st)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		b.heading(n, st)
	case "table":
		b.table(n, st)
	case "p", "figcaption", "dt", "dd", "summary", "caption", "address":
		b.paragraph(n, st)
	case "body", "div", "section", "article", "main", "header", "footer", "aside",
		"nav", "form", "fieldset", "figure", "details", "center", "hgroup":
		b.container(n, st)
	default:
		b.walkChildren(n, st)
	}
}

func (b *builder) container(n *html.Node, st *style) {
	if hasBlockChild(n) {
		b.walkChildren(n, st)
		return
	}
	b.paragraph(n, st)
}

func (b *builder) paragraph(n *html.Node, st *style) {
	kind := KindParagraph
	if b.quoteDepth > 0 {
		kind = KindQuote
	}
	extra := float32(0)
	if strings.EqualFold(n.Data, "dd") {
		extra = 1
	}
	blk := b.openBlock(kind, 0, b.quoteDepth, st)
	blk.Node = n
	blk.Indent = b.indentOf(n) + extra
	blk.FirstLineIndent = st.firstLine
	b.walkChildren(n, st)
	b.flush()
}

func (b *builder) heading(n *html.Node, st *style) {
	level, _ := strconv.Atoi(strings.TrimPrefix(strings.ToLower(n.Data), "h"))
	blk := b.openBlock(KindHeading, level, b.quoteDepth, st)
	blk.Node = n
	blk.Indent = b.indentOf(n)
	blk.FirstLineIndent = st.firstLine
	b.walkChildren(n, st)
	b.flush()
}

func (b *builder) preBlock(n *html.Node, st *style) {
	blk := b.openBlock(KindPre, 0, b.quoteDepth, st)
	blk.Node = n
	blk.Indent = b.indentOf(n)
	b.pre++
	b.preFirst = true
	b.walkChildren(n, st)
	b.pre--
	b.flush()
}

func (b *builder) quote(n *html.Node, st *style) {
	b.flush()
	b.quoteDepth++
	b.walkChildren(n, st)
	b.flush()
	b.quoteDepth--
}

func (b *builder) list(n *html.Node, st *style) {
	b.flush()
	ls := &listState{ordered: strings.EqualFold(n.Data, "ol"), typ: "1"}
	if ls.ordered {
		if v, ok := attrOf(n, "type"); ok && v != "" {
			ls.typ = v
		}
		_, ls.reversed = attrOf(n, "reversed")
		start := 1
		_, hasStart := attrOf(n, "start")
		if v, ok := attrOf(n, "start"); ok {
			if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				start = i
			}
		}
		if ls.reversed && !hasStart {
			start = countListItems(n)
		}
		ls.counter = start
	}
	b.lists = append(b.lists, ls)
	b.walkChildren(n, st)
	b.flush()
	b.lists = b.lists[:len(b.lists)-1]
}

func (b *builder) listItem(n *html.Node, st *style) {
	marker := b.nextMarker(n)
	depth := b.quoteDepth
	if l := len(b.lists); l > 0 {
		depth += l - 1
	}
	blk := b.openBlock(KindListItem, 0, depth, st)
	if blk.Align == "" {
		blk.Align = b.listAlign(n)
	}
	blk.Marker = marker
	blk.Node = n
	blk.Indent = b.indentOf(n) + 1.5*float32(maxInt(0, len(b.lists)-1))
	b.walkChildren(n, st)
	b.flush()
}

func (b *builder) listAlign(n *html.Node) string {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		tag := strings.ToLower(p.Data)
		if tag == "ul" || tag == "ol" {
			return b.styleOf(p).align
		}
	}
	return ""
}

func (b *builder) nextMarker(n *html.Node) string {
	if len(b.lists) == 0 {
		return ""
	}
	ls := b.lists[len(b.lists)-1]
	if !ls.ordered {
		bullets := []string{"•", "◦", "▪"}
		return bullets[(len(b.lists)-1)%len(bullets)]
	}
	if v, ok := attrOf(n, "value"); ok {
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			ls.counter = i
		}
	}
	cur := ls.counter
	if ls.reversed {
		ls.counter--
	} else {
		ls.counter++
	}
	return formatMarker(cur, ls.typ)
}

func formatMarker(n int, typ string) string {
	switch typ {
	case "a":
		return toAlpha(n) + "."
	case "A":
		return strings.ToUpper(toAlpha(n)) + "."
	case "i":
		return strings.ToLower(toRoman(n)) + "."
	case "I":
		return toRoman(n) + "."
	}
	return strconv.Itoa(n) + "."
}

func toAlpha(n int) string {
	if n <= 0 {
		return strconv.Itoa(n)
	}
	if n > 26 {
		return strconv.Itoa(n)
	}
	return string(rune('a' + n - 1))
}

func toRoman(n int) string {
	if n <= 0 || n > 3999 {
		return strconv.Itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

func countListItems(n *html.Node) int {
	count := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, "li") {
			count++
		}
	}
	return count
}

type tableRowRef struct {
	node *html.Node
	head bool
}

func collectTableRows(n *html.Node) ([]tableRowRef, []*html.Node) {
	var rows []tableRowRef
	var captions []*html.Node
	var walk func(*html.Node, bool)
	walk = func(x *html.Node, head bool) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch strings.ToLower(c.Data) {
			case "thead":
				walk(c, true)
			case "tbody", "tfoot":
				walk(c, false)
			case "tr":
				rows = append(rows, tableRowRef{node: c, head: head})
			case "caption":
				captions = append(captions, c)
			}
		}
	}
	walk(n, false)
	return rows, captions
}

func tableCells(tr *html.Node) []*html.Node {
	var cells []*html.Node
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		tag := strings.ToLower(c.Data)
		if tag == "td" || tag == "th" {
			cells = append(cells, c)
		}
	}
	return cells
}

func cellSpan(cell *html.Node) int {
	if v, ok := attrOf(cell, "colspan"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 1 {
			return n
		}
	}
	return 1
}

func cellRowspan(cell *html.Node) int {
	if v, ok := attrOf(cell, "rowspan"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 1 {
			return n
		}
	}
	return 1
}

func hasClass(n *html.Node, want string) bool {
	v, ok := attrOf(n, "class")
	if !ok {
		return false
	}
	for _, f := range strings.Fields(v) {
		if strings.EqualFold(f, want) {
			return true
		}
	}
	return false
}

func tableColumns(rows []tableRowRef) int {
	max := 0
	for _, row := range rows {
		n := 0
		for _, cell := range tableCells(row.node) {
			n += cellSpan(cell)
		}
		if n > max {
			max = n
		}
	}
	return max
}

func (b *builder) table(n *html.Node, st *style) {
	rows, captions := collectTableRows(n)
	role, _ := attrOf(n, "role")
	layout := strings.EqualFold(strings.TrimSpace(role), "presentation") || tableColumns(rows) <= 1
	if layout {
		for _, cap := range captions {
			b.paragraph(cap, b.styleOf(cap))
		}
		for _, row := range rows {
			for _, cell := range tableCells(row.node) {
				b.paragraph(cell, b.styleOf(cell))
			}
		}
		return
	}
	b.flush()
	for _, cap := range captions {
		b.captionBlock(cap, b.styleOf(cap))
	}
	start := len(b.doc.Blocks)
	covered := map[int]int{}
	for _, row := range rows {
		added := b.tableRow(row.node, st, row.head, covered)
		for col := range covered {
			if covered[col] <= 1 {
				delete(covered, col)
			} else {
				covered[col]--
			}
		}
		for col, left := range added {
			covered[col] = left
		}
	}
	max := 0
	for i := start; i < len(b.doc.Blocks); i++ {
		if b.doc.Blocks[i].Kind != KindTableRow {
			continue
		}
		if len(b.doc.Blocks[i].Cells) > max {
			max = len(b.doc.Blocks[i].Cells)
		}
	}
	for i := start; i < len(b.doc.Blocks); i++ {
		blk := &b.doc.Blocks[i]
		if blk.Kind != KindTableRow {
			continue
		}
		for len(blk.Cells) < max {
			blk.Cells = append(blk.Cells, []Span{})
		}
		for len(blk.CellAlign) < max {
			blk.CellAlign = append(blk.CellAlign, "")
		}
		for len(blk.CellRowspan) < max {
			blk.CellRowspan = append(blk.CellRowspan, 0)
		}
	}
	b.flush()
}

func (b *builder) captionBlock(n *html.Node, st *style) {
	blk := b.openBlock(KindCaption, 0, b.quoteDepth, st)
	blk.Node = n
	blk.Indent = b.indentOf(n)
	b.walkChildren(n, st)
	b.flush()
}

func (b *builder) tableRow(tr *html.Node, st *style, head bool, covered map[int]int) map[int]int {
	blk := b.openBlock(KindTableRow, 0, b.quoteDepth, st)
	blk.Node = tr
	blk.Indent = b.indentOf(tr)
	blk.Header = head
	added := map[int]int{}
	b.inCell++
	first := true
	col := 0
	placeholder := func() {
		b.cur.Cells = append(b.cur.Cells, []Span{})
		b.cur.CellAlign = append(b.cur.CellAlign, "")
		b.cur.CellRowspan = append(b.cur.CellRowspan, 0)
	}
	for _, cell := range tableCells(tr) {
		for covered[col] > 0 {
			placeholder()
			col++
		}
		tag := strings.ToLower(cell.Data)
		if tag == "th" {
			blk.Header = true
		}
		if !first {
			b.writeRaw(" ", spanStyle{Scale: 1})
		}
		first = false
		cst := b.styleOf(cell)
		rowspan := cellRowspan(cell)
		if hasClass(cell, "vmerge") {
			rowspan = 0
		}
		var cellSpans []Span
		if rowspan != 0 {
			before := len(b.cur.Spans)
			b.walkChildren(cell, cst)
			after := len(b.cur.Spans)
			cellSpans = append([]Span(nil), b.cur.Spans[before:after]...)
		}
		b.cur.Cells = append(b.cur.Cells, cellSpans)
		b.cur.CellAlign = append(b.cur.CellAlign, cst.align)
		b.cur.CellRowspan = append(b.cur.CellRowspan, rowspan)
		span := cellSpan(cell)
		for k := 1; k < span; k++ {
			placeholder()
		}
		if rowspan > 1 {
			for k := 0; k < span; k++ {
				added[col+k] = rowspan - 1
			}
		}
		col += span
	}
	for covered[col] > 0 {
		placeholder()
		col++
	}
	b.inCell--
	b.flush()
	return added
}

func (b *builder) rule(n *html.Node, st *style) {
	b.flush()
	b.recordElementAt(n, b.pos)
	blk := Block{Kind: KindRule, Start: b.pos, End: b.pos, Node: n, Align: st.align, RTL: b.doc.RTL, hidden: b.hideDepth > 0}
	if st != nil {
		blk.BreakBefore = st.breakBefore
		blk.RTL = st.rtl
	}
	b.doc.Blocks = append(b.doc.Blocks, blk)
	b.buf.WriteString("\n")
	b.pos++
	b.lastByte = '\n'
}

func (b *builder) image(n *html.Node, st *style) {
	src := imageSource(n)
	if src == "" {
		return
	}
	img := &Image{Src: src}
	img.Alt, _ = attrOf(n, "alt")
	img.Width = parseDimension(n, "width")
	img.Height = parseDimension(n, "height")
	_, wSet := attrOf(n, "width")
	_, hSet := attrOf(n, "height")
	if wSet && hSet && img.Width < 2 && img.Height < 2 {
		return
	}
	if !b.recordImage(img, n) {
		return
	}
	b.ensureImageBlock()
	if b.skipVisibleSpan() {
		if len(b.cur.Spans) == 0 && b.cur.Start == b.pos {
			b.cur.hiddenImage = img
		}
		return
	}
	if b.hideDepth == 0 {
		b.cur.hasVisible = true
	}
	b.cur.Spans = append(b.cur.Spans, Span{Image: img, Start: b.pos, Node: n, Scale: st.scale})
}

func (b *builder) svgImage(n *html.Node, st *style) {
	imgEl := findDescendant(n, "image")
	if imgEl == nil {
		return
	}
	src, _ := attrOf(imgEl, "href")
	if src == "" {
		src, _ = attrNS(imgEl, "xlink", "href")
	}
	if src == "" {
		src, _ = attrOf(imgEl, "xlink:href")
	}
	if src == "" {
		return
	}
	img := &Image{Src: src}
	img.Width = parseDimension(imgEl, "width")
	if img.Width == 0 {
		img.Width = parseDimension(n, "width")
	}
	img.Height = parseDimension(imgEl, "height")
	if img.Height == 0 {
		img.Height = parseDimension(n, "height")
	}
	if !b.recordImage(img, imgEl) {
		return
	}
	b.ensureImageBlock()
	if b.skipVisibleSpan() {
		if len(b.cur.Spans) == 0 && b.cur.Start == b.pos {
			b.cur.hiddenImage = img
		}
		return
	}
	if b.hideDepth == 0 {
		b.cur.hasVisible = true
	}
	b.cur.Spans = append(b.cur.Spans, Span{Image: img, Start: b.pos, Node: n, Scale: st.scale})
}

func (b *builder) ensureImageBlock() {
	if b.cur == nil {
		b.openLazy()
		return
	}
	if b.cur.Node != nil {
		return
	}
	for _, sp := range b.cur.Spans {
		if sp.Image == nil || strings.TrimSpace(sp.Text) != "" {
			return
		}
	}
	b.flush()
	b.openLazy()
}

func (b *builder) recordImage(img *Image, node *html.Node) bool {
	if img.Width > 0 && img.Height > 0 && img.Width < 2 && img.Height < 2 {
		return false
	}
	img.Node = node
	img.Inline = true
	img.hidden = b.hideDepth > 0
	b.images = append(b.images, img)
	b.recordElementAt(node, b.pos)
	return true
}

func (b *builder) recordElementAt(node *html.Node, off int) {
	if _, ok := b.imageAt[node]; !ok {
		b.imageAt[node] = off
	}
	if _, ok := b.imageNode[off]; !ok {
		b.imageNode[off] = node
	}
}

func imageSource(n *html.Node) string {
	var picture *html.Node
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && strings.EqualFold(p.Data, "picture") {
			picture = p
			break
		}
		if p.Type == html.ElementNode && blockTags[strings.ToLower(p.Data)] {
			break
		}
	}
	if picture != nil {
		best := ""
		bestScore := -1.0
		for c := picture.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || !strings.EqualFold(c.Data, "source") {
				continue
			}
			if v, ok := attrOf(c, "srcset"); ok {
				if s, score := bestSrcsetScore(v); s != "" && score > bestScore {
					best, bestScore = s, score
				}
			}
			if v, ok := attrOf(c, "src"); ok && best == "" {
				best = strings.TrimSpace(v)
			}
		}
		if best != "" {
			return best
		}
	}
	for _, key := range []string{"src", "data-src", "data-lazy-src", "data-original"} {
		if v, ok := attrOf(n, key); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if v, ok := attrOf(n, "srcset"); ok {
		if s := bestSrcset(v); s != "" {
			return s
		}
	}
	return ""
}

func bestSrcset(s string) string {
	url, _ := bestSrcsetScore(s)
	return url
}

func bestSrcsetScore(s string) (string, float64) {
	best := ""
	bestScore := -1.0
	for _, part := range strings.Split(s, ",") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		url := fields[0]
		score := 1.0
		if len(fields) > 1 {
			d := fields[1]
			switch {
			case strings.HasSuffix(d, "w"):
				if f, err := strconv.ParseFloat(strings.TrimSuffix(d, "w"), 64); err == nil {
					score = f
				}
			case strings.HasSuffix(d, "x"):
				if f, err := strconv.ParseFloat(strings.TrimSuffix(d, "x"), 64); err == nil {
					score = f
				}
			}
		}
		if score > bestScore {
			best, bestScore = url, score
		}
	}
	return best, bestScore
}

func (b *builder) ruby(n *html.Node, st *style) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			switch strings.ToLower(c.Data) {
			case "rt":
				small := *st
				small.scale = st.scale * 0.6
				b.writeRaw("(", spanStyle{Scale: small.scale})
				b.walkChildren(c, &small)
				b.writeRaw(")", spanStyle{Scale: small.scale})
				continue
			case "rp":
				continue
			}
		}
		b.walkElement(c, st)
	}
}

func (b *builder) lineBreak() {
	b.pending = nil
	st := spanStyle{Scale: 1}
	b.writeRaw("\n", st)
}

func (b *builder) appendTextNode(n *html.Node, parent *style) {
	data := n.Data
	if data == "" {
		return
	}
	st := spanStyleOf(parent)
	if b.pre > 0 || (parent != nil && parent.pre) {
		rawStart := 0
		if b.preFirst && b.cur != nil && len(b.cur.Spans) == 0 && strings.HasPrefix(data, "\n") {
			data = data[1:]
			rawStart = 1
		}
		if b.preFirst && strings.TrimSpace(data) != "" {
			b.preFirst = false
		}
		if data != "" {
			b.write(data, n, rawStart, len(n.Data), st)
		}
		return
	}
	if strings.TrimFunc(data, isSpaceRune) == "" {
		if b.canSpace() {
			b.pending = &pendingSpace{node: n, rawStart: 0, rawEnd: len(data), st: st}
		}
		return
	}
	i := 0
	for i < len(data) {
		r, size := utf8.DecodeRuneInString(data[i:])
		if isSpaceRune(r) {
			j := i + size
			for j < len(data) {
				r2, s2 := utf8.DecodeRuneInString(data[j:])
				if !isSpaceRune(r2) {
					break
				}
				j += s2
			}
			if b.canSpace() {
				b.pending = &pendingSpace{node: n, rawStart: i, rawEnd: j, st: st}
			}
			i = j
			continue
		}
		b.flushPending()
		j := i + size
		for j < len(data) {
			r2, s2 := utf8.DecodeRuneInString(data[j:])
			if isSpaceRune(r2) {
				break
			}
			j += s2
		}
		b.write(data[i:j], n, i, j, st)
		i = j
	}
}

func (b *builder) canSpace() bool {
	return b.cur != nil && b.lastByte != 0 && b.lastByte != '\n' && b.lastByte != ' '
}

func (b *builder) flushPending() {
	if b.pending == nil {
		return
	}
	p := b.pending
	b.pending = nil
	if !b.canSpace() {
		return
	}
	b.write(" ", p.node, p.rawStart, p.rawEnd, p.st)
}

func (b *builder) openLazy() {
	if b.cur != nil {
		return
	}
	if l := len(b.lists); l > 0 {
		blk := b.openBlock(KindListItem, 0, b.quoteDepth+l-1, nil)
		blk.Indent = 1.5 * float32(l-1)
		return
	}
	kind := KindParagraph
	if b.quoteDepth > 0 {
		kind = KindQuote
	}
	b.openBlock(kind, 0, b.quoteDepth, nil)
}

func (b *builder) openBlock(kind Kind, level, depth int, st *style) *Block {
	b.flush()
	blk := &Block{Kind: kind, Level: level, Depth: depth, Start: b.pos, RTL: b.doc.RTL, hidden: b.hideDepth > 0}
	use := st
	if use == nil {
		use = b.active
	}
	if use != nil {
		blk.Align = use.align
		blk.BreakBefore = use.breakBefore
		blk.RTL = use.rtl
	}
	if b.pendingBreak {
		blk.BreakBefore = true
		b.pendingBreak = false
	}
	if len(b.pendingIDs) > 0 {
		blk.IDs = append(blk.IDs, b.pendingIDs...)
		b.pendingIDs = nil
	}
	b.cur = blk
	return blk
}

func (b *builder) flush() {
	if b.cur == nil {
		b.pending = nil
		return
	}
	b.pending = nil
	blk := b.cur
	b.cur = nil
	if len(blk.Spans) == 1 && blk.Spans[0].Image != nil && strings.TrimSpace(blk.Spans[0].Text) == "" {
		blk.Kind = KindImage
		blk.Image = blk.Spans[0].Image
		blk.Image.Inline = false
		blk.Spans = nil
	}
	if len(blk.Spans) == 0 && blk.hiddenImage != nil && blk.Start == b.pos {
		blk.Kind = KindImage
		blk.Image = blk.hiddenImage
		blk.hidden = true
	}
	if blk.Kind != KindImage && blk.Kind != KindRule && blk.Start == b.pos {
		return
	}
	if !blk.hasVisible {
		blk.hidden = true
	}
	blk.End = b.pos
	b.doc.Blocks = append(b.doc.Blocks, *blk)
	b.buf.WriteString("\n")
	b.pos++
	b.lastByte = '\n'
}

func (b *builder) skipVisibleSpan() bool {
	return b.hideDepth > 0 && b.cur != nil && !b.cur.hidden
}

func (b *builder) write(s string, n *html.Node, rawStart, rawEnd int, st spanStyle) {
	if s == "" {
		return
	}
	if b.cur == nil {
		b.openLazy()
	}
	start := b.pos
	if b.skipVisibleSpan() {
		b.recordPiece(n, rawStart, rawEnd, start, start+utf16Len(s))
		b.buf.WriteString(s)
		b.pos += utf16Len(s)
		b.lastByte = s[len(s)-1]
		return
	}
	if b.hideDepth == 0 {
		b.cur.hasVisible = true
	}
	merged := false
	if l := len(b.cur.Spans); l > 0 {
		last := &b.cur.Spans[l-1]
		if last.Node == n && last.Start+utf16Len(last.Text) == start && sameSpanStyle(*last, st) && last.Image == nil {
			last.Text += s
			merged = true
		}
	}
	if !merged {
		sp := Span{Text: s, Start: start, Node: n}
		fillSpan(&sp, st)
		sp.NodeOffset = utf16Len(n.Data[:rawStart])
		b.cur.Spans = append(b.cur.Spans, sp)
	}
	b.recordPiece(n, rawStart, rawEnd, start, start+utf16Len(s))
	b.buf.WriteString(s)
	b.pos += utf16Len(s)
	b.lastByte = s[len(s)-1]
}

func (b *builder) writeRaw(s string, st spanStyle) {
	if s == "" {
		return
	}
	if b.cur == nil {
		b.openLazy()
	}
	if b.skipVisibleSpan() {
		b.buf.WriteString(s)
		b.pos += utf16Len(s)
		b.lastByte = s[len(s)-1]
		return
	}
	if b.hideDepth == 0 {
		b.cur.hasVisible = true
	}
	sp := Span{Text: s, Start: b.pos}
	fillSpan(&sp, st)
	b.cur.Spans = append(b.cur.Spans, sp)
	b.buf.WriteString(s)
	b.pos += utf16Len(s)
	b.lastByte = s[len(s)-1]
}

func (b *builder) recordPiece(n *html.Node, rawStart, rawEnd, docStart, docEnd int) {
	if n == nil || n.Type != html.TextNode {
		return
	}
	info := b.doc.nodes[n]
	if info == nil {
		info = &textNode{node: n, u16Len: utf16Len(n.Data)}
		b.doc.nodes[n] = info
	}
	p := piece{
		node:       n,
		rawStart:   rawStart,
		rawEnd:     rawEnd,
		rawU16From: utf16Len(n.Data[:rawStart]),
		rawU16To:   utf16Len(n.Data[:rawEnd]),
		docStart:   docStart,
		docEnd:     docEnd,
	}
	info.pieces = append(info.pieces, p)
	if docEnd > docStart {
		b.doc.pieces = append(b.doc.pieces, p)
	}
}

func fillSpan(sp *Span, st spanStyle) {
	sp.Bold = st.Bold
	sp.Italic = st.Italic
	sp.Underline = st.Underline
	sp.Strike = st.Strike
	sp.Code = st.Code
	sp.Sup = st.Sup
	sp.Sub = st.Sub
	sp.SmallCaps = st.SmallCaps
	sp.Scale = st.Scale
	sp.Color = st.Color
	sp.Background = st.Background
	sp.Href = st.Href
	sp.Footnote = st.Footnote
}

func sameSpanStyle(sp Span, st spanStyle) bool {
	return sp.Bold == st.Bold && sp.Italic == st.Italic && sp.Underline == st.Underline &&
		sp.Strike == st.Strike && sp.Code == st.Code && sp.Sup == st.Sup && sp.Sub == st.Sub &&
		sp.SmallCaps == st.SmallCaps && sp.Scale == st.Scale && sp.Color == st.Color &&
		sp.Background == st.Background && sp.Href == st.Href && sp.Footnote == st.Footnote
}

func (b *builder) recordAnchor(n *html.Node, tag string) {
	var ids []string
	if v, ok := attrOf(n, "id"); ok && v != "" {
		ids = append(ids, v)
	}
	if tag == "a" {
		if v, ok := attrOf(n, "name"); ok && v != "" {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		return
	}
	if b.cur != nil {
		b.cur.IDs = append(b.cur.IDs, ids...)
		return
	}
	b.pendingIDs = append(b.pendingIDs, ids...)
}

func (b *builder) indentOf(n *html.Node) float32 {
	total := float32(0)
	for e := n; e != nil; e = e.Parent {
		if e.Type != html.ElementNode {
			continue
		}
		if !blockTags[strings.ToLower(e.Data)] {
			continue
		}
		s := b.styleOf(e)
		total += s.marginLeft + s.paddingLeft
	}
	return total
}

func hasBlockChild(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if blockTags[strings.ToLower(c.Data)] {
			return true
		}
	}
	return false
}

func findDescendant(n *html.Node, tag string) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && strings.EqualFold(c.Data, tag) {
			return c
		}
		if d := findDescendant(c, tag); d != nil {
			return d
		}
	}
	return nil
}

func parseDimension(n *html.Node, key string) int {
	v, ok := attrOf(n, key)
	if !ok || v == "" {
		return 0
	}
	v = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(v), "px"), "PX")
	f, err := strconv.ParseFloat(v, 32)
	if err != nil {
		return 0
	}
	return int(f)
}

func isSpaceRune(r rune) bool {
	return r == ' ' || r == '\n' || r == '\t' || r == '\r' || r == '\f'
}

func textOfSpans(spans []Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func (b *builder) collectCSS(root *html.Node) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "style":
				var sb strings.Builder
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.TextNode {
						sb.WriteString(c.Data)
					}
				}
				parseCSS(sb.String(), b.sheet)
			case "link":
				rel, _ := attrOf(n, "rel")
				if strings.Contains(strings.ToLower(rel), "stylesheet") {
					href, _ := attrOf(n, "href")
					if href != "" && b.opts.LoadResource != nil {
						if data, err := b.opts.LoadResource(href); err == nil {
							parseCSS(string(data), b.sheet)
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
}

func findBody(root *html.Node) *html.Node {
	if root.Type == html.ElementNode && strings.EqualFold(root.Data, "body") {
		return root
	}
	if root.Type == html.ElementNode && strings.EqualFold(root.Data, "html") {
		if b := findDescendant(root, "body"); b != nil {
			return b
		}
		return root
	}
	if root.Type == html.ElementNode {
		return root
	}
	if b := findDescendant(root, "body"); b != nil {
		return b
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

func documentRTL(body *html.Node) bool {
	var htmlEl *html.Node
	for e := body; e != nil; e = e.Parent {
		if e.Type == html.ElementNode && strings.EqualFold(e.Data, "html") {
			htmlEl = e
		}
	}
	if body != nil {
		if v, ok := attrOf(body, "dir"); ok {
			return strings.EqualFold(strings.TrimSpace(v), "rtl")
		}
	}
	if htmlEl != nil {
		if v, ok := attrOf(htmlEl, "dir"); ok {
			return strings.EqualFold(strings.TrimSpace(v), "rtl")
		}
	}
	return false
}

func findTitle(root *html.Node) string {
	t := findDescendant(root, "title")
	if t == nil {
		return ""
	}
	var sb strings.Builder
	for c := t.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			sb.WriteString(c.Data)
		}
	}
	return strings.TrimSpace(sb.String())
}

var skipTags = map[string]bool{
	"head": true, "script": true, "style": true, "template": true, "noscript": true,
	"title": true, "meta": true, "link": true, "base": true, "iframe": true,
	"object": true, "embed": true, "canvas": true, "video": true, "audio": true,
	"select": true, "textarea": true, "input": true, "button": true, "map": true,
	"area": true, "param": true, "source": true, "track": true,
}

var inlineTags = map[string]bool{
	"a": true, "abbr": true, "acronym": true, "b": true, "bdi": true, "bdo": true,
	"big": true, "cite": true, "code": true, "data": true, "del": true, "dfn": true,
	"em": true, "font": true, "i": true, "ins": true, "kbd": true, "label": true,
	"mark": true, "q": true, "ruby": true, "s": true, "samp": true, "small": true,
	"span": true, "strike": true, "strong": true, "sub": true, "sup": true,
	"time": true, "tt": true, "u": true, "var": true,
}

var blockTags = map[string]bool{
	"address": true, "article": true, "aside": true, "blockquote": true, "body": true,
	"caption": true, "center": true, "dd": true, "details": true, "dialog": true,
	"dir": true, "div": true, "dl": true, "dt": true, "fieldset": true,
	"figcaption": true, "figure": true, "footer": true, "form": true, "h1": true,
	"h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "header": true,
	"hgroup": true, "hr": true, "li": true, "main": true, "nav": true, "ol": true,
	"p": true, "pre": true, "section": true, "summary": true, "table": true,
	"tbody": true, "td": true, "tfoot": true, "th": true, "thead": true, "tr": true,
	"ul": true,
}
