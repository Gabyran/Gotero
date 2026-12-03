package cmap

const maxNum = 16

type bstream struct {
	b   []byte
	pos int
	err bool
	tmp [maxNum + 8]byte
}

func (s *bstream) byte() int {
	if s.pos >= len(s.b) {
		s.err = true
		return -1
	}
	c := s.b[s.pos]
	s.pos++
	return int(c)
}

func (s *bstream) number() uint32 {
	var n uint32
	for i := 0; i < 6; i++ {
		b := s.byte()
		if b < 0 {
			return n
		}
		n = n<<7 | uint32(b&0x7f)
		if b&0x80 == 0 {
			return n
		}
	}
	s.err = true
	return n
}

func (s *bstream) signed() int64 {
	n := s.number()
	if n&1 != 0 {
		return ^int64(n >> 1)
	}
	return int64(n >> 1)
}

func (s *bstream) hex(num []byte, size int) {
	if s.pos+size+1 > len(s.b) {
		s.err = true
		s.pos = len(s.b)
		return
	}
	copy(num, s.b[s.pos:s.pos+size+1])
	s.pos += size + 1
}

func (s *bstream) hexNumber(num []byte, size int) {
	sp := 0
	for {
		b := s.byte()
		if b < 0 {
			return
		}
		if sp < len(s.tmp) {
			s.tmp[sp] = byte(b & 0x7f)
			sp++
		}
		if b&0x80 == 0 {
			break
		}
	}
	buf, bits := 0, 0
	for i := size; i >= 0; i-- {
		for bits < 8 {
			v := 0
			if sp > 0 {
				sp--
				v = int(s.tmp[sp])
			}
			buf |= v << bits
			bits += 7
		}
		num[i] = byte(buf)
		buf >>= 8
		bits -= 8
	}
}

func (s *bstream) hexSigned(num []byte, size int) {
	s.hexNumber(num, size)
	var sign byte
	if num[size]&1 != 0 {
		sign = 255
	}
	c := 0
	for i := 0; i <= size; i++ {
		c = (c&1)<<8 | int(num[i])
		num[i] = byte(c>>1) ^ sign
	}
}

func (s *bstream) str() string {
	n := s.number()
	if n > 1<<16 {
		s.err = true
		return ""
	}
	r := make([]rune, 0, n)
	for i := uint32(0); i < n && !s.err; i++ {
		r = append(r, rune(s.number()))
	}
	return string(r)
}

func hexInt(a []byte, size int) uint32 {
	var n uint32
	for i := 0; i <= size; i++ {
		n = n<<8 | uint32(a[i])
	}
	return n
}

func addHex(a, b []byte, size int) {
	c := 0
	for i := size; i >= 0; i-- {
		c += int(a[i]) + int(b[i])
		a[i] = byte(c)
		c >>= 8
	}
}

func incHex(a []byte, size int) {
	c := 1
	for i := size; i >= 0 && c > 0; i-- {
		c += int(a[i])
		a[i] = byte(c)
		c >>= 8
	}
}

func ParseBinary(data []byte, resolve func(name string) (*CMap, error)) (*CMap, error) {
	s := &bstream{b: data}
	h := s.byte()
	if h < 0 {
		return nil, ErrFormat
	}
	c := New()
	c.Vertical = h&1 != 0
	var start, end, char, code, tmp [maxNum]byte
	use := ""
	for !s.err {
		b := s.byte()
		if b < 0 {
			break
		}
		typ := b >> 5
		if typ == 7 {
			switch b & 0x1f {
			case 0:
				s.str()
			case 1:
				use = s.str()
			}
			continue
		}
		seq := b&0x10 != 0
		size := b & 15
		if size+1 > maxNum {
			return nil, ErrFormat
		}
		count := int(s.number())
		switch typ {
		case 0:
			s.hex(start[:], size)
			s.hexNumber(end[:], size)
			addHex(end[:], start[:], size)
			c.AddSpace(size+1, hexInt(start[:], size), hexInt(end[:], size))
			for i := 1; i < count && !s.err; i++ {
				incHex(end[:], size)
				s.hexNumber(start[:], size)
				addHex(start[:], end[:], size)
				s.hexNumber(end[:], size)
				addHex(end[:], start[:], size)
				c.AddSpace(size+1, hexInt(start[:], size), hexInt(end[:], size))
			}
		case 1:
			s.hex(start[:], size)
			s.hexNumber(end[:], size)
			addHex(end[:], start[:], size)
			s.number()
			for i := 1; i < count && !s.err; i++ {
				incHex(end[:], size)
				s.hexNumber(start[:], size)
				addHex(start[:], end[:], size)
				s.hexNumber(end[:], size)
				addHex(end[:], start[:], size)
				s.number()
			}
		case 2:
			s.hex(char[:], size)
			cid := int64(s.number())
			k := hexInt(char[:], size)
			c.MapCID(k, k, uint32(cid))
			for i := 1; i < count && !s.err; i++ {
				incHex(char[:], size)
				if !seq {
					s.hexNumber(tmp[:], size)
					addHex(char[:], tmp[:], size)
				}
				cid = s.signed() + cid + 1
				k := hexInt(char[:], size)
				c.MapCID(k, k, uint32(cid))
			}
		case 3:
			s.hex(start[:], size)
			s.hexNumber(end[:], size)
			addHex(end[:], start[:], size)
			c.MapCID(hexInt(start[:], size), hexInt(end[:], size), s.number())
			for i := 1; i < count && !s.err; i++ {
				incHex(end[:], size)
				if !seq {
					s.hexNumber(start[:], size)
					addHex(start[:], end[:], size)
				} else {
					start = end
				}
				s.hexNumber(end[:], size)
				addHex(end[:], start[:], size)
				c.MapCID(hexInt(start[:], size), hexInt(end[:], size), s.number())
			}
		case 4:
			s.hex(char[:], 1)
			s.hex(code[:], size)
			c.MapUnicode(hexInt(char[:], 1), string(code[:size+1]))
			for i := 1; i < count && !s.err; i++ {
				incHex(char[:], 1)
				if !seq {
					s.hexNumber(tmp[:], 1)
					addHex(char[:], tmp[:], 1)
				}
				incHex(code[:], size)
				s.hexSigned(tmp[:], size)
				addHex(code[:], tmp[:], size)
				c.MapUnicode(hexInt(char[:], 1), string(code[:size+1]))
			}
		case 5:
			s.hex(start[:], 1)
			s.hexNumber(end[:], 1)
			addHex(end[:], start[:], 1)
			s.hex(code[:], size)
			c.MapUnicodeRange(hexInt(start[:], 1), hexInt(end[:], 1), string(code[:size+1]))
			for i := 1; i < count && !s.err; i++ {
				incHex(end[:], 1)
				if !seq {
					s.hexNumber(start[:], 1)
					addHex(start[:], end[:], 1)
				} else {
					start = end
				}
				s.hexNumber(end[:], 1)
				addHex(end[:], start[:], 1)
				s.hex(code[:], size)
				c.MapUnicodeRange(hexInt(start[:], 1), hexInt(end[:], 1), string(code[:size+1]))
			}
		default:
			return nil, ErrFormat
		}
	}
	if use != "" && resolve != nil {
		if p, err := resolve(use); err == nil {
			c.SetParent(p)
		}
	}
	c.Finish()
	return c, nil
}
