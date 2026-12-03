package rtfscan

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

var charsetEncodings = map[int]encoding.Encoding{
	0:   charmap.Windows1252,
	128: japanese.ShiftJIS,
	129: korean.EUCKR,
	134: simplifiedchinese.GBK,
	136: traditionalchinese.Big5,
	161: charmap.Windows1253,
	162: charmap.Windows1254,
	163: charmap.Windows1258,
	177: charmap.Windows1255,
	178: charmap.Windows1256,
	186: charmap.Windows1257,
	204: charmap.Windows1251,
	238: charmap.Windows1250,
}

var ansiCodepages = map[int]encoding.Encoding{
	932:  japanese.ShiftJIS,
	936:  simplifiedchinese.GBK,
	949:  korean.EUCKR,
	950:  traditionalchinese.Big5,
	1250: charmap.Windows1250,
	1251: charmap.Windows1251,
	1252: charmap.Windows1252,
	1253: charmap.Windows1253,
	1254: charmap.Windows1254,
	1255: charmap.Windows1255,
	1256: charmap.Windows1256,
	1257: charmap.Windows1257,
	1258: charmap.Windows1258,
}

var (
	deffRe      = regexp.MustCompile(`\\deff(\d+)`)
	fontEntryRe = regexp.MustCompile(`\\f(\d+)[^}]*?\\fcharset(\d+)`)
	ucSpaceRe   = regexp.MustCompile(`\\(uc|u)(-?[0-9]+) `)
	rtfUCRe     = regexp.MustCompile(`\\uc(-?[0-9]+)`)
)

func decodeBytes(enc encoding.Encoding, raw []byte) string {
	if enc == nil {
		return string(raw)
	}
	out, err := enc.NewDecoder().Bytes(raw)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func isEscaped(s string, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

func isHexByte(c byte) bool {
	return isDigitByte(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}

func readNumber(s string, i int) (int, int) {
	j := i
	neg := false
	if j < len(s) && s[j] == '-' {
		neg = true
		j++
	}
	start := j
	for j < len(s) && isDigitByte(s[j]) {
		j++
	}
	if j == start {
		return 0, 0
	}
	n, err := strconv.Atoi(s[start:j])
	if err != nil {
		return 0, 0
	}
	if neg {
		n = -n
	}
	return n, j - i
}

func extractFonts(rtf string) map[int]encoding.Encoding {
	out := map[int]encoding.Encoding{}
	for _, start := range fontTableStarts(rtf) {
		depth := 0
		end := -1
		for i := start; i < len(rtf); i++ {
			switch {
			case rtf[i] == '{' && !isEscaped(rtf, i):
				depth++
			case rtf[i] == '}' && !isEscaped(rtf, i):
				depth--
				if depth == 0 {
					end = i
				}
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			continue
		}
		for _, m := range fontEntryRe.FindAllStringSubmatch(rtf[start:end+1], -1) {
			id, err := strconv.Atoi(m[1])
			if err != nil {
				continue
			}
			charset, err := strconv.Atoi(m[2])
			if err != nil {
				continue
			}
			if enc, ok := charsetEncodings[charset]; ok {
				out[id] = enc
			}
		}
	}
	return out
}

func fontTableStarts(rtf string) []int {
	var out []int
	for i := 0; i < len(rtf); i++ {
		if rtf[i] != '{' || isEscaped(rtf, i) {
			continue
		}
		j := i + 1
		for j < len(rtf) && rtf[j] == ' ' {
			j++
		}
		if strings.HasPrefix(rtf[j:], `\fonttbl`) {
			out = append(out, i)
		}
	}
	return out
}

func stripControlDelimiterSpaces(s string) string {
	matches := ucSpaceRe.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		if isEscaped(s, m[0]) || m[0] < last {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteByte('\\')
		b.WriteString(s[m[2]:m[3]])
		b.WriteString(s[m[4]:m[5]])
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func Decode(rtf string) string {
	if rtf == "" {
		return ""
	}
	fonts := extractFonts(rtf)
	dec := encoding.Encoding(charmap.Windows1252)
	if m := deffRe.FindStringSubmatch(rtf); m != nil {
		if id, err := strconv.Atoi(m[1]); err == nil {
			if enc, ok := fonts[id]; ok {
				dec = enc
			}
		}
	}
	s := stripControlDelimiterSpaces(rtf)

	var b strings.Builder
	ucs := []int{1}
	decs := []encoding.Encoding{dec}

	for i := 0; i < len(s); {
		if s[i] == '\\' && !isEscaped(s, i) && i+1 < len(s) {
			n := s[i+1]
			if n == 'u' && i+2 < len(s) && s[i+2] == 'c' {
				if v, size := readNumber(s, i+3); size > 0 {
					ucs[len(ucs)-1] = v
					i += 3 + size
					continue
				}
			}
			if n == 'u' {
				if v, size := readNumber(s, i+2); size > 0 {
					code := v
					if code < 0 {
						code += 65536
					}
					b.WriteRune(rune(code))
					i += 2 + size
					j := i
					if len(ucs) > 0 {
						for k := 0; k < ucs[len(ucs)-1] && j < len(s); k++ {
							if s[j] == '\\' && j+1 < len(s) {
								j += 2
							} else {
								j++
							}
						}
					}
					i = j
					continue
				}
			}
			if n == 'a' && strings.HasPrefix(s[i:], `\ansicpg`) {
				if v, size := readNumber(s, i+8); size > 0 {
					decs[len(decs)-1] = ansiCodepages[v]
					b.WriteString(`\ansicpg`)
					b.WriteString(strconv.Itoa(v))
					i += 8 + size
					continue
				}
			}
			if n == 'f' {
				if v, size := readNumber(s, i+2); size > 0 {
					if enc, ok := fonts[v]; ok {
						decs[len(decs)-1] = enc
					}
				}
			}
			if n == '\'' {
				j := i
				var raw []byte
				for j+3 < len(s) && s[j] == '\\' && s[j+1] == '\'' && isHexByte(s[j+2]) && isHexByte(s[j+3]) {
					raw = append(raw, byte(hexVal(s[j+2])<<4|hexVal(s[j+3])))
					j += 4
				}
				if len(raw) > 0 {
					b.WriteString(decodeBytes(decs[len(decs)-1], raw))
					i = j
					continue
				}
			}
			if n == '\\' {
				b.WriteByte('\\')
				i += 2
				continue
			}
			b.WriteByte(s[i])
			i++
			continue
		}
		switch s[i] {
		case '{':
			ucs = append(ucs, ucs[len(ucs)-1])
			decs = append(decs, decs[len(decs)-1])
		case '}':
			if len(ucs) > 1 {
				ucs = ucs[:len(ucs)-1]
			}
			if len(decs) > 1 {
				decs = decs[:len(decs)-1]
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func Encode(text string) string {
	if text == "" {
		return ""
	}
	var filtered strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && !isEscaped(text, i) {
			if m := rtfUCRe.FindStringIndex(text[i:]); m != nil && m[0] == 0 {
				i += m[1] - 1
				continue
			}
		}
		filtered.WriteByte(text[i])
	}
	text = filtered.String()
	text = strings.Replace(text, `\rtf1`, `\rtf1\uc0`, 1)

	var b strings.Builder
	for _, unit := range utf16.Encode([]rune(text)) {
		if unit > 127 {
			b.WriteString(`\u`)
			b.WriteString(strconv.Itoa(int(unit)))
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(byte(unit))
	}
	return b.String()
}
