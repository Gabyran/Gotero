package dspace

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	authorLeadRe  = regexp.MustCompile(`^[\s\x{00A0}.,/:\[\]]+`)
	authorTrailRe = regexp.MustCompile(`[\s\x{00A0}.,/:\[\]]+$`)
	authorSpaceRe = regexp.MustCompile(`[\s\x{00A0}]+`)
	initialDotRe  = regexp.MustCompile(`\.([^ ])`)
	allCapsRe     = regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	initialRe     = regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)
	nameLeadRe    = regexp.MustCompile(`^[\s.]+`)
	nameTrailRe   = regexp.MustCompile(`[\s,]+$`)
	dashSpaceRe   = regexp.MustCompile(`\s*[-\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}]\s*`)
)

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = authorLeadRe.ReplaceAllString(author, "")
	author = authorTrailRe.ReplaceAllString(author, "")
	author = authorSpaceRe.ReplaceAllString(author, " ")

	lastName := ""
	firstName := ""
	if useComma {
		author = initialDotRe.ReplaceAllString(author, ". $1")
		parts := splitOnComma(author)
		if len(parts) > 1 {
			lastName = parts[0]
			firstName = parts[1]
		} else {
			lastName = author
		}
	} else {
		spaceIndex := len(author)
		for {
			spaceIndex = strings.LastIndex(author[:spaceIndex], " ")
			if spaceIndex < 0 {
				lastName = author
				firstName = ""
				break
			}
			lastName = author[spaceIndex+1:]
			firstName = author[:spaceIndex]
			if firstLetter(lastName) || spaceIndex <= 0 {
				break
			}
		}
	}

	if firstName != "" && allCapsRe.MatchString(firstName) && len(firstName) < 4 &&
		(len(firstName) == 1 || strings.ToUpper(lastName) != lastName) {
		var b strings.Builder
		for _, r := range firstName {
			b.WriteString(" ")
			b.WriteRune(r)
			b.WriteString(".")
		}
		firstName = b.String()[1:]
	}

	if firstName != "" {
		s := nameLeadRe.ReplaceAllString(firstName, "")
		s = nameTrailRe.ReplaceAllString(s, "")
		s = dashSpaceRe.ReplaceAllString(s, "-")
		var b strings.Builder
		for _, token := range splitNameTokens(s) {
			b.WriteString(token)
			if initialRe.MatchString(token) {
				b.WriteString(".")
			}
			b.WriteString(" ")
		}
		firstName = strings.TrimSpace(strings.ReplaceAll(b.String(), " -", "-"))
	}

	return map[string]any{
		"firstName":   firstName,
		"lastName":    lastName,
		"creatorType": creatorType,
	}
}

var spacesRe = regexp.MustCompile(` +`)

var internalSpaceRe = regexp.MustCompile(`[\s\x{00A0}]+`)

func trimInternal(s string) string {
	return strings.TrimSpace(internalSpaceRe.ReplaceAllString(s, " "))
}

func splitOnComma(s string) []string {
	parts := []string{}
	cur := strings.Builder{}
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] == ',' || runes[i] == '\u060C' {
			parts = append(parts, cur.String())
			cur.Reset()
			if i+1 < len(runes) && runes[i+1] == ' ' {
				i++
			}
			continue
		}
		cur.WriteRune(runes[i])
	}
	parts = append(parts, cur.String())
	return parts
}

func firstLetter(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r)
	}
	return false
}

func isDash(r rune) bool {
	switch r {
	case '-', '\u00AD', '\u2212', '\u2E3A', '\u2E3B':
		return true
	}
	return r >= '\u2010' && r <= '\u2015'
}

func splitNameTokens(s string) []string {
	tokens := []string{}
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case unicode.IsSpace(r) || r == '.':
			flush()
		case isDash(r):
			flush()
			cur.WriteRune(r)
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return tokens
}
