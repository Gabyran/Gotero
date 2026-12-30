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
}

func NewParser(b []byte) *Parser { return &Parser{lx: NewLexer(b)} }

func NewContentParser(b []byte) *Parser { return NewParser(b) }

func (p *Parser) Lexer() *Lexer { return p.lx }

func (p *Parser) Parse() (Object, error) {
	t, err := p.lx.Next()
	if err != nil {
		return nil, err
	}
	return p.parseFrom(t)
}

func (p *Parser) parseFrom(t Token) (Object, error) {
	switch t.Kind {
	case TokEOF:
		return nil, errEOF
	case TokInt:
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
