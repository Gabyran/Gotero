package encoding

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func ByName(name string) (*[256]string, bool) {
	switch name {
	case "StandardEncoding":
		return &Standard, true
	case "MacRomanEncoding":
		return &MacRoman, true
	case "WinAnsiEncoding":
		return &WinAnsi, true
	case "MacExpertEncoding":
		return &MacExpert, true
	case "SymbolSetEncoding", "Symbol":
		return &Symbol, true
	case "ZapfDingbatsEncoding", "ZapfDingbats":
		return &ZapfDingbats, true
	case "PDFDocEncoding":
		return &PDFDoc, true
	}
	return nil, false
}

func lookupAGL(name string) (string, bool) {
	if i := sort.SearchStrings(aglNames[:], name); i < len(aglNames) && aglNames[i] == name {
		return string(rune(aglCodes[i])), true
	}
	if i := sort.SearchStrings(aglMultiNames[:], name); i < len(aglMultiNames) && aglMultiNames[i] == name {
		return aglMultiValues[i], true
	}
	return "", false
}

func ToUnicode(name string) string {
	if name == "" || name == ".notdef" {
		return ""
	}
	if s, ok := lookupAGL(name); ok {
		return s
	}
	base := name
	if i := strings.IndexByte(base, '.'); i > 0 {
		base = base[:i]
		if s, ok := lookupAGL(base); ok {
			return s
		}
	}
	if strings.IndexByte(base, '_') >= 0 {
		var b strings.Builder
		for _, part := range strings.Split(base, "_") {
			b.WriteString(component(part))
		}
		return b.String()
	}
	return component(base)
}

func component(s string) string {
	if v, ok := lookupAGL(s); ok {
		return v
	}
	if strings.HasPrefix(s, "uni") && len(s) >= 7 && (len(s)-3)%4 == 0 {
		var rs []rune
		for i := 3; i < len(s); i += 4 {
			v, err := strconv.ParseUint(s[i:i+4], 16, 16)
			if err != nil || !upperHex(s[i:i+4]) {
				return ""
			}
			rs = append(rs, rune(v))
		}
		return fixSurrogates(rs)
	}
	if strings.HasPrefix(s, "u") && len(s) >= 5 && len(s) <= 7 && upperHex(s[1:]) {
		v, err := strconv.ParseUint(s[1:], 16, 32)
		if err == nil && v <= utf8.MaxRune && (v < 0xd800 || v > 0xdfff) {
			return string(rune(v))
		}
	}
	return ""
}

func upperHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'F' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func fixSurrogates(rs []rune) string {
	out := rs[:0]
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r >= 0xd800 && r < 0xdc00 && i+1 < len(rs) && rs[i+1] >= 0xdc00 && rs[i+1] < 0xe000 {
			out = append(out, (r-0xd800)<<10+(rs[i+1]-0xdc00)+0x10000)
			i++
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func NameForRune(r rune) string {
	if r >= 0 && r <= 0xffff {
		c := uint16(r)
		i := sort.Search(len(revCodes), func(i int) bool { return revCodes[i] >= c })
		if i < len(revCodes) && revCodes[i] == c {
			return aglNames[revNames[i]]
		}
		return "uni" + strings.ToUpper(strconv.FormatUint(uint64(r)|0x10000, 16)[1:])
	}
	return "u" + strings.ToUpper(strconv.FormatUint(uint64(r), 16))
}

func IsKnown(name string) bool {
	_, ok := lookupAGL(name)
	return ok
}
