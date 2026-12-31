package render

import (
	"bytes"
	"math"
	"strconv"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type textScanArgKind uint8

const (
	textScanArgNum textScanArgKind = iota
	textScanArgName
	textScanArgStr
	textScanArgHex
	textScanArgArray
	textScanArgDict
	textScanArgOther
)

type textScanArg struct {
	kind  textScanArgKind
	start int
	end   int
	dict  cos.Dict
}

type textScanCMSpan struct {
	start int
	end   int
}

const (
	textScanClsRegular   = 0
	textScanClsSpace     = 1
	textScanClsDelimiter = 2
)

var (
	textScanCharClass [256]uint8
	textScanFastStop  [256]uint8
	textScanFastOp    [256]uint8
	textScanHexLUT    [256]int8
	textScanPow10     = [23]float64{
		1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10,
		1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22,
	}
)

func init() {
	for _, c := range []byte{0, '\t', '\n', '\f', '\r', ' '} {
		textScanCharClass[c] = textScanClsSpace
	}
	for _, c := range []byte("()<>[]{}/%") {
		textScanCharClass[c] = textScanClsDelimiter
	}
	for i := range textScanFastStop {
		textScanFastStop[i] = 1
	}
	for _, c := range []byte{0, '\t', '\n', '\f', '\r', ' ', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '+', '-', '.', 'c', 'f', 'h', 'l', 'S', 'v', 'y'} {
		textScanFastStop[c] = 0
	}
	for _, c := range []byte{'c', 'f', 'h', 'l', 'S', 'v', 'y'} {
		textScanFastOp[c] = 1
	}
	for i := range textScanHexLUT {
		textScanHexLUT[i] = -1
	}
	for c := byte('0'); c <= '9'; c++ {
		textScanHexLUT[c] = int8(c - '0')
	}
	for c := byte('a'); c <= 'f'; c++ {
		textScanHexLUT[c] = int8(c - 'a' + 10)
	}
	for c := byte('A'); c <= 'F'; c++ {
		textScanHexLUT[c] = int8(c - 'A' + 10)
	}
}

type textScanResult struct {
	sawText       bool
	sawOC         bool
	hitDepthLimit bool
	poppedBelow   bool
}

type textScanner struct {
	r          *Renderer
	b          []byte
	pos        int
	args       [64]textScanArg
	argc       int
	lazyArr    [32]int
	lazyStack  []int
	cmArr      [32]textScanCMSpan
	pendingCMs []textScanCMSpan
	strBuf     []byte
	nameBuf    []byte
	savedDepth int
	res        textScanResult
}

func (r *Renderer) execText(content []byte) error {
	var sc textScanner
	sc.init(r, content)
	return sc.run()
}

func (s *textScanner) init(r *Renderer, content []byte) {
	s.r = r
	s.b = content
	s.pos = 0
	s.argc = 0
	s.lazyStack = s.lazyArr[:0]
	s.pendingCMs = s.cmArr[:0]
	s.savedDepth = len(r.stack)
}

func (s *textScanner) run() error {
	r := s.r
	b := s.b
	n := len(b)
	defer func() {
		for len(r.stack) > s.savedDepth {
			r.popState()
		}
	}()

	for r.err == nil && s.pos < n {
		if s.argc == 0 {
			fastStart := s.pos
			i := s.pos
			for i < n {
				chunkEnd := min(n, i+8192)
				for i+8 <= chunkEnd {
					p := b[i : i+8 : i+8]
					if (textScanFastStop[p[0]] | textScanFastStop[p[1]] | textScanFastStop[p[2]] | textScanFastStop[p[3]] |
						textScanFastStop[p[4]] | textScanFastStop[p[5]] | textScanFastStop[p[6]] | textScanFastStop[p[7]]) != 0 {
						break
					}
					i += 8
				}
				for i < chunkEnd && textScanFastStop[b[i]] == 0 {
					i++
				}
				if i < chunkEnd {
					break
				}
				if r.ctx != nil && r.ctx.Err() != nil {
					r.err = r.ctx.Err()
					return r.err
				}
			}
			if i >= n {
				break
			}
			c := b[i]
			if i+1 >= n || textScanCharClass[b[i+1]] != textScanClsRegular {
				if c == 'q' && (i == fastStart || textScanCharClass[b[i-1]] != textScanClsRegular) {
					s.pos = i + 1
					r.ops++
					if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
						r.err = r.ctx.Err()
						return r.err
					}
					if len(r.stack)+len(s.lazyStack) <= 512 {
						s.lazyStack = append(s.lazyStack, len(s.pendingCMs))
					}
					continue
				}
				if c == 'Q' && (i == fastStart || textScanCharClass[b[i-1]] != textScanClsRegular) {
					s.pos = i + 1
					r.ops++
					if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
						r.err = r.ctx.Err()
						return r.err
					}
					if ln := len(s.lazyStack); ln > 0 {
						cmBase := s.lazyStack[ln-1]
						s.lazyStack = s.lazyStack[:ln-1]
						s.pendingCMs = s.pendingCMs[:cmBase]
					} else {
						if len(r.stack) <= s.savedDepth {
							s.res.poppedBelow = true
						}
						r.popState()
					}
					continue
				}
				if c == 'm' {
					if i == fastStart || textScanCharClass[b[i-1]] != textScanClsRegular {
						s.pos = i + 1
						r.ops++
						if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
							r.err = r.ctx.Err()
							return r.err
						}
						continue
					}
					if b[i-1] == 'c' && (i-1 == fastStart || textScanCharClass[b[i-2]] != textScanClsRegular) {
						s.pos = i + 1
						r.ops++
						if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
							r.err = r.ctx.Err()
							return r.err
						}
						if len(s.lazyStack) > 0 {
							s.pendingCMs = append(s.pendingCMs, textScanCMSpan{start: fastStart, end: i - 1})
						} else {
							s.applyCMRange(fastStart, i-1)
						}
						continue
					}
				}
			}
			if textScanCharClass[c] == textScanClsRegular {
				for i > fastStart && textScanCharClass[b[i-1]] == textScanClsRegular {
					i--
				}
				c = b[i]
			}
			if textScanCharClass[c] == textScanClsRegular && !textScanIsNumLead(c) {
				tokEnd := i + 1
				for tokEnd < n && textScanCharClass[b[tokEnd]] == textScanClsRegular {
					tokEnd++
				}
				tok := b[i:tokEnd]
				if textScanIsBoolOrNull(tok) {
					s.collectFastArgs(fastStart, i)
					s.pushArg(textScanArg{kind: textScanArgOther, start: i, end: tokEnd})
					s.pos = tokEnd
					continue
				}
				if len(tok) == 2 && tok[0] == 'B' && tok[1] == 'I' {
					s.pos = r.textScanSkipInlineImage(b, tokEnd)
					continue
				}
				if textScanNeedsArgs(tok) {
					s.collectFastArgs(fastStart, i)
					s.pos = tokEnd
					if r.checkCtx() {
						return r.err
					}
					s.execOp(tok)
					s.argc = 0
					continue
				}
				s.pos = tokEnd
				if r.checkCtx() {
					return r.err
				}
				if textScanNoArgOp(tok) {
					s.execOp(tok)
				}
				continue
			}
			s.collectFastArgs(fastStart, i)
			s.pos = i
		}

		if !s.scanOneSlow() {
			break
		}
	}
	return r.err
}

