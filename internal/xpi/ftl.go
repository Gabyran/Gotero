package xpi

import (
	"math"
	"runtime"
	"strconv"
	"strings"
)

type ftlBundle struct {
	messages map[string]*ftlMessage
	terms    map[string]*ftlMessage
}

type ftlMessage struct {
	id    string
	value *ftlPattern
	attrs map[string]*ftlPattern
}

type ftlPattern struct {
	elems []ftlElem
}

type ftlElem interface{}

type ftlText struct{ text string }

type ftlPlace struct{ expr ftlExpr }

type ftlExpr interface{}

type ftlVar struct{ name string }

type ftlLit struct{ text string }

type ftlNum struct{ n float64 }

type ftlRef struct {
	id   string
	attr string
	term bool
}

type ftlCall struct {
	name string
	args []ftlExpr
}

type ftlSelect struct {
	selector ftlExpr
	variants []ftlVariant
	def      int
}

type ftlVariant struct {
	key string
	pat *ftlPattern
}

func newFTLBundle() *ftlBundle {
	return &ftlBundle{messages: map[string]*ftlMessage{}, terms: map[string]*ftlMessage{}}
}

func (b *ftlBundle) merge(other *ftlBundle) {
	if other == nil {
		return
	}
	for id, msg := range other.messages {
		if _, ok := b.messages[id]; !ok {
			b.messages[id] = msg
		}
	}
	for id, msg := range other.terms {
		if _, ok := b.terms[id]; !ok {
			b.terms[id] = msg
		}
	}
}

type ftlParser struct {
	src string
	pos int
}

func parseFTL(src string) *ftlBundle {
	b := newFTLBundle()
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			i++
			continue
		}
		term := false
		head := trimmed
		if strings.HasPrefix(head, "-") {
			term = true
			head = head[1:]
		}
		eq := strings.Index(head, "=")
		if eq <= 0 {
			i++
			continue
		}
		id := strings.TrimSpace(head[:eq])
		if !validFTLID(id) {
			i++
			continue
		}
		rest := head[eq+1:]
		var body []string
		if strings.TrimSpace(rest) != "" {
			body = append(body, rest)
		}
		i++
		blanks := 0
		for i < len(lines) {
			l := lines[i]
			if strings.TrimSpace(l) == "" {
				j := i
				for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
					j++
				}
				if j < len(lines) && (strings.HasPrefix(lines[j], " ") || strings.HasPrefix(lines[j], "\t")) {
					blanks = j - i
					i = j
					continue
				}
				break
			}
			if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "\t") {
				break
			}
			for k := 0; k < blanks; k++ {
				body = append(body, "")
			}
			blanks = 0
			body = append(body, l)
			i++
		}
		text := strings.Join(body, "\n")
		p := &ftlParser{src: text}
		msg := &ftlMessage{id: id, value: normalizePattern(p.parsePattern(true, false)), attrs: map[string]*ftlPattern{}}
		for {
			p.skipWS()
			if p.eof() {
				break
			}
			if p.src[p.pos] != '.' {
				p.pos++
				continue
			}
			p.pos++
			name := p.readIdent()
			p.skipWS()
			if name == "" || p.eof() || p.src[p.pos] != '=' {
				break
			}
			p.pos++
			msg.attrs[name] = normalizePattern(p.parsePattern(true, false))
		}
		if term {
			b.terms[id] = msg
		} else {
			b.messages[id] = msg
		}
	}
	return b
}

func validFTLID(id string) bool {
	if id == "" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func (p *ftlParser) eof() bool { return p.pos >= len(p.src) }

func (p *ftlParser) skipWS() {
	for !p.eof() {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *ftlParser) readIdent() string {
	start := p.pos
	for !p.eof() {
		c := p.src[p.pos]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			p.pos++
			continue
		}
		break
	}
	return p.src[start:p.pos]
}

func (p *ftlParser) readAttr() string {
	if p.eof() || p.src[p.pos] != '.' {
		return ""
	}
	save := p.pos
	p.pos++
	name := p.readIdent()
	if name == "" {
		p.pos = save
		return ""
	}
	return name
}

func (p *ftlParser) readEscape() (string, bool) {
	if p.eof() {
		return "", false
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case '\\':
		return "\\", true
	case '{':
		return "{", true
	case '}':
		return "}", true
	case '"':
		return "\"", true
	case 'n':
		return "\n", true
	case 't':
		return "\t", true
	case 'r':
		return "\r", true
	case 'u':
		if p.pos+4 > len(p.src) {
			return "", false
		}
		n, err := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 32)
		if err != nil {
			return "", false
		}
		p.pos += 4
		return string(rune(n)), true
	}
	return string(c), true
}

