package mods

import (
	"regexp"
	"strings"
)

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = trimPunctPrefix(author)
	author = trimPunctSuffix(author)
	author = regexp.MustCompile(`[\s\x{00a0}]+`).ReplaceAllString(author, " ")

	var firstName, lastName string
	if useComma {
		author = regexp.MustCompile(`\.([^ ])`).ReplaceAllString(author, ". $1")
		parts := regexp.MustCompile(`[,،] ?`).Split(author, -1)
		if len(parts) > 1 {
			lastName = parts[0]
			firstName = parts[1]
		} else {
			lastName = author
		}
	} else {
		spaceIndex := len(author)
		for {
			idx := strings.LastIndex(author[:spaceIndex], " ")
			spaceIndex = idx
			if spaceIndex < 0 {
				lastName = author
				firstName = ""
				break
			}
			lastName = author[spaceIndex+1:]
			firstName = author[:spaceIndex]
			if lastRuneOK(lastName) || spaceIndex <= 0 {
				break
			}
		}
	}

	allCaps := regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	initial := regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)

	if firstName != "" && allCaps.MatchString(firstName) && len([]rune(firstName)) < 4 &&
		(len([]rune(firstName)) == 1 || strings.ToUpper(lastName) != lastName) {
		var sb strings.Builder
		for _, r := range firstName {
			sb.WriteString(" ")
			sb.WriteRune(r)
			sb.WriteString(".")
		}
		firstName = sb.String()[1:]
	}

	if firstName != "" {
		s := regexp.MustCompile(`^[\s.]+`).ReplaceAllString(firstName, "")
		s = regexp.MustCompile(`[\s,]+$`).ReplaceAllString(s, "")
		s = regexp.MustCompile(`\s*([\x{002D}\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])\s*`).ReplaceAllString(s, "-")
		names := splitNames(s)
		var sb strings.Builder
		for _, name := range names {
			sb.WriteString(name)
			if initial.MatchString(name) {
				sb.WriteString(".")
			}
			sb.WriteString(" ")
		}
		firstName = strings.TrimSpace(strings.ReplaceAll(sb.String(), " -", "-"))
	}

	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": creatorType}
}

func trimPunctPrefix(s string) string {
	return strings.TrimLeft(s, " \u00a0.,/[]:")
}

func trimPunctSuffix(s string) string {
	return strings.TrimRight(s, " \u00a0.,/[]:")
}

func lastRuneOK(s string) bool {
	for _, r := range s {
		return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
	}
	return false
}

func splitNames(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == ' ' || r == '.' || r == '\t' || r == '\n' || r == '\r':
			flush()
		case r == '-':
			flush()
			cur.WriteRune(r)
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}
