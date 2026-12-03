package bibtex

import (
	"regexp"
	"unicode/utf8"
)

const spaceClass = `\t\n\v\f\r \x{00A0}\x{1680}\x{2000}-\x{200A}\x{2028}\x{2029}\x{202F}\x{205F}\x{3000}\x{FEFF}`

var (
	jsSpaceRunRe      = regexp.MustCompile(`[` + spaceClass + `]+`)
	jsSpaceTrimLeadRe = regexp.MustCompile(`^[` + spaceClass + `]+`)
	jsSpaceTrimTailRe = regexp.MustCompile(`[` + spaceClass + `]+$`)
)

func jsTrim(s string) string {
	s = jsSpaceTrimLeadRe.ReplaceAllString(s, "")
	return jsSpaceTrimTailRe.ReplaceAllString(s, "")
}

func trimInternal(s string) string {
	return jsTrim(jsSpaceRunRe.ReplaceAllString(s, " "))
}

func isSpaceRune(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func lpad(s, pad string, length int) string {
	for utf8.RuneCountInString(s) < length {
		s = pad + s
	}
	return s
}