func (p *ftlParser) readQuoted() string {
	p.pos++
	var b strings.Builder
	for !p.eof() {
		c := p.src[p.pos]
		if c == '"' {
			p.pos++
			break
		}
		if c == '\\' {
			p.pos++
			if s, ok := p.readEscape(); ok {
				b.WriteString(s)
			}
			continue
		}
		b.WriteByte(c)
		p.pos++
	}
	return b.String()
}

func (p *ftlParser) atAttrLine() bool {
	j := p.pos
	for j < len(p.src) && (p.src[j] == ' ' || p.src[j] == '\t') {
		j++
	}
	if j >= len(p.src) || p.src[j] != '.' {
		return false
	}
	j++
	if j >= len(p.src) {
		return false
	}
	c := p.src[j]
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '-'
}

func (p *ftlParser) atVariantLine() bool {
	j := p.pos
	for j < len(p.src) && (p.src[j] == ' ' || p.src[j] == '\t') {
		j++
	}
	if j >= len(p.src) {
		return false
	}
	if p.src[j] == '[' {
		return true
	}
	return p.src[j] == '*' && j+1 < len(p.src) && p.src[j+1] == '['
}

func (p *ftlParser) parsePattern(stopAttr, stopVariant bool) *ftlPattern {
	pat := &ftlPattern{}
	var b strings.Builder
	lineStart := p.pos == 0 || p.src[p.pos-1] == '\n'
	flush := func() {
		if b.Len() > 0 {
			pat.elems = append(pat.elems, ftlText{text: b.String()})
			b.Reset()
		}
	}
	for !p.eof() {
		c := p.src[p.pos]
		if lineStart {
			if stopAttr && p.atAttrLine() {
				break
			}
			if stopVariant && p.atVariantLine() {
				break
			}
		}
		switch c {
		case '{':
			flush()
			p.pos++
			pat.elems = append(pat.elems, ftlPlace{expr: p.parsePlaceable()})
			lineStart = false
		case '}':
			flush()
			return pat
		case '\n':
			b.WriteByte('\n')
			p.pos++
			for !p.eof() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
				p.pos++
			}
			lineStart = true
		case '\\':
			p.pos++
			if s, ok := p.readEscape(); ok {
				b.WriteString(s)
			}
			lineStart = false
		default:
			b.WriteByte(c)
			p.pos++
			lineStart = false
		}
	}
	flush()
	return pat
}

func (p *ftlParser) parsePlaceable() ftlExpr {
	p.skipWS()
	expr := p.parseExpr()
	p.skipWS()
	if strings.HasPrefix(p.src[p.pos:], "->") {
		p.pos += 2
		return p.parseSelect(expr)
	}
	if !p.eof() && p.src[p.pos] == '}' {
		p.pos++
	}
	return expr
}

func (p *ftlParser) parseExpr() ftlExpr {
	p.skipWS()
	if p.eof() {
		return ftlLit{}
	}
	c := p.src[p.pos]
	switch {
	case c == '$':
		p.pos++
		return ftlVar{name: p.readIdent()}
	case c == '-':
		p.pos++
		id := p.readIdent()
		return ftlRef{id: id, attr: p.readAttr(), term: true}
	case c == '"':
		return ftlLit{text: p.readQuoted()}
	case c >= '0' && c <= '9':
		start := p.pos
		for !p.eof() {
			d := p.src[p.pos]
			if d >= '0' && d <= '9' || d == '.' {
				p.pos++
				continue
			}
			break
		}
		n, _ := strconv.ParseFloat(p.src[start:p.pos], 64)
		return ftlNum{n: n}
	}
	id := p.readIdent()
	if id == "" {
		p.pos++
		return ftlLit{}
	}
	if !p.eof() && p.src[p.pos] == '(' {
		return p.parseCall(id)
	}
	return ftlRef{id: id, attr: p.readAttr()}
}

func (p *ftlParser) parseCall(name string) ftlExpr {
	p.pos++
	call := ftlCall{name: name}
	for {
		p.skipWS()
		if p.eof() || p.src[p.pos] == ')' {
			break
		}
		call.args = append(call.args, p.parseExpr())
		p.skipWS()
		if !p.eof() && p.src[p.pos] == ',' {
			p.pos++
			continue
		}
		break
	}
	if !p.eof() && p.src[p.pos] == ')' {
		p.pos++
	}
	return call
}

func (p *ftlParser) parseSelect(sel ftlExpr) ftlExpr {
	out := ftlSelect{selector: sel, def: -1}
	for {
		p.skipWS()
		if p.eof() {
			break
		}
		if p.src[p.pos] == '}' {
			p.pos++
			break
		}
		def := false
		if p.src[p.pos] == '*' {
			def = true
			p.pos++
			for !p.eof() && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
				p.pos++
			}
		}
		if p.eof() || p.src[p.pos] != '[' {
			p.pos++
			continue
		}
		p.pos++
		start := p.pos
		for !p.eof() && p.src[p.pos] != ']' {
			p.pos++
		}
		key := strings.TrimSpace(p.src[start:p.pos])
		if !p.eof() {
			p.pos++
		}
		pat := normalizePattern(p.parsePattern(false, true))
		if def {
			out.def = len(out.variants)
		}
		out.variants = append(out.variants, ftlVariant{key: key, pat: pat})
	}
	return out
}

