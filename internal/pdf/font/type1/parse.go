package type1

import (
	"bytes"
	"encoding/binary"
	"math"
	"strconv"

	"gotero/internal/pdf/geom"
)

const (
	eexecKey  = 55665
	charKey   = 4330
	cryptC1   = 52845
	cryptC2   = 22719
	maxGlyphs = 1 << 16
	maxSubrs  = 1 << 16
	probeLen  = 4096
	maxTries  = 32
)

func isCFF(data []byte) bool {
	return len(data) >= 4 && data[0] == 1 && data[2] >= 4 && data[3] >= 1 && data[3] <= 4
}

func unwrapPFB(data []byte) ([]byte, int) {
	if len(data) < 6 || data[0] != 0x80 || data[1] < 1 || data[1] > 3 {
		return data, -1
	}
	out := make([]byte, 0, len(data))
	hint := -1
	i := 0
	for i < len(data) {
		if i+6 > len(data) || data[i] != 0x80 {
			out = append(out, data[i:]...)
			break
		}
		typ := data[i+1]
		if typ == 3 {
			break
		}
		n := int(binary.LittleEndian.Uint32(data[i+2:]))
		i += 6
		end := len(data)
		if n >= 0 && n <= len(data)-i {
			end = i + n
		}
		if typ == 2 && hint < 0 {
			hint = len(out)
		}
		out = append(out, data[i:end]...)
		i = end
	}
	return out, hint
}

func decrypt(dst, src []byte, key uint16) {
	r := key
	for i, c := range src {
		dst[i] = c ^ byte(r>>8)
		r = (uint16(c)+r)*cryptC1 + cryptC2
	}
}

func findEexec(data []byte) int {
	from := 0
	for range maxTries {
		i := bytes.Index(data[from:], []byte("eexec"))
		if i < 0 {
			return -1
		}
		i += from
		if i == 0 || isSpace(data[i-1]) || (isDelim(data[i-1]) && data[i-1] != '/') {
			return i
		}
		from = i + 1
	}
	return -1
}

func splitEexec(data []byte, hint int) (clear, priv []byte) {
	pos := findEexec(data)
	if pos < 0 {
		return data, bytes.Clone(data)
	}
	return data[:pos], decodeEexec(data, pos+5, hint)
}

func decodeEexec(data []byte, start, hint int) []byte {
	j := start
	for j < len(data) && isSpace(data[j]) {
		j++
	}
	var hexData []byte
	if hexRun(data[j:], 4) {
		hexData = decodeHex(data[j:])
	}
	var probe [probeLen + 4]byte
	try := func(src []byte) bool {
		n := min(len(src), len(probe))
		decrypt(probe[:n], src[:n], eexecKey)
		return n > 4 && plausible(probe[4:n])
	}
	finish := func(src []byte) []byte {
		if len(src) <= 4 {
			return nil
		}
		out := make([]byte, len(src))
		decrypt(out, src, eexecKey)
		return out[4:]
	}
	if hint >= start && hint <= len(data) && try(data[hint:]) {
		return finish(data[hint:])
	}
	if hexData != nil && try(hexData) {
		return finish(hexData)
	}
	for k := j; k >= start && k >= j-8; k-- {
		if try(data[k:]) {
			return finish(data[k:])
		}
	}
	if plausible(data[j:min(len(data), j+probeLen)]) {
		return bytes.Clone(data[j:])
	}
	if hexData != nil {
		return finish(hexData)
	}
	if hint >= start && hint <= len(data) {
		return finish(data[hint:])
	}
	return finish(data[j:])
}

