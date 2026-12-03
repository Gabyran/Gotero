package native

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	doiPattern    = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s\.,]`)
	isbnDashStrip = regexp.MustCompile(`[\x2D\xAD\x{2010}-\x{2015}\x{2043}\x{2212}]+`)
	spaceStrip    = regexp.MustCompile(`[ \x{A0}]+`)
	arxivPattern  = regexp.MustCompile(`([-A-Za-z.]+/[0-9]{7}|[0-9]{4}\.[0-9]{4,5})(v[0-9]+)?`)
	adsBibcode    = regexp.MustCompile(`\b([0-9]{4}\D\S{13}[A-Z.:])\b`)
)

func ExtractIdentifiers(text string) []map[string]string {
	var identifiers []map[string]string
	found := map[string]bool{}

	add := func(key, value string) {
		if value == "" || found[value] {
			return
		}
		found[value] = true
		identifiers = append(identifiers, map[string]string{key: value})
	}

	for _, token := range strings.FieldsFunc(text, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\u00A0'
	}) {
		add("DOI", cleanDOI(token))
	}
	if len(identifiers) > 0 {
		return identifiers
	}

	dashed := isbnDashStrip.ReplaceAllString(strings.ToUpper(text), "")
	for _, isbn := range findISBNs(dashed) {
		add("ISBN", isbn)
	}
	if len(identifiers) == 0 {
		for _, isbn := range findISBNs(spaceStrip.ReplaceAllString(dashed, "")) {
			add("ISBN", isbn)
		}
	}
	if len(identifiers) > 0 {
		return identifiers
	}

	for _, index := range arxivPattern.FindAllStringSubmatchIndex(text, -1) {
		start, idEnd, end := index[2], index[3], index[3]
		if index[4] >= 0 {
			end = index[5]
		}
		if start > 0 && isDigitByte(text[start-1]) {
			continue
		}
		if end < len(text) && isDigitByte(text[end]) {
			continue
		}
		id := text[start:idEnd]
		if strings.Contains(id, "/") {
			if start > 0 && isLetterByte(text[start-1]) {
				continue
			}
		}
		add("arXiv", id)
	}
	if len(identifiers) > 0 {
		return identifiers
	}

	for _, match := range adsBibcode.FindAllStringSubmatch(text, -1) {
		add("adsBibcode", match[1])
	}
	if len(identifiers) > 0 {
		return identifiers
	}

	for _, pmid := range findPMIDs(text) {
		add("PMID", pmid)
	}
	return identifiers
}

func cleanDOI(x string) string {
	if x == "" {
		return ""
	}
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.PathUnescape(x); err == nil {
			x = decoded
		}
	}
	if open := strings.Index(x, "%3C"); open != -1 && open < strings.Index(x, "%3E") {
		x = strings.ReplaceAll(x, "%3C", "<")
		x = strings.ReplaceAll(x, "%3E", ">")
	}
	loc := doiPattern.FindStringIndex(x)
	if loc == nil {
		return ""
	}
	result := x[loc[0]:loc[1]]
	var opening byte
	switch result[len(result)-1] {
	case ']':
		opening = '['
	case ')':
		opening = '('
	case '}':
		opening = '{'
	}
	if opening != 0 {
		before := x[:loc[0]]
		closing := result[len(result)-1]
		if strings.LastIndexByte(before, opening) > strings.LastIndexByte(before, closing) {
			result = result[:len(result)-1]
		}
	}
	return result
}

func findISBNs(s string) []string {
	var out []string
	for i := 0; i+10 <= len(s); {
		if i > 0 && isDigitByte(s[i-1]) {
			i++
			continue
		}
		if i+13 <= len(s) && isISBN13Prefix(s[i:]) && (i+13 == len(s) || !isDigitByte(s[i+13])) {
			candidate := s[i : i+13]
			if validISBN13(candidate) {
				out = append(out, candidate)
				i += 13
				continue
			}
		}
		if i+10 <= len(s) && isISBN10Shape(s[i:i+10]) && (i+10 == len(s) || !isDigitByte(s[i+10])) {
			candidate := s[i : i+10]
			if validISBN10(candidate) {
				out = append(out, candidate)
				i += 10
				continue
			}
		}
		i++
	}
	return out
}

func isISBN13Prefix(s string) bool {
	if len(s) < 3 || s[:3] != "978" && s[:3] != "979" {
		return false
	}
	for i := 3; i < 13; i++ {
		if !isDigitByte(s[i]) {
			return false
		}
	}
	return true
}

func isISBN10Shape(s string) bool {
	for i := 0; i < 9; i++ {
		if !isDigitByte(s[i]) {
			return false
		}
	}
	return isDigitByte(s[9]) || s[9] == 'X'
}

func validISBN13(s string) bool {
	sum := 0
	for i := 0; i < 13; i++ {
		d := int(s[i] - '0')
		if i%2 == 1 {
			sum += d * 3
		} else {
			sum += d
		}
	}
	return sum%10 == 0
}

func validISBN10(s string) bool {
	sum := 0
	for i := 0; i < 9; i++ {
		sum += int(s[i]-'0') * (10 - i)
	}
	if s[9] == 'X' {
		sum += 10
	} else {
		sum += int(s[9] - '0')
	}
	return sum%11 == 0
}

func findPMIDs(s string) []string {
	var out []string
	for i := 0; i < len(s); i++ {
		if !isDigitByte(s[i]) {
			continue
		}
		if i > 0 && !pmidLead(s[i-1]) {
			continue
		}
		j := i
		for j < len(s) && isDigitByte(s[j]) {
			j++
		}
		if j-i <= 9 && (j == len(s) || pmidTrail(s[j])) {
			out = append(out, s[i:j])
		}
		i = j - 1
	}
	return out
}

func pmidLead(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', ',', ':':
		return true
	}
	return false
}

func pmidTrail(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', ',':
		return true
	}
	return false
}

func isDigitByte(c byte) bool {
	return c >= '0' && c <= '9'
}

func isLetterByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