func normalizePattern(pat *ftlPattern) *ftlPattern {
	if pat == nil || len(pat.elems) == 0 {
		return pat
	}
	if t, ok := pat.elems[0].(ftlText); ok {
		t.text = strings.TrimLeft(t.text, " \t\n")
		pat.elems[0] = t
	}
	last := len(pat.elems) - 1
	if t, ok := pat.elems[last].(ftlText); ok {
		t.text = strings.TrimRight(t.text, " \t\n")
		pat.elems[last] = t
	}
	if t, ok := pat.elems[0].(ftlText); ok && t.text == "" {
		pat.elems = pat.elems[1:]
	}
	if len(pat.elems) > 0 {
		last = len(pat.elems) - 1
		if t, ok := pat.elems[last].(ftlText); ok && t.text == "" {
			pat.elems = pat.elems[:last]
		}
	}
	return pat
}

func (b *ftlBundle) message(id string, term bool) *ftlMessage {
	if term {
		return b.terms[id]
	}
	return b.messages[id]
}

func (b *ftlBundle) formatPattern(pat *ftlPattern, args map[string]any, lang string, depth int) string {
	if pat == nil || depth > 32 {
		return ""
	}
	var sb strings.Builder
	for _, el := range pat.elems {
		switch e := el.(type) {
		case ftlText:
			sb.WriteString(e.text)
		case ftlPlace:
			sb.WriteString(ftlValueText(b.eval(e.expr, args, lang, depth+1)))
		}
	}
	return sb.String()
}

func (b *ftlBundle) eval(expr ftlExpr, args map[string]any, lang string, depth int) any {
	switch e := expr.(type) {
	case ftlLit:
		return e.text
	case ftlNum:
		return e.n
	case ftlVar:
		if v, ok := args[e.name]; ok {
			return v
		}
		return ""
	case ftlRef:
		msg := b.message(e.id, e.term)
		if msg == nil {
			if e.term {
				return "-" + e.id
			}
			return e.id
		}
		pat := msg.value
		if e.attr != "" {
			pat = msg.attrs[e.attr]
		}
		if pat == nil {
			return ""
		}
		return b.formatPattern(pat, args, lang, depth+1)
	case ftlCall:
		return b.call(e, args, lang, depth)
	case ftlSelect:
		return b.selectValue(e, args, lang, depth)
	}
	return ""
}

func (b *ftlBundle) call(c ftlCall, args map[string]any, lang string, depth int) any {
	switch strings.ToUpper(c.name) {
	case "PLATFORM":
		return ftlPlatform()
	case "NUMBER":
		if len(c.args) > 0 {
			return b.eval(c.args[0], args, lang, depth+1)
		}
		return ""
	}
	return ""
}

func (b *ftlBundle) selectValue(sel ftlSelect, args map[string]any, lang string, depth int) string {
	v := b.eval(sel.selector, args, lang, depth+1)
	if n, ok := ftlNumber(v); ok {
		key := ftlNumText(n)
		for _, variant := range sel.variants {
			if variant.key != "" && variant.key == key {
				return b.formatPattern(variant.pat, args, lang, depth+1)
			}
		}
		cat := ftlPlural(lang, n)
		for _, variant := range sel.variants {
			if variant.key == cat {
				return b.formatPattern(variant.pat, args, lang, depth+1)
			}
		}
	} else {
		key := ftlValueText(v)
		for _, variant := range sel.variants {
			if variant.key == key {
				return b.formatPattern(variant.pat, args, lang, depth+1)
			}
		}
	}
	if sel.def >= 0 && sel.def < len(sel.variants) {
		return b.formatPattern(sel.variants[sel.def].pat, args, lang, depth+1)
	}
	return ""
}

func ftlValueText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		return ftlNumText(t)
	case float32:
		return ftlNumText(float64(t))
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	}
	if n, ok := ftlNumber(v); ok {
		return ftlNumText(n)
	}
	return ""
}

func ftlNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

func ftlNumText(n float64) string {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return ""
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func ftlPlural(lang string, n float64) string {
	l := strings.ToLower(lang)
	for _, prefix := range []string{"zh", "ja", "ko", "vi", "th", "id"} {
		if strings.HasPrefix(l, prefix) {
			return "other"
		}
	}
	if n == 1 {
		return "one"
	}
	return "other"
}

func ftlPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	}
	return "linux"
}
