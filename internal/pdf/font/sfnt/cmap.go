package sfnt

import "sort"

type CmapSubtable struct {
	PlatformID, EncodingID, Format int
}

type cmapSub struct {
	CmapSubtable
	data   []byte
	sorted bool
}

func (f *Font) initCmap() {
	c := f.table("cmap")
	n := u16(c, 2)
	if lim := (len(c) - 4) / 8; n > lim {
		n = lim
	}
	if n <= 0 {
		return
	}
	f.cmaps = make([]cmapSub, 0, n)
	for i := 0; i < n; i++ {
		r := 4 + 8*i
		off := uint64(u32(c, r+4))
		if off+2 > uint64(len(c)) {
			continue
		}
		d := c[off:]
		s := cmapSub{CmapSubtable: CmapSubtable{u16(c, r), u16(c, r+2), u16(d, 0)}, data: d}
		switch s.Format {
		case 4:
			s.sorted = sorted4(d)
		case 8:
			s.sorted = sortedGroups(d, 8204, 8208)
		case 12, 13:
			s.sorted = sortedGroups(d, 12, 16)
		case 14:
			if f.uvs == nil {
				f.uvs = d
			}
		}
		f.cmaps = append(f.cmaps, s)
	}
}

func sorted4(d []byte) bool {
	n := u16(d, 6) / 2
	if 16+8*n > len(d) {
		return false
	}
	prev := -1
	for i := 0; i < n; i++ {
		e := u16(d, 14+2*i)
		if e <= prev || u16(d, 16+2*n+2*i) > e {
			return false
		}
		prev = e
	}
	return true
}

func groupCount(d []byte, countAt, groupsAt int) int {
	n := uint64(u32(d, countAt))
	if len(d) < groupsAt {
		return 0
	}
	if lim := uint64((len(d) - groupsAt) / 12); n > lim {
		n = lim
	}
	return int(n)
}

func sortedGroups(d []byte, countAt, groupsAt int) bool {
	n := groupCount(d, countAt, groupsAt)
	var prev int64 = -1
	for i := 0; i < n; i++ {
		g := groupsAt + 12*i
		s, e := u32(d, g), u32(d, g+4)
		if e < s || int64(s) <= prev {
			return false
		}
		prev = int64(e)
	}
	return true
}

func (f *Font) Cmaps() []CmapSubtable {
	out := make([]CmapSubtable, len(f.cmaps))
	for i := range f.cmaps {
		out[i] = f.cmaps[i].CmapSubtable
	}
	return out
}

func (f *Font) Lookup(platformID, encodingID int, code uint32) (int, bool) {
	for i := range f.cmaps {
		s := &f.cmaps[i]
		if s.PlatformID != platformID || s.EncodingID != encodingID {
			continue
		}
		if g := s.lookup(code); g > 0 {
			return g, true
		}
	}
	return 0, false
}

var unicodeCmaps = [...][2]int{{3, 10}, {0, 6}, {0, 4}, {3, 1}, {0, 3}, {0, 2}, {0, 1}, {0, 0}, {0, 5}}

func (f *Font) LookupRune(r rune) (int, bool) {
	if r < 0 {
		return 0, false
	}
	for _, e := range unicodeCmaps {
		if g, ok := f.Lookup(e[0], e[1], uint32(r)); ok {
			return g, true
		}
	}
	return 0, false
}

func (f *Font) lookupLatin(r rune) (int, bool) {
	if g, ok := f.LookupRune(r); ok {
		return g, true
	}
	if g, ok := f.Lookup(1, 0, uint32(r)); ok {
		return g, true
	}
	if g, ok := f.Lookup(3, 0, uint32(r)); ok {
		return g, true
	}
	return f.Lookup(3, 0, 0xF000|uint32(r))
}

func (s *cmapSub) lookup(c uint32) int {
	d := s.data
	switch s.Format {
	case 0:
		if c > 255 {
			return 0
		}
		return u8(d, 6+int(c))
	case 2:
		return lookup2(d, c)
	case 4:
		return lookup4(d, c, s.sorted)
	case 6:
		first, count := uint32(u16(d, 6)), uint32(u16(d, 8))
		if c < first || c-first >= count {
			return 0
		}
		return u16(d, 10+2*int(c-first))
	case 8:
		return lookupGroups(d, c, groupCount(d, 8204, 8208), 8208, s.sorted, false)
	case 10:
		start, num := u32(d, 12), u32(d, 16)
		if c < start || c-start >= num || uint64(c-start) >= uint64(len(d)) {
			return 0
		}
		return u16(d, 20+2*int(c-start))
	case 12:
		return lookupGroups(d, c, groupCount(d, 12, 16), 16, s.sorted, false)
	case 13:
		return lookupGroups(d, c, groupCount(d, 12, 16), 16, s.sorted, true)
	}
	return 0
}

