package ccitt

import "errors"

type Params struct {
	K                      int
	EndOfLine              bool
	EncodedByteAlign       bool
	BlackIs1               bool
	EndOfBlock             bool
	Columns                int
	Rows                   int
	DamagedRowsBeforeError int
}

func DefaultParams() Params {
	return Params{K: 0, Columns: 1728, EndOfBlock: true}
}

var ErrParams = errors.New("ccitt: invalid parameters")

const (
	maxColumns = 1 << 20
	maxOutput  = 1 << 29
)

const (
	codeEOF = -1
	codeEOL = -2
	codeBad = -3
)

const (
	modePass = iota
	modeHoriz
	modeV0
	modeVR1
	modeVL1
	modeVR2
	modeVL2
	modeVR3
	modeVL3
)

type faxCode struct {
	bits  uint8
	code  uint16
	value int16
}

type lookupEntry struct {
	bits  int8
	value int16
}

var (
	whiteLookup  [1 << 12]lookupEntry
	blackLookup  [1 << 13]lookupEntry
	twoDimLookup [1 << 7]lookupEntry
)

func init() {
	fillLookup(whiteLookup[:], 12, whiteCodes)
	fillLookup(blackLookup[:], 13, blackCodes)
	fillLookup(twoDimLookup[:], 7, twoDimCodes)
}

func fillLookup(t []lookupEntry, width int, codes []faxCode) {
	for _, c := range codes {
		shift := width - int(c.bits)
		start := int(c.code) << shift
		for i := 0; i < 1<<shift; i++ {
			t[start+i] = lookupEntry{int8(c.bits), c.value}
		}
	}
}

type decoder struct {
	data      []byte
	pos       int
	buf       uint32
	bits      int
	k         int
	eoline    bool
	align     bool
	eoblock   bool
	columns   int
	rows      int
	coding    []int
	ref       []int
	codingPos int
	next2D    bool
	row       int
	eof       bool
	rowsDone  bool
	hasEOL    bool
	soft      bool
	hard      bool
}

func newDecoder(data []byte, k int, eoline, align, eoblock bool, columns, rows int) *decoder {
	d := &decoder{
		data:    data,
		k:       k,
		eoline:  eoline,
		align:   align,
		eoblock: eoblock,
		columns: columns,
		rows:    rows,
		coding:  make([]int, columns+1),
		ref:     make([]int, columns+4),
		next2D:  k < 0,
	}
	d.coding[0] = columns
	c := d.look(12)
	for c == 0 {
		d.eat(1)
		c = d.look(12)
	}
	gotEOL := false
	if c == 1 {
		d.eat(12)
		gotEOL = true
		d.hasEOL = k >= 0
	} else if c == codeEOF {
		d.eof = true
	}
	d.afterEOL(gotEOL)
	return d
}

func (d *decoder) look(n int) int {
	for d.bits < n {
		if d.pos >= len(d.data) {
			if d.bits == 0 {
				return codeEOF
			}
			return int((d.buf << uint(n-d.bits)) & (1<<uint(n) - 1))
		}
		d.buf = d.buf<<8 | uint32(d.data[d.pos])
		d.pos++
		d.bits += 8
	}
	return int((d.buf >> uint(d.bits-n)) & (1<<uint(n) - 1))
}

func (d *decoder) eat(n int) {
	d.bits -= n
	if d.bits < 0 {
		d.bits = 0
	}
}

func (d *decoder) consumed() int {
	return d.pos - d.bits/8
}

func (d *decoder) twoDimCode() int {
	c := d.look(7)
	if c < 0 {
		return codeEOF
	}
	e := twoDimLookup[c]
	if e.bits > 0 {
		d.eat(int(e.bits))
		return int(e.value)
	}
	return codeBad
}

func (d *decoder) runCode(black bool) int {
	var e lookupEntry
	if black {
		c := d.look(13)
		if c < 0 {
			return codeEOF
		}
		e = blackLookup[c]
	} else {
		c := d.look(12)
		if c < 0 {
			return codeEOF
		}
		e = whiteLookup[c]
	}
	if e.bits <= 0 {
		return codeBad
	}
	if e.value == codeEOL {
		return codeEOL
	}
	d.eat(int(e.bits))
	return int(e.value)
}

func (d *decoder) run(black bool) (int, bool) {
	total := 0
	for {
		c := d.runCode(black)
		if c < 0 {
			if c == codeEOF {
				d.eof = true
			} else {
				d.hard = true
			}
			return total, false
		}
		total += c
		if total > d.columns {
			total = d.columns + 1
		}
		if c < 64 {
			return total, true
		}
	}
}

