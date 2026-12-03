package cos

import (
	"errors"
	"math"
	"strconv"
)

type TokKind uint8

const (
	TokEOF TokKind = iota
	TokInt
	TokReal
	TokName
	TokString
	TokArrayOpen
	TokArrayClose
	TokDictOpen
	TokDictClose
	TokKeyword
	TokBraceOpen
	TokBraceClose
)

type Token struct {
	Kind TokKind
	Int  int64
	Real float64
	Data []byte
	Hex  bool
}

var errEOF = errors.New("cos: unexpected end of data")

var charClass [256]uint8

const (
	clsRegular   = 0
	clsSpace     = 1
	clsDelimiter = 2
)

func init() {
	for _, c := range []byte{0, '\t', '\n', '\f', '\r', ' '} {
		charClass[c] = clsSpace
	}
	for _, c := range []byte("()<>[]{}/%") {
		charClass[c] = clsDelimiter
	}
}

func IsSpace(c byte) bool     { return charClass[c] == clsSpace }
func IsDelimiter(c byte) bool { return charClass[c] == clsDelimiter }
func IsRegular(c byte) bool   { return charClass[c] == clsRegular }

type Lexer struct {
	b   []byte
	pos int
	buf []byte
}

func NewLexer(b []byte) *Lexer { return &Lexer{b: b} }

func (l *Lexer) Reset(b []byte) {
	l.b = b
	l.pos = 0
}

func (l *Lexer) Pos() int     { return l.pos }
func (l *Lexer) SetPos(p int) { l.pos = p }
func (l *Lexer) Bytes() []byte {
	return l.b
}

func (l *Lexer) SkipSpace() {
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		if charClass[c] == clsSpace {
			l.pos++
			continue
		}
		if c == '%' {
			for l.pos < len(l.b) && l.b[l.pos] != '\r' && l.b[l.pos] != '\n' {
				l.pos++
			}
			continue
		}
		return
	}
}

func (l *Lexer) Next() (Token, error) {
	l.SkipSpace()
	if l.pos >= len(l.b) {
		return Token{Kind: TokEOF}, nil
	}
	c := l.b[l.pos]
	switch c {
	case '[':
		l.pos++
		return Token{Kind: TokArrayOpen}, nil
	case ']':
		l.pos++
		return Token{Kind: TokArrayClose}, nil
	case '{':
		l.pos++
		return Token{Kind: TokBraceOpen}, nil
	case '}':
		l.pos++
		return Token{Kind: TokBraceClose}, nil
	case '<':
		if l.pos+1 < len(l.b) && l.b[l.pos+1] == '<' {
			l.pos += 2
			return Token{Kind: TokDictOpen}, nil
		}
		return l.hexString()
	case '>':
		if l.pos+1 < len(l.b) && l.b[l.pos+1] == '>' {
			l.pos += 2
			return Token{Kind: TokDictClose}, nil
		}
		l.pos++
		return Token{Kind: TokKeyword, Data: []byte(">")}, nil
	case '(':
		return l.literalString()
	case ')':
		l.pos++
		return Token{Kind: TokKeyword, Data: []byte(")")}, nil
	case '/':
		return l.name()
	}
	if c == '+' || c == '-' || c == '.' || (c >= '0' && c <= '9') {
		if t, ok := l.number(); ok {
			return t, nil
		}
	}
	start := l.pos
	for l.pos < len(l.b) && charClass[l.b[l.pos]] == clsRegular {
		l.pos++
	}
	if l.pos == start {
		l.pos++
	}
	return Token{Kind: TokKeyword, Data: l.b[start:l.pos]}, nil
}