func textScanIsNumLead(c byte) bool {
	return (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
}

func textScanIsBoolOrNull(tok []byte) bool {
	switch len(tok) {
	case 4:
		return (tok[0] == 't' && tok[1] == 'r' && tok[2] == 'u' && tok[3] == 'e') ||
			(tok[0] == 'n' && tok[1] == 'u' && tok[2] == 'l' && tok[3] == 'l')
	case 5:
		return tok[0] == 'f' && tok[1] == 'a' && tok[2] == 'l' && tok[3] == 's' && tok[4] == 'e'
	}
	return false
}

func textScanNeedsArgs(tok []byte) bool {
	switch len(tok) {
	case 1:
		return tok[0] == '\'' || tok[0] == '"'
	case 2:
		switch tok[0] {
		case 'T':
			switch tok[1] {
			case 'c', 'w', 'z', 'L', 'f', 'r', 's', 'd', 'D', 'm', 'j', 'J':
				return true
			}
		case 'c':
			return tok[1] == 'm'
		case 'g':
			return tok[1] == 's'
		case 'D':
			return tok[1] == 'o'
		}
	case 3:
		return tok[0] == 'B' && tok[1] == 'D' && tok[2] == 'C'
	}
	return false
}

func textScanNoArgOp(tok []byte) bool {
	switch len(tok) {
	case 1:
		return tok[0] == 'q' || tok[0] == 'Q'
	case 2:
		return (tok[0] == 'B' && tok[1] == 'T') ||
			(tok[0] == 'E' && tok[1] == 'T') ||
			(tok[0] == 'T' && tok[1] == '*')
	case 3:
		return (tok[0] == 'B' && tok[1] == 'M' && tok[2] == 'C') ||
			(tok[0] == 'E' && tok[1] == 'M' && tok[2] == 'C')
	}
	return false
}

func textScanTrailingArgsStart(b []byte, lo, hi int) int {
	for k := hi - 1; k >= lo; k-- {
		if textScanFastOp[b[k]] != 0 {
			j := k + 1
			for j < hi && textScanCharClass[b[j]] == textScanClsRegular {
				j++
			}
			return j
		}
	}
	return lo
}

func (s *textScanner) collectFastArgs(lo, hi int) {
	start := textScanTrailingArgsStart(s.b, lo, hi)
	s.scanNumericSpan(start, hi)
}

func (s *textScanner) scanNumericSpan(lo, hi int) {
	b := s.b
	i := lo
	for i < hi {
		for i < hi && textScanCharClass[b[i]] == textScanClsSpace {
			i++
		}
		if i >= hi {
			break
		}
		tokStart := i
		for i < hi && textScanCharClass[b[i]] == textScanClsRegular {
			i++
		}
		if textScanValidNumber(b[tokStart:i]) {
			s.pushArg(textScanArg{kind: textScanArgNum, start: tokStart, end: i})
		} else {
			s.argc = 0
		}
	}
}

func (s *textScanner) pushArg(a textScanArg) {
	if s.argc < len(s.args) {
		s.args[s.argc] = a
		s.argc++
	}
}

func (s *textScanner) opPushQ() {
	if len(s.r.stack)+len(s.lazyStack) > 512 {
		return
	}
	s.lazyStack = append(s.lazyStack, len(s.pendingCMs))
}

func (s *textScanner) opPopQ() {
	if n := len(s.lazyStack); n > 0 {
		cmBase := s.lazyStack[n-1]
		s.lazyStack = s.lazyStack[:n-1]
		s.pendingCMs = s.pendingCMs[:cmBase]
		return
	}
	if len(s.r.stack) <= s.savedDepth {
		s.res.poppedBelow = true
	}
	s.r.popState()
}

func (s *textScanner) flushLazy() {
	if len(s.lazyStack) == 0 {
		return
	}
	r := s.r
	for fi, base := range s.lazyStack {
		r.pushState()
		end := len(s.pendingCMs)
		if fi+1 < len(s.lazyStack) {
			end = s.lazyStack[fi+1]
		}
		for _, sp := range s.pendingCMs[base:end] {
			s.applyCMRange(sp.start, sp.end)
		}
	}
	s.lazyStack = s.lazyStack[:0]
	s.pendingCMs = s.pendingCMs[:0]
}

func (s *textScanner) applyCMRange(lo, hi int) {
	var saved [64]textScanArg
	savedCount := s.argc
	if savedCount > 0 {
		copy(saved[:savedCount], s.args[:savedCount])
	}
	s.argc = 0
	s.collectFastArgs(lo, hi)
	if m, ok := s.argMatrix(); ok {
		s.r.gs.ctm = m.Mul(s.r.gs.ctm)
	}
	if savedCount > 0 {
		copy(s.args[:savedCount], saved[:savedCount])
	}
	s.argc = savedCount
}

func (s *textScanner) skipSpaceAndComments() {
	b := s.b
	n := len(b)
	i := s.pos
	for i < n {
		c := b[i]
		if textScanCharClass[c] == textScanClsSpace {
			i++
			continue
		}
		if c == '%' {
			i++
			for i < n && b[i] != '\r' && b[i] != '\n' {
				i++
			}
			continue
		}
		break
	}
	s.pos = i
}

func (s *textScanner) scanOneSlow() bool {
	s.skipSpaceAndComments()
	b := s.b
	n := len(b)
	if s.pos >= n {
		return false
	}
	start := s.pos
	c := b[start]
	switch c {
	case '(':
		end, ok := textScanSkipLiteralString(b, start)
		s.pos = end
		if !ok {
			return false
		}
		s.pushArg(textScanArg{kind: textScanArgStr, start: start, end: end})
		return true
	case '<':
		if start+1 < n && b[start+1] == '<' {
			sub := cos.NewContentParser(b[start:])
			o, err := sub.Parse()
			next := start + sub.Lexer().Pos()
			if err != nil {
				if next >= n {
					s.pos = n
					return false
				}
				s.pos = next + 1
				s.argc = 0
				return true
			}
			s.pos = next
			d, _ := o.(cos.Dict)
			s.pushArg(textScanArg{kind: textScanArgDict, start: start, end: next, dict: d})
			return true
		}
		end := textScanSkipHexString(b, start)
		s.pos = end
		s.pushArg(textScanArg{kind: textScanArgHex, start: start, end: end})
		return true
	case '[':
		end, status := textScanSkipArray(b, start, 1)
		if status == textScanSkipEOF {
			s.pos = n
			return false
		}
		if status == textScanSkipErr {
			if end >= n {
				s.pos = n
				return false
			}
			s.pos = end + 1
			s.argc = 0
			return true
		}
		s.pos = end
		s.pushArg(textScanArg{kind: textScanArgArray, start: start, end: end})
		return true
	case '/':
		end := start + 1
		for end < n && textScanCharClass[b[end]] == textScanClsRegular {
			end++
		}
		s.pos = end
		s.pushArg(textScanArg{kind: textScanArgName, start: start, end: end})
		return true
	case ']', '{', '}', ')':
		s.pos = start + 1
		s.argc = 0
		return !s.r.checkCtx()
	case '>':
		if start+1 < n && b[start+1] == '>' {
			s.pos = start + 2
		} else {
			s.pos = start + 1
		}
		s.argc = 0
		return !s.r.checkCtx()
	}

	end := start + 1
	for end < n && textScanCharClass[b[end]] == textScanClsRegular {
		end++
	}
	tok := b[start:end]
	if textScanIsNumLead(c) && textScanValidNumber(tok) {
		s.pos = end
		s.pushArg(textScanArg{kind: textScanArgNum, start: start, end: end})
		return true
	}
	if textScanIsBoolOrNull(tok) {
		s.pos = end
		s.pushArg(textScanArg{kind: textScanArgOther, start: start, end: end})
		return true
	}
	s.pos = end
	if len(tok) == 2 && tok[0] == 'B' && tok[1] == 'I' {
		s.pos = s.r.textScanSkipInlineImage(b, end)
		s.argc = 0
		return true
	}
	if s.r.checkCtx() {
		return false
	}
	s.execOp(tok)
	s.argc = 0
	return true
}

func (s *textScanner) execOp(tok []byte) {
	r := s.r
	switch len(tok) {
	case 1:
		switch tok[0] {
		case 'q':
			s.opPushQ()
		case 'Q':
			s.opPopQ()
		case '\'':
			s.flushLazy()
			s.res.sawText = true
			r.nextLine()
			if s.argc > 0 {
				if sb, ok := s.argString(s.argc - 1); ok {
					r.showText(sb)
				}
			}
		case '"':
			if s.argc >= 3 {
				s.flushLazy()
				s.res.sawText = true
				ts := &r.gs.text
				ts.wordSpace = s.argFloat(0)
				ts.charSpace = s.argFloat(1)
				r.nextLine()
				if sb, ok := s.argString(2); ok {
					r.showText(sb)
				}
			}
		}
	case 2:
		switch tok[0] {
		case 'c':
			if tok[1] == 'm' {
				if m, ok := s.argMatrix(); ok {
					s.flushLazy()
					r.gs.ctm = m.Mul(r.gs.ctm)
				}
			}
		case 'B':
			if tok[1] == 'T' {
				s.flushLazy()
				ts := &r.gs.text
				ts.tm = geom.Identity
				ts.tlm = geom.Identity
				ts.inText = true
				ts.clipPath = nil
			}
		case 'E':
			if tok[1] == 'T' {
				s.flushLazy()
				ts := &r.gs.text
				ts.inText = false
				if ts.clipPath != nil {
					r.gs.clip = r.c.ClipPath(r.gs.clip, ts.clipPath, geom.Identity, false)
					ts.clipPath = nil
				}
			}
		case 'g':
			if tok[1] == 's' && s.argc > 0 && s.args[0].kind == textScanArgName {
				s.flushLazy()
				r.extGState(r.dict(r.lookup("ExtGState", s.argName(0))))
			}
		case 'D':
			if tok[1] == 'o' && s.argc > 0 && r.visible() && s.args[0].kind == textScanArgName {
				s.flushLazy()
				s.doTextXObject(r.lookup("XObject", s.argName(0)))
			}
		case 'T':
			switch tok[1] {
			case 'c':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.charSpace = s.argFloat(0)
				}
			case 'w':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.wordSpace = s.argFloat(0)
				}
			case 'z':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.hscale = s.argFloat(0) / 100
				}
			case 'L':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.leading = s.argFloat(0)
				}
			case 'f':
				if s.argc >= 2 {
					s.flushLazy()
					ts := &r.gs.text
					if s.args[0].kind == textScanArgName {
						ts.font = r.loadFontByName(s.argName(0))
					}
					ts.size = s.argFloat(1)
				}
			case 'r':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.render = int(s.argFloat(0))
				}
			case 's':
				if s.argc > 0 {
					s.flushLazy()
					r.gs.text.rise = s.argFloat(0)
				}
			case 'd':
				if s.argc >= 2 {
					s.flushLazy()
					ts := &r.gs.text
					ts.tlm = geom.Translate(s.argFloat(0), s.argFloat(1)).Mul(ts.tlm)
					ts.tm = ts.tlm
				}
			case 'D':
				if s.argc >= 2 {
					s.flushLazy()
					ts := &r.gs.text
					ty := s.argFloat(1)
					ts.leading = -ty
					ts.tlm = geom.Translate(s.argFloat(0), ty).Mul(ts.tlm)
					ts.tm = ts.tlm
				}
			case 'm':
				if m, ok := s.argMatrix(); ok {
					s.flushLazy()
					r.gs.text.tlm = m
					r.gs.text.tm = m
				}
			case '*':
				s.flushLazy()
				r.nextLine()
			case 'j':
				if s.argc > 0 {
					if sb, ok := s.argString(s.argc - 1); ok {
						s.flushLazy()
						s.res.sawText = true
						r.showText(sb)
					}
				}
			case 'J':
				if s.argc > 0 && s.args[s.argc-1].kind == textScanArgArray {
					s.flushLazy()
					s.res.sawText = true
					s.execTJ(s.args[s.argc-1])
				}
			}
		}
	case 3:
		if tok[0] == 'B' && tok[1] == 'M' && tok[2] == 'C' {
			r.hidden = append(r.hidden, false)
		} else if tok[0] == 'B' && tok[1] == 'D' && tok[2] == 'C' {
			hide := false
			if s.argc >= 2 && r.opt.Visible != nil {
				if s.args[0].kind == textScanArgName && s.argName(0) == "OC" {
					var oc cos.Object
					if s.args[1].kind == textScanArgName {
						oc = r.lookupRaw("Properties", s.argName(1))
					} else if s.args[1].kind == textScanArgDict {
						oc = s.args[1].dict
					} else {
						oc, _ = cos.NewContentParser(s.b[s.args[1].start:s.args[1].end]).Parse()
					}
					if oc != nil {
						s.res.sawOC = true
						hide = !r.opt.Visible(oc)
					}
				}
			}
			r.hidden = append(r.hidden, hide)
			if hide {
				r.hideN++
			}
		} else if tok[0] == 'E' && tok[1] == 'M' && tok[2] == 'C' {
			if n := len(r.hidden); n > 0 {
				if r.hidden[n-1] {
					r.hideN--
				}
				r.hidden = r.hidden[:n-1]
			}
		}
	}
}

