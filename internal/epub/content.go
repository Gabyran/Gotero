package epub

import (
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type Position struct {
	Node   *html.Node
	Offset int
}

var xmlEncodingRe = regexp.MustCompile(`(?i)<\?xml[^>]*encoding\s*=\s*["']([^"']+)["']`)

var metaCharsetRe = regexp.MustCompile(`(?i)<meta[^>]+charset\s*=\s*["']?([A-Za-z0-9_.:-]+)`)

func (b *Book) ReadFile(href string) ([]byte, error) {
	if b.encrypted {
		return nil, ErrEncrypted
	}
	return b.readResource(href)
}

func (b *Book) readResource(href string) ([]byte, error) {
	raw, _ := splitFragment(href)
	decoded := decodeHref(raw)
	data, err := b.readEntryName(cleanPath(decoded))
	if err == nil {
		return data, nil
	}
	if alt := cleanPath(raw); alt != "" && alt != cleanPath(decoded) {
		return b.readEntryName(alt)
	}
	return nil, fmt.Errorf("%w: %s", ErrNotFound, href)
}

func (b *Book) Resolve(base, ref string) string {
	return resolveRef(base, ref)
}

func resolveRef(base, ref string) string {
	if ref == "" {
		return ""
	}
	if isAbsoluteRef(ref) {
		return ref
	}
	bp, _ := splitFragment(base)
	bp = decodeHref(bp)
	p, frag := splitFragment(ref)
	p = decodeHref(p)
	var out string
	switch {
	case p == "":
		out = cleanPath(bp)
	case strings.HasPrefix(p, "/"):
		out = cleanPath(p)
	default:
		out = cleanPath(path.Join(path.Dir(bp), p))
	}
	if frag != "" {
		out += "#" + decodeHref(frag)
	}
	return out
}

func isAbsoluteRef(ref string) bool {
	if strings.HasPrefix(ref, "//") {
		return true
	}
	i := strings.IndexByte(ref, ':')
	if i <= 0 {
		return false
	}
	for j, r := range ref[:i] {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			continue
		}
		if j > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.') {
			continue
		}
		return false
	}
	return true
}

func (b *Book) SpineIndex(href string) int {
	p, _ := splitFragment(href)
	want := strings.ToLower(cleanPath(decodeHref(p)))
	for i, item := range b.spine {
		if strings.ToLower(item.Href) == want {
			return i
		}
	}
	return -1
}

func (b *Book) SpineIndexFrom(base, ref string) int {
	return b.SpineIndex(b.Resolve(base, ref))
}

func (b *Book) SetDocumentCache(n int) {
	if n < 0 {
		n = 0
	}
	b.cacheMu.Lock()
	defer b.cacheMu.Unlock()
	b.cacheMax = n
	for b.cacheList.Len() > b.cacheMax {
		b.evictLocked()
	}
}

func (b *Book) ReleaseDocument(index int) {
	b.cacheMu.Lock()
	defer b.cacheMu.Unlock()
	if el, ok := b.cacheElems[index]; ok {
		b.cacheList.Remove(el)
		delete(b.cacheElems, index)
		delete(b.cachedDocs, index)
	}
}

func (b *Book) cacheTouchLocked(index int) *html.Node {
	el, ok := b.cacheElems[index]
	if !ok {
		return nil
	}
	b.cacheList.MoveToFront(el)
	return b.cachedDocs[index]
}

func (b *Book) cacheStoreLocked(index int, node *html.Node) {
	if b.cacheMax <= 0 {
		return
	}
	if el, ok := b.cacheElems[index]; ok {
		b.cacheList.MoveToFront(el)
		b.cachedDocs[index] = node
		return
	}
	el := b.cacheList.PushFront(index)
	b.cacheElems[index] = el
	b.cachedDocs[index] = node
	for b.cacheList.Len() > b.cacheMax {
		b.evictLocked()
	}
}

func (b *Book) evictLocked() {
	el := b.cacheList.Back()
	if el == nil {
		return
	}
	index := el.Value.(int)
	b.cacheList.Remove(el)
	delete(b.cacheElems, index)
	delete(b.cachedDocs, index)
}

func (b *Book) Document(index int) (*html.Node, error) {
	if index < 0 || index >= len(b.spine) {
		return nil, fmt.Errorf("epub: spine index %d out of range", index)
	}
	if b.encrypted {
		return nil, ErrEncrypted
	}
	b.cacheMu.Lock()
	if node := b.cacheTouchLocked(index); node != nil {
		b.cacheMu.Unlock()
		return node, nil
	}
	b.cacheMu.Unlock()
	data, err := b.readResource(b.spine[index].Href)
	if err != nil {
		return nil, err
	}
	node, err := html.Parse(bytes.NewReader(decodeMarkup(data)))
	if err != nil {
		return nil, fmt.Errorf("epub: parse %s: %w", b.spine[index].Href, err)
	}
	b.cacheMu.Lock()
	b.cacheStoreLocked(index, node)
	b.cacheMu.Unlock()
	return node, nil
}

func (b *Book) Text(index int) (string, error) {
	doc, err := b.Document(index)
	if err != nil {
		return "", err
	}
	return textFromDoc(doc), nil
}

