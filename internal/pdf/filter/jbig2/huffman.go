package jbig2

import "sync"

const (
	lineNormal = iota
	lineLower
	lineUpper
	lineOOB
)

type huffLine struct {
	low      int
	prefLen  int
	rangeLen int
	code     int
	kind     int
}

type huffNode struct {
	child [2]int32
	line  int32
}

type huffTable struct {
	nodes []huffNode
	lines []huffLine
}

var (
	standardTablesOnce sync.Once
	standardTables     [16]*huffTable
)

func stdTable(i int) *huffTable {
	standardTablesOnce.Do(func() {
		for idx := 1; idx < len(standardTableLines); idx++ {
			standardTables[idx] = buildTable(standardTableLines[idx], false)
		}
	})
	return standardTables[i]
}

func assignCodes(lines []huffLine) {
	maxLen := 0
	for _, l := range lines {
		if l.prefLen > maxLen {
			maxLen = l.prefLen
		}
	}
	count := make([]int, maxLen+1)
	for _, l := range lines {
		count[l.prefLen]++
	}
	count[0] = 0
	first := 0
	for n := 1; n <= maxLen; n++ {
		first = (first + count[n-1]) << 1
		code := first
		for i := range lines {
			if lines[i].prefLen == n {
				lines[i].code = code
				code++
			}
		}
	}
}

func buildTable(lines []huffLine, assign bool) *huffTable {
	ls := append([]huffLine(nil), lines...)
	if assign {
		assignCodes(ls)
	}
	t := &huffTable{lines: ls, nodes: []huffNode{{child: [2]int32{-1, -1}, line: -1}}}
	for i, l := range ls {
		if l.prefLen <= 0 || l.prefLen > 32 {
			continue
		}
		n := 0
		for b := l.prefLen - 1; b >= 0; b-- {
			bit := (l.code >> uint(b)) & 1
			if t.nodes[n].line >= 0 {
				fail("invalid Huffman table")
			}
			next := t.nodes[n].child[bit]
			if next < 0 {
				next = int32(len(t.nodes))
				t.nodes = append(t.nodes, huffNode{child: [2]int32{-1, -1}, line: -1})
				t.nodes[n].child[bit] = next
			}
			n = int(next)
		}
		if t.nodes[n].line >= 0 || t.nodes[n].child[0] >= 0 || t.nodes[n].child[1] >= 0 {
			fail("invalid Huffman table")
		}
		t.nodes[n].line = int32(i)
	}
	return t
}

type bitReader struct {
	data []byte
	pos  int
	bit  uint
}

func (r *bitReader) readBit() int {
	if r.pos >= len(r.data) {
		fail("Huffman data exhausted")
	}
	b := int(r.data[r.pos]>>(7-r.bit)) & 1
	r.bit++
	if r.bit == 8 {
		r.bit = 0
		r.pos++
	}
	return b
}

func (r *bitReader) readBits(n int) int64 {
	var v int64
	for i := 0; i < n; i++ {
		v = v<<1 | int64(r.readBit())
	}
	return v
}

func (r *bitReader) align() {
	if r.bit != 0 {
		r.bit = 0
		r.pos++
	}
}

func (r *bitReader) offset() int {
	return r.pos
}

func (t *huffTable) decode(r *bitReader) (int, bool) {
	n := 0
	for t.nodes[n].line < 0 {
		next := t.nodes[n].child[r.readBit()]
		if next < 0 {
			fail("invalid Huffman code")
		}
		n = int(next)
	}
	l := &t.lines[t.nodes[n].line]
	var v int64
	switch l.kind {
	case lineOOB:
		return 0, false
	case lineLower:
		v = int64(l.low) - r.readBits(l.rangeLen)
	default:
		v = int64(l.low) + r.readBits(l.rangeLen)
	}
	if v > 1<<31-1 || v < -1<<31 {
		fail("integer out of range")
	}
	return int(v), true
}

func (t *huffTable) must(r *bitReader) int {
	v, ok := t.decode(r)
	if !ok {
		fail("unexpected OOB")
	}
	return v
}

func parseTable(data []byte) *huffTable {
	if len(data) < 9 {
		fail("short table segment")
	}
	flags := data[0]
	low := int64(int32(be32(data[1:])))
	high := int64(int32(be32(data[5:])))
	ps := int((flags>>1)&7) + 1
	rs := int((flags>>4)&7) + 1
	r := &bitReader{data: data[9:]}
	var lines []huffLine
	cur := low
	for cur < high {
		pl := int(r.readBits(ps))
		rl := int(r.readBits(rs))
		lines = append(lines, huffLine{low: int(cur), prefLen: pl, rangeLen: rl, kind: lineNormal})
		cur += 1 << uint(rl)
		if len(lines) > 1<<16 {
			fail("table too large")
		}
	}
	lines = append(lines, huffLine{low: int(low - 1), prefLen: int(r.readBits(ps)), rangeLen: 32, kind: lineLower})
	lines = append(lines, huffLine{low: int(high), prefLen: int(r.readBits(ps)), rangeLen: 32, kind: lineUpper})
	if flags&1 != 0 {
		lines = append(lines, huffLine{prefLen: int(r.readBits(ps)), kind: lineOOB})
	}
	return buildTable(lines, true)
}