func (s *textScanner) doTextXObject(o cos.Object) {
	r := s.r
	stm, ok := o.(*cos.Stream)
	if !ok {
		return
	}
	if oc := stm.Dict["OC"]; oc != nil && r.opt.Visible != nil {
		s.res.sawOC = true
		if !r.opt.Visible(oc) {
			return
		}
	}
	sub, _ := cos.AsName(r.resolve(stm.Dict["Subtype"]))
	if sub != "Form" {
		return
	}
	s.drawTextForm(stm)
}

func textScanMayHaveTextOrFormOrMC(data []byte) bool {
	return bytes.IndexByte(data, 'T') >= 0 ||
		bytes.IndexByte(data, '\'') >= 0 ||
		bytes.IndexByte(data, '"') >= 0 ||
		bytes.IndexByte(data, 'D') >= 0 ||
		bytes.IndexByte(data, 'B') >= 0 ||
		bytes.IndexByte(data, 'E') >= 0
}

func (s *textScanner) drawTextForm(stm *cos.Stream) {
	r := s.r
	if r.forms[stm] || r.depth > 28 {
		s.res.hitDepthLimit = true
		return
	}
	if r.err != nil {
		return
	}
	if stm.Ref.Num != 0 && r.cache.isNoTextForm(stm.Ref) {
		return
	}
	if r.ctx != nil && r.ctx.Err() != nil {
		r.err = r.ctx.Err()
		return
	}
	data, err := r.doc.StreamData(stm)
	if err != nil && len(data) == 0 {
		return
	}
	if !textScanMayHaveTextOrFormOrMC(data) && bytes.IndexByte(data, 'Q') < 0 {
		if stm.Ref.Num != 0 {
			r.cache.markNoTextForm(stm.Ref)
		}
		return
	}

	r.forms[stm] = true
	r.depth++
	defer func() {
		delete(r.forms, stm)
		r.depth--
	}()

	hiddenBefore := len(r.hidden)
	hideNBefore := r.hideN

	r.pushState()
	defer r.popState()
	r.gs.ctm = r.formMatrix(stm).Mul(r.gs.ctm)
	savedBase := r.patBase
	r.patBase = r.gs.ctm
	defer func() { r.patBase = savedBase }()

	res := r.dict(stm.Dict["Resources"])
	pushed := res != nil
	if pushed {
		r.res = append(r.res, res)
	}
	base := len(r.res)
	if pushed {
		base--
	}
	outerLow := *r.resLow
	*r.resLow = base
	var child textScanner
	child.init(r, data)
	child.run()
	selfContained := *r.resLow >= base
	*r.resLow = min(outerLow, *r.resLow)
	if pushed {
		r.res = r.res[:len(r.res)-1]
	}

	if child.res.sawText {
		s.res.sawText = true
	}
	if child.res.sawOC {
		s.res.sawOC = true
	}
	if child.res.hitDepthLimit {
		s.res.hitDepthLimit = true
	}
	if child.res.poppedBelow {
		s.res.poppedBelow = true
	}
	if stm.Ref.Num != 0 && r.err == nil && selfContained &&
		!child.res.sawText && !child.res.sawOC && !child.res.hitDepthLimit && !child.res.poppedBelow &&
		len(r.hidden) == hiddenBefore && r.hideN == hideNBefore {
		r.cache.markNoTextForm(stm.Ref)
	}
}

