package cos

const (
	intCacheMin    = -256
	intCacheMax    = 4095
	realCacheSize  = 2048
	realCacheShift = 64 - 11
	realKeyNegBit  = uint64(1) << 63
)

type realCache struct {
	keys [realCacheSize]uint64
	objs [realCacheSize]Object
}

var pow10 = [16]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7,
	1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15,
}

var (
	intObjects     [intCacheMax - intCacheMin + 1]Object
	kwLen1         [128]Object
	objTrue        Object = Bool(true)
	objFalse       Object = Bool(false)
	objNull        Object = Null{}
	objKwRBracket  Object = Keyword("]")
	objKwDictClose Object = Keyword(">>")
	objKwLBrace    Object = Keyword("{")
	objKwRBrace    Object = Keyword("}")
	objKwGT        Object = Keyword(">")
	objKwRParen    Object = Keyword(")")
	objKwEmpty     Object = Keyword("")

	objKwCM  Object = Keyword("cm")
	objKwRG  Object = Keyword("RG")
	objKwRg  Object = Keyword("rg")
	objKwRe  Object = Keyword("re")
	objKwFSt Object = Keyword("f*")
	objKwBSt Object = Keyword("B*")
	objKwbSt Object = Keyword("b*")
	objKwWSt Object = Keyword("W*")
	objKwGS  Object = Keyword("gs")
	objKwCS  Object = Keyword("CS")
	objKwCs  Object = Keyword("cs")
	objKwSC  Object = Keyword("SC")
	objKwSc  Object = Keyword("sc")
	objKwSh  Object = Keyword("sh")
	objKwDo  Object = Keyword("Do")
	objKwBT  Object = Keyword("BT")
	objKwET  Object = Keyword("ET")
	objKwTc  Object = Keyword("Tc")
	objKwTw  Object = Keyword("Tw")
	objKwTz  Object = Keyword("Tz")
	objKwTL  Object = Keyword("TL")
	objKwTf  Object = Keyword("Tf")
	objKwTr  Object = Keyword("Tr")
	objKwTs  Object = Keyword("Ts")
	objKwTd  Object = Keyword("Td")
	objKwTD  Object = Keyword("TD")
	objKwTm  Object = Keyword("Tm")
	objKwTSt Object = Keyword("T*")
	objKwTj  Object = Keyword("Tj")
	objKwTJ  Object = Keyword("TJ")
	objKwD0  Object = Keyword("d0")
	objKwD1  Object = Keyword("d1")
	objKwMP  Object = Keyword("MP")
	objKwDP  Object = Keyword("DP")
	objKwBX  Object = Keyword("BX")
	objKwEX  Object = Keyword("EX")
	objKwBI  Object = Keyword("BI")
	objKwID  Object = Keyword("ID")
	objKwEI  Object = Keyword("EI")
	objKwRI  Object = Keyword("ri")

	objKwSCN Object = Keyword("SCN")
	objKwScn Object = Keyword("scn")
	objKwBMC Object = Keyword("BMC")
	objKwBDC Object = Keyword("BDC")
	objKwEMC Object = Keyword("EMC")
)

func init() {
	for i := intCacheMin; i <= intCacheMax; i++ {
		intObjects[i-intCacheMin] = Int(i)
	}
	for _, c := range []byte("cqmQlhSfsFBbnWwJjMdiGgKkvy'\"R") {
		kwLen1[c] = Keyword(string(c))
	}
}

func (p *Parser) boxInt(v int64) Object {
	if u := uint64(v - intCacheMin); u < uint64(len(intObjects)) {
		return intObjects[u]
	}
	return Object(Int(v))
}

func (p *Parser) boxRealMiss(rc *realCache, idx uint64, key uint64, f float64) Object {
	o := Object(Real(f))
	rc.keys[idx] = key
	rc.objs[idx] = o
	return o
}

func (p *Parser) boxReal(f float64) Object {
	return Object(Real(f))
}

func contentDelimKeyword(k TokKind) Object {
	switch k {
	case TokArrayClose:
		return objKwRBracket
	case TokDictClose:
		return objKwDictClose
	case TokBraceOpen:
		return objKwLBrace
	case TokBraceClose:
		return objKwRBrace
	}
	return objKwEmpty
}

