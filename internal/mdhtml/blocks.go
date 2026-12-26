package mdhtml

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/text/cases"
)

type block struct {
	kind     string
	level    int
	text     string
	lang     string
	code     []string
	ordered  bool
	start    int
	tight    bool
	children []*block
	items    []*block
	header   []string
	aligns   []string
	rows     [][]string
	html     string
}

type blockParser struct {
	st *state
}

var (
	atxRe      = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	listRe     = regexp.MustCompile(`^( *)([-+*]|\d{1,9}[.)])([ \t]+|$)(.*)$`)
	footDefRe  = regexp.MustCompile(`^ {0,3}\[\^([^\]]+)\]:[ \t]*(.*)$`)
	refDefRe   = regexp.MustCompile(`^ {0,3}\[([^\]]+)\]:[ \t]*(.*)$`)
	tableDelim = regexp.MustCompile(`^ {0,3}\|?[ \t]*:?-+:?[ \t]*(\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$`)
	htmlTagRe  = regexp.MustCompile(`^</?[A-Za-z][A-Za-z0-9-]*(\s|/?>|$)`)
)

func (p *blockParser) parse(lines []string) []*block {
	var out []*block
	i := 0
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			i++
			continue
		}
		if b, next, ok := p.footnoteDef(lines, i); ok {
			_ = b
			i = next
			continue
		}
		if _, _, ok := p.refDef(line); ok {
			i++
			continue
		}
		if fence, info, ok := fenceOpen(line); ok {
			i = p.fenced(lines, i, fence, info, &out)
			continue
		}
		if next, ok := p.tryMathBlock(lines, i, &out); ok {
			i = next
			continue
		}
		if indentOf(line) >= 4 {
			i = p.indentedCode(lines, i, &out)
			continue
		}
		if m := atxRe.FindStringSubmatch(line); m != nil {
			text := ""
			if len(m) > 2 {
				text = strings.TrimSpace(m[2])
			}
			out = append(out, &block{kind: "h", level: len(m[1]), text: trimClosingHashes(text)})
			i++
			continue
		}
		if isHR(line) {
			out = append(out, &block{kind: "hr"})
			i++
			continue
		}
		if isQuote(line) {
			i = p.quote(lines, i, &out)
			continue
		}
		if indentOf(line) <= 3 && isHTMLBlockStart(line) {
			i = p.htmlBlock(lines, i, &out)
			continue
		}
		if m := listRe.FindStringSubmatch(line); m != nil {
			i = p.list(lines, i, &out)
			continue
		}
		if i+1 < len(lines) && isSetext(lines[i+1]) && indentOf(lines[i+1]) < 4 && strings.TrimSpace(line) != "" && indentOf(line) < 4 {
			level := 2
			if strings.HasPrefix(strings.TrimSpace(lines[i+1]), "=") {
				level = 1
			}
			out = append(out, &block{kind: "h", level: level, text: strings.TrimSpace(line)})
			i += 2
			continue
		}
		if i+1 < len(lines) && isTableDelim(lines[i+1]) && strings.Contains(line, "|") {
			i = p.table(lines, i, &out)
			continue
		}
		i = p.paragraph(lines, i, &out)
	}
	return out
}

func (p *blockParser) startsParagraph(lines []string, i int) bool {
	if i == 0 {
		return false
	}
	prev := lines[i-1]
	return strings.TrimSpace(prev) != "" && indentOf(prev) >= 4
}

func (p *blockParser) refDef(line string) (linkRef, int, bool) {
	m := refDefRe.FindStringSubmatch(line)
	if m == nil {
		return linkRef{}, 0, false
	}
	if hasUnescapedBracket(m[1]) {
		return linkRef{}, 0, false
	}
	raw := unescapeLabel(m[1])
	label := normalizeLabel(raw)
	dest, title := splitDest(m[2])
	if dest == "" {
		return linkRef{}, 0, false
	}
	if _, exists := p.st.refs[label]; !exists {
		p.st.refs[label] = linkRef{dest: html.UnescapeString(dest), title: title}
	}
	ref := p.st.refs[label]
	return ref, 1, true
}

func hasUnescapedBracket(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '[' || s[i] == ']' {
			return true
		}
	}
	return false
}

