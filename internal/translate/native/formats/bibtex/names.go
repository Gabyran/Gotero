package bibtex

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	commaDelimRe    = regexp.MustCompile(`[` + spaceClass + `]*,[` + spaceClass + `]*`)
	andDelimRe      = regexp.MustCompile(`(?i)[` + spaceClass + `]+and[` + spaceClass + `]+`)
	spaceDelimRe    = regexp.MustCompile(` +`)
	keywordDelimRe  = regexp.MustCompile(`[` + spaceClass + `]*[,;][` + spaceClass + `]*`)
	allCapsRe       = regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	initialRe       = regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)
	nameLeadTrimRe  = regexp.MustCompile(`^[\s\x{00A0}.,/\[\]:]+`)
	nameTailTrimRe  = regexp.MustCompile(`[\s\x{00A0}.,/\[\]:]+$`)
	nameSpaceRunRe  = regexp.MustCompile(`[\s\x{00A0}]+`)
	dotSpaceRe      = regexp.MustCompile(`\.([^ ])`)
	firstNameLeadRe = regexp.MustCompile(`^[\s.]+`)
	firstNameTailRe = regexp.MustCompile(`[\s,]+$`)
	nameDashRe      = regexp.MustCompile(`[` + spaceClass + `]*([-\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])[` + spaceClass + `]*`)
	dashSpaceRe     = regexp.MustCompile(` -`)
)

func replaceFirst(re *regexp.Regexp, s, repl string) string {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[:loc[0]] + re.ReplaceAllString(s[loc[0]:loc[1]], repl) + s[loc[1]:]
}

func splitUnprotected(str string, delim *regexp.Regexp) []string {
	runes := []rune(str)
	next := func(from int) (int, int, bool) {
		if from > len(runes) {
			return 0, 0, false
		}
		text := string(runes[from:])
		loc := delim.FindStringIndex(text)
		if loc == nil {
			return 0, 0, false
		}
		return from + utf8.RuneCountInString(text[:loc[0]]), from + utf8.RuneCountInString(text[:loc[1]]), true
	}
	ns, ne, ok := next(0)
	if !ok {
		return []string{str}
	}
	cursor := ne
	var parts []string
	open := 0
	nextPartStart := 0
	for i := 0; i < len(runes); i++ {
		if i > ns {
			ns, ne, ok = next(cursor)
			if !ok {
				parts = append(parts, string(runes[nextPartStart:]))
				return parts
			}
			cursor = ne
		}
		if runes[i] == '\\' {
			i++
			continue
		}
		if runes[i] == '{' {
			open++
			continue
		}
		if runes[i] == '}' {
			open--
			if open < 0 {
				open = 0
			}
			continue
		}
		if open > 0 {
			continue
		}
		if i == ns {
			parts = append(parts, string(runes[nextPartStart:i]))
			i = ne - 1
			nextPartStart = ne
			ns, ne, ok = next(cursor)
			if !ok {
				parts = append(parts, string(runes[nextPartStart:]))
				return parts
			}
			cursor = ne
		}
	}
	last := jsTrim(string(runes[nextPartStart:]))
	if last != "" {
		parts = append(parts, last)
	}
	return parts
}

func splitOnNameChars(s string) []string {
	var parts []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			parts = append(parts, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		if r == '.' || isSpaceRune(r) {
			flush()
			continue
		}
		if r == '-' {
			flush()
			cur.WriteRune(r)
			continue
		}
		cur.WriteRune(r)
	}
	flush()
	return parts
}

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = nameLeadTrimRe.ReplaceAllString(author, "")
	author = nameTailTrimRe.ReplaceAllString(author, "")
	author = replaceFirst(nameSpaceRunRe, author, " ")

	var firstName, lastName string
	if useComma {
		author = replaceFirst(dotSpaceRe, author, ". $1")
		splitNames := regexp.MustCompile(`[,\x{060C}] ?`).Split(author, -1)
		lastName = splitNames[0]
		if len(splitNames) > 1 {
			firstName = splitNames[1]
		}
	} else {
		spaceIndex := len(author)
		for {
			idx := -1
			if spaceIndex > 0 {
				if spaceIndex > len(author) {
					spaceIndex = len(author)
				}
				idx = strings.LastIndex(author[:spaceIndex], " ")
			}
			spaceIndex = idx
			if spaceIndex >= 0 {
				lastName = author[spaceIndex+1:]
				firstName = author[:spaceIndex]
			} else {
				lastName = author
				firstName = ""
			}
			if isLetterFirst(lastName) || spaceIndex <= 0 {
				break
			}
		}
	}

	if firstName != "" && allCapsRe.MatchString(firstName) && utf8.RuneCountInString(firstName) < 4 &&
		(utf8.RuneCountInString(firstName) == 1 || strings.ToUpper(lastName) != lastName) {
		var b strings.Builder
		for _, r := range firstName {
			b.WriteString(" ")
			b.WriteRune(r)
			b.WriteString(".")
		}
		firstName = strings.TrimPrefix(b.String(), " ")
	}

	if firstName != "" {
		firstName = firstNameLeadRe.ReplaceAllString(firstName, "")
		firstName = firstNameTailRe.ReplaceAllString(firstName, "")
		firstName = replaceFirst(nameDashRe, firstName, "-")
		names := splitOnNameChars(firstName)
		var b strings.Builder
		for _, name := range names {
			b.WriteString(name)
			if initialRe.MatchString(name) {
				b.WriteString(".")
			}
			b.WriteString(" ")
		}
		firstName = jsTrim(dashSpaceRe.ReplaceAllString(b.String(), "-"))
	}
	return map[string]any{"firstName": firstName, "lastName": lastName, "creatorType": creatorType}
}

func isLetterFirst(s string) bool {
	if s == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsLetter(r)
}

var diacriticsRe = regexp.MustCompile(`^[a-zA-Z0-9_-]*$`)

func removeDiacritics(str string) string {
	if diacriticsRe.MatchString(str) {
		return str
	}
	var b strings.Builder
	dm := diacriticsMap()
	for _, r := range str {
		if base, ok := dm[r]; ok {
			b.WriteString(base)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func tidyAccents(s string) string {
	return removeDiacritics(strings.ToLower(s))
}
