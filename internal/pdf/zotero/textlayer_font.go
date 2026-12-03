package zotero

import (
	"encoding/binary"
	"sort"
	"unicode/utf16"
)

const (
	ocrUnitsPerEm = 1000
	ocrGlyphWidth = 500
)

type ocrTable struct {
	tag  string
	data []byte
}

func ocrPutU16(b []byte, v uint16) { binary.BigEndian.PutUint16(b, v) }

func ocrPutI16(b []byte, v int) { binary.BigEndian.PutUint16(b, uint16(int16(v))) }

func ocrPutU32(b []byte, v uint32) { binary.BigEndian.PutUint32(b, v) }

func ocrChecksum(b []byte) uint32 {
	var s uint32
	for i := 0; i < len(b); i += 4 {
		var w uint32
		for k := 0; k < 4; k++ {
			w <<= 8
			if i+k < len(b) {
				w |= uint32(b[i+k])
			}
		}
		s += w
	}
	return s
}

func ocrFontProgram() []byte {
	tables := []ocrTable{
		{"OS/2", ocrOS2()},
		{"cmap", ocrCmap()},
		{"glyf", nil},
		{"head", ocrHead()},
		{"hhea", ocrHhea()},
		{"hmtx", ocrHmtx()},
		{"loca", make([]byte, 6)},
		{"maxp", ocrMaxp()},
		{"name", ocrName()},
		{"post", ocrPost()},
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	n := len(tables)
	dir := 12 + 16*n
	off := dir
	offs := make([]int, n)
	for i := range tables {
		offs[i] = off
		off += len(tables[i].data)
		off += (4 - len(tables[i].data)%4) % 4
	}
	buf := make([]byte, dir, off)
	ocrPutU32(buf[0:], 0x00010000)
	ocrPutU16(buf[4:], uint16(n))
	sr := 1
	es := 0
	for sr*2 <= n {
		sr *= 2
		es++
	}
	ocrPutU16(buf[6:], uint16(sr*16))
	ocrPutU16(buf[8:], uint16(es))
	ocrPutU16(buf[10:], uint16(n*16-sr*16))
	headOff := 0
	for i, t := range tables {
		p := 12 + 16*i
		copy(buf[p:], t.tag)
		ocrPutU32(buf[p+4:], ocrChecksum(t.data))
		ocrPutU32(buf[p+8:], uint32(offs[i]))
		ocrPutU32(buf[p+12:], uint32(len(t.data)))
		if t.tag == "head" {
			headOff = offs[i]
		}
		buf = append(buf, t.data...)
		for k := (4 - len(t.data)%4) % 4; k > 0; k-- {
			buf = append(buf, 0)
		}
	}
	ocrPutU32(buf[headOff+8:], 0xB1B0AFBA-ocrChecksum(buf))
	return buf
}

func ocrHead() []byte {
	b := make([]byte, 54)
	ocrPutU32(b[0:], 0x00010000)
	ocrPutU32(b[4:], 0x00010000)
	ocrPutU32(b[12:], 0x5F0F3CF5)
	ocrPutU16(b[18:], ocrUnitsPerEm)
	ocrPutU16(b[46:], 8)
	ocrPutU16(b[48:], 2)
	return b
}

func ocrHhea() []byte {
	b := make([]byte, 36)
	ocrPutU32(b[0:], 0x00010000)
	ocrPutI16(b[4:], 800)
	ocrPutI16(b[6:], -200)
	ocrPutU16(b[10:], ocrGlyphWidth)
	ocrPutU16(b[18:], 1)
	ocrPutU16(b[34:], 2)
	return b
}

func ocrMaxp() []byte {
	b := make([]byte, 32)
	ocrPutU32(b[0:], 0x00010000)
	ocrPutU16(b[4:], 2)
	return b
}

func ocrHmtx() []byte {
	b := make([]byte, 8)
	ocrPutU16(b[0:], ocrGlyphWidth)
	ocrPutU16(b[4:], ocrGlyphWidth)
	return b
}

func ocrCmap() []byte {
	b := make([]byte, 36)
	ocrPutU16(b[2:], 1)
	ocrPutU16(b[4:], 3)
	ocrPutU16(b[6:], 1)
	ocrPutU32(b[8:], 12)
	s := b[12:]
	ocrPutU16(s[0:], 4)
	ocrPutU16(s[2:], 24)
	ocrPutU16(s[6:], 2)
	ocrPutU16(s[8:], 2)
	ocrPutU16(s[14:], 0xFFFF)
	ocrPutU16(s[18:], 0xFFFF)
	ocrPutU16(s[20:], 1)
	return b
}

func ocrName() []byte {
	u := utf16.Encode([]rune("GoteroOCR"))
	b := make([]byte, 18+2*len(u))
	ocrPutU16(b[2:], 1)
	ocrPutU16(b[4:], 18)
	ocrPutU16(b[6:], 3)
	ocrPutU16(b[8:], 1)
	ocrPutU16(b[10:], 0x409)
	ocrPutU16(b[12:], 4)
	ocrPutU16(b[14:], uint16(2*len(u)))
	for i, c := range u {
		ocrPutU16(b[18+2*i:], c)
	}
	return b
}

func ocrOS2() []byte {
	b := make([]byte, 96)
	ocrPutU16(b[0:], 4)
	ocrPutU16(b[2:], ocrGlyphWidth)
	ocrPutU16(b[4:], 400)
	ocrPutU16(b[6:], 5)
	ocrPutU16(b[62:], 0x40)
	ocrPutU16(b[64:], 0xFFFF)
	ocrPutU16(b[66:], 0xFFFF)
	ocrPutI16(b[68:], 800)
	ocrPutI16(b[70:], -200)
	ocrPutU16(b[74:], 800)
	ocrPutU16(b[76:], 200)
	ocrPutU16(b[92:], 32)
	ocrPutU16(b[94:], 1)
	return b
}

func ocrPost() []byte {
	b := make([]byte, 32)
	ocrPutU32(b[0:], 0x00030000)
	ocrPutI16(b[8:], -100)
	ocrPutU16(b[10:], 50)
	return b
}
