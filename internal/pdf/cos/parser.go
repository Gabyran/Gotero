package cos

import (
	"bytes"
	"errors"
	"fmt"
)

type Keyword string

const maxDepth = 64

type Parser struct {
	lx      *Lexer
	depth   int
	decrypt func(String) String
	content bool
	rc      *realCache
}

func NewParser(b []byte) *Parser { return &Parser{lx: NewLexer(b)} }

func NewContentParser(b []byte) *Parser {
	p := &Parser{lx: NewLexer(b), content: true}
	if len(b) >= 4096 {
		p.rc = new(realCache)
	}
	return p
}

func (p *Parser) Lexer() *Lexer { return p.lx }

func (p *Parser) parseNormal() (Object, error) {
	t, err := p.lx.Next()
	if err != nil {
		return nil, err
	}
	return p.parseFrom(t)
}

func (p *Parser) Parse() (Object, error) {
	if !p.content {
		return p.parseNormal()
	}

	lx := p.lx
	b := lx.b
	n := len(b)
	pos := lx.pos

	if pos >= n {
		lx.pos = pos
		return nil, errEOF
	}
	c := b[pos]
	if charClass[c] == clsSpace {
		pos++
		if pos >= n {
			lx.pos = pos
			return nil, errEOF
		}
		c = b[pos]
	}
	if c <= ' ' || c == '%' {
		for pos < n {
			c = b[pos]
			if charClass[c] == clsSpace {
				pos++
				continue
			}
			if c == '%' {
				pos++
				for pos < n && b[pos] != '\r' && b[pos] != '\n' {
					pos++
				}
				continue
			}
			break
		}
		if pos >= n {
			lx.pos = pos
			return nil, errEOF
		}
	}

	if d := c - '0'; d <= 9 {
		start := pos
		m := uint64(d)
		pos++
		var next byte
		if pos < n {
			next = b[pos]
			if dd := next - '0'; dd <= 9 {
				m = m*10 + uint64(dd)
				pos++
				for pos < n {
					next = b[pos]
					dd = next - '0'
					if dd > 9 {
						break
					}
					m = m*10 + uint64(dd)
					pos++
				}
			}
		}
		intLen := pos - start
		if pos < n && next == '.' {
			pos++
			fracStart := pos
			var endc byte
			for pos < n {
				endc = b[pos]
				dd := endc - '0'
				if dd > 9 {
					break
				}
				m = m*10 + uint64(dd)
				pos++
			}
			fracLen := pos - fracStart
			totalDigits := intLen + fracLen
			if totalDigits <= 15 && (pos >= n || charClass[endc] != clsRegular) {
				lx.pos = pos
				rc := p.rc
				if rc != nil {
					key := m | uint64(fracLen+1)<<56
					idx := (key * 0x9e3779b97f4a7c15) >> realCacheShift
					if rc.keys[idx] == key {
						return rc.objs[idx], nil
					}
					return p.boxRealMiss(rc, idx, key, float64(m)/pow10[fracLen]), nil
				}
				return Object(Real(float64(m) / pow10[fracLen])), nil
			}
			return p.parseContentNumberSlow(start)
		}
		if intLen <= 15 && (pos >= n || charClass[next] != clsRegular) {
			lx.pos = pos
			if m <= intCacheMax {
				return intObjects[int(m)-intCacheMin], nil
			}
			return Object(Int(m)), nil
		}
		return p.parseContentNumberSlow(start)
	}

	if c == '-' {
		start := pos
		pos++
		intStart := pos
		var m uint64
		var next byte
		for pos < n {
			next = b[pos]
			dd := next - '0'
			if dd > 9 {
				break
			}
			m = m*10 + uint64(dd)
			pos++
		}
		intLen := pos - intStart
		if pos < n && next == '.' {
			pos++
			fracStart := pos
			var endc byte
			for pos < n {
				endc = b[pos]
				dd := endc - '0'
				if dd > 9 {
					break
				}
				m = m*10 + uint64(dd)
				pos++
			}
			fracLen := pos - fracStart
			totalDigits := intLen + fracLen
			if totalDigits > 0 && totalDigits <= 15 && (pos >= n || charClass[endc] != clsRegular) {
				lx.pos = pos
				rc := p.rc
				if rc != nil {
					key := m | uint64(fracLen+1)<<56 | realKeyNegBit
					idx := (key * 0x9e3779b97f4a7c15) >> realCacheShift
					if rc.keys[idx] == key {
						return rc.objs[idx], nil
					}
					return p.boxRealMiss(rc, idx, key, -(float64(m) / pow10[fracLen])), nil
				}
				return Object(Real(-(float64(m) / pow10[fracLen]))), nil
			}
			return p.parseContentNumberSlow(start)
		}
		if intLen > 0 && intLen <= 15 && (pos >= n || charClass[next] != clsRegular) {
			lx.pos = pos
			ip := -int64(m)
			if u := uint64(ip - intCacheMin); u < uint64(len(intObjects)) {
				return intObjects[u], nil
			}
			return Object(Int(ip)), nil
		}
		return p.parseContentNumberSlow(start)
	}

	if c < 128 {
		if o := kwLen1[c]; o != nil {
			if pos+1 >= n || charClass[b[pos+1]] != clsRegular {
				lx.pos = pos + 1
				return o, nil
			}
		}
	}
	if c == '.' || c == '+' {
		return p.parseContentDotPlus(b, pos)
	}
	if charClass[c] == clsRegular {
		start := pos
		pos++
		for pos < n && charClass[b[pos]] == clsRegular {
			pos++
		}
		lx.pos = pos
		return lookupContentKeyword(b[start:pos]), nil
	}

	return p.parseContentDelim(b, pos)
}