func (l *Lexer) number() (Token, bool) {
	start := l.pos
	p := l.pos
	neg := false
	for p < len(l.b) && (l.b[p] == '+' || l.b[p] == '-') {
		if l.b[p] == '-' {
			neg = true
		}
		p++
	}
	var ip int64
	digits := 0
	overflow := false
	intStart := p
	for p < len(l.b) && l.b[p] >= '0' && l.b[p] <= '9' {
		if ip > (math.MaxInt64-9)/10 {
			overflow = true
		} else {
			ip = ip*10 + int64(l.b[p]-'0')
		}
		digits++
		p++
	}
	intEnd := p
	isReal := false
	fracStart, fracEnd := p, p
	if p < len(l.b) && l.b[p] == '.' {
		isReal = true
		p++
		fracStart = p
		for p < len(l.b) && l.b[p] >= '0' && l.b[p] <= '9' {
			digits++
			p++
		}
		fracEnd = p
		for p < len(l.b) && (l.b[p] == '.' || (l.b[p] >= '0' && l.b[p] <= '9')) {
			p++
		}
	}
	if digits == 0 {
		if p == start {
			return Token{}, false
		}
		if p < len(l.b) && charClass[l.b[p]] == clsRegular {
			return Token{}, false
		}
		l.pos = p
		return Token{Kind: TokInt, Int: 0}, true
	}
	if p < len(l.b) && (l.b[p] == 'e' || l.b[p] == 'E') && isReal {
		q := p + 1
		if q < len(l.b) && (l.b[q] == '+' || l.b[q] == '-') {
			q++
		}
		if q < len(l.b) && l.b[q] >= '0' && l.b[q] <= '9' {
			for q < len(l.b) && l.b[q] >= '0' && l.b[q] <= '9' {
				q++
			}
			f, err := strconv.ParseFloat(string(l.b[start:q]), 64)
			if err == nil {
				l.pos = q
				return Token{Kind: TokReal, Real: f}, true
			}
		}
	}
	if p < len(l.b) && charClass[l.b[p]] == clsRegular {
		return Token{}, false
	}
	l.pos = p
	if isReal || overflow {
		f, _ := strconv.ParseFloat(string(l.b[intStart:intEnd])+"."+string(l.b[fracStart:fracEnd]), 64)
		if neg {
			f = -f
		}
		return Token{Kind: TokReal, Real: f}, true
	}
	if neg {
		ip = -ip
	}
	return Token{Kind: TokInt, Int: ip}, true
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

func (l *Lexer) name() (Token, error) {
	l.pos++
	start := l.pos
	needDecode := false
	for l.pos < len(l.b) && charClass[l.b[l.pos]] == clsRegular {
		if l.b[l.pos] == '#' {
			needDecode = true
		}
		l.pos++
	}
	raw := l.b[start:l.pos]
	if !needDecode {
		return Token{Kind: TokName, Data: raw}, nil
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i+2 < len(raw) {
			h, lo := hexVal(raw[i+1]), hexVal(raw[i+2])
			if h >= 0 && lo >= 0 {
				out = append(out, byte(h<<4|lo))
				i += 2
				continue
			}
		}
		out = append(out, raw[i])
	}
	return Token{Kind: TokName, Data: out}, nil
}

func (l *Lexer) hexString() (Token, error) {
	l.pos++
	out := l.buf[:0]
	hi := -1
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		l.pos++
		if c == '>' {
			if hi >= 0 {
				out = append(out, byte(hi<<4))
			}
			l.buf = out
			return Token{Kind: TokString, Data: append([]byte(nil), out...), Hex: true}, nil
		}
		v := hexVal(c)
		if v < 0 {
			continue
		}
		if hi < 0 {
			hi = v
		} else {
			out = append(out, byte(hi<<4|v))
			hi = -1
		}
	}
	if hi >= 0 {
		out = append(out, byte(hi<<4))
	}
	l.buf = out
	return Token{Kind: TokString, Data: append([]byte(nil), out...), Hex: true}, nil
}

func (l *Lexer) literalString() (Token, error) {
	l.pos++
	out := l.buf[:0]
	depth := 1
	for l.pos < len(l.b) {
		c := l.b[l.pos]
		l.pos++
		switch c {
		case '(':
			depth++
			out = append(out, c)
		case ')':
			depth--
			if depth == 0 {
				l.buf = out
				return Token{Kind: TokString, Data: append([]byte(nil), out...)}, nil
			}
			out = append(out, c)
		case '\\':
			if l.pos >= len(l.b) {
				break
			}
			e := l.b[l.pos]
			l.pos++
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '\r':
				if l.pos < len(l.b) && l.b[l.pos] == '\n' {
					l.pos++
				}
			case '\n':
			case '0', '1', '2', '3', '4', '5', '6', '7':
				v := int(e - '0')
				for k := 0; k < 2 && l.pos < len(l.b) && l.b[l.pos] >= '0' && l.b[l.pos] <= '7'; k++ {
					v = v*8 + int(l.b[l.pos]-'0')
					l.pos++
				}
				out = append(out, byte(v))
			default:
				out = append(out, e)
			}
		default:
			out = append(out, c)
		}
	}
	l.buf = out
	return Token{Kind: TokString, Data: append([]byte(nil), out...)}, errEOF
}

func (l *Lexer) SkipEOLAfterStream() {
	if l.pos < len(l.b) && l.b[l.pos] == '\r' {
		l.pos++
	}
	if l.pos < len(l.b) && l.b[l.pos] == '\n' {
		l.pos++
	}
}