func unescapeLabel(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isASCIIPunct(s[i+1]) {
			b.WriteByte(s[i+1])
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return html.UnescapeString(b.String())
}

func normalizeLabel(s string) string {
	return cases.Fold().String(strings.Join(strings.Fields(s), " "))
}

func splitDest(s string) (string, string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	if strings.HasPrefix(s, "<") {
		if end := strings.IndexByte(s, '>'); end > 0 {
			return s[1:end], trimTitle(s[end+1:])
		}
	}
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return "", ""
	}
	return parts[0], trimTitle(strings.Join(parts[1:], " "))
}

func trimTitle(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '(' && s[len(s)-1] == ')') {
			return s[1 : len(s)-1]
		}
	}
	return ""
}

func (p *blockParser) footnoteDef(lines []string, i int) (*block, int, bool) {
	m := footDefRe.FindStringSubmatch(lines[i])
	if m == nil {
		return nil, i, false
	}
	label := normalizeLabel(m[1])
	var content []string
	if strings.TrimSpace(m[2]) != "" {
		content = append(content, m[2])
	}
	j := i + 1
	for j < len(lines) {
		line := lines[j]
		if strings.TrimSpace(line) == "" {
			content = append(content, "")
			j++
			continue
		}
		if indentOf(line) >= 2 || strings.HasPrefix(line, "\t") {
			content = append(content, stripIndent(line, 2))
			j++
			continue
		}
		break
	}
	for len(content) > 0 && strings.TrimSpace(content[len(content)-1]) == "" {
		content = content[:len(content)-1]
	}
	if _, ok := p.st.footDefs[label]; !ok {
		p.st.footDefs[label] = content
		p.st.footOrder = append(p.st.footOrder, label)
	}
	return nil, j, true
}

func fenceOpen(line string) (string, string, bool) {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 {
		return "", "", false
	}
	if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
		ch := t[0]
		n := 0
		for n < len(t) && t[n] == ch {
			n++
		}
		info := strings.TrimSpace(t[n:])
		if ch == '`' && strings.ContainsRune(info, '`') {
			return "", "", false
		}
		return strings.Repeat(string(ch), n), info, true
	}
	return "", "", false
}

func (p *blockParser) fenced(lines []string, i int, fence, info string, out *[]*block) int {
	openIndent := indentOf(lines[i])
	i++
	var code []string
	closed := false
	for i < len(lines) {
		line := lines[i]
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) <= 3 && isFenceClose(t, fence) {
			i++
			closed = true
			break
		}
		code = append(code, stripIndent(line, openIndent))
		i++
	}
	if !closed && len(code) > 0 && code[len(code)-1] == "" {
		code = code[:len(code)-1]
	}
	lang := ""
	if info != "" {
		lang = strings.Fields(info)[0]
	}
	*out = append(*out, &block{kind: "code", lang: lang, code: code})
	return i
}

func (p *blockParser) isMathBlockOpener(line string) bool {
	if indentOf(line) >= 4 {
		return false
	}
	t := strings.TrimSpace(line)
	if t == "$$" {
		return true
	}
	if !p.st.opts.Math {
		return false
	}
	if strings.HasPrefix(t, "$$") {
		if strings.HasSuffix(t, "$$") && len(t) >= 4 {
			inner := t[2 : len(t)-2]
			return strings.TrimSpace(inner) != "" && !strings.Contains(inner, "$$")
		}
		return !strings.Contains(t[2:], "$$")
	}
	if strings.HasPrefix(t, "\\[") {
		if t == "\\[" {
			return true
		}
		if strings.HasSuffix(t, "\\]") && len(t) >= 4 {
			inner := t[2 : len(t)-2]
			return strings.TrimSpace(inner) != "" && !strings.Contains(inner, "\\]")
		}
		return !strings.Contains(t[2:], "\\]")
	}
	return false
}