func (p *Parser) parseFrom(t Token) (Object, error) {
	switch t.Kind {
	case TokEOF:
		return nil, errEOF
	case TokInt:
		if p.content {
			return p.boxInt(t.Int), nil
		}
		save := p.lx.pos
		t2, _ := p.lx.Next()
		if t2.Kind == TokInt && t2.Int >= 0 && t2.Int <= 65535 && t.Int >= 0 && t.Int < 1<<31 {
			t3, _ := p.lx.Next()
			if t3.Kind == TokKeyword && len(t3.Data) == 1 && t3.Data[0] == 'R' {
				return Ref{Num: uint32(t.Int), Gen: uint16(t2.Int)}, nil
			}
		}
		p.lx.pos = save
		return Int(t.Int), nil
	case TokReal:
		if p.content {
			return p.boxReal(t.Real), nil
		}
		return Real(t.Real), nil
	case TokName:
		return Name(t.Data), nil
	case TokString:
		s := String(t.Data)
		if p.decrypt != nil {
			s = p.decrypt(s)
		}
		return s, nil
	case TokArrayOpen:
		return p.array()
	case TokDictOpen:
		return p.dict()
	case TokKeyword:
		if p.content {
			return lookupContentKeyword(t.Data), nil
		}
		switch string(t.Data) {
		case "true":
			return Bool(true), nil
		case "false":
			return Bool(false), nil
		case "null":
			return Null{}, nil
		}
		return Keyword(t.Data), nil
	case TokArrayClose, TokDictClose, TokBraceOpen, TokBraceClose:
		if p.content {
			return contentDelimKeyword(t.Kind), nil
		}
		return Keyword(tokText(t.Kind)), nil
	}
	return nil, fmt.Errorf("cos: unexpected token")
}

func tokText(k TokKind) string {
	switch k {
	case TokArrayClose:
		return "]"
	case TokDictClose:
		return ">>"
	case TokBraceOpen:
		return "{"
	case TokBraceClose:
		return "}"
	}
	return ""
}

func (p *Parser) array() (Object, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, errors.New("cos: nesting too deep")
	}
	arr := Array{}
	for {
		t, err := p.lx.Next()
		if err != nil {
			return arr, err
		}
		switch t.Kind {
		case TokArrayClose:
			return arr, nil
		case TokEOF:
			return arr, errEOF
		case TokDictClose:
			continue
		case TokKeyword:
			k := string(t.Data)
			if k == "endobj" || k == "stream" || k == "endstream" || k == "obj" {
				p.lx.pos -= len(t.Data)
				return arr, nil
			}
		}
		o, err := p.parseFrom(t)
		if err != nil {
			return arr, err
		}
		arr = append(arr, o)
	}
}

func (p *Parser) dict() (Object, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, errors.New("cos: nesting too deep")
	}
	d := Dict{}
	for {
		t, err := p.lx.Next()
		if err != nil {
			return d, err
		}
		switch t.Kind {
		case TokDictClose:
			return d, nil
		case TokEOF:
			return d, errEOF
		case TokName:
		case TokKeyword:
			k := string(t.Data)
			if k == "endobj" || k == "stream" || k == "endstream" || k == "obj" {
				p.lx.pos -= len(t.Data)
				return d, nil
			}
			continue
		default:
			if _, err := p.parseFrom(t); err != nil {
				return d, err
			}
			continue
		}
		key := Name(t.Data)
		save := p.lx.pos
		t2, err := p.lx.Next()
		if err != nil {
			return d, err
		}
		if t2.Kind == TokDictClose {
			d[key] = Null{}
			return d, nil
		}
		if t2.Kind == TokKeyword {
			k := string(t2.Data)
			if k == "endobj" || k == "stream" || k == "endstream" {
				p.lx.pos = save
				d[key] = Null{}
				return d, nil
			}
		}
		v, err := p.parseFrom(t2)
		if err != nil {
			return d, err
		}
		if kw, ok := v.(Keyword); ok && (kw == "]" || kw == "}") {
			continue
		}
		if _, ok := v.(Null); ok {
			continue
		}
		d[key] = v
	}
}

func ParseObject(b []byte) (Object, error) {
	return NewParser(b).Parse()
}

func trimEOL(b []byte) []byte {
	if bytes.HasSuffix(b, []byte("\r\n")) {
		return b[:len(b)-2]
	}
	if bytes.HasSuffix(b, []byte("\n")) || bytes.HasSuffix(b, []byte("\r")) {
		return b[:len(b)-1]
	}
	return b
}
