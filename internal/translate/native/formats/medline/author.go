package medline

import (
	"strings"
	"unicode"
)

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func trimJS(s string) string {
	return strings.TrimFunc(s, isJSSpace)
}

func isDash(r rune) bool {
	switch r {
	case 0x002D, 0x00AD, 0x2212, 0x2E3A, 0x2E3B:
		return true
	}
	return r >= 0x2010 && r <= 0x2015
}

func isCapsRune(r rune) bool {
	if r >= 'A' && r <= 'Z' {
		return true
	}
	return r >= 0x0400 && r <= 0x042F
}

func isAllCaps(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isCapsRune(r) {
			return false
		}
	}
	return true
}

func isInitial(s string) bool {
	runes := []rune(s)
	if len(runes) == 1 {
		return isCapsRune(runes[0])
	}
	if len(runes) == 2 && runes[0] == '-' {
		return isCapsRune(runes[1])
	}
	return false
}

func isSpaceOrDot(r rune) bool {
	return r == '.' || isJSSpace(r)
}

func runeIndex(runes []rune, want rune) int {
	for i, r := range runes {
		if r == want {
			return i
		}
	}
	return -1
}

func collapseFirstSpace(s string) string {
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if !isJSSpace(runes[i]) {
			continue
		}
		j := i
		for j < len(runes) && isJSSpace(runes[j]) {
			j++
		}
		out := runes[:i]
		out = append(out, ' ')
		out = append(out, runes[j:]...)
		return string(out)
	}
	return s
}

func replaceFirstDashRun(s string) string {
	runes := []rune(s)
	for i, r := range runes {
		if !isDash(r) {
			continue
		}
		start := i
		for start > 0 && isJSSpace(runes[start-1]) {
			start--
		}
		end := i + 1
		for end < len(runes) && isJSSpace(runes[end]) {
			end++
		}
		out := append([]rune{}, runes[:start]...)
		out = append(out, '-')
		out = append(out, runes[end:]...)
		return string(out)
	}
	return s
}

func replaceFirstPeriodSpace(s string) string {
	runes := []rune(s)
	for i := 0; i < len(runes)-1; i++ {
		if runes[i] != '.' || runes[i+1] == ' ' {
			continue
		}
		out := append([]rune{}, runes[:i+1]...)
		out = append(out, ' ')
		out = append(out, runes[i+1:]...)
		return string(out)
	}
	return s
}

func splitInitials(s string) []string {
	runes := []rune(s)
	var parts []string
	p := 0
	q := 0
	for q < len(runes) {
		idx := -1
		end := 0
		for k := q; k < len(runes); k++ {
			if runes[k] == '-' {
				idx = k
				end = k
				break
			}
			if isSpaceOrDot(runes[k]) {
				idx = k
				j := k
				for j < len(runes) && isSpaceOrDot(runes[j]) {
					j++
				}
				end = j
				break
			}
		}
		if idx == -1 {
			break
		}
		if end == p {
			q = end + 1
			continue
		}
		parts = append(parts, string(runes[p:idx]))
		p = end
		q = p
	}
	parts = append(parts, string(runes[p:]))
	return parts
}

func splitCommaSpace(s string) []string {
	runes := []rune(s)
	var parts []string
	p := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != ',' && r != 0x060C {
			continue
		}
		end := i + 1
		if end < len(runes) && runes[end] == ' ' {
			end++
		}
		if end == p {
			continue
		}
		parts = append(parts, string(runes[p:i]))
		p = end
		i = end - 1
	}
	parts = append(parts, string(runes[p:]))
	return parts
}

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = strings.TrimFunc(author, func(r rune) bool {
		return isJSSpace(r) || r == '.' || r == ',' || r == '/' || r == '[' || r == ']' || r == ':'
	})
	author = collapseFirstSpace(author)

	lastName := ""
	firstName := ""
	if useComma {
		author = replaceFirstPeriodSpace(author)
		fields := splitCommaSpace(author)
		if len(fields) > 1 {
			lastName = fields[0]
			firstName = fields[1]
		} else {
			lastName = author
		}
	} else {
		runes := []rune(author)
		spaceIndex := len(runes)
		for {
			limit := spaceIndex - 1
			if limit > len(runes)-1 {
				limit = len(runes) - 1
			}
			idx := -1
			if limit >= 0 {
				for i := limit; i >= 0; i-- {
					if runes[i] == ' ' {
						idx = i
						break
					}
				}
			}
			spaceIndex = idx
			if spaceIndex < 0 {
				lastName = string(runes)
				firstName = ""
			} else {
				lastName = string(runes[spaceIndex+1:])
				firstName = string(runes[:spaceIndex])
			}
			if unicode.IsLetter(firstRune(lastName)) || spaceIndex <= 0 {
				break
			}
		}
	}

	if firstName != "" && isAllCaps(firstName) && len([]rune(firstName)) < 4 &&
		(len([]rune(firstName)) == 1 || strings.ToUpper(lastName) != lastName) {
		var b strings.Builder
		for _, r := range firstName {
			b.WriteString(" ")
			b.WriteRune(r)
			b.WriteString(".")
		}
		firstName = b.String()[1:]
	}

	if firstName != "" {
		firstName = strings.TrimLeftFunc(firstName, func(r rune) bool { return isJSSpace(r) || r == '.' })
		firstName = strings.TrimRightFunc(firstName, func(r rune) bool { return isJSSpace(r) || r == ',' })
		firstName = replaceFirstDashRun(firstName)
		names := splitInitials(firstName)
		var b strings.Builder
		for _, name := range names {
			b.WriteString(name)
			if isInitial(name) {
				b.WriteString(".")
			}
			b.WriteString(" ")
		}
		firstName = strings.ReplaceAll(b.String(), " -", "-")
		firstName = trimJS(firstName)
	}

	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": creatorType}
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}