func (d *decoder) addPixels(a1, black int) {
	cl := d.coding
	pos := d.codingPos
	if a1 > cl[pos] {
		if a1 > d.columns {
			d.soft = true
			a1 = d.columns
		}
		if (pos&1)^black != 0 {
			pos++
		}
		cl[pos] = a1
	}
	d.codingPos = pos
}

func (d *decoder) addPixelsNeg(a1, black int) {
	cl := d.coding
	pos := d.codingPos
	if a1 > cl[pos] {
		if a1 > d.columns {
			d.soft = true
			a1 = d.columns
		}
		if (pos&1)^black != 0 {
			pos++
		}
		cl[pos] = a1
	} else if a1 < cl[pos] {
		if a1 < 0 {
			d.soft = true
			a1 = 0
		}
		for pos > 0 && a1 < cl[pos-1] {
			pos--
		}
		cl[pos] = a1
	}
	d.codingPos = pos
}

func (d *decoder) decode2D() {
	cl, rl, cols := d.coding, d.ref, d.columns
	i := 0
	for cl[i] < cols {
		rl[i] = cl[i]
		i++
	}
	rl[i] = cols
	rl[i+1] = cols
	rl[i+2] = cols
	cl[0] = 0
	d.codingPos = 0
	refPos := 0
	black := 0
	for cl[d.codingPos] < cols {
		code := d.twoDimCode()
		switch code {
		case modePass:
			d.addPixels(rl[refPos+1], black)
			if rl[refPos+1] < cols {
				refPos += 2
			}
		case modeHoriz:
			r1, ok := d.run(black == 1)
			if !ok {
				d.addPixels(cols, 0)
				return
			}
			r2, ok := d.run(black == 0)
			if !ok {
				d.addPixels(cl[d.codingPos]+r1, black)
				d.addPixels(cols, 0)
				return
			}
			d.addPixels(cl[d.codingPos]+r1, black)
			if cl[d.codingPos] < cols {
				d.addPixels(cl[d.codingPos]+r2, black^1)
			}
			for rl[refPos] <= cl[d.codingPos] && rl[refPos] < cols {
				refPos += 2
			}
		case modeV0, modeVR1, modeVR2, modeVR3:
			delta := 0
			switch code {
			case modeVR1:
				delta = 1
			case modeVR2:
				delta = 2
			case modeVR3:
				delta = 3
			}
			d.addPixels(rl[refPos]+delta, black)
			black ^= 1
			if cl[d.codingPos] < cols {
				refPos++
				for rl[refPos] <= cl[d.codingPos] && rl[refPos] < cols {
					refPos += 2
				}
			}
		case modeVL1, modeVL2, modeVL3:
			delta := 1
			switch code {
			case modeVL2:
				delta = 2
			case modeVL3:
				delta = 3
			}
			d.addPixelsNeg(rl[refPos]-delta, black)
			black ^= 1
			if cl[d.codingPos] < cols {
				if refPos > 0 {
					refPos--
				} else {
					refPos++
				}
				for rl[refPos] <= cl[d.codingPos] && rl[refPos] < cols {
					refPos += 2
				}
			}
		default:
			if code == codeEOF {
				d.eof = true
			} else {
				d.hard = true
			}
			d.addPixels(cols, 0)
			return
		}
	}
}

func (d *decoder) decode1D() {
	cl, cols := d.coding, d.columns
	cl[0] = 0
	d.codingPos = 0
	black := 0
	for cl[d.codingPos] < cols {
		r, ok := d.run(black == 1)
		if !ok {
			d.addPixels(cols, 0)
			return
		}
		d.addPixels(cl[d.codingPos]+r, black)
		black ^= 1
	}
}

func (d *decoder) decodeRow() bool {
	if d.eof || d.rowsDone {
		return false
	}
	if d.look(1) == codeEOF {
		d.eof = true
		return false
	}
	d.soft = false
	d.hard = false
	if d.next2D {
		d.decode2D()
	} else {
		d.decode1D()
	}
	d.afterRow()
	d.row++
	return true
}