func (s *textScanner) execTJ(a textScanArg) {
	b := s.b
	r := s.r
	i := a.start + 1
	end := a.end
	if end > i && b[end-1] == ']' {
		end--
	}
	last := false
	for i < end {
		for i < end {
			c := b[i]
			if textScanCharClass[c] == textScanClsSpace {
				i++
				continue
			}
			if c == '%' {
				i++
				for i < end && b[i] != '\r' && b[i] != '\n' {
					i++
				}
				continue
			}
			break
		}
		if i >= end {
			break
		}
		c := b[i]
		switch c {
		case '(':
			next, ok := textScanSkipLiteralString(b[:end], i)
			if !ok {
				return
			}
			s.strBuf = textScanDecodeLiteralString(b[i:next], s.strBuf[:0])
			if len(s.strBuf) > 0 {
				last = r.showText(s.strBuf)
			}
			i = next
		case '<':
			if i+1 < end && b[i+1] == '<' {
				sub := cos.NewContentParser(b[i:end])
				_, err := sub.Parse()
				i += sub.Lexer().Pos()
				if err != nil {
					return
				}
				continue
			}
			next := textScanSkipHexString(b[:end], i)
			s.strBuf = textScanDecodeHexString(b[i:next], s.strBuf[:0])
			if len(s.strBuf) > 0 {
				last = r.showText(s.strBuf)
			}
			i = next
		case '[':
			next, status := textScanSkipArray(b[:end], i, 2)
			if status != textScanSkipOK {
				return
			}
			i = next
		case '/':
			i++
			for i < end && textScanCharClass[b[i]] == textScanClsRegular {
				i++
			}
		case '>':
			if i+1 < end && b[i+1] == '>' {
				i += 2
			} else {
				i++
			}
		case ']', '{', '}', ')':
			i++
		default:
			tokStart := i
			i++
			for i < end && textScanCharClass[b[i]] == textScanClsRegular {
				i++
			}
			tok := b[tokStart:i]
			if textScanIsNumLead(c) && textScanValidNumber(tok) {
				v := textScanParseFloat(tok)
				if math.IsNaN(v) || math.IsInf(v, 0) {
					v = 0
				}
				if !r.opt.TextCompat {
					r.adjust(v)
				} else if v != 0 {
					if last {
						r.adjust(v)
					}
					last = false
				}
			}
		}
	}
}

