package pinyin

import (
	_ "embed"
	"encoding/binary"
	"sync"
)

//go:embed table.bin
var tableBin string

const (
	extAStart = 0x3400
	extACount = 0x4DC0 - 0x3400 // 6592
	bmpStart  = 0x4E00
	bmpCount  = 0xA000 - 0x4E00 // 20992
)

var (
	initOnce   sync.Once
	syls       []string
	extAOff    int
	bmpOff     int
	extrasOff  int
	extrasLen  int
)

func ensureInit() {
	initOnce.Do(func() {
		pos := 0
		n := int(binary.LittleEndian.Uint16([]byte(tableBin[pos : pos+2])))
		pos += 2
		syls = make([]string, n+1)
		for i := 1; i <= n; i++ {
			l := int(tableBin[pos])
			pos++
			// Substring of embedded string stays in .rodata with zero heap copy.
			syls[i] = tableBin[pos : pos+l]
			pos += l
		}
		extAOff = pos
		pos += extACount * 2
		bmpOff = pos
		pos += bmpCount * 2
		extrasLen = int(binary.LittleEndian.Uint32([]byte(tableBin[pos : pos+4])))
		pos += 4
		extrasOff = pos
	})
}

func u16At(off int) uint16 {
	return uint16(tableBin[off]) | uint16(tableBin[off+1])<<8
}

func u32At(off int) uint32 {
	return uint32(tableBin[off]) |
		uint32(tableBin[off+1])<<8 |
		uint32(tableBin[off+2])<<16 |
		uint32(tableBin[off+3])<<24
}

// Syllable returns the primary toneless pinyin syllable for r, or "" if r is not in the table.
func Syllable(r rune) string {
	if r < 0x3000 {
		return ""
	}
	ensureInit()
	var idx uint16
	switch {
	case r >= bmpStart && r < bmpStart+bmpCount:
		idx = u16At(bmpOff + int(r-bmpStart)*2)
	case r >= extAStart && r < extAStart+extACount:
		idx = u16At(extAOff + int(r-extAStart)*2)
	default:
		u := uint32(r)
		lo, hi := 0, extrasLen
		for lo < hi {
			mid := int(uint(lo+hi) >> 1)
			v := u32At(extrasOff + mid*6)
			if v < u {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		if lo < extrasLen && u32At(extrasOff+lo*6) == u {
			idx = u16At(extrasOff + lo*6 + 4)
		}
	}
	if int(idx) >= len(syls) {
		return ""
	}
	return syls[idx]
}

// FirstLetter returns the first ASCII letter of r's primary pinyin syllable, or 0 if absent.
func FirstLetter(r rune) byte {
	s := Syllable(r)
	if len(s) == 0 {
		return 0
	}
	return s[0]
}

// String converts all Han/pinyin-mapped runes in s to their concatenated toneless pinyin.
func String(s string) string {
	var buf []byte
	for _, r := range s {
		if p := Syllable(r); p != "" {
			buf = append(buf, p...)
		}
	}
	return string(buf)
}
