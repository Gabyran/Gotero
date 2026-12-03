package epub

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type CFIStepType int

const (
	CFIElementStep CFIStepType = iota
	CFITextStep
)

type CFIStep struct {
	Type  CFIStepType
	Index int
	ID    string
}

type CFITerminal struct {
	Offset    int
	Assertion string
}

type CFIPath struct {
	Steps    []CFIStep
	Terminal CFITerminal
}

type CFI struct {
	Base  CFIPath
	Path  CFIPath
	Start *CFIPath
	End   *CFIPath
}

var errCFI = errors.New("epub: invalid cfi")

func (c CFI) IsRange() bool {
	return c.Start != nil && c.End != nil
}

func (c CFI) String() string {
	var sb strings.Builder
	sb.WriteString("epubcfi(")
	sb.WriteString(c.Base.encode())
	sb.WriteByte('!')
	sb.WriteString(c.Path.encode())
	if c.Start != nil {
		sb.WriteByte(',')
		sb.WriteString(c.Start.encode())
	}
	if c.End != nil {
		sb.WriteByte(',')
		sb.WriteString(c.End.encode())
	}
	sb.WriteByte(')')
	return sb.String()
}

func (p CFIPath) encode() string {
	var sb strings.Builder
	if len(p.Steps) > 0 {
		sb.WriteByte('/')
		for i, st := range p.Steps {
			if i > 0 {
				sb.WriteByte('/')
			}
			if st.Type == CFITextStep {
				sb.WriteString(strconv.Itoa(1 + 2*st.Index))
			} else {
				sb.WriteString(strconv.Itoa(2 * (st.Index + 1)))
			}
			if st.ID != "" {
				sb.WriteByte('[')
				sb.WriteString(escapeCFIText(st.ID))
				sb.WriteByte(']')
			}
		}
	}
	if p.Terminal.Offset >= 0 {
		sb.WriteByte(':')
		sb.WriteString(strconv.Itoa(p.Terminal.Offset))
	}
	if p.Terminal.Assertion != "" {
		sb.WriteByte('[')
		sb.WriteString(escapeCFIText(p.Terminal.Assertion))
		sb.WriteByte(']')
	}
	return sb.String()
}