func (b *Book) TextLength(index int) (int, error) {
	if index < 0 || index >= len(b.spine) {
		return 0, fmt.Errorf("epub: spine index %d out of range", index)
	}
	if b.encrypted {
		return 0, ErrEncrypted
	}
	b.cacheMu.Lock()
	if n, ok := b.textLens[index]; ok {
		b.cacheMu.Unlock()
		return n, nil
	}
	b.cacheMu.Unlock()
	data, err := b.readResource(b.spine[index].Href)
	if err != nil {
		return 0, err
	}
	doc, err := html.Parse(bytes.NewReader(decodeMarkup(data)))
	if err != nil {
		return 0, fmt.Errorf("epub: parse %s: %w", b.spine[index].Href, err)
	}
	n := utf16Len(textFromDoc(doc))
	b.cacheMu.Lock()
	b.textLens[index] = n
	b.cacheMu.Unlock()
	return n, nil
}

func (b *Book) TotalTextLength() (int, error) {
	if b.encrypted {
		return 0, ErrEncrypted
	}
	total := 0
	for i := range b.spine {
		n, err := b.TextLength(i)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func textFromDoc(doc *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "script", "style", "template":
				return
			}
		}
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "p", "div", "br", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
				sb.WriteByte('\n')
			}
		}
	}
	walk(doc)
	return sb.String()
}

func decodeMarkup(data []byte) []byte {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(data) >= 2 && (data[0] == 0xFE && data[1] == 0xFF || data[0] == 0xFF && data[1] == 0xFE) {
		if r, err := charset.NewReader(bytes.NewReader(data), "text/html"); err == nil {
			if out, err := io.ReadAll(r); err == nil {
				return out
			}
		}
		return data
	}
	label := ""
	if m := xmlEncodingRe.FindSubmatch(data); m != nil {
		label = string(m[1])
	} else if m := metaCharsetRe.FindSubmatch(data); m != nil {
		label = string(m[1])
	}
	if label == "" || strings.EqualFold(label, "utf-8") || strings.EqualFold(label, "utf8") {
		return data
	}
	r, err := charset.NewReaderLabel(label, bytes.NewReader(data))
	if err != nil {
		return data
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return data
	}
	return out
}

func documentElement(doc *html.Node) *html.Node {
	if doc == nil {
		return nil
	}
	if doc.Type == html.ElementNode {
		return doc
	}
	for c := doc.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return c
		}
	}
	return nil
}

func attrValue(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func nthElementChild(n *html.Node, index int) *html.Node {
	if index < 0 {
		return nil
	}
	i := 0
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if i == index {
			return c
		}
		i++
	}
	return nil
}

func findElementByID(root *html.Node, id string) *html.Node {
	if root == nil || id == "" {
		return nil
	}
	if root.Type == html.ElementNode && attrValue(root, "id") == id {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if n := findElementByID(c, id); n != nil {
			return n
		}
	}
	return nil
}

func findFirstElement(n *html.Node, name string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == name {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findFirstElement(c, name); found != nil {
			return found
		}
	}
	return nil
}

func findAllElements(n *html.Node, name string) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.ElementNode && cur.Data == name {
			out = append(out, cur)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return out
}

func nodeText(n *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			sb.WriteString(cur.Data)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(sb.String()), " ")
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func utf16ToRuneOffset(s string, offset int) int {
	if offset <= 0 {
		return 0
	}
	units := 0
	runes := 0
	for _, r := range s {
		if units >= offset {
			return runes
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		runes++
	}
	return runes
}

func runeToUTF16Offset(s string, offset int) int {
	if offset <= 0 {
		return 0
	}
	units := 0
	runes := 0
	for _, r := range s {
		if runes >= offset {
			break
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		runes++
	}
	return units
}

func textRunIndex(n *html.Node) int {
	if n == nil || n.Parent == nil || n.Type != html.TextNode {
		return -1
	}
	index := 0
	inRun := false
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			if !inRun {
				if c == n {
					return index
				}
				index++
				inRun = true
			} else if c == n {
				return index - 1
			}
			continue
		}
		inRun = false
		if c == n {
			return -1
		}
	}
	return -1
}

func elementIndex(n *html.Node) int {
	if n == nil || n.Parent == nil || n.Type != html.ElementNode {
		return -1
	}
	index := 0
	for c := n.Parent.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if c == n {
			return index
		}
		index++
	}
	return -1
}

func textRuns(n *html.Node) [][]*html.Node {
	var runs [][]*html.Node
	var cur []*html.Node
	flush := func() {
		if len(cur) > 0 {
			runs = append(runs, cur)
			cur = nil
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			cur = append(cur, c)
			continue
		}
		flush()
	}
	flush()
	return runs
}

func runLength(run []*html.Node) int {
	n := 0
	for _, t := range run {
		n += utf16Len(t.Data)
	}
	return n
}

func offsetInRun(run []*html.Node, offset int) (*html.Node, int) {
	if len(run) == 0 {
		return nil, 0
	}
	if offset < 0 {
		offset = 0
	}
	remaining := offset
	for _, t := range run {
		l := utf16Len(t.Data)
		if remaining <= l {
			return t, remaining
		}
		remaining -= l
	}
	last := run[len(run)-1]
	return last, utf16Len(last.Data)
}

func positionInRun(run []*html.Node, offset int) Position {
	node, off := offsetInRun(run, offset)
	return Position{Node: node, Offset: off}
}

func parseIndex(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("epub: invalid index %q", s)
	}
	return n, nil
}
