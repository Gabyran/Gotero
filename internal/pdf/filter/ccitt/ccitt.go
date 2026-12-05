package ccitt

import (
	"encoding/binary"
	"errors"
)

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
	buf       uint64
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
		coding:  make([]int, columns+4),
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

func (d *decoder) refill() {
	if d.bits <= 32 && d.pos+4 <= len(d.data) {
		d.buf = d.buf<<32 | uint64(binary.BigEndian.Uint32(d.data[d.pos:d.pos+4]))
		d.pos += 4
		d.bits += 32
		return
	}
	for d.bits <= 56 && d.pos < len(d.data) {
		d.buf = d.buf<<8 | uint64(d.data[d.pos])
		d.pos++
		d.bits += 8
	}
}

func (d *decoder) look(n int) int {
	if d.bits < n {
		d.refill()
		if d.bits < n {
			if d.bits == 0 {
				return codeEOF
			}
			return int((d.buf << uint(n-d.bits)) & (uint64(1)<<uint(n) - 1))
		}
	}
	return int((d.buf >> uint(d.bits-n)) & (uint64(1)<<uint(n) - 1))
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
	// Swap coding and ref instead of copying every changing element each row.
	d.coding, d.ref = d.ref, d.coding
	cl, rl, cols := d.coding, d.ref, d.columns
	end := d.codingPos
	if rl[end] < cols {
		end++
	}
	rl[end] = cols
	rl[end+1] = cols
	rl[end+2] = cols
	cl[0] = 0
	cpos := 0
	refPos := 0
	black := 0
	data := d.data
	dlen := len(data)
	pos := d.pos
	buf := d.buf
	nbits := d.bits

	flush := func() {
		d.pos, d.buf, d.bits, d.codingPos = pos, buf, nbits, cpos
	}

	for cl[cpos] < cols {
		if nbits < 7 {
			if nbits <= 32 && pos+4 <= dlen {
				buf = buf<<32 | uint64(binary.BigEndian.Uint32(data[pos:pos+4]))
				pos += 4
				nbits += 32
			} else {
				for nbits <= 56 && pos < dlen {
					buf = buf<<8 | uint64(data[pos])
					pos++
					nbits += 8
				}
			}
		}
		var code int
		if nbits >= 7 {
			e := twoDimLookup[(buf>>uint(nbits-7))&0x7f]
			if e.bits > 0 {
				nbits -= int(e.bits)
				code = int(e.value)
			} else {
				code = codeBad
			}
		} else if nbits == 0 {
			code = codeEOF
		} else {
			e := twoDimLookup[(buf<<uint(7-nbits))&0x7f]
			if e.bits > 0 {
				nbits -= int(e.bits)
				if nbits < 0 {
					nbits = 0
				}
				code = int(e.value)
			} else {
				code = codeBad
			}
		}
		switch code {
		case modeV0:
			a1 := rl[refPos]
			if a1 > cl[cpos] {
				if a1 > cols {
					d.soft = true
					a1 = cols
				}
				if (cpos&1)^black != 0 {
					cpos++
				}
				cl[cpos] = a1
			}
			black ^= 1
			if cl[cpos] < cols {
				refPos++
				cur := cl[cpos]
				for rl[refPos] <= cur && rl[refPos] < cols {
					refPos += 2
				}
			}
		case modeVR1, modeVR2, modeVR3:
			a1 := rl[refPos] + (code - modeV0)
			if code == modeVR2 {
				a1 = rl[refPos] + 2
			} else if code == modeVR3 {
				a1 = rl[refPos] + 3
			}
			if a1 > cl[cpos] {
				if a1 > cols {
					d.soft = true
					a1 = cols
				}
				if (cpos&1)^black != 0 {
					cpos++
				}
				cl[cpos] = a1
			}
			black ^= 1
			if cl[cpos] < cols {
				refPos++
				cur := cl[cpos]
				for rl[refPos] <= cur && rl[refPos] < cols {
					refPos += 2
				}
			}
		case modeVL1, modeVL2, modeVL3:
			delta := 1
			if code == modeVL2 {
				delta = 2
			} else if code == modeVL3 {
				delta = 3
			}
			d.codingPos = cpos
			d.addPixelsNeg(rl[refPos]-delta, black)
			cpos = d.codingPos
			black ^= 1
			if cl[cpos] < cols {
				if refPos > 0 {
					refPos--
				} else {
					refPos++
				}
				cur := cl[cpos]
				for rl[refPos] <= cur && rl[refPos] < cols {
					refPos += 2
				}
			}
		case modePass:
			a1 := rl[refPos+1]
			if a1 > cl[cpos] {
				if a1 > cols {
					d.soft = true
					a1 = cols
				}
				if (cpos&1)^black != 0 {
					cpos++
				}
				cl[cpos] = a1
			}
			if rl[refPos+1] < cols {
				refPos += 2
			}
		case modeHoriz:
			flush()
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
			cpos = d.codingPos
			pos, buf, nbits = d.pos, d.buf, d.bits
			cur := cl[cpos]
			for rl[refPos] <= cur && rl[refPos] < cols {
				refPos += 2
			}
		default:
			if code == codeEOF {
				d.eof = true
			} else {
				d.hard = true
			}
			flush()
			d.addPixels(cols, 0)
			return
		}
	}
	flush()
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

func invertBytes(b []byte) {
	i := 0
	for ; i+8 <= len(b); i += 8 {
		v := binary.LittleEndian.Uint64(b[i : i+8])
		binary.LittleEndian.PutUint64(b[i:i+8], ^v)
	}
	for ; i < len(b); i++ {
		b[i] = ^b[i]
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
	k := i + 1
	for ; k+8 <= j; k += 8 {
		binary.LittleEndian.PutUint64(row[k:k+8], ^uint64(0))
	}
	for ; k < j; k++ {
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
		if rows > 0 {
			if len(out) < rows*stride {
				grown := make([]byte, rows*stride)
				copy(grown, out)
				out = grown
			} else {
				out = out[:rows*stride]
			}
		} else {
			out = out[:n*stride]
		}
		if !p.BlackIs1 {
			invertBytes(out)
		}
	}()
	if rows > 0 {
		out = make([]byte, rows*stride)
	} else {
		out = make([]byte, 64*stride)
	}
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
		need := (n + 1) * stride
		if need > len(out) {
			nextCap := max(len(out)*2, need)
			if nextCap > maxRows*stride {
				nextCap = maxRows * stride
			}
			grown := make([]byte, nextCap)
			copy(grown, out[:n*stride])
			out = grown
		}
		row := out[n*stride : need]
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
