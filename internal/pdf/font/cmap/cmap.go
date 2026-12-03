package cmap

import (
	"errors"
	"sort"
	"strings"
)

var ErrFormat = errors.New("cmap: invalid data")

type space struct {
	lo, hi uint32
}

type cidRange struct {
	lo, hi, cid uint32
}

type uniRange struct {
	lo, hi uint32
	dst    string
}

type CMap struct {
	Name       string
	Registry   string
	Ordering   string
	Supplement int
	Vertical   bool
	spaces     [4][]space
	cids       []cidRange
	sortedCID  bool
	uni        map[uint32]string
	uniRanges  []uniRange
	sortedUni  bool
	parent     *CMap
}

func New() *CMap { return &CMap{} }

func (c *CMap) AddSpace(n int, lo, hi uint32) {
	if n < 1 || n > 4 || lo > hi {
		return
	}
	c.spaces[n-1] = append(c.spaces[n-1], space{lo, hi})
}

func (c *CMap) MapCID(lo, hi, cid uint32) {
	if lo > hi {
		return
	}
	if n := len(c.cids); n > 0 {
		l := &c.cids[n-1]
		if l.hi+1 == lo && l.cid+(l.hi-l.lo)+1 == cid {
			l.hi = hi
			return
		}
		if lo < l.lo {
			c.sortedCID = false
		}
	} else {
		c.sortedCID = true
	}
	c.cids = append(c.cids, cidRange{lo, hi, cid})
}

func (c *CMap) MapUnicode(code uint32, dst string) {
	if c.uni == nil {
		c.uni = make(map[uint32]string)
	}
	c.uni[code] = dst
}

func (c *CMap) MapUnicodeRange(lo, hi uint32, dst string) {
	if lo > hi || dst == "" {
		return
	}
	if lo == hi {
		c.MapUnicode(lo, dst)
		return
	}
	if hi-lo > 1<<16 {
		hi = lo + 1<<16
	}
	c.uniRanges = append(c.uniRanges, uniRange{lo, hi, dst})
	c.sortedUni = false
}

func (c *CMap) SetParent(p *CMap) {
	c.parent = p
	if p == nil {
		return
	}
	if c.Registry == "" {
		c.Registry, c.Ordering, c.Supplement = p.Registry, p.Ordering, p.Supplement
	}
	empty := true
	for _, s := range c.spaces {
		if len(s) > 0 {
			empty = false
		}
	}
	if empty {
		c.spaces = p.spaces
	}
}

func (c *CMap) HasSpaces() bool {
	for _, s := range c.spaces {
		if len(s) > 0 {
			return true
		}
	}
	return false
}

func (c *CMap) Next(b []byte) (code uint32, n int) {
	if len(b) == 0 {
		return 0, 0
	}
	if !c.HasSpaces() {
		if len(b) >= 2 {
			return uint32(b[0])<<8 | uint32(b[1]), 2
		}
		return uint32(b[0]), 1
	}
	var v uint32
	for i := 0; i < 4 && i < len(b); i++ {
		v = v<<8 | uint32(b[i])
		for _, s := range c.spaces[i] {
			if v >= s.lo && v <= s.hi {
				return v, i + 1
			}
		}
	}
	for i := 0; i < 4; i++ {
		if len(c.spaces[i]) > 0 {
			n := i + 1
			if n > len(b) {
				n = len(b)
			}
			v = 0
			for j := 0; j < n; j++ {
				v = v<<8 | uint32(b[j])
			}
			return v, n
		}
	}
	return uint32(b[0]), 1
}

func (c *CMap) sortCIDs() {
	if !c.sortedCID {
		sort.SliceStable(c.cids, func(i, j int) bool { return c.cids[i].lo < c.cids[j].lo })
		c.sortedCID = true
	}
}

func (c *CMap) Finish() {
	c.sortCIDs()
	if !c.sortedUni {
		sort.SliceStable(c.uniRanges, func(i, j int) bool { return c.uniRanges[i].lo < c.uniRanges[j].lo })
		c.sortedUni = true
	}
}

func (c *CMap) CID(code uint32) (uint32, bool) {
	for m := c; m != nil; m = m.parent {
		r := m.cids
		i := sort.Search(len(r), func(i int) bool { return r[i].lo > code }) - 1
		for ; i >= 0; i-- {
			if code <= r[i].hi {
				return r[i].cid + code - r[i].lo, true
			}
			if i > 0 && r[i-1].hi < r[i].lo {
				break
			}
		}
	}
	return 0, false
}

func (c *CMap) NumCIDRanges() int { return len(c.cids) }

func (c *CMap) ForEachCID(fn func(code, cid uint32)) {
	for _, r := range c.cids {
		for v := r.lo; ; v++ {
			fn(v, r.cid+v-r.lo)
			if v == r.hi {
				break
			}
		}
	}
	if c.parent != nil {
		c.parent.ForEachCID(fn)
	}
}

func (c *CMap) raw(code uint32) (string, bool) {
	for m := c; m != nil; m = m.parent {
		if s, ok := m.uni[code]; ok {
			return s, true
		}
		r := m.uniRanges
		i := sort.Search(len(r), func(i int) bool { return r[i].lo > code }) - 1
		for ; i >= 0; i-- {
			if code <= r[i].hi {
				return offsetString(r[i].dst, code-r[i].lo), true
			}
			if code-r[i].lo > 1<<16 {
				break
			}
		}
	}
	return "", false
}

func offsetString(s string, d uint32) string {
	b := []byte(s)
	if len(b) == 0 {
		return s
	}
	i := len(b) - 1
	v := uint32(b[i]) + d
	b[i] = byte(v)
	carry := v >> 8
	for i--; i >= 0 && carry > 0; i-- {
		v = uint32(b[i]) + carry
		b[i] = byte(v)
		carry = v >> 8
	}
	return string(b)
}

func (c *CMap) Unicode(code uint32) (string, bool) {
	s, ok := c.raw(code)
	if !ok {
		return "", false
	}
	return DecodeUTF16(s), true
}

func (c *CMap) HasUnicode() bool {
	for m := c; m != nil; m = m.parent {
		if len(m.uni) > 0 || len(m.uniRanges) > 0 {
			return true
		}
	}
	return false
}

func DecodeUTF16(s string) string {
	if len(s)%2 != 0 {
		s = "\x00" + s
	}
	var b strings.Builder
	for k := 0; k+1 < len(s); k += 2 {
		w1 := rune(s[k])<<8 | rune(s[k+1])
		if w1&0xf800 != 0xd800 {
			b.WriteRune(w1)
			continue
		}
		k += 2
		var w2 rune
		if k+1 < len(s) {
			w2 = rune(s[k])<<8 | rune(s[k+1])
		}
		b.WriteRune((w1&0x3ff)<<10 + w2&0x3ff + 0x10000)
	}
	return b.String()
}
