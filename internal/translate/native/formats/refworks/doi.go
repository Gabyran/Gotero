package refworks

import (
	"net/url"
	"regexp"
	"strings"
)

var doiRe = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)

func cleanDOI(x string) string {
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.PathUnescape(x); err == nil {
			x = decoded
		}
	}
	opening := strings.Index(x, "%3C")
	if opening != -1 && opening < strings.Index(x, "%3E") {
		x = strings.ReplaceAll(x, "%3C", "<")
		x = strings.ReplaceAll(x, "%3E", ">")
	}
	loc := doiRe.FindStringIndex(x)
	if loc == nil {
		return ""
	}
	result := x[loc[0]:loc[1]]
	if n := len(result); n > 0 {
		trailing := result[n-1]
		if trailing == ']' || trailing == ')' || trailing == '}' {
			openingBracket := byte('[')
			switch trailing {
			case ')':
				openingBracket = '('
			case '}':
				openingBracket = '{'
			}
			before := x[:loc[0]]
			if strings.LastIndexByte(before, openingBracket) > strings.LastIndexByte(before, trailing) {
				result = result[:n-1]
			}
		}
	}
	return result
}