func (s *textScanner) argFloat(idx int) float64 {
	if idx < 0 || idx >= s.argc || s.args[idx].kind != textScanArgNum {
		return 0
	}
	v := textScanParseFloat(s.b[s.args[idx].start:s.args[idx].end])
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (s *textScanner) argMatrix() (geom.Matrix, bool) {
	if s.argc < 6 {
		return geom.Identity, false
	}
	var m geom.Matrix
	base := s.argc - 6
	for i := range 6 {
		a := s.args[base+i]
		if a.kind != textScanArgNum {
			return geom.Identity, false
		}
		v := textScanParseFloat(s.b[a.start:a.end])
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return geom.Identity, false
		}
		m[i] = v
	}
	return m, true
}

func (s *textScanner) argName(idx int) cos.Name {
	a := s.args[idx]
	raw := s.b[a.start+1 : a.end]
	if bytes.IndexByte(raw, '#') < 0 {
		return cos.Name(raw)
	}
	out := s.nameBuf[:0]
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i+2 < len(raw) {
			hi, lo := textScanHexLUT[raw[i+1]], textScanHexLUT[raw[i+2]]
			if hi >= 0 && lo >= 0 {
				out = append(out, byte(hi<<4|lo))
				i += 2
				continue
			}
		}
		out = append(out, raw[i])
	}
	s.nameBuf = out
	return cos.Name(out)
}

