package tokenize

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func isWordRune(r rune) bool {
	if r < 128 {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_'
	}
	if unicode.Is(unicode.Han, r) {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func fold(r rune) string {
	r = unicode.ToLower(r)
	switch r {
	case 'á', 'à', 'ä', 'â', 'ã', 'å', 'ā':
		return "a"
	case 'é', 'è', 'ë', 'ê', 'ē':
		return "e"
	case 'í', 'ì', 'ï', 'î', 'ī':
		return "i"
	case 'ó', 'ò', 'ö', 'ô', 'õ', 'ø', 'ō':
		return "o"
	case 'ú', 'ù', 'ü', 'û', 'ū':
		return "u"
	case 'ñ':
		return "n"
	case 'ç':
		return "c"
	}
	return string(unicode.ToLower(r))
}

func hanOnly(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isHan(r) {
			return false
		}
	}
	return true
}

func Tokens(s string) []string {
	s = norm.NFKC.String(s)
	out := make([]string, 0, len(s)/3+4)
	var word []byte
	var han []rune
	flushWord := func() {
		if len(word) > 0 {
			out = append(out, string(word))
			word = word[:0]
		}
	}
	flushHan := func() {
		if len(han) == 1 {
			out = append(out, string(han[0]))
		}
		for i := 0; i+1 < len(han); i++ {
			out = append(out, string(han[i:i+2]))
		}
		han = han[:0]
	}
	for _, r := range s {
		if isHan(r) {
			flushWord()
			han = append(han, r)
			continue
		}
		if isWordRune(r) {
			flushHan()
			if r < 128 {
				word = append(word, byte(unicode.ToLower(r)))
			} else {
				word = append(word, fold(r)...)
			}
			continue
		}
		flushWord()
		flushHan()
	}
	flushWord()
	flushHan()
	return out
}

func Index(s string) string {
	return strings.Join(Tokens(s), " ")
}

func Query(s string) (expr string, like string) {
	s = strings.TrimSpace(s)
	toks := Tokens(s)
	if len(toks) == 0 {
		return "", ""
	}
	parts := make([]string, 0, len(toks))
	single := false
	for i, t := range toks {
		if len([]rune(t)) == 1 {
			if hanOnly(t) {
				single = true
				continue
			}
		}
		q := `"` + t + `"`
		if i == len(toks)-1 && !hanOnly(t) {
			q += `*`
		}
		parts = append(parts, q)
	}
	if single || len(parts) == 0 {
		return "", "%" + s + "%"
	}
	return strings.Join(parts, " "), ""
}