func lookupContentKeyword(tok []byte) Object {
	switch len(tok) {
	case 1:
		c := tok[0]
		if c < 128 {
			if o := kwLen1[c]; o != nil {
				return o
			}
		}
	case 2:
		switch uint16(tok[0])<<8 | uint16(tok[1]) {
		case 'c'<<8 | 'm':
			return objKwCM
		case 'r'<<8 | 'g':
			return objKwRg
		case 'R'<<8 | 'G':
			return objKwRG
		case 'r'<<8 | 'e':
			return objKwRe
		case 'f'<<8 | '*':
			return objKwFSt
		case 'B'<<8 | '*':
			return objKwBSt
		case 'b'<<8 | '*':
			return objKwbSt
		case 'W'<<8 | '*':
			return objKwWSt
		case 'g'<<8 | 's':
			return objKwGS
		case 'C'<<8 | 'S':
			return objKwCS
		case 'c'<<8 | 's':
			return objKwCs
		case 'S'<<8 | 'C':
			return objKwSC
		case 's'<<8 | 'c':
			return objKwSc
		case 's'<<8 | 'h':
			return objKwSh
		case 'D'<<8 | 'o':
			return objKwDo
		case 'B'<<8 | 'T':
			return objKwBT
		case 'E'<<8 | 'T':
			return objKwET
		case 'T'<<8 | 'c':
			return objKwTc
		case 'T'<<8 | 'w':
			return objKwTw
		case 'T'<<8 | 'z':
			return objKwTz
		case 'T'<<8 | 'L':
			return objKwTL
		case 'T'<<8 | 'f':
			return objKwTf
		case 'T'<<8 | 'r':
			return objKwTr
		case 'T'<<8 | 's':
			return objKwTs
		case 'T'<<8 | 'd':
			return objKwTd
		case 'T'<<8 | 'D':
			return objKwTD
		case 'T'<<8 | 'm':
			return objKwTm
		case 'T'<<8 | '*':
			return objKwTSt
		case 'T'<<8 | 'j':
			return objKwTj
		case 'T'<<8 | 'J':
			return objKwTJ
		case 'd'<<8 | '0':
			return objKwD0
		case 'd'<<8 | '1':
			return objKwD1
		case 'M'<<8 | 'P':
			return objKwMP
		case 'D'<<8 | 'P':
			return objKwDP
		case 'B'<<8 | 'X':
			return objKwBX
		case 'E'<<8 | 'X':
			return objKwEX
		case 'B'<<8 | 'I':
			return objKwBI
		case 'I'<<8 | 'D':
			return objKwID
		case 'E'<<8 | 'I':
			return objKwEI
		case 'r'<<8 | 'i':
			return objKwRI
		}
	case 3:
		switch uint32(tok[0])<<16 | uint32(tok[1])<<8 | uint32(tok[2]) {
		case 'S'<<16 | 'C'<<8 | 'N':
			return objKwSCN
		case 's'<<16 | 'c'<<8 | 'n':
			return objKwScn
		case 'B'<<16 | 'M'<<8 | 'C':
			return objKwBMC
		case 'B'<<16 | 'D'<<8 | 'C':
			return objKwBDC
		case 'E'<<16 | 'M'<<8 | 'C':
			return objKwEMC
		}
	case 4:
		if tok[0] == 't' && tok[1] == 'r' && tok[2] == 'u' && tok[3] == 'e' {
			return objTrue
		}
		if tok[0] == 'n' && tok[1] == 'u' && tok[2] == 'l' && tok[3] == 'l' {
			return objNull
		}
	case 5:
		if tok[0] == 'f' && tok[1] == 'a' && tok[2] == 'l' && tok[3] == 's' && tok[4] == 'e' {
			return objFalse
		}
	}
	return Keyword(tok)
}

func (p *Parser) parseContentDotPlus(b []byte, pos int) (Object, error) {
	lx := p.lx
	n := len(b)
	start := pos
	if b[pos] == '+' {
		pos++
	}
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
	if intLen > 0 && intLen <= 15 && (pos >= n || charClass[next] != clsRegular) {
		lx.pos = pos
		if m <= intCacheMax {
			return intObjects[int(m)-intCacheMin], nil
		}
		return Object(Int(m)), nil
	}
	return p.parseContentNumberSlow(start)
}

func (p *Parser) parseContentDelim(b []byte, pos int) (Object, error) {
	lx := p.lx
	n := len(b)
	switch b[pos] {
	case '[':
		lx.pos = pos + 1
		return p.array()
	case ']':
		lx.pos = pos + 1
		return objKwRBracket, nil
	case '{':
		lx.pos = pos + 1
		return objKwLBrace, nil
	case '}':
		lx.pos = pos + 1
		return objKwRBrace, nil
	case '<':
		if pos+1 < n && b[pos+1] == '<' {
			lx.pos = pos + 2
			return p.dict()
		}
		lx.pos = pos
		t, err := lx.hexString()
		if err != nil {
			return nil, err
		}
		return p.contentString(t.Data), nil
	case '>':
		if pos+1 < n && b[pos+1] == '>' {
			lx.pos = pos + 2
			return objKwDictClose, nil
		}
		lx.pos = pos + 1
		return objKwGT, nil
	case '(':
		lx.pos = pos
		t, err := lx.literalString()
		if err != nil {
			return nil, err
		}
		return p.contentString(t.Data), nil
	case ')':
		lx.pos = pos + 1
		return objKwRParen, nil
	case '/':
		lx.pos = pos
		t, err := lx.name()
		if err != nil {
			return nil, err
		}
		return Name(t.Data), nil
	}
	lx.pos = pos + 1
	return lookupContentKeyword(b[pos : pos+1]), nil
}

func (p *Parser) contentString(data []byte) Object {
	s := String(data)
	if p.decrypt != nil {
		s = p.decrypt(s)
	}
	return s
}

func (p *Parser) parseContentNumberSlow(start int) (Object, error) {
	p.lx.pos = start
	if t, ok := p.lx.number(); ok {
		if t.Kind == TokInt {
			return p.boxInt(t.Int), nil
		}
		return Object(Real(t.Real)), nil
	}
	pos := start
	b := p.lx.b
	n := len(b)
	for pos < n && charClass[b[pos]] == clsRegular {
		pos++
	}
	if pos == start {
		pos++
	}
	p.lx.pos = pos
	return lookupContentKeyword(b[start:pos]), nil
}
