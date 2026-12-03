package text

import "unicode/utf8"

const (
	bL    = 'L'
	bR    = 'R'
	bAL   = 'A'
	bAN   = 'N'
	bEN   = 'E'
	bES   = 's'
	bET   = 't'
	bCS   = 'c'
	bNSM  = 'M'
	bON   = 'O'
	bWS   = 'W'
	bNone = '_'
)

const baseTypes = "" +
	"bbbbbbbbbSBSWBbbbbbbbbbbbbbbBBBSWOOtttOOOOOscsccEEEEEEEEEEcOOOOO" +
	"OLLLLLLLLLLLLLLLLLLLLLLLLLLOOOOOOLLLLLLLLLLLLLLLLLLLLLLLLLLOOOOb" +
	"bbbbbBbbbbbbbbbbbbbbbbbbbbbbbbbbcOttttOOOOLOObOOttEEOLOOOELOOOOO" +
	"LLLLLLLLLLLLLLLLLLLLLLLOLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLLOLLLLLLLL"

const arabicTypes = "" +
	"NNNNNNOOAttAcAOOMMMMMMMMMMMAA_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" +
	"AAAAAAAAAAAMMMMMMMMMMMMMMMMMMMMMNNNNNNNNNNtNNAAAMAAAAAAAAAAAAAAA" +
	"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" +
	"AAAAAAAAAAAAAAAAAAAAAAMMMMMMMNOMMMMMMAAMMOMMMMAAEEEEEEEEEEAAAAAA"

func firstCodeUnit(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r >= 0x10000 {
		return 0xd800 + (int(r)-0x10000)>>10, true
	}
	return int(r), true
}

func bidiType(s string) byte {
	cu, ok := firstCodeUnit(s)
	switch {
	case !ok:
		return bL
	case cu <= 0xff:
		return baseTypes[cu]
	case cu >= 0x590 && cu <= 0x5f4:
		return bR
	case cu >= 0x600 && cu <= 0x6ff:
		return arabicTypes[cu&0xff]
	case cu >= 0x700 && cu <= 0x8ac:
		return bAL
	}
	return bL
}

func isRTL(s string) bool {
	t := bidiType(s)
	return t == bR || t == bAL || t == bAN
}

type bidiState struct {
	types  []byte
	levels []int
}

func (b *bidiState) reorder(chars []Char) {
	n := len(chars)
	if n == 0 {
		return
	}
	if cap(b.types) < n {
		b.types = make([]byte, n)
		b.levels = make([]int, n)
	}
	types := b.types[:n]
	levels := b.levels[:n]
	numBidi := 0
	for i := range chars {
		t := bidiType(chars[i].C)
		if t == bR || t == bAL || t == bAN {
			numBidi++
		}
		types[i] = t
	}
	if numBidi == 0 {
		return
	}
	startLevel := 1
	if float64(numBidi)/float64(n) < 0.3 && n > 4 {
		startLevel = 0
	}
	for i := range levels {
		levels[i] = startLevel
	}
	e := byte(bL)
	if startLevel&1 != 0 {
		e = bR
	}
	sor, eor := e, e

	last := sor
	for i := range types {
		if types[i] == bNSM {
			types[i] = last
		} else {
			last = types[i]
		}
	}

	last = sor
	for i, t := range types {
		if t == bEN {
			if last == bAL {
				types[i] = bAN
			} else {
				types[i] = bEN
			}
		} else if t == bR || t == bL || t == bAL {
			last = t
		}
	}

	for i, t := range types {
		if t == bAL {
			types[i] = bR
		}
	}

	for i := 1; i < n-1; i++ {
		if types[i] == bES && types[i-1] == bEN && types[i+1] == bEN {
			types[i] = bEN
		}
		if types[i] == bCS && (types[i-1] == bEN || types[i-1] == bAN) && types[i+1] == types[i-1] {
			types[i] = types[i-1]
		}
	}

	for i := 0; i < n; i++ {
		if types[i] != bEN {
			continue
		}
		for j := i - 1; j >= 0 && types[j] == bET; j-- {
			types[j] = bEN
		}
		for j := i + 1; j < n && types[j] == bET; j++ {
			types[j] = bEN
		}
	}

	for i, t := range types {
		if t == bWS || t == bES || t == bET || t == bCS {
			types[i] = bON
		}
	}

	last = sor
	for i, t := range types {
		if t == bEN {
			if last == bL {
				types[i] = bL
			} else {
				types[i] = bEN
			}
		} else if t == bR || t == bL {
			last = t
		}
	}

	for i := 0; i < n; i++ {
		if types[i] != bON {
			continue
		}
		end := i + 1
		for end < n && types[end] == bON {
			end++
		}
		before := sor
		if i > 0 {
			before = types[i-1]
		}
		after := eor
		if end+1 < n {
			after = types[end+1]
		}
		if before != bL {
			before = bR
		}
		if after != bL {
			after = bR
		}
		if before == after {
			for j := i; j < end; j++ {
				types[j] = before
			}
		}
		i = end - 1
	}

	for i := range types {
		if types[i] == bON {
			types[i] = e
		}
	}

	for i, t := range types {
		if levels[i]&1 == 0 {
			if t == bR {
				levels[i]++
			} else if t == bAN || t == bEN {
				levels[i] += 2
			}
		} else if t == bL || t == bAN || t == bEN {
			levels[i]++
		}
	}

	highest, lowestOdd := -1, 99
	for _, l := range levels {
		if highest < l {
			highest = l
		}
		if lowestOdd > l && l&1 != 0 {
			lowestOdd = l
		}
	}
	for level := highest; level >= lowestOdd; level-- {
		start := -1
		for i, l := range levels {
			if l < level {
				if start >= 0 {
					reverseChars(chars[start:i])
					start = -1
				}
			} else if start < 0 {
				start = i
			}
		}
		if start >= 0 {
			reverseChars(chars[start:])
		}
	}
}

func reverseChars(c []Char) {
	for i, j := 0, len(c)-1; i < j; i, j = i+1, j-1 {
		c[i], c[j] = c[j], c[i]
	}
}