func escapeCFIText(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '^', '[', ']', '(', ')', ',', ';', '=':
			sb.WriteByte('^')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

func unescapeCFIText(s string) (string, error) {
	var sb strings.Builder
	escaped := false
	for _, r := range s {
		if escaped {
			sb.WriteRune(r)
			escaped = false
			continue
		}
		if r == '^' {
			escaped = true
			continue
		}
		sb.WriteRune(r)
	}
	if escaped {
		return "", fmt.Errorf("%w: dangling escape", errCFI)
	}
	return sb.String(), nil
}

func splitCFI(s string, sep byte) []string {
	var out []string
	depth := 0
	escaped := false
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c == '[' {
			depth++
			continue
		}
		if c == ']' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if c == sep && depth == 0 {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	out = append(out, s[start:])
	return out
}

func firstTopLevel(s string, sep byte) int {
	depth := 0
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c == '[' {
			depth++
			continue
		}
		if c == ']' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if c == sep && depth == 0 {
			return i
		}
	}
	return -1
}

func takeCFIAssertion(s string) (string, string, bool) {
	i := strings.IndexByte(s, '[')
	if i < 0 {
		return s, "", false
	}
	depth := 0
	escaped := false
	for j := i; j < len(s); j++ {
		c := s[j]
		if escaped {
			escaped = false
			continue
		}
		if c == '^' {
			escaped = true
			continue
		}
		if c == '[' {
			depth++
			continue
		}
		if c == ']' {
			depth--
			if depth == 0 {
				if j != len(s)-1 {
					return "", "", false
				}
				text, err := unescapeCFIText(s[i+1 : j])
				if err != nil {
					return "", "", false
				}
				return s[:i], text, true
			}
		}
	}
	return "", "", false
}

func parseCFIStep(s string) (CFIStep, error) {
	var st CFIStep
	if s == "" {
		return st, fmt.Errorf("%w: empty step", errCFI)
	}
	numPart, id, hasID := takeCFIAssertion(s)
	if hasID {
		st.ID = id
	}
	n, err := strconv.Atoi(numPart)
	if err != nil || n <= 0 {
		return st, fmt.Errorf("%w: bad step %q", errCFI, s)
	}
	if n%2 == 0 {
		st.Type = CFIElementStep
		st.Index = n/2 - 1
	} else {
		st.Type = CFITextStep
		st.Index = (n - 1) / 2
	}
	return st, nil
}

func parseCFITerminal(s string) (CFITerminal, error) {
	t := CFITerminal{Offset: -1}
	head, assertion, hasAssertion := takeCFIAssertion(s)
	if hasAssertion {
		t.Assertion = assertion
	}
	if head != "" {
		n, err := strconv.Atoi(head)
		if err != nil || n < 0 {
			return t, fmt.Errorf("%w: bad terminal %q", errCFI, s)
		}
		t.Offset = n
	}
	return t, nil
}

func parseCFIPath(s string) (CFIPath, error) {
	p := CFIPath{Terminal: CFITerminal{Offset: -1}}
	head := s
	if i := firstTopLevel(s, ':'); i >= 0 {
		head = s[:i]
		t, err := parseCFITerminal(s[i+1:])
		if err != nil {
			return p, err
		}
		p.Terminal = t
	}
	if head == "" {
		return p, nil
	}
	if !strings.HasPrefix(head, "/") {
		return p, fmt.Errorf("%w: path must start with slash", errCFI)
	}
	for _, part := range splitCFI(head[1:], '/') {
		st, err := parseCFIStep(part)
		if err != nil {
			return p, err
		}
		p.Steps = append(p.Steps, st)
	}
	return p, nil
}

func ParseCFI(s string) (CFI, error) {
	var c CFI
	text := strings.TrimSpace(s)
	if !strings.HasPrefix(text, "epubcfi(") || !strings.HasSuffix(text, ")") {
		return c, fmt.Errorf("%w: missing epubcfi() wrapper", errCFI)
	}
	body := text[len("epubcfi(") : len(text)-1]
	parts := splitCFI(body, '!')
	if len(parts) != 2 {
		return c, fmt.Errorf("%w: expected one indirection", errCFI)
	}
	base, err := parseCFIPath(parts[0])
	if err != nil {
		return c, err
	}
	segments := splitCFI(parts[1], ',')
	var path CFIPath
	switch len(segments) {
	case 1:
		path, err = parseCFIPath(segments[0])
		if err != nil {
			return c, err
		}
	case 3:
		path, err = parseCFIPath(segments[0])
		if err != nil {
			return c, err
		}
		start, err := parseCFIPath(segments[1])
		if err != nil {
			return c, err
		}
		end, err := parseCFIPath(segments[2])
		if err != nil {
			return c, err
		}
		c.Start = &start
		c.End = &end
	default:
		return c, fmt.Errorf("%w: bad range", errCFI)
	}
	if len(base.Steps) < 2 {
		return c, fmt.Errorf("%w: base path has no spine steps", errCFI)
	}
	c.Base = base
	c.Path = path
	return c, nil
}

func compareCFISteps(a, b []CFIStep) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i].Index < b[i].Index {
			return -1
		}
		if a[i].Index > b[i].Index {
			return 1
		}
		if a[i].Type < b[i].Type {
			return -1
		}
		if a[i].Type > b[i].Type {
			return 1
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func (c CFI) compareTarget() ([]CFIStep, CFITerminal) {
	if c.IsRange() {
		steps := make([]CFIStep, 0, len(c.Path.Steps)+len(c.Start.Steps))
		steps = append(steps, c.Path.Steps...)
		steps = append(steps, c.Start.Steps...)
		return steps, c.Start.Terminal
	}
	return c.Path.Steps, c.Path.Terminal
}

func CompareCFI(a, b CFI) int {
	if r := compareCFISteps(a.Base.Steps, b.Base.Steps); r != 0 {
		return r
	}
	aSteps, aTerm := a.compareTarget()
	bSteps, bTerm := b.compareTarget()
	if r := compareCFISteps(aSteps, bSteps); r != 0 {
		return r
	}
	if aTerm.Offset >= 0 && bTerm.Offset >= 0 {
		if aTerm.Offset < bTerm.Offset {
			return -1
		}
		if aTerm.Offset > bTerm.Offset {
			return 1
		}
	}
	return 0
}

func (b *Book) chapterPath(spineIndex int) CFIPath {
	p := CFIPath{Terminal: CFITerminal{Offset: -1}}
	p.Steps = append(p.Steps, CFIStep{Type: CFIElementStep, Index: b.spineStep/2 - 1})
	p.Steps = append(p.Steps, CFIStep{Type: CFIElementStep, Index: spineIndex})
	return p
}

func cfiContainer(root *html.Node) *html.Node {
	if root == nil {
		return nil
	}
	if root.Type == html.ElementNode {
		return root
	}
	if root.Type == html.DocumentNode {
		return documentElement(root)
	}
	return nil
}

func precedingTextLength(n *html.Node) int {
	total := 0
	for s := n.PrevSibling; s != nil; s = s.PrevSibling {
		if s.Type != html.TextNode {
			break
		}
		total += utf16Len(s.Data)
	}
	return total
}

func pathFromPosition(container, node *html.Node, offset int) (CFIPath, bool) {
	p := CFIPath{Terminal: CFITerminal{Offset: -1}}
	var rev []CFIStep
	for cur := node; cur != nil && cur != container; cur = cur.Parent {
		switch cur.Type {
		case html.TextNode:
			index := textRunIndex(cur)
			if index < 0 {
				return p, false
			}
			rev = append(rev, CFIStep{Type: CFITextStep, Index: index})
		case html.ElementNode:
			index := elementIndex(cur)
			if index < 0 {
				return p, false
			}
			rev = append(rev, CFIStep{Type: CFIElementStep, Index: index})
		case html.CommentNode:
		default:
			return p, false
		}
	}
	if node == nil || node == container {
		return p, false
	}
	last := node
	for last.Parent != nil && last != container {
		last = last.Parent
	}
	if last != container {
		return p, false
	}
	for i := len(rev) - 1; i >= 0; i-- {
		p.Steps = append(p.Steps, rev[i])
	}
	if node.Type == html.TextNode {
		if offset < 0 {
			offset = 0
		}
		p.Terminal.Offset = precedingTextLength(node) + offset
	}
	return p, true
}

func (b *Book) CFIFromPosition(spineIndex int, root *html.Node, node *html.Node, offset int) string {
	container := cfiContainer(root)
	if container == nil {
		return ""
	}
	p, ok := pathFromPosition(container, node, offset)
	if !ok {
		return ""
	}
	c := CFI{Base: b.chapterPath(spineIndex), Path: p}
	return c.String()
}

func equalCFIStep(a, b CFIStep) bool {
	return a.Type == b.Type && a.Index == b.Index && a.ID == b.ID
}

func splitCFIPath(p CFIPath, n int) CFIPath {
	out := CFIPath{Terminal: p.Terminal}
	if n < len(p.Steps) {
		out.Steps = append(out.Steps, p.Steps[n:]...)
	}
	return out
}

func (b *Book) CFIFromRange(spineIndex int, root *html.Node, startNode *html.Node, startOffset int, endNode *html.Node, endOffset int) string {
	container := cfiContainer(root)
	if container == nil {
		return ""
	}
	startPath, ok := pathFromPosition(container, startNode, startOffset)
	if !ok {
		return ""
	}
	endPath, ok := pathFromPosition(container, endNode, endOffset)
	if !ok {
		return ""
	}
	common := 0
	for common < len(startPath.Steps) && common < len(endPath.Steps) && equalCFIStep(startPath.Steps[common], endPath.Steps[common]) {
		common++
	}
	c := CFI{Base: b.chapterPath(spineIndex)}
	if common == len(startPath.Steps) && common == len(endPath.Steps) && startPath.Terminal.Offset == endPath.Terminal.Offset {
		c.Path = startPath
		return c.String()
	}
	c.Path = CFIPath{Steps: append([]CFIStep(nil), startPath.Steps[:common]...), Terminal: CFITerminal{Offset: -1}}
	start := splitCFIPath(startPath, common)
	end := splitCFIPath(endPath, common)
	c.Start = &start
	c.End = &end
	return c.String()
}

func (b *Book) ResolveCFI(s string) (int, Position, Position, error) {
	c, err := ParseCFI(s)
	if err != nil {
		return 0, Position{}, Position{}, err
	}
	if len(c.Base.Steps) < 2 || c.Base.Steps[1].Type != CFIElementStep {
		return 0, Position{}, Position{}, fmt.Errorf("%w: bad spine base", errCFI)
	}
	spineIndex := c.Base.Steps[1].Index
	if spineIndex < 0 || spineIndex >= len(b.spine) {
		return 0, Position{}, Position{}, fmt.Errorf("%w: spine index %d out of range", errCFI, spineIndex)
	}
	doc, err := b.Document(spineIndex)
	if err != nil {
		return 0, Position{}, Position{}, err
	}
	container := documentElement(doc)
	if container == nil {
		return 0, Position{}, Position{}, fmt.Errorf("%w: empty document", errCFI)
	}
	if !c.IsRange() {
		start, err := resolveCFIPath(container, c.Path.Steps, c.Path.Terminal, false)
		if err != nil {
			return 0, Position{}, Position{}, err
		}
		return spineIndex, start, start, nil
	}
	startSteps := append(append([]CFIStep(nil), c.Path.Steps...), c.Start.Steps...)
	endSteps := append(append([]CFIStep(nil), c.Path.Steps...), c.End.Steps...)
	start, err := resolveCFIPath(container, startSteps, c.Start.Terminal, false)
	if err != nil {
		return 0, Position{}, Position{}, err
	}
	end, err := resolveCFIPath(container, endSteps, c.End.Terminal, true)
	if err != nil {
		return 0, Position{}, Position{}, err
	}
	return spineIndex, start, end, nil
}

func resolveCFIPath(container *html.Node, steps []CFIStep, terminal CFITerminal, end bool) (Position, error) {
	cur := container
	for i, st := range steps {
		if cur == nil {
			return Position{}, fmt.Errorf("%w: step outside document", errCFI)
		}
		if st.Type == CFIElementStep {
			var next *html.Node
			if st.ID != "" {
				next = findElementByID(container, st.ID)
			}
			if next == nil {
				next = nthElementChild(cur, st.Index)
			}
			if next == nil {
				return Position{}, fmt.Errorf("%w: missing element step %d", errCFI, st.Index)
			}
			cur = next
			continue
		}
		runs := textRuns(cur)
		if st.Index < 0 || st.Index >= len(runs) {
			return Position{}, fmt.Errorf("%w: missing text step %d", errCFI, st.Index)
		}
		if i != len(steps)-1 {
			return Position{}, fmt.Errorf("%w: text step before path end", errCFI)
		}
		if terminal.Offset >= 0 {
			return positionInRun(runs[st.Index], terminal.Offset), nil
		}
		return Position{Node: runs[st.Index][0], Offset: 0}, nil
	}
	if terminal.Offset >= 0 {
		return positionInElement(cur, terminal.Offset), nil
	}
	if end {
		return endOfElement(cur), nil
	}
	return Position{Node: cur, Offset: 0}, nil
}

func elementTextNodes(n *html.Node) []*html.Node {
	var nodes []*html.Node
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			nodes = append(nodes, cur)
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return nodes
}

func positionInElement(n *html.Node, offset int) Position {
	nodes := elementTextNodes(n)
	if len(nodes) == 0 {
		return Position{Node: n, Offset: 0}
	}
	if offset < 0 {
		offset = 0
	}
	remaining := offset
	for _, text := range nodes {
		length := utf16Len(text.Data)
		if remaining <= length {
			return Position{Node: text, Offset: remaining}
		}
		remaining -= length
	}
	last := nodes[len(nodes)-1]
	return Position{Node: last, Offset: utf16Len(last.Data)}
}

func endOfElement(n *html.Node) Position {
	nodes := elementTextNodes(n)
	if len(nodes) == 0 {
		return Position{Node: n, Offset: 0}
	}
	last := nodes[len(nodes)-1]
	return Position{Node: last, Offset: utf16Len(last.Data)}
}

func SortIndex(spineIndex int, charOffset int) string {
	if spineIndex < 0 {
		spineIndex = 0
	}
	if charOffset < 0 {
		charOffset = 0
	}
	return fmt.Sprintf("%05d|%08d", spineIndex, charOffset)
}