func (p *blockParser) tryMathBlock(lines []string, i int, out *[]*block) (int, bool) {
	line := lines[i]
	if indentOf(line) >= 4 {
		return i, false
	}
	t := strings.TrimSpace(line)
	if t == "$$" {
		return p.mathDelim(lines, i, "$$", "", out), true
	}
	if !p.st.opts.Math {
		return i, false
	}
	if strings.HasPrefix(t, "$$") {
		if strings.HasSuffix(t, "$$") && len(t) >= 4 {
			inner := t[2 : len(t)-2]
			if strings.TrimSpace(inner) != "" && !strings.Contains(inner, "$$") {
				*out = append(*out, &block{kind: "math", code: []string{strings.TrimSpace(inner)}})
				return i + 1, true
			}
			return i, false
		}
		if !strings.Contains(t[2:], "$$") {
			return p.mathDelim(lines, i, "$$", strings.TrimSpace(t[2:]), out), true
		}
	}
	if strings.HasPrefix(t, "\\[") {
		if t == "\\[" {
			return p.mathDelim(lines, i, "\\]", "", out), true
		}
		if strings.HasSuffix(t, "\\]") && len(t) >= 4 {
			inner := t[2 : len(t)-2]
			if strings.TrimSpace(inner) != "" && !strings.Contains(inner, "\\]") {
				*out = append(*out, &block{kind: "math", code: []string{strings.TrimSpace(inner)}})
				return i + 1, true
			}
			return i, false
		}
		if !strings.Contains(t[2:], "\\]") {
			return p.mathDelim(lines, i, "\\]", strings.TrimSpace(t[2:]), out), true
		}
	}
	return i, false
}

func (p *blockParser) mathDelim(lines []string, i int, closeDelim, first string, out *[]*block) int {
	i++
	var code []string
	if first != "" {
		code = append(code, first)
	}
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == closeDelim {
			i++
			break
		}
		if p.st.opts.Math && strings.HasSuffix(trimmed, closeDelim) {
			before := strings.TrimSpace(strings.TrimSuffix(trimmed, closeDelim))
			if before != "" {
				code = append(code, before)
			}
			i++
			break
		}
		code = append(code, lines[i])
		i++
	}
	*out = append(*out, &block{kind: "math", code: code})
	return i
}

func isHR(line string) bool {
	t := strings.TrimSpace(line)
	if len(t) < 3 {
		return false
	}
	ch := t[0]
	if ch != '-' && ch != '*' && ch != '_' {
		return false
	}
	n := 0
	for _, r := range t {
		switch r {
		case rune(ch):
			n++
		case ' ', '\t':
		default:
			return false
		}
	}
	return n >= 3
}

func isSetext(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	ch := t[0]
	if ch != '=' && ch != '-' {
		return false
	}
	for _, r := range t {
		if r != rune(ch) {
			return false
		}
	}
	return true
}

func isQuote(line string) bool {
	t := strings.TrimLeft(line, " ")
	return len(line)-len(t) <= 3 && strings.HasPrefix(t, ">")
}

func (p *blockParser) quote(lines []string, i int, out *[]*block) int {
	var inner []string
	lastBlank := false
	fence := ""
	for i < len(lines) {
		line := lines[i]
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) <= 3 && strings.HasPrefix(t, ">") {
			t = strings.TrimPrefix(t, ">")
			t = strings.TrimPrefix(t, " ")
			if fence == "" {
				if f, _, ok := fenceOpen(t); ok {
					fence = f
				}
			} else if isFenceClose(t, fence) {
				fence = ""
			}
			inner = append(inner, t)
			lastBlank = strings.TrimSpace(t) == ""
			i++
			continue
		}
		if strings.TrimSpace(line) == "" {
			break
		}
		if lastBlank || fence != "" || startsNewBlock(line) {
			break
		}
		inner = append(inner, line)
		i++
	}
	*out = append(*out, &block{kind: "quote", children: p.parse(inner)})
	return i
}

func isFenceClose(line, fence string) bool {
	t := strings.TrimSpace(line)
	if len(t) < len(fence) || t[0] != fence[0] {
		return false
	}
	n := 0
	for n < len(t) && t[n] == fence[0] {
		n++
	}
	return n >= len(fence) && strings.TrimSpace(t[n:]) == ""
}

func startsNewBlock(line string) bool {
	if atxRe.MatchString(line) {
		return true
	}
	if isHR(line) || isQuote(line) {
		return true
	}
	if _, _, ok := fenceOpen(line); ok {
		return true
	}
	if m := listRe.FindStringSubmatch(line); m != nil && m[4] != "" {
		return true
	}
	if footDefRe.MatchString(line) || refDefRe.MatchString(line) {
		return true
	}
	return isHTMLBlockStart(line)
}

func trimClosingHashes(text string) string {
	text = strings.TrimRight(text, " \t")
	n := 0
	for n < len(text) && text[len(text)-1-n] == '#' {
		n++
	}
	if n == 0 {
		return text
	}
	rest := text[:len(text)-n]
	if rest == "" {
		return ""
	}
	if strings.HasSuffix(rest, " ") || strings.HasSuffix(rest, "\t") {
		return strings.TrimRight(rest, " \t")
	}
	return text
}

