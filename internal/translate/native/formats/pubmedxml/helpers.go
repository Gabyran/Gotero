package pubmedxml

import (
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"gotero/internal/cite"
)

var (
	cleanLeadingRe  = regexp.MustCompile(`^[\s.,/:;]+`)
	cleanTrailingRe = regexp.MustCompile(`[\s.,/:;]+$`)
	spacesRe        = regexp.MustCompile(` +`)
	internalSpaceRe = regexp.MustCompile(`[\s\x{00A0}]+`)
	numberRe        = regexp.MustCompile(`[0-9]+`)
	isbnRe          = regexp.MustCompile(`[0-9X-]+`)
	gluePunctRe     = regexp.MustCompile(`[?:,.!;]\s*$`)
	authorLeadRe    = regexp.MustCompile(`^[\s\x{00A0}.,/:\[\]]+`)
	authorTrailRe   = regexp.MustCompile(`[\s\x{00A0}.,/:\[\]]+$`)
	authorSpaceRe   = regexp.MustCompile(`[\s\x{00A0}]+`)
	initialDotRe    = regexp.MustCompile(`\.([^ ])`)
	allCapsRe       = regexp.MustCompile(`^[A-Z\x{0400}-\x{042F}]+$`)
	initialRe       = regexp.MustCompile(`^-?[A-Z\x{0400}-\x{042F}]$`)
	nameLeadRe      = regexp.MustCompile(`^[\s.]+`)
	nameTrailRe     = regexp.MustCompile(`[\s,]+$`)
	dashSpaceRe     = regexp.MustCompile(`\s*[-\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}]\s*`)
	nonAlphaRe      = regexp.MustCompile(`[^a-zA-Z]+`)
)

func clean(value string) string {
	value = cleanLeadingRe.ReplaceAllString(value, "")
	value = cleanTrailingRe.ReplaceAllString(value, "")
	value = spacesRe.ReplaceAllString(value, " ")
	if value == "" {
		return value
	}
	first := value[0]
	last := value[len(value)-1]
	if (first == '[' && last == ']') || (first == '(' && last == ')') {
		return value[1 : len(value)-1]
	}
	return value
}

func pullNumber(text string) string {
	return numberRe.FindString(text)
}

func pullISBN(text string) string {
	return isbnRe.FindString(text)
}

func glueTogether(part1, part2, delimiter string) string {
	if part1 == "" && part2 == "" {
		return ""
	}
	if part2 == "" {
		return part1
	}
	if part1 == "" {
		return part2
	}
	if delimiter == "" {
		return part1 + " " + part2
	}
	if gluePunctRe.MatchString(part1) {
		return part1 + " " + part2
	}
	return part1 + delimiter + part2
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

func strToISO(value string) string {
	if value == "" {
		return ""
	}
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return ""
	}
	result := reflect.ValueOf(parser.StrToDate(value))
	year := result.FieldByName("Year").String()
	if year == "" {
		return ""
	}
	out := lpad(year, "0", 4)
	if result.FieldByName("HasMonth").Bool() {
		out += "-" + lpad(strconv.Itoa(int(result.FieldByName("Month").Int())+1), "0", 2)
		if day := result.FieldByName("Day").Int(); day != 0 {
			out += "-" + lpad(strconv.Itoa(int(day)), "0", 2)
		}
	}
	return out
}

func lpad(s, pad string, length int) string {
	for len(s) < length {
		s = pad + s
	}
	return s
}

func firstLetter(s string) bool {
	for _, r := range s {
		return unicode.IsLetter(r)
	}
	return false
}

func trimInternal(s string) string {
	return strings.TrimSpace(internalSpaceRe.ReplaceAllString(s, " "))
}

var skipWords = map[string]bool{
	"but": true, "or": true, "yet": true, "so": true, "for": true, "and": true, "nor": true,
	"a": true, "an": true, "the": true, "at": true, "by": true, "from": true, "in": true,
	"into": true, "of": true, "on": true, "to": true, "with": true, "up": true, "down": true,
	"as": true,
}

var (
	titleDelimiterRe = regexp.MustCompile(`([ /\-\x{00AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])`)
	titleColonRe     = regexp.MustCompile(` : `)
	titlePunctLeadRe = regexp.MustCompile(`^['"¡¿“‘„«\s]+`)
)

func isTitleDelimiter(s string) bool {
	if len([]rune(s)) != 1 {
		return false
	}
	r := []rune(s)[0]
	return r == ' ' || r == '/' || isDash(r)
}

func capitalizeTitle(s string, force bool) string {
	s = trimInternal(s)
	s = titleColonRe.ReplaceAllString(s, ": ")
	if !force && !capitalizeTitlesPref {
		return s
	}
	if s == "" {
		return ""
	}
	parts := titleDelimiterRe.Split(s, -1)
	delims := titleDelimiterRe.FindAllString(s, -1)
	words := make([]string, 0, len(parts)+len(delims))
	for i, part := range parts {
		words = append(words, part)
		if i < len(delims) {
			words = append(words, delims[i])
		}
	}
	isUpper := strings.ToUpper(s) == s
	var b strings.Builder
	lastWordIndex := len(words) - 1
	previousWordIndex := -1
	for i, word := range words {
		if len(word) != 0 && !(len([]rune(word)) == 1 && isTitleDelimiter(word)) {
			lower := strings.ToLower(word)
			if isUpper || word == lower {
				skip := skipWords[nonAlphaRe.ReplaceAllString(lower, "")]
				afterColon := previousWordIndex != -1 && strings.ContainsAny(lastRune(words[previousWordIndex]), ":?!")
				if skip && i != 0 && i != lastWordIndex && !afterColon {
					words[i] = lower
				} else {
					punct := 1
					if m := titlePunctLeadRe.FindString(word); m != "" {
						punct = len([]rune(m)) + 1
					}
					runes := []rune(word)
					if punct > len(runes) {
						punct = len(runes)
					}
					words[i] = strings.ToUpper(string(runes[:punct])) + strings.ToLower(string(runes[punct:]))
				}
			}
			previousWordIndex = i
		}
		b.WriteString(words[i])
	}
	return b.String()
}

func lastRune(s string) string {
	runes := []rune(s)
	if len(runes) == 0 {
		return ""
	}
	return string(runes[len(runes)-1])
}

const capitalizeTitlesPref = false
