package rdf

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	trimJunkRe    = regexp.MustCompile(`^[\s\x{00A0}.,/\[\]:]+|[\s\x{00A0}.,/\[\]:]+$`)
	spaceRunRe    = regexp.MustCompile(`[\s\x{00A0}]+`)
	dotNoSpaceRe  = regexp.MustCompile(`\.([^ ])`)
	isbnStripRe   = regexp.MustCompile(`[\x{2D}\x{AD}\x{2010}-\x{2015}\x{2043}\x{2212}]+`)
	isbnRe        = regexp.MustCompile(`(?:97[89]\s*(?:\d\s*){9}\d|(?:\d\s*){9}[\dX])`)
	issnStripRe   = regexp.MustCompile(`[\x{2D}\x{AD}\x{2010}-\x{2015}\x{2043}\x{2212}]+`)
	issnRe        = regexp.MustCompile(`(?:\d\s*){7}[\dX]`)
	doiRe         = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)
	initialRe     = regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)
	allCapsRe     = regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	dashSpaceRe   = regexp.MustCompile(`\s*([\x{002D}\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])\s*`)
	firstTrimRe   = regexp.MustCompile(`^[\s.]+`)
	lastTrimRe    = regexp.MustCompile(`[\s,]+$`)
	spaceBeforeRe = regexp.MustCompile(` -`)
)

type author struct {
	firstName   string
	lastName    string
	creatorType string
	fieldMode   int
}

func cleanAuthor(raw, creatorType string, useComma bool) author {
	name := trimJunkRe.ReplaceAllString(raw, "")
	name = spaceRunRe.ReplaceAllString(name, " ")

	a := author{creatorType: creatorType}
	if useComma {
		name = dotNoSpaceRe.ReplaceAllString(name, ". $1")
		parts := regexp.MustCompile(`[,،] ?`).Split(name, -1)
		if len(parts) > 1 {
			a.lastName = parts[0]
			a.firstName = parts[1]
		} else {
			a.lastName = name
		}
	} else {
		spaceIndex := len(name)
		last := name
		first := ""
		for {
			idx := -1
			if spaceIndex > 0 {
				idx = strings.LastIndex(name[:spaceIndex], " ")
			}
			spaceIndex = idx
			if spaceIndex < 0 {
				last = name
				first = ""
				break
			}
			last = name[spaceIndex+1:]
			first = name[:spaceIndex]
			if spaceIndex <= 0 || startsWithLetter(last) {
				break
			}
		}
		a.lastName = last
		a.firstName = first
	}

	if a.firstName != "" && allCapsRe.MatchString(a.firstName) && len(a.firstName) < 4 &&
		(len(a.firstName) == 1 || strings.ToUpper(a.lastName) != a.lastName) {
		var b strings.Builder
		for i := 0; i < len(a.firstName); i++ {
			b.WriteString(" " + string(a.firstName[i]) + ".")
		}
		a.firstName = strings.TrimPrefix(b.String(), " ")
	}

	if a.firstName != "" {
		first := firstTrimRe.ReplaceAllString(a.firstName, "")
		first = lastTrimRe.ReplaceAllString(first, "")
		first = dashSpaceRe.ReplaceAllString(first, "-")
		names := splitFirstName(first)
		var b strings.Builder
		for _, part := range names {
			b.WriteString(part)
			if initialRe.MatchString(part) {
				b.WriteString(".")
			}
			b.WriteString(" ")
		}
		a.firstName = strings.TrimSpace(spaceBeforeRe.ReplaceAllString(b.String(), "-"))
	}
	return a
}

func splitFirstName(s string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		out = append(out, cur.String())
		cur.Reset()
	}
	for i := 0; i < len(s); {
		c := s[i]
		if isSpaceOrDot(c) {
			flush()
			for i < len(s) && isSpaceOrDot(s[i]) {
				i++
			}
			continue
		}
		if c == '-' {
			flush()
			cur.WriteByte(c)
			i++
			continue
		}
		cur.WriteByte(c)
		i++
	}
	flush()
	return out
}

func isSpaceOrDot(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v', '.':
		return true
	}
	return false
}

func startsWithLetter(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		return unicode.IsLetter(r)
	}
	return false
}

func cleanISBN(input string) string {
	str := strings.ToUpper(input)
	str = isbnStripRe.ReplaceAllString(str, "")
	for _, match := range isbnRe.FindAllString(str, -1) {
		isbn := spaceRunRe.ReplaceAllString(match, "")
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
			if sum%11 == 0 {
				return isbn
			}
		} else {
			sum := 0
			for i := 0; i < 12; i += 2 {
				sum += int(isbn[i] - '0')
			}
			for i := 1; i < 12; i += 2 {
				sum += int(isbn[i]-'0') * 3
			}
			sum += int(isbn[12] - '0')
			if sum%10 == 0 {
				return isbn
			}
		}
	}
	return ""
}

func cleanISSN(input string) string {
	str := strings.ToUpper(input)
	str = issnStripRe.ReplaceAllString(str, "")
	locs := issnRe.FindAllStringIndex(str, -1)
	for _, loc := range locs {
		issn := spaceRunRe.ReplaceAllString(str[loc[0]:loc[1]], "")
		sum := 0
		for i := 0; i < 7; i++ {
			sum += int(issn[i]-'0') * (8 - i)
		}
		if issn[7] == 'X' {
			sum += 10
		} else {
			sum += int(issn[7] - '0')
		}
		if sum%11 == 0 {
			return issn[:4] + "-" + issn[4:]
		}
	}
	return ""
}

func cleanDOI(input string) string {
	x := input
	m := doiRe.FindString(x)
	if m == "" {
		return ""
	}
	return m
}
