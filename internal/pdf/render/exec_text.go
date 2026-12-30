package render

import (
	"bytes"
	"container/list"
	"math"
	"runtime"
	"strconv"
	"sync"
	"weak"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type wp4ArgKind uint8

const (
	wp4ArgNum wp4ArgKind = iota
	wp4ArgName
	wp4ArgStr
	wp4ArgHex
	wp4ArgArray
	wp4ArgDict
	wp4ArgOther
)

type wp4Arg struct {
	kind  wp4ArgKind
	start int
	end   int
	dict  cos.Dict
}

type wp4CMSpan struct {
	start int
	end   int
}

const (
	wp4ClsRegular   = 0
	wp4ClsSpace     = 1
	wp4ClsDelimiter = 2
)

var (
	wp4CharClass [256]uint8
	wp4FastStop  [256]uint8
	wp4FastOp    [256]uint8
	wp4HexLUT    [256]int8
	wp4Pow10     = [23]float64{
		1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10,
		1e11, 1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22,
	}
)

func init() {
	for _, c := range []byte{0, '\t', '\n', '\f', '\r', ' '} {
		wp4CharClass[c] = wp4ClsSpace
	}
	for _, c := range []byte("()<>[]{}/%") {
		wp4CharClass[c] = wp4ClsDelimiter
	}
	for i := range wp4FastStop {
		wp4FastStop[i] = 1
	}
	for _, c := range []byte{0, '\t', '\n', '\f', '\r', ' ', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '+', '-', '.', 'c', 'f', 'h', 'l', 'S', 'v', 'y'} {
		wp4FastStop[c] = 0
	}
	for _, c := range []byte{'c', 'f', 'h', 'l', 'S', 'v', 'y'} {
		wp4FastOp[c] = 1
	}
	for i := range wp4HexLUT {
		wp4HexLUT[i] = -1
	}
	for c := byte('0'); c <= '9'; c++ {
		wp4HexLUT[c] = int8(c - '0')
	}
	for c := byte('a'); c <= 'f'; c++ {
		wp4HexLUT[c] = int8(c - 'a' + 10)
	}
	for c := byte('A'); c <= 'F'; c++ {
		wp4HexLUT[c] = int8(c - 'A' + 10)
	}
}

const (
	wp4NoTextFormCap  = 4096
	wp4TextCacheLimit = 4 << 20
)

var (
	wp4CacheSentinel = cos.Ref{Num: 0, Gen: 65535}
	wp4CacheMu       sync.Mutex
	wp4CacheMap      = map[weak.Pointer[Cache]]*wp4CacheState{}
)

type wp4TextEntry struct {
	key  uint64
	val  any
	size int64
}

type wp4CacheState struct {
	noTextForms map[cos.Ref]struct{}
	textMap     map[uint64]*list.Element
	textLRU     *list.List
	textBytes   int64
}

func wp4CleanupCache(wp weak.Pointer[Cache]) {
	wp4CacheMu.Lock()
	delete(wp4CacheMap, wp)
	wp4CacheMu.Unlock()
}

func (c *Cache) wp4State(create bool) (*wp4CacheState, bool) {
	if c == nil {
		return nil, false
	}
	wp := weak.Make(c)
	c.mu.Lock()
	_, alive := c.fonts[wp4CacheSentinel]
	if !alive && !create {
		c.mu.Unlock()
		wp4CacheMu.Lock()
		delete(wp4CacheMap, wp)
		wp4CacheMu.Unlock()
		return nil, false
	}
	if !alive {
		c.fonts[wp4CacheSentinel] = nil
	}
	wp4CacheMu.Lock()
	st := wp4CacheMap[wp]
	if !alive || st == nil {
		if !create {
			delete(wp4CacheMap, wp)
			wp4CacheMu.Unlock()
			c.mu.Unlock()
			return nil, false
		}
		existed := st != nil
		st = &wp4CacheState{
			noTextForms: map[cos.Ref]struct{}{},
			textMap:     map[uint64]*list.Element{},
			textLRU:     list.New(),
		}
		wp4CacheMap[wp] = st
		if !existed {
			runtime.AddCleanup(c, wp4CleanupCache, wp)
		}
	}
	c.mu.Unlock()
	return st, true
}

func (c *Cache) wp4IsNoTextForm(ref cos.Ref) bool {
	if c == nil || ref.Num == 0 {
		return false
	}
	st, ok := c.wp4State(false)
	if !ok {
		return false
	}
	_, hit := st.noTextForms[ref]
	wp4CacheMu.Unlock()
	return hit
}

func (c *Cache) wp4MarkNoTextForm(ref cos.Ref) {
	if c == nil || ref.Num == 0 {
		return
	}
	st, ok := c.wp4State(true)
	if !ok {
		return
	}
	if len(st.noTextForms) >= wp4NoTextFormCap {
		clear(st.noTextForms)
	}
	st.noTextForms[ref] = struct{}{}
	wp4CacheMu.Unlock()
}

func (c *Cache) LookupText(key uint64) (any, bool) {
	st, ok := c.wp4State(false)
	if !ok {
		return nil, false
	}
	el, hit := st.textMap[key]
	if !hit {
		wp4CacheMu.Unlock()
		return nil, false
	}
	st.textLRU.MoveToFront(el)
	val := el.Value.(*wp4TextEntry).val
	wp4CacheMu.Unlock()
	return val, true
}

func (c *Cache) StoreText(key uint64, val any, size int64) {
	if c == nil || size <= 0 || size > wp4TextCacheLimit {
		return
	}
	st, ok := c.wp4State(true)
	if !ok {
		return
	}
	if el, hit := st.textMap[key]; hit {
		ent := el.Value.(*wp4TextEntry)
		st.textBytes -= ent.size
		ent.val = val
		ent.size = size
		st.textBytes += size
		st.textLRU.MoveToFront(el)
	} else {
		ent := &wp4TextEntry{key: key, val: val, size: size}
		st.textMap[key] = st.textLRU.PushFront(ent)
		st.textBytes += size
	}
	for st.textBytes > wp4TextCacheLimit && st.textLRU.Len() > 0 {
		back := st.textLRU.Back()
		ent := back.Value.(*wp4TextEntry)
		st.textLRU.Remove(back)
		delete(st.textMap, ent.key)
		st.textBytes -= ent.size
	}
	wp4CacheMu.Unlock()
}

type wp4TextResult struct {
	sawText       bool
	sawOC         bool
	hitDepthLimit bool
	poppedBelow   bool
}

type wp4TextScanner struct {
	r          *Renderer
	b          []byte
	pos        int
	args       [64]wp4Arg
	argc       int
	lazyArr    [32]int
	lazyStack  []int
	cmArr      [32]wp4CMSpan
	pendingCMs []wp4CMSpan
	strBuf     []byte
	nameBuf    []byte
	savedDepth int
	res        wp4TextResult
}

func (r *Renderer) execText(content []byte) error {
	var sc wp4TextScanner
	sc.init(r, content)
	return sc.run()
}

func (s *wp4TextScanner) init(r *Renderer, content []byte) {
	s.r = r
	s.b = content
	s.pos = 0
	s.argc = 0
	s.lazyStack = s.lazyArr[:0]
	s.pendingCMs = s.cmArr[:0]
	s.savedDepth = len(r.stack)
}

func (s *wp4TextScanner) run() error {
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
					if (wp4FastStop[p[0]] | wp4FastStop[p[1]] | wp4FastStop[p[2]] | wp4FastStop[p[3]] |
						wp4FastStop[p[4]] | wp4FastStop[p[5]] | wp4FastStop[p[6]] | wp4FastStop[p[7]]) != 0 {
						break
					}
					i += 8
				}
				for i < chunkEnd && wp4FastStop[b[i]] == 0 {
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
			if i+1 >= n || wp4CharClass[b[i+1]] != wp4ClsRegular {
				if c == 'q' && (i == fastStart || wp4CharClass[b[i-1]] != wp4ClsRegular) {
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
				if c == 'Q' && (i == fastStart || wp4CharClass[b[i-1]] != wp4ClsRegular) {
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
					if i == fastStart || wp4CharClass[b[i-1]] != wp4ClsRegular {
						s.pos = i + 1
						r.ops++
						if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
							r.err = r.ctx.Err()
							return r.err
						}
						continue
					}
					if b[i-1] == 'c' && (i-1 == fastStart || wp4CharClass[b[i-2]] != wp4ClsRegular) {
						s.pos = i + 1
						r.ops++
						if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
							r.err = r.ctx.Err()
							return r.err
						}
						if len(s.lazyStack) > 0 {
							s.pendingCMs = append(s.pendingCMs, wp4CMSpan{start: fastStart, end: i - 1})
						} else {
							s.applyCMRange(fastStart, i-1)
						}
						continue
					}
				}
			}
			if wp4CharClass[c] == wp4ClsRegular {
				for i > fastStart && wp4CharClass[b[i-1]] == wp4ClsRegular {
					i--
				}
				c = b[i]
			}
			if wp4CharClass[c] == wp4ClsRegular && !wp4IsNumLead(c) {
				tokEnd := i + 1
				for tokEnd < n && wp4CharClass[b[tokEnd]] == wp4ClsRegular {
					tokEnd++
				}
				tok := b[i:tokEnd]
				if wp4IsBoolOrNull(tok) {
					s.collectFastArgs(fastStart, i)
					s.pushArg(wp4Arg{kind: wp4ArgOther, start: i, end: tokEnd})
					s.pos = tokEnd
					continue
				}
				if len(tok) == 2 && tok[0] == 'B' && tok[1] == 'I' {
					s.pos = r.wp4SkipInlineImage(b, tokEnd)
					continue
				}
				if wp4NeedsArgs(tok) {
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
				if wp4NoArgOp(tok) {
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

func wp4IsNumLead(c byte) bool {
	return (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
}

func wp4IsBoolOrNull(tok []byte) bool {
	switch len(tok) {
	case 4:
		return (tok[0] == 't' && tok[1] == 'r' && tok[2] == 'u' && tok[3] == 'e') ||
			(tok[0] == 'n' && tok[1] == 'u' && tok[2] == 'l' && tok[3] == 'l')
	case 5:
		return tok[0] == 'f' && tok[1] == 'a' && tok[2] == 'l' && tok[3] == 's' && tok[4] == 'e'
	}
	return false
}

func wp4NeedsArgs(tok []byte) bool {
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

func wp4NoArgOp(tok []byte) bool {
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

func wp4TrailingArgsStart(b []byte, lo, hi int) int {
	for k := hi - 1; k >= lo; k-- {
		if wp4FastOp[b[k]] != 0 {
			j := k + 1
			for j < hi && wp4CharClass[b[j]] == wp4ClsRegular {
				j++
			}
			return j
		}
	}
	return lo
}

func (s *wp4TextScanner) collectFastArgs(lo, hi int) {
	start := wp4TrailingArgsStart(s.b, lo, hi)
	s.scanNumericSpan(start, hi)
}

func (s *wp4TextScanner) scanNumericSpan(lo, hi int) {
	b := s.b
	i := lo
	for i < hi {
		for i < hi && wp4CharClass[b[i]] == wp4ClsSpace {
			i++
		}
		if i >= hi {
			break
		}
		tokStart := i
		for i < hi && wp4CharClass[b[i]] == wp4ClsRegular {
			i++
		}
		if wp4ValidNumber(b[tokStart:i]) {
			s.pushArg(wp4Arg{kind: wp4ArgNum, start: tokStart, end: i})
		} else {
			s.argc = 0
		}
	}
}

func (s *wp4TextScanner) pushArg(a wp4Arg) {
	if s.argc < len(s.args) {
		s.args[s.argc] = a
		s.argc++
	}
}

func (s *wp4TextScanner) opPushQ() {
	if len(s.r.stack)+len(s.lazyStack) > 512 {
		return
	}
	s.lazyStack = append(s.lazyStack, len(s.pendingCMs))
}

func (s *wp4TextScanner) opPopQ() {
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

func (s *wp4TextScanner) flushLazy() {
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

func (s *wp4TextScanner) applyCMRange(lo, hi int) {
	var saved [64]wp4Arg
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

func (s *wp4TextScanner) skipSpaceAndComments() {
	b := s.b
	n := len(b)
	i := s.pos
	for i < n {
		c := b[i]
		if wp4CharClass[c] == wp4ClsSpace {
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

func (s *wp4TextScanner) scanOneSlow() bool {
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
		end, ok := wp4SkipLiteralString(b, start)
		s.pos = end
		if !ok {
			return false
		}
		s.pushArg(wp4Arg{kind: wp4ArgStr, start: start, end: end})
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
			s.pushArg(wp4Arg{kind: wp4ArgDict, start: start, end: next, dict: d})
			return true
		}
		end := wp4SkipHexString(b, start)
		s.pos = end
		s.pushArg(wp4Arg{kind: wp4ArgHex, start: start, end: end})
		return true
	case '[':
		end, status := wp4SkipArray(b, start, 1)
		if status == wp4SkipEOF {
			s.pos = n
			return false
		}
		if status == wp4SkipErr {
			if end >= n {
				s.pos = n
				return false
			}
			s.pos = end + 1
			s.argc = 0
			return true
		}
		s.pos = end
		s.pushArg(wp4Arg{kind: wp4ArgArray, start: start, end: end})
		return true
	case '/':
		end := start + 1
		for end < n && wp4CharClass[b[end]] == wp4ClsRegular {
			end++
		}
		s.pos = end
		s.pushArg(wp4Arg{kind: wp4ArgName, start: start, end: end})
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
	for end < n && wp4CharClass[b[end]] == wp4ClsRegular {
		end++
	}
	tok := b[start:end]
	if wp4IsNumLead(c) && wp4ValidNumber(tok) {
		s.pos = end
		s.pushArg(wp4Arg{kind: wp4ArgNum, start: start, end: end})
		return true
	}
	if wp4IsBoolOrNull(tok) {
		s.pos = end
		s.pushArg(wp4Arg{kind: wp4ArgOther, start: start, end: end})
		return true
	}
	s.pos = end
	if len(tok) == 2 && tok[0] == 'B' && tok[1] == 'I' {
		s.pos = s.r.wp4SkipInlineImage(b, end)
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

func (s *wp4TextScanner) execOp(tok []byte) {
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
			if tok[1] == 's' && s.argc > 0 && s.args[0].kind == wp4ArgName {
				s.flushLazy()
				r.extGState(r.dict(r.lookup("ExtGState", s.argName(0))))
			}
		case 'D':
			if tok[1] == 'o' && s.argc > 0 && r.visible() && s.args[0].kind == wp4ArgName {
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
					if s.args[0].kind == wp4ArgName {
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
				if s.argc > 0 && s.args[s.argc-1].kind == wp4ArgArray {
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
				if s.args[0].kind == wp4ArgName && s.argName(0) == "OC" {
					var oc cos.Object
					if s.args[1].kind == wp4ArgName {
						oc = r.lookupRaw("Properties", s.argName(1))
					} else if s.args[1].kind == wp4ArgDict {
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

func (s *wp4TextScanner) doTextXObject(o cos.Object) {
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

func wp4MayHaveTextOrFormOrMC(data []byte) bool {
	return bytes.IndexByte(data, 'T') >= 0 ||
		bytes.IndexByte(data, '\'') >= 0 ||
		bytes.IndexByte(data, '"') >= 0 ||
		bytes.IndexByte(data, 'D') >= 0 ||
		bytes.IndexByte(data, 'B') >= 0 ||
		bytes.IndexByte(data, 'E') >= 0
}

func (s *wp4TextScanner) drawTextForm(stm *cos.Stream) {
	r := s.r
	if r.forms[stm] || r.depth > 28 {
		s.res.hitDepthLimit = true
		return
	}
	if r.err != nil {
		return
	}
	if stm.Ref.Num != 0 && r.cache.wp4IsNoTextForm(stm.Ref) {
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
	if !wp4MayHaveTextOrFormOrMC(data) && bytes.IndexByte(data, 'Q') < 0 {
		if stm.Ref.Num != 0 {
			r.cache.wp4MarkNoTextForm(stm.Ref)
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
	var child wp4TextScanner
	child.init(r, data)
	child.run()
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
	if stm.Ref.Num != 0 && r.err == nil &&
		!child.res.sawText && !child.res.sawOC && !child.res.hitDepthLimit && !child.res.poppedBelow &&
		len(r.hidden) == hiddenBefore && r.hideN == hideNBefore {
		r.cache.wp4MarkNoTextForm(stm.Ref)
	}
}

func (s *wp4TextScanner) execTJ(a wp4Arg) {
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
			if wp4CharClass[c] == wp4ClsSpace {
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
			next, ok := wp4SkipLiteralString(b[:end], i)
			if !ok {
				return
			}
			s.strBuf = wp4DecodeLiteralString(b[i:next], s.strBuf[:0])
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
			next := wp4SkipHexString(b[:end], i)
			s.strBuf = wp4DecodeHexString(b[i:next], s.strBuf[:0])
			if len(s.strBuf) > 0 {
				last = r.showText(s.strBuf)
			}
			i = next
		case '[':
			next, status := wp4SkipArray(b[:end], i, 2)
			if status != wp4SkipOK {
				return
			}
			i = next
		case '/':
			i++
			for i < end && wp4CharClass[b[i]] == wp4ClsRegular {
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
			for i < end && wp4CharClass[b[i]] == wp4ClsRegular {
				i++
			}
			tok := b[tokStart:i]
			if wp4IsNumLead(c) && wp4ValidNumber(tok) {
				v := wp4ParseFloat(tok)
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

func (s *wp4TextScanner) argFloat(idx int) float64 {
	if idx < 0 || idx >= s.argc || s.args[idx].kind != wp4ArgNum {
		return 0
	}
	v := wp4ParseFloat(s.b[s.args[idx].start:s.args[idx].end])
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func (s *wp4TextScanner) argMatrix() (geom.Matrix, bool) {
	if s.argc < 6 {
		return geom.Identity, false
	}
	var m geom.Matrix
	base := s.argc - 6
	for i := range 6 {
		a := s.args[base+i]
		if a.kind != wp4ArgNum {
			return geom.Identity, false
		}
		v := wp4ParseFloat(s.b[a.start:a.end])
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return geom.Identity, false
		}
		m[i] = v
	}
	return m, true
}

func (s *wp4TextScanner) argName(idx int) cos.Name {
	a := s.args[idx]
	raw := s.b[a.start+1 : a.end]
	if bytes.IndexByte(raw, '#') < 0 {
		return cos.Name(raw)
	}
	out := s.nameBuf[:0]
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i+2 < len(raw) {
			hi, lo := wp4HexLUT[raw[i+1]], wp4HexLUT[raw[i+2]]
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

func (s *wp4TextScanner) argString(idx int) ([]byte, bool) {
	if idx < 0 || idx >= s.argc {
		return nil, false
	}
	a := s.args[idx]
	switch a.kind {
	case wp4ArgStr:
		s.strBuf = wp4DecodeLiteralString(s.b[a.start:a.end], s.strBuf[:0])
		return s.strBuf, true
	case wp4ArgHex:
		s.strBuf = wp4DecodeHexString(s.b[a.start:a.end], s.strBuf[:0])
		return s.strBuf, true
	}
	return nil, false
}

func (r *Renderer) wp4SkipInlineImage(content []byte, pos int) int {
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
	if pos < n && wp4CharClass[content[pos]] == wp4ClsSpace {
		pos++
	}
	end := findEI(content, pos, r.inlineLength(dict))
	next := end + 2
	if next > n {
		next = n
	}
	return next
}

func wp4SkipLiteralString(b []byte, start int) (int, bool) {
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

func wp4DecodeLiteralString(raw []byte, dst []byte) []byte {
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

func wp4SkipHexString(b []byte, start int) int {
	k := bytes.IndexByte(b[start+1:], '>')
	if k < 0 {
		return len(b)
	}
	return start + 1 + k + 1
}

func wp4DecodeHexString(raw []byte, dst []byte) []byte {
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
		v := wp4HexLUT[c]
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

type wp4SkipStatus uint8

const (
	wp4SkipOK wp4SkipStatus = iota
	wp4SkipEOF
	wp4SkipErr
)

func wp4SkipArray(b []byte, start int, depth int) (int, wp4SkipStatus) {
	if depth > 64 {
		return start + 1, wp4SkipErr
	}
	n := len(b)
	i := start + 1
	for i < n {
		for i < n {
			c := b[i]
			if wp4CharClass[c] == wp4ClsSpace {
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
			return n, wp4SkipEOF
		}
		switch b[i] {
		case ']':
			return i + 1, wp4SkipOK
		case '[':
			next, status := wp4SkipArray(b, i, depth+1)
			if status != wp4SkipOK {
				return next, status
			}
			i = next
		case '(':
			next, ok := wp4SkipLiteralString(b, i)
			if !ok {
				return n, wp4SkipEOF
			}
			i = next
		case '<':
			if i+1 < n && b[i+1] == '<' {
				if depth+1 > 64 {
					return i + 2, wp4SkipErr
				}
				sub := cos.NewContentParser(b[i:])
				_, err := sub.Parse()
				next := i + sub.Lexer().Pos()
				if err != nil {
					if next >= n {
						return n, wp4SkipEOF
					}
					return next, wp4SkipErr
				}
				i = next
			} else {
				i = wp4SkipHexString(b, i)
			}
		case '/':
			i++
			for i < n && wp4CharClass[b[i]] == wp4ClsRegular {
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
			for i < n && wp4CharClass[b[i]] == wp4ClsRegular {
				i++
			}
			tok := b[tokStart:i]
			if wp4IsObjBoundary(tok) {
				return tokStart, wp4SkipOK
			}
		}
	}
	return n, wp4SkipEOF
}

func wp4IsObjBoundary(tok []byte) bool {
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

func wp4ValidNumber(tok []byte) bool {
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

func wp4ParseFloat(tok []byte) float64 {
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
		f := float64(mant) / wp4Pow10[fracDigits]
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