func indentOf(line string) int {
	n := 0
	for _, r := range line {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4 - n%4
		} else {
			break
		}
	}
	return n
}

func spaces(line string) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

func stripLeading(line string, n int) string {
	i := 0
	for i < n && i < len(line) && line[i] == ' ' {
		i++
	}
	return line[i:]
}

func stripIndent(line string, n int) string {
	i := 0
	col := 0
	for i < len(line) && col < n {
		if line[i] == ' ' {
			col++
			i++
		} else if line[i] == '\t' {
			col += 4 - col%4
			i++
		} else {
			break
		}
	}
	return line[i:]
}

func (p *blockParser) indentedCode(lines []string, i int, out *[]*block) int {
	var code []string
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			code = append(code, "")
			i++
			continue
		}
		if indentOf(line) < 4 {
			break
		}
		code = append(code, stripIndent(line, 4))
		i++
	}
	for len(code) > 0 && strings.TrimSpace(code[len(code)-1]) == "" {
		code = code[:len(code)-1]
	}
	*out = append(*out, &block{kind: "code", code: code})
	return i
}

func isHTMLBlockStart(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "<") {
		return false
	}
	if strings.HasPrefix(t, "<!--") || strings.HasPrefix(t, "<!") || strings.HasPrefix(t, "<?") {
		return true
	}
	if !htmlTagRe.MatchString(t) {
		return false
	}
	name := strings.ToLower(strings.TrimLeft(t, "</"))
	for _, tag := range htmlBlockTags {
		if strings.HasPrefix(name, tag) {
			return true
		}
	}
	return false
}

var htmlBlockTags = []string{
	"address", "article", "aside", "base", "blockquote", "body", "caption", "center", "col",
	"colgroup", "dd", "details", "dialog", "dir", "div", "dl", "dt", "fieldset", "figcaption",
	"figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "head", "header", "hr",
	"html", "iframe", "legend", "li", "link", "main", "menu", "nav", "ol", "p", "pre",
	"script", "section", "style", "summary", "table", "tbody", "td", "tfoot", "th", "thead",
	"title", "tr", "ul", "video", "audio", "canvas", "svg", "math", "picture", "source",
}

func (p *blockParser) htmlBlock(lines []string, i int, out *[]*block) int {
	var parts []string
	comment := strings.HasPrefix(strings.TrimSpace(lines[i]), "<!--")
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			if comment {
				parts = append(parts, line)
				i++
				continue
			}
			break
		}
		parts = append(parts, line)
		i++
		if comment && strings.Contains(line, "-->") {
			break
		}
	}
	*out = append(*out, &block{kind: "html", html: strings.Join(parts, "\n")})
	return i
}

func (p *blockParser) paragraph(lines []string, i int, out *[]*block) int {
	var parts []string
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			break
		}
		if len(parts) > 0 && indentOf(line) < 4 && isSetext(line) {
			level := 2
			if strings.HasPrefix(strings.TrimSpace(line), "=") {
				level = 1
			}
			text := strings.TrimRight(strings.Join(parts, "\n"), " \t")
			*out = append(*out, &block{kind: "h", level: level, text: strings.TrimLeft(text, " ")})
			return i + 1
		}
		if len(parts) > 0 && indentOf(line) < 4 {
			if _, _, ok := fenceOpen(line); ok {
				break
			}
			if atxRe.MatchString(line) || isHR(line) || isQuote(line) {
				break
			}
			if m := listRe.FindStringSubmatch(line); m != nil && canInterruptParagraph(m) {
				break
			}
			if footDefRe.MatchString(line) || refDefRe.MatchString(line) {
				break
			}
			if isHTMLBlockStart(line) {
				break
			}
			if p.st.opts.Math && p.isMathBlockOpener(line) {
				break
			}
		}
		parts = append(parts, strings.TrimLeft(line, " "))
		i++
	}
	text := strings.TrimRight(strings.Join(parts, "\n"), " \t")
	*out = append(*out, &block{kind: "p", text: text})
	return i
}