func (d *decoder) afterRow() {
	if d.eof {
		return
	}
	if !d.eoblock && d.rows > 0 && d.row == d.rows-1 {
		d.rowsDone = true
		return
	}
	gotEOL := false
	if d.eoline || d.hasEOL || !d.align {
		c := d.look(12)
		if d.eoline || (d.hasEOL && d.hard) {
			for c != codeEOF && c != 1 {
				d.eat(1)
				c = d.look(12)
			}
		} else {
			for c == 0 {
				d.eat(1)
				c = d.look(12)
			}
		}
		if c == 1 {
			d.eat(12)
			gotEOL = true
		} else if c == codeEOF {
			d.eof = true
			return
		}
	}
	if d.align && !gotEOL {
		d.bits &^= 7
		if d.eoblock && d.look(24) == 0x001001 {
			d.eat(12)
			gotEOL = true
		}
	}
	d.afterEOL(gotEOL)
}

func (d *decoder) afterEOL(gotEOL bool) {
	if d.eof {
		return
	}
	if d.k > 0 {
		t := d.look(1)
		if t == codeEOF {
			d.eof = true
			return
		}
		d.next2D = t == 0
		d.eat(1)
	}
	if !gotEOL {
		return
	}
	c := d.look(12)
	for c == 0 {
		d.eat(1)
		c = d.look(12)
	}
	if c == 1 {
		d.eat(12)
		d.eof = true
	} else if c == codeEOF {
		d.eof = true
	}
}

func (d *decoder) emit(row []byte) {
	cl := d.coding
	start := 0
	for i := 0; i <= d.codingPos; i++ {
		end := cl[i]
		if i&1 == 1 {
			setBits(row, start, end, d.columns)
		}
		start = end
	}
}

func setBits(row []byte, a, b, limit int) {
	if a < 0 {
		a = 0
	}
	if b > limit {
		b = limit
	}
	if a >= b {
		return
	}
	i, j := a>>3, (b-1)>>3
	first := byte(0xff >> uint(a&7))
	last := byte(0xff << uint(7-(b-1)&7))
	if i == j {
		row[i] |= first & last
		return
	}
	row[i] |= first
	for k := i + 1; k < j; k++ {
		row[k] = 0xff
	}
	row[j] |= last
}

func Decode(data []byte, p Params) (out []byte, err error) {
	if p.Columns <= 0 || p.Columns > maxColumns {
		return nil, ErrParams
	}
	stride := (p.Columns + 7) >> 3
	maxRows := maxOutput / stride
	rows := p.Rows
	if rows < 0 {
		rows = 0
	}
	if rows > maxRows {
		rows = maxRows
	}
	n := 0
	defer func() {
		if r := recover(); r != nil {
			out = out[:n*stride]
		}
		if rows > 0 && n < rows {
			out = append(out, make([]byte, (rows-n)*stride)...)
		}
		if !p.BlackIs1 {
			for i := range out {
				out[i] = ^out[i]
			}
		}
	}()
	hint := rows
	if hint == 0 {
		hint = 64
	}
	out = make([]byte, 0, hint*stride)
	d := newDecoder(data, p.K, p.EndOfLine, p.EncodedByteAlign, p.EndOfBlock, p.Columns, rows)
	tolerate := p.EndOfLine && p.K >= 0 && p.DamagedRowsBeforeError > 0
	damaged := 0
	prevDamaged := true
	for rows == 0 || n < rows {
		if n >= maxRows {
			break
		}
		if !d.decodeRow() {
			break
		}
		out = append(out, make([]byte, stride)...)
		row := out[n*stride:]
		bad := d.soft || d.hard
		if bad && tolerate {
			damaged++
			if damaged > p.DamagedRowsBeforeError {
				out = out[:n*stride]
				break
			}
			if !prevDamaged {
				copy(row, out[(n-1)*stride:n*stride])
			}
			prevDamaged = true
		} else {
			d.emit(row)
			prevDamaged = bad
		}
		n++
		if d.hard && !p.EndOfLine && !d.hasEOL {
			break
		}
	}
	return out, nil
}

func DecodeMMR(data []byte, width, height int, endOfBlock bool) (out []byte, consumed int, err error) {
	if width <= 0 || width > maxColumns || height < 0 {
		return nil, 0, ErrParams
	}
	stride := (width + 7) >> 3
	if height > maxOutput/stride {
		return nil, 0, ErrParams
	}
	out = make([]byte, stride*height)
	if height == 0 {
		return out, 0, nil
	}
	d := newDecoder(data, -1, false, false, endOfBlock, width, height)
	defer func() {
		if r := recover(); r != nil {
			consumed = len(data)
		}
	}()
	for y := 0; y < height; y++ {
		if !d.decodeRow() {
			break
		}
		d.emit(out[y*stride : (y+1)*stride])
		if d.hard {
			break
		}
	}
	consumed = d.consumed()
	if consumed > len(data) {
		consumed = len(data)
	}
	return out, consumed, nil
}