func (s *textScanner) argString(idx int) ([]byte, bool) {
	if idx < 0 || idx >= s.argc {
		return nil, false
	}
	a := s.args[idx]
	switch a.kind {
	case textScanArgStr:
		s.strBuf = textScanDecodeLiteralString(s.b[a.start:a.end], s.strBuf[:0])
		return s.strBuf, true
	case textScanArgHex:
		s.strBuf = textScanDecodeHexString(s.b[a.start:a.end], s.strBuf[:0])
		return s.strBuf, true
	}
	return nil, false
}

func (r *Renderer) textScanSkipInlineImage(content []byte, pos int) int {
	dict := cos.Dict{}
	n := len(content)
	for {
		sub := cos.NewParser(content[pos:])
		k, err := sub.Parse()
		if err != nil {
			return n
		}
		if kw, ok := k.(cos.Keyword); ok {
			pos += sub.Lexer().Pos()
			if kw == "ID" {
				break
			}
			continue
		}
		v, err := sub.Parse()
		if err != nil {
			return n
		}
		pos += sub.Lexer().Pos()
		if name, ok := k.(cos.Name); ok {
			dict[name] = v
		}
	}
	if pos < n && textScanCharClass[content[pos]] == textScanClsSpace {
		pos++
	}
	end := findEI(content, pos, r.inlineLength(dict))
	next := end + 2
	if next > n {
		next = n
	}
	return next
}