func (p *blockParser) list(lines []string, i int, out *[]*block) int {
	first := listRe.FindStringSubmatch(lines[i])
	ordered := first[2][0] != '-' && first[2][0] != '+' && first[2][0] != '*'
	start := 1
	if ordered {
		start = parseOrdinal(first[2])
	}
	lb := &block{kind: "list", ordered: ordered, start: start, tight: true}
	indent := len(first[1])
	sig := markerSig(first)
	for i < len(lines) {
		m := listRe.FindStringSubmatch(lines[i])
		if m == nil {
			break
		}
		if len(m[1]) < indent || len(m[1]) > indent+3 {
			break
		}
		ord := m[2][0] != '-' && m[2][0] != '+' && m[2][0] != '*'
		if ord != ordered || markerSig(m) != sig {
			break
		}
		ws := len(m[3])
		content := m[4]
		if ws > 4 {
			content = strings.Repeat(" ", ws-1) + m[4]
			ws = 1
		}
		if ws == 0 {
			ws = 1
		}
		contentIndent := len(m[1]) + len(m[2]) + ws
		itemLines := []string{content}
		i++
		blank := false
		for i < len(lines) {
			line := lines[i]
			if strings.TrimSpace(line) == "" {
				itemLines = append(itemLines, "")
				blank = true
				i++
				continue
			}
			if nm := listRe.FindStringSubmatch(line); nm != nil && len(nm[1]) < contentIndent {
				break
			}
			if indentOf(line) >= contentIndent {
				itemLines = append(itemLines, stripIndent(line, contentIndent))
				i++
				continue
			}
			if blank {
				break
			}
			if indentOf(line) >= len(m[1])+1 && !startsNewBlock(line) {
				itemLines = append(itemLines, strings.TrimLeft(line, " "))
				i++
				continue
			}
			if blank {
				break
			}
			if startsNewBlock(line) {
				break
			}
			itemLines = append(itemLines, strings.TrimLeft(line, " "))
			i++
			blank = false
		}
		for len(itemLines) > 0 && strings.TrimSpace(itemLines[len(itemLines)-1]) == "" {
			itemLines = itemLines[:len(itemLines)-1]
			lb.tight = false
		}
		if blank && i < len(lines) && strings.TrimSpace(lines[i]) != "" {
			lb.tight = false
		}
		children := p.parse(itemLines)
		if len(children) > 1 {
			lb.tight = false
		}
		lb.items = append(lb.items, &block{kind: "item", children: children})
	}
	*out = append(*out, lb)
	return i
}

func canInterruptParagraph(m []string) bool {
	if m == nil || m[4] == "" {
		return false
	}
	marker := m[2]
	if marker[0] == '-' || marker[0] == '+' || marker[0] == '*' {
		return true
	}
	return parseOrdinal(marker) == 1
}

func markerSig(m []string) string {
	if m[2][0] == '-' || m[2][0] == '+' || m[2][0] == '*' {
		return string(m[2][0])
	}
	return string(m[2][len(m[2])-1])
}

func parseOrdinal(marker string) int {
	n := 0
	for _, r := range marker {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	if n < 0 {
		return 1
	}
	return n
}

func isTableDelim(line string) bool {
	if !strings.Contains(line, "-") || !strings.Contains(line, "|") {
		return false
	}
	return tableDelim.MatchString(line)
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	var cells []string
	var cur strings.Builder
	inCode := false
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		switch c {
		case '\\':
			escaped = true
			cur.WriteByte(c)
		case '`':
			inCode = !inCode
			cur.WriteByte(c)
		case '|':
			if inCode {
				cur.WriteByte(c)
			} else {
				cells = append(cells, strings.TrimSpace(cur.String()))
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	cells = append(cells, strings.TrimSpace(cur.String()))
	return cells
}

func (p *blockParser) table(lines []string, i int, out *[]*block) int {
	header := splitRow(lines[i])
	aligns := tableAligns(lines[i+1])
	i += 2
	var rows [][]string
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" || !strings.Contains(line, "|") {
			break
		}
		rows = append(rows, splitRow(line))
		i++
	}
	*out = append(*out, &block{kind: "table", header: header, aligns: aligns, rows: rows})
	return i
}

func tableAligns(line string) []string {
	cells := splitRow(line)
	out := make([]string, len(cells))
	for i, c := range cells {
		c = strings.TrimSpace(c)
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		switch {
		case left && right:
			out[i] = "center"
		case left:
			out[i] = "left"
		case right:
			out[i] = "right"
		}
	}
	return out
}