func plausible(b []byte) bool {
	for _, k := range [...]string{"/Private", "/Subrs", "/CharStrings", "/lenIV", "/OtherSubrs"} {
		if bytes.Contains(b, []byte(k)) {
			return true
		}
	}
	return false
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func hexRun(b []byte, n int) bool {
	if len(b) < n {
		return false
	}
	for _, c := range b[:n] {
		if _, ok := hexVal(c); !ok {
			return false
		}
	}
	return true
}

func decodeHex(src []byte) []byte {
	out := make([]byte, 0, len(src)/2)
	var hi byte
	half := false
	for _, c := range src {
		v, ok := hexVal(c)
		if !ok {
			if isSpace(c) {
				continue
			}
			break
		}
		if half {
			out = append(out, hi<<4|v)
		} else {
			hi = v
		}
		half = !half
	}
	return out
}

func isSpace(c byte) bool {
	switch c {
	case 0, '\t', '\n', '\f', '\r', ' ':
		return true
	}
	return false
}

func isDelim(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

type tokKind uint8

const (
	tEOF tokKind = iota
	tName
	tLit
	tNum
	tStr
	tOpen
	tClose
	tOther
)

type token struct {
	kind tokKind
	b    []byte
	num  float64
}

func (t token) is(s string) bool { return t.kind == tName && string(t.b) == s }

type lexer struct {
	data []byte
	pos  int
}

func (l *lexer) skipSpace() {
	d := l.data
	for l.pos < len(d) {
		c := d[l.pos]
		if isSpace(c) {
			l.pos++
			continue
		}
		if c != '%' {
			return
		}
		for l.pos < len(d) && d[l.pos] != '\n' && d[l.pos] != '\r' {
			l.pos++
		}
	}
}

func (l *lexer) skipRegular() {
	for l.pos < len(l.data) && !isSpace(l.data[l.pos]) && !isDelim(l.data[l.pos]) {
		l.pos++
	}
}

func (l *lexer) skipUntil(s string) {
	i := bytes.Index(l.data[l.pos:], []byte(s))
	if i < 0 {
		l.pos = len(l.data)
		return
	}
	l.pos += i + len(s)
}

func (l *lexer) skipString() {
	d := l.data
	depth := 0
	for l.pos < len(d) {
		c := d[l.pos]
		l.pos++
		switch c {
		case '\\':
			l.pos++
		case '(':
			depth++
		case ')':
			depth--
			if depth <= 0 {
				l.pos = min(l.pos, len(d))
				return
			}
		}
	}
	l.pos = min(l.pos, len(d))
}

func (l *lexer) next() token {
	l.skipSpace()
	d := l.data
	if l.pos >= len(d) {
		return token{kind: tEOF}
	}
	start := l.pos
	switch d[l.pos] {
	case '[', '{':
		l.pos++
		return token{kind: tOpen, b: d[start:l.pos]}
	case ']', '}':
		l.pos++
		return token{kind: tClose, b: d[start:l.pos]}
	case '(':
		l.skipString()
		return token{kind: tStr, b: d[start:l.pos]}
	case '<':
		l.pos++
		if l.pos < len(d) && d[l.pos] == '<' {
			l.pos++
			return token{kind: tOther, b: d[start:l.pos]}
		}
		if l.pos < len(d) && d[l.pos] == '~' {
			l.skipUntil("~>")
		} else {
			l.skipUntil(">")
		}
		return token{kind: tStr, b: d[start:l.pos]}
	case '>':
		l.pos++
		if l.pos < len(d) && d[l.pos] == '>' {
			l.pos++
		}
		return token{kind: tOther, b: d[start:l.pos]}
	case ')':
		l.pos++
		return token{kind: tOther, b: d[start:l.pos]}
	case '/':
		l.pos++
		if l.pos < len(d) && d[l.pos] == '/' {
			l.pos++
		}
		s := l.pos
		l.skipRegular()
		return token{kind: tLit, b: d[s:l.pos]}
	}
	l.skipRegular()
	b := d[start:l.pos]
	if v, ok := parseNumber(b); ok {
		return token{kind: tNum, b: b, num: v}
	}
	return token{kind: tName, b: b}
}

func (l *lexer) binary(n int) []byte {
	if l.pos < len(l.data) && isSpace(l.data[l.pos]) {
		l.pos++
	}
	end := len(l.data)
	if n <= end-l.pos {
		end = l.pos + n
	}
	b := l.data[l.pos:end:end]
	l.pos = end
	return b
}

func (l *lexer) numbers(dst []float64) int {
	if t := l.next(); t.kind != tOpen {
		return -1
	}
	n := 0
	for {
		t := l.next()
		switch t.kind {
		case tNum:
			if n < len(dst) {
				dst[n] = t.num
			}
			n++
		case tClose, tEOF:
			return n
		default:
			return -1
		}
	}
}

func parseNumber(b []byte) (float64, bool) {
	if len(b) == 0 || len(b) > 64 {
		return 0, false
	}
	if i := bytes.IndexByte(b, '#'); i > 0 {
		base := 0
		for _, c := range b[:i] {
			if c < '0' || c > '9' {
				return 0, false
			}
			base = base*10 + int(c-'0')
			if base > 36 {
				return 0, false
			}
		}
		if base < 2 || i+1 >= len(b) {
			return 0, false
		}
		v := 0.0
		for _, c := range b[i+1:] {
			var d int
			switch {
			case c >= '0' && c <= '9':
				d = int(c - '0')
			case c >= 'a' && c <= 'z':
				d = int(c-'a') + 10
			case c >= 'A' && c <= 'Z':
				d = int(c-'A') + 10
			default:
				return 0, false
			}
			if d >= base {
				return 0, false
			}
			v = v*float64(base) + float64(d)
		}
		return v, true
	}
	i := 0
	if b[0] == '+' || b[0] == '-' {
		i++
	}
	digits := 0
	for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
		digits++
	}
	if i < len(b) && b[i] == '.' {
		i++
		for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
			digits++
		}
	}
	if digits == 0 {
		return 0, false
	}
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < len(b) && (b[i] == '+' || b[i] == '-') {
			i++
		}
		ed := 0
		for ; i < len(b) && b[i] >= '0' && b[i] <= '9'; i++ {
			ed++
		}
		if ed == 0 {
			return 0, false
		}
	}
	if i != len(b) {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(b), 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

func intVal(v float64) (int, bool) {
	if v != math.Trunc(v) || v < -(1<<31) || v >= 1<<31 {
		return 0, false
	}
	return int(v), true
}

func (f *Font) parseHeader(data []byte) {
	l := lexer{data: data}
	var gotName, gotMatrix, gotBBox, gotEnc bool
	for {
		t := l.next()
		if t.kind == tEOF {
			return
		}
		if t.kind != tLit {
			continue
		}
		switch string(t.b) {
		case "FontName":
			save := l.pos
			n := l.next()
			switch {
			case gotName:
				l.pos = save
			case n.kind == tLit && len(n.b) > 0:
				f.name, gotName = string(n.b), true
			case n.kind == tStr && len(n.b) >= 2 && n.b[0] == '(':
				f.name, gotName = string(bytes.TrimSuffix(n.b[1:], []byte(")"))), true
			default:
				l.pos = save
			}
		case "FontMatrix":
			var m [6]float64
			save := l.pos
			if l.numbers(m[:]) != 6 {
				l.pos = save
			} else if !gotMatrix && validMatrix(m) {
				f.matrix, gotMatrix = m, true
			}
		case "FontBBox":
			var b [4]float64
			save := l.pos
			if l.numbers(b[:]) != 4 {
				l.pos = save
			} else if !gotBBox && finite(b[:]) {
				f.bbox, gotBBox = geom.Rect{X0: b[0], Y0: b[1], X1: b[2], Y1: b[3]}.Normalize(), true
			}
		case "Encoding":
			if !gotEnc {
				gotEnc = f.parseEncoding(&l)
			}
		}
	}
}

func finite(v []float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

func validMatrix(m geom.Matrix) bool {
	if !finite(m[:]) {
		return false
	}
	d := m.Det()
	return d != 0 && !math.IsInf(d, 0) && !math.IsNaN(d)
}

func (f *Font) parseEncoding(l *lexer) bool {
	save := l.pos
	t := l.next()
	switch t.kind {
	case tName:
		if string(t.b) == "StandardEncoding" {
			f.encoding = standardEncoding
			return true
		}
		l.pos = save
		return false
	case tOpen:
		for code := 0; ; {
			save = l.pos
			t = l.next()
			switch t.kind {
			case tLit:
				if code < 256 {
					f.encoding[code] = string(t.b)
				}
				code++
			case tName:
				code++
			case tClose:
				return true
			default:
				l.pos = save
				return true
			}
		}
	case tNum:
	default:
		l.pos = save
		return false
	}
	depth := 0
	for {
		save = l.pos
		t = l.next()
		switch t.kind {
		case tEOF:
			return true
		case tOpen:
			depth++
		case tClose:
			depth--
		case tLit:
			if depth <= 0 {
				l.pos = save
				return true
			}
		case tName:
			if depth > 0 {
				continue
			}
			switch string(t.b) {
			case "dup":
				s := l.pos
				c, n := l.next(), l.next()
				code, ok := intVal(c.num)
				if c.kind != tNum || n.kind != tLit || !ok {
					l.pos = s
					continue
				}
				if code >= 0 && code < 256 {
					f.encoding[code] = string(n.b)
				}
			case "def", "currentdict", "eexec", "end":
				return true
			}
		}
	}
}

type privParser struct {
	data  []byte
	lenIV int
	arena []byte
}

func (p *privParser) charstring(raw []byte) []byte {
	if p.lenIV < 0 {
		return raw
	}
	if len(raw) <= p.lenIV {
		return []byte{}
	}
	n := len(p.arena)
	if cap(p.arena)-n < len(raw) {
		p.arena = make([]byte, 0, max(len(raw), 64<<10))
		n = 0
	}
	p.arena = p.arena[:n+len(raw)]
	dst := p.arena[n : n+len(raw) : n+len(raw)]
	decrypt(dst, raw, charKey)
	return dst[p.lenIV:]
}

func indexKey(data []byte, key string, from int) int {
	for from >= 0 && from < len(data) {
		i := bytes.Index(data[from:], []byte(key))
		if i < 0 {
			return -1
		}
		i += from
		e := i + len(key)
		if e >= len(data) || isSpace(data[e]) || isDelim(data[e]) {
			return i
		}
		from = i + 1
	}
	return -1
}

func (f *Font) parsePrivate(data []byte) {
	p := privParser{data: data, lenIV: 4}
	if i := indexKey(data, "/lenIV", 0); i >= 0 {
		l := lexer{data: data, pos: i + len("/lenIV")}
		if t := l.next(); t.kind == tNum {
			if v, ok := intVal(t.num); ok && v >= -1 && v <= 1<<16 {
				p.lenIV = v
			}
		}
	}
	p.arena = make([]byte, 0, len(data))
	end := 0
	f.subrs, end = p.parseSubrs()
	f.glyphs, f.index = p.parseCharStrings(end)
}

func (p *privParser) parseSubrs() ([][]byte, int) {
	for from, tries := 0, 0; tries < maxTries; tries++ {
		i := indexKey(p.data, "/Subrs", from)
		if i < 0 {
			return nil, 0
		}
		from = i + 1
		l := lexer{data: p.data, pos: i + len("/Subrs")}
		n, a := l.next(), l.next()
		if n.kind != tNum || !a.is("array") {
			continue
		}
		var subrs [][]byte
		for {
			save := l.pos
			t := l.next()
			if t.kind != tName {
				l.pos = save
				break
			}
			if string(t.b) != "dup" {
				continue
			}
			idx, ln, rd := l.next(), l.next(), l.next()
			k, ok1 := intVal(idx.num)
			size, ok2 := intVal(ln.num)
			if idx.kind != tNum || ln.kind != tNum || rd.kind != tName || !ok1 || !ok2 || k < 0 || k >= maxSubrs || size < 0 {
				l.pos = save
				break
			}
			raw := l.binary(size)
			if k >= len(subrs) {
				subrs = append(subrs, make([][]byte, k+1-len(subrs))...)
			}
			subrs[k] = p.charstring(raw)
		}
		return subrs, l.pos
	}
	return nil, 0
}

func (p *privParser) findCharStrings(from int) int {
	first := -1
	for _, start := range [2]int{from, 0} {
		for at, tries := start, 0; tries < maxTries; tries++ {
			i := indexKey(p.data, "/CharStrings", at)
			if i < 0 {
				break
			}
			if first < 0 {
				first = i
			}
			at = i + 1
			l := lexer{data: p.data, pos: i + len("/CharStrings")}
			n, d := l.next(), l.next()
			if n.kind == tNum && d.is("dict") {
				return l.pos
			}
		}
	}
	if first < 0 {
		return -1
	}
	return first + len("/CharStrings")
}

func (p *privParser) parseCharStrings(from int) ([]glyph, map[string]int) {
	pos := p.findCharStrings(from)
	if pos < 0 {
		return nil, nil
	}
	var glyphs []glyph
	index := make(map[string]int)
	l := lexer{data: p.data, pos: pos}
	for len(glyphs) < maxGlyphs {
		t := l.next()
		if t.kind == tEOF || t.is("end") {
			break
		}
		if t.kind != tLit || len(t.b) == 0 {
			continue
		}
		save := l.pos
		ln, rd := l.next(), l.next()
		size, ok := intVal(ln.num)
		if ln.kind != tNum || rd.kind != tName || !ok || size < 0 {
			l.pos = save
			continue
		}
		cs := p.charstring(l.binary(size))
		if i, dup := index[string(t.b)]; dup {
			glyphs[i].cs = cs
			continue
		}
		name := string(t.b)
		index[name] = len(glyphs)
		glyphs = append(glyphs, glyph{name: name, cs: cs})
	}
	return glyphs, index
}