func textScanSkipLiteralString(b []byte, start int) (int, bool) {
	n := len(b)
	i := start + 1
	depth := 1
	for i < n {
		c := b[i]
		i++
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i, true
			}
		case '\\':
			if i < n {
				i++
			}
		}
	}
	return n, false
}

func textScanDecodeLiteralString(raw []byte, dst []byte) []byte {
	n := len(raw)
	if n < 2 {
		return dst
	}
	i := 1
	end := n - 1
	if bytes.IndexByte(raw[i:end], '\\') < 0 {
		return append(dst, raw[i:end]...)
	}
	for i < end {
		c := raw[i]
		i++
		if c != '\\' {
			dst = append(dst, c)
			continue
		}
		if i >= end {
			break
		}
		e := raw[i]
		i++
		switch e {
		case 'n':
			dst = append(dst, '\n')
		case 'r':
			dst = append(dst, '\r')
		case 't':
			dst = append(dst, '\t')
		case 'b':
			dst = append(dst, '\b')
		case 'f':
			dst = append(dst, '\f')
		case '\r':
			if i < end && raw[i] == '\n' {
				i++
			}
		case '\n':
		case '0', '1', '2', '3', '4', '5', '6', '7':
			v := int(e - '0')
			for k := 0; k < 2 && i < end && raw[i] >= '0' && raw[i] <= '7'; k++ {
				v = v*8 + int(raw[i]-'0')
				i++
			}
			dst = append(dst, byte(v))
		default:
			dst = append(dst, e)
		}
	}
	return dst
}

func textScanSkipHexString(b []byte, start int) int {
	k := bytes.IndexByte(b[start+1:], '>')
	if k < 0 {
		return len(b)
	}
	return start + 1 + k + 1
}

func textScanDecodeHexString(raw []byte, dst []byte) []byte {
	n := len(raw)
	if n < 1 {
		return dst
	}
	i := 1
	hi := int8(-1)
	for i < n {
		c := raw[i]
		i++
		if c == '>' {
			break
		}
		v := textScanHexLUT[c]
		if v < 0 {
			continue
		}
		if hi < 0 {
			hi = v
		} else {
			dst = append(dst, byte(hi<<4|v))
			hi = -1
		}
	}
	if hi >= 0 {
		dst = append(dst, byte(hi<<4))
	}
	return dst
}

type textScanSkipStatus uint8

const (
	textScanSkipOK textScanSkipStatus = iota
	textScanSkipEOF
	textScanSkipErr
)

func textScanSkipArray(b []byte, start int, depth int) (int, textScanSkipStatus) {
	if depth > 64 {
		return start + 1, textScanSkipErr
	}
	n := len(b)
	i := start + 1
	for i < n {
		for i < n {
			c := b[i]
			if textScanCharClass[c] == textScanClsSpace {
				i++
				continue
			}
			if c == '%' {
				i++
				for i < n && b[i] != '\r' && b[i] != '\n' {
					i++
				}
				continue
			}
			break
		}
		if i >= n {
			return n, textScanSkipEOF
		}
		switch b[i] {
		case ']':
			return i + 1, textScanSkipOK
		case '[':
			next, status := textScanSkipArray(b, i, depth+1)
			if status != textScanSkipOK {
				return next, status
			}
			i = next
		case '(':
			next, ok := textScanSkipLiteralString(b, i)
			if !ok {
				return n, textScanSkipEOF
			}
			i = next
		case '<':
			if i+1 < n && b[i+1] == '<' {
				if depth+1 > 64 {
					return i + 2, textScanSkipErr
				}
				sub := cos.NewContentParser(b[i:])
				_, err := sub.Parse()
				next := i + sub.Lexer().Pos()
				if err != nil {
					if next >= n {
						return n, textScanSkipEOF
					}
					return next, textScanSkipErr
				}
				i = next
			} else {
				i = textScanSkipHexString(b, i)
			}
		case '/':
			i++
			for i < n && textScanCharClass[b[i]] == textScanClsRegular {
				i++
			}
		case '>':
			if i+1 < n && b[i+1] == '>' {
				i += 2
			} else {
				i++
			}
		case '{', '}', ')':
			i++
		default:
			tokStart := i
			i++
			for i < n && textScanCharClass[b[i]] == textScanClsRegular {
				i++
			}
			tok := b[tokStart:i]
			if textScanIsObjBoundary(tok) {
				return tokStart, textScanSkipOK
			}
		}
	}
	return n, textScanSkipEOF
}