func lookup2(d []byte, c uint32) int {
	if c > 0xFFFF {
		return 0
	}
	hi, lo := int(c>>8), int(c&0xFF)
	k := 0
	if hi == 0 {
		if u16(d, 6+2*lo) != 0 {
			return 0
		}
	} else {
		k = u16(d, 6+2*hi) / 8
		if k == 0 {
			return 0
		}
	}
	sh := 6 + 512 + 8*k
	if sh > len(d)-8 {
		return 0
	}
	first, count := u16(d, sh), u16(d, sh+2)
	if lo < first || lo >= first+count {
		return 0
	}
	g := u16(d, sh+6+u16(d, sh+6)+2*(lo-first))
	if g == 0 {
		return 0
	}
	return (g + i16(d, sh+4)) & 0xFFFF
}

func lookup4(d []byte, c uint32, sorted bool) int {
	if c > 0xFFFF {
		return 0
	}
	code := int(c)
	n := u16(d, 6) / 2
	ends, starts, deltas, ranges := 14, 16+2*n, 16+4*n, 16+6*n
	seg := -1
	if sorted {
		i := sort.Search(n, func(i int) bool { return u16(d, ends+2*i) >= code })
		if i < n && u16(d, starts+2*i) <= code {
			seg = i
		}
	} else {
		for i := 0; i < n; i++ {
			if u16(d, starts+2*i) <= code && code <= u16(d, ends+2*i) {
				seg = i
				break
			}
		}
	}
	if seg < 0 {
		return 0
	}
	delta := u16(d, deltas+2*seg)
	ro := u16(d, ranges+2*seg)
	if ro == 0 {
		return (code + delta) & 0xFFFF
	}
	g := u16(d, ranges+2*seg+ro+2*(code-u16(d, starts+2*seg)))
	if g == 0 {
		return 0
	}
	return (g + delta) & 0xFFFF
}

func lookupGroups(d []byte, c uint32, n, at int, sorted, constant bool) int {
	idx := -1
	if sorted {
		i := sort.Search(n, func(i int) bool { return u32(d, at+12*i+4) >= c })
		if i < n && u32(d, at+12*i) <= c {
			idx = i
		}
	} else {
		for i := 0; i < n; i++ {
			g := at + 12*i
			if u32(d, g) <= c && c <= u32(d, g+4) {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		return 0
	}
	g := at + 12*idx
	gid := uint64(u32(d, g+8))
	if !constant {
		gid += uint64(c - u32(d, g))
	}
	if gid > 0xFFFF {
		return 0
	}
	return int(gid)
}

func (f *Font) LookupVariation(code, selector uint32) (int, bool) {
	d := f.uvs
	if d == nil {
		return 0, false
	}
	n := int(min(uint64(u32(d, 6)), uint64(max(len(d)-10, 0)/11)))
	i := sort.Search(n, func(i int) bool { return u24(d, 10+11*i) >= selector })
	if i >= n || u24(d, 10+11*i) != selector {
		return 0, false
	}
	r := 10 + 11*i
	if off := uint64(u32(d, r+7)); off != 0 && off < uint64(len(d)) {
		t := d[off:]
		m := int(min(uint64(u32(t, 0)), uint64(max(len(t)-4, 0)/5)))
		j := sort.Search(m, func(j int) bool { return u24(t, 4+5*j) >= code })
		if j < m && u24(t, 4+5*j) == code {
			return u16(t, 4+5*j+3), true
		}
	}
	if off := uint64(u32(d, r+3)); off != 0 && off < uint64(len(d)) {
		t := d[off:]
		m := int(min(uint64(u32(t, 0)), uint64(max(len(t)-4, 0)/4)))
		j := sort.Search(m, func(j int) bool {
			e := 4 + 4*j
			return u24(t, e)+uint32(t[e+3]) >= code
		})
		if j < m && u24(t, 4+4*j) <= code {
			return f.LookupRune(rune(code))
		}
	}
	return 0, false
}
