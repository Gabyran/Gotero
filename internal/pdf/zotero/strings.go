package zotero

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"gotero/internal/pdf/cos"
)

var pdfDocTable = [256]rune{
	0x18: 0x2d8, 0x2c7, 0x2c6, 0x2d9, 0x2dd, 0x2db, 0x2da, 0x2dc,
	0x80: 0x2022, 0x2020, 0x2021, 0x2026, 0x2014, 0x2013, 0x192, 0x2044, 0x2039, 0x203a, 0x2212, 0x2030,
	0x201e, 0x201c, 0x201d, 0x2018, 0x2019, 0x201a, 0x2122, 0xfb01, 0xfb02, 0x141, 0x152, 0x160, 0x178,
	0x17d, 0x131, 0x142, 0x153, 0x161, 0x17e, 0, 0x20ac,
}

func latin1(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return sb.String()
}

func decodeUTF16(b []byte, be bool) (string, bool) {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if be {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
		}
	}
	for i := 0; i < len(u); i++ {
		switch {
		case u[i] >= 0xd800 && u[i] < 0xdc00:
			if i+1 >= len(u) || u[i+1] < 0xdc00 || u[i+1] >= 0xe000 {
				return "", false
			}
			i++
		case u[i] >= 0xdc00 && u[i] < 0xe000:
			return "", false
		}
	}
	return string(utf16.Decode(u)), true
}

func stripEscapes(s string) string {
	if !strings.Contains(s, "\x1b") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.IndexByte(s, 0x1b)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		s = s[i+1:]
		j := strings.IndexByte(s, 0x1b)
		if j < 0 {
			return b.String()
		}
		s = s[j+1:]
	}
}

func pdfString(b []byte, keepEscape bool) string {
	if len(b) > 0 && b[0] >= 0xef {
		var s string
		ok := false
		switch {
		case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
			s, ok = decodeUTF16(b[2:len(b)&^1], true)
		case len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe:
			s, ok = decodeUTF16(b[2:len(b)&^1], false)
		case len(b) >= 3 && b[0] == 0xef && b[1] == 0xbb && b[2] == 0xbf:
			s, ok = string(b[3:]), utf8.Valid(b[3:])
		}
		if ok {
			if keepEscape {
				return s
			}
			return stripEscapes(s)
		}
	}
	var sb strings.Builder
	for i := 0; i < len(b); i++ {
		c := b[i]
		if !keepEscape && c == 0x1b {
			for i++; i < len(b) && b[i] != 0x1b; i++ {
			}
			continue
		}
		if r := pdfDocTable[c]; r != 0 {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

func rawString(o cos.Object) ([]byte, bool) {
	switch v := o.(type) {
	case cos.String:
		return []byte(v), true
	}
	return nil, false
}

func textString(d *cos.Doc, o cos.Object) string {
	b, _ := rawString(d.Resolve(o))
	return pdfString(b, false)
}

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

func round3(x float64) float64 { return jsRound(x*1000) / 1000 }

func jsNumber(x float64) string {
	if x == 0 {
		return "0"
	}
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.IsInf(x, 0) {
		if x > 0 {
			return "Infinity"
		}
		return "-Infinity"
	}
	a := math.Abs(x)
	if a >= 1e21 || a < 1e-6 {
		s := strconv.FormatFloat(x, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		if exp[0] == '+' {
			return mant + "e+" + strings.TrimLeft(exp[1:], "0")
		}
		return mant + "e-" + strings.TrimLeft(exp[1:], "0")
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

func u8clamp(x float64) uint8 {
	if math.IsNaN(x) || x <= 0 {
		return 0
	}
	if x >= 255 {
		return 255
	}
	f := math.Floor(x)
	switch {
	case f+0.5 < x:
		return uint8(f + 1)
	case x < f+0.5:
		return uint8(f)
	}
	if int(f)%2 == 0 {
		return uint8(f)
	}
	return uint8(f + 1)
}

func num(d *cos.Doc, o cos.Object) (float64, bool) {
	switch v := d.Resolve(o).(type) {
	case cos.Int:
		return float64(v), true
	case cos.Real:
		return float64(v), !math.IsNaN(float64(v))
	}
	return 0, false
}

func numArray(d *cos.Doc, o cos.Object) ([]float64, bool) {
	a, ok := d.Resolve(o).(cos.Array)
	if !ok {
		return nil, false
	}
	out := make([]float64, len(a))
	for i, v := range a {
		f, ok := num(d, v)
		if !ok {
			return nil, false
		}
		out[i] = f
	}
	return out, true
}
