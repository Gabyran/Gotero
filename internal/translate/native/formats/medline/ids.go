package medline

import (
	"strings"
)

var issnDashRe = strings.NewReplacer("-", "", "\u00ad", "", "\u2010", "", "\u2011", "", "\u2012", "", "\u2013", "", "\u2014", "", "\u2015", "", "\u2043", "", "\u2212", "")

func isWordChar(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func isDigitByte(b byte) bool { return b >= '0' && b <= '9' }

func isSpaceByte(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

func wordBoundaryBefore(s string, i int) bool {
	if i == 0 {
		return true
	}
	return isWordChar(s[i-1]) != isWordChar(s[i])
}

func matchDigitWithSpaces(s string, i int) (int, bool) {
	if i >= len(s) || !isDigitByte(s[i]) {
		return i, false
	}
	i++
	for i < len(s) && isSpaceByte(s[i]) {
		i++
	}
	return i, true
}

func cleanISSN(input string) string {
	s := issnDashRe.Replace(strings.ToUpper(input))
	for i := 0; i < len(s); i++ {
		if !wordBoundaryBefore(s, i) {
			continue
		}
		j := i
		ok := true
		for k := 0; k < 7; k++ {
			var good bool
			j, good = matchDigitWithSpaces(s, j)
			if !good {
				ok = false
				break
			}
		}
		if !ok || j >= len(s) {
			continue
		}
		c := s[j]
		if !isDigitByte(c) && c != 'X' {
			continue
		}
		j++
		if j < len(s) && isWordChar(s[j]) {
			continue
		}
		candidate := strings.ReplaceAll(s[i:j], " ", "")
		sum := 0
		for k := 0; k < 7; k++ {
			sum += int(candidate[k]-'0') * (8 - k)
		}
		if candidate[7] == 'X' {
			sum += 10
		} else {
			sum += int(candidate[7] - '0')
		}
		if sum%11 == 0 {
			return candidate[:4] + "-" + candidate[4:]
		}
	}
	return ""
}

func cleanISBN(input string) string {
	s := issnDashRe.Replace(strings.ToUpper(input))
	for i := 0; i < len(s); i++ {
		if !wordBoundaryBefore(s, i) {
			continue
		}
		if candidate, ok := matchISBN13(s, i); ok {
			if isbnValid(candidate) {
				return candidate
			}
			continue
		}
		if candidate, ok := matchISBN10(s, i); ok {
			if isbnValid(candidate) {
				return candidate
			}
		}
	}
	return ""
}

func matchISBN13(s string, i int) (string, bool) {
	if i+2 >= len(s) || s[i] != '9' || s[i+1] != '7' || (s[i+2] != '8' && s[i+2] != '9') {
		return "", false
	}
	j := i + 3
	for j < len(s) && isSpaceByte(s[j]) {
		j++
	}
	ok := true
	for k := 0; k < 9; k++ {
		var good bool
		j, good = matchDigitWithSpaces(s, j)
		if !good {
			ok = false
			break
		}
	}
	if !ok || j >= len(s) || !isDigitByte(s[j]) {
		return "", false
	}
	j++
	if j < len(s) && isWordChar(s[j]) {
		return "", false
	}
	return dropSpaceString(s[i:j]), true
}

func dropSpace(r rune) rune {
	if r == ' ' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' {
		return -1
	}
	return r
}

func matchISBN10(s string, i int) (string, bool) {
	j := i
	ok := true
	for k := 0; k < 9; k++ {
		var good bool
		j, good = matchDigitWithSpaces(s, j)
		if !good {
			ok = false
			break
		}
	}
	if !ok || j >= len(s) {
		return "", false
	}
	c := s[j]
	if !isDigitByte(c) && c != 'X' {
		return "", false
	}
	j++
	if j < len(s) && isWordChar(s[j]) {
		return "", false
	}
	return dropSpaceString(s[i:j]), true
}

func dropSpaceString(s string) string {
	return strings.Map(dropSpace, s)
}

func isbnValid(isbn string) bool {
	if len(isbn) == 10 {
		sum := 0
		for i := 0; i < 9; i++ {
			sum += int(isbn[i]-'0') * (10 - i)
		}
		if isbn[9] == 'X' {
			sum += 10
		} else {
			sum += int(isbn[9] - '0')
		}
		return sum%11 == 0
	}
	if len(isbn) != 13 {
		return false
	}
	sum := 0
	for i := 0; i < 12; i += 2 {
		sum += int(isbn[i] - '0')
	}
	for i := 1; i < 12; i += 2 {
		sum += int(isbn[i]-'0') * 3
	}
	sum += int(isbn[12] - '0')
	return sum%10 == 0
}