func textScanIsObjBoundary(tok []byte) bool {
	switch len(tok) {
	case 3:
		return tok[0] == 'o' && tok[1] == 'b' && tok[2] == 'j'
	case 6:
		return (tok[0] == 'e' && tok[1] == 'n' && tok[2] == 'd' && tok[3] == 'o' && tok[4] == 'b' && tok[5] == 'j') ||
			(tok[0] == 's' && tok[1] == 't' && tok[2] == 'r' && tok[3] == 'e' && tok[4] == 'a' && tok[5] == 'm')
	case 9:
		return tok[0] == 'e' && tok[1] == 'n' && tok[2] == 'd' && tok[3] == 's' && tok[4] == 't' && tok[5] == 'r' && tok[6] == 'e' && tok[7] == 'a' && tok[8] == 'm'
	}
	return false
}

func textScanValidNumber(tok []byte) bool {
	n := len(tok)
	p := 0
	for p < n && (tok[p] == '+' || tok[p] == '-') {
		p++
	}
	digits := 0
	for p < n && tok[p] >= '0' && tok[p] <= '9' {
		digits++
		p++
	}
	isReal := false
	if p < n && tok[p] == '.' {
		isReal = true
		p++
		for p < n && tok[p] >= '0' && tok[p] <= '9' {
			digits++
			p++
		}
		for p < n && (tok[p] == '.' || (tok[p] >= '0' && tok[p] <= '9')) {
			p++
		}
	}
	if digits == 0 {
		return p == n && p > 0
	}
	if p < n && (tok[p] == 'e' || tok[p] == 'E') && isReal {
		q := p + 1
		if q < n && (tok[q] == '+' || tok[q] == '-') {
			q++
		}
		if q < n && tok[q] >= '0' && tok[q] <= '9' {
			for q < n && tok[q] >= '0' && tok[q] <= '9' {
				q++
			}
			if q == n {
				_, err := strconv.ParseFloat(string(tok), 64)
				return err == nil
			}
		}
	}
	return p == n
}

func textScanParseFloat(tok []byte) float64 {
	n := len(tok)
	p := 0
	neg := false
	for p < n && (tok[p] == '+' || tok[p] == '-') {
		if tok[p] == '-' {
			neg = true
		}
		p++
	}
	var mant uint64
	sigDigits := 0
	digits := 0
	intStart := p
	for p < n && tok[p] >= '0' && tok[p] <= '9' {
		d := tok[p] - '0'
		if sigDigits > 0 || d != 0 {
			if sigDigits < 16 {
				mant = mant*10 + uint64(d)
			}
			sigDigits++
		}
		digits++
		p++
	}
	intEnd := p
	isReal := false
	fracStart, fracEnd := p, p
	fracDigits := 0
	if p < n && tok[p] == '.' {
		isReal = true
		p++
		fracStart = p
		for p < n && tok[p] >= '0' && tok[p] <= '9' {
			d := tok[p] - '0'
			if sigDigits > 0 || d != 0 {
				if sigDigits < 16 {
					mant = mant*10 + uint64(d)
				}
				sigDigits++
			}
			fracDigits++
			digits++
			p++
		}
		fracEnd = p
		for p < n && (tok[p] == '.' || (tok[p] >= '0' && tok[p] <= '9')) {
			p++
		}
	}
	if digits == 0 {
		return 0
	}
	if p < n && (tok[p] == 'e' || tok[p] == 'E') && isReal {
		f, _ := strconv.ParseFloat(string(tok), 64)
		return f
	}
	if !isReal && sigDigits <= 15 {
		if neg {
			return -float64(mant)
		}
		return float64(mant)
	}
	if isReal && sigDigits <= 15 && fracDigits <= 22 && mant <= (1<<53) {
		f := float64(mant) / textScanPow10[fracDigits]
		if neg {
			f = -f
		}
		return f
	}
	f, _ := strconv.ParseFloat(string(tok[intStart:intEnd])+"."+string(tok[fracStart:fracEnd]), 64)
	if neg {
		f = -f
	}
	return f
}
