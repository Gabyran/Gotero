package datacite

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	authorTrimLeadRe = regexp.MustCompile(`^[\s\x{A0}.,/[\]:]+`)
	authorTrimTailRe = regexp.MustCompile(`[\s\x{A0}.,/[\]:]+$`)
	authorSpaceRe    = regexp.MustCompile(`[\s\x{A0}]+`)
	authorPeriodRe   = regexp.MustCompile(`\.([^ ])`)
	allCapsRe        = regexp.MustCompile(`^[A-Z\x{400}-\x{42f}]+$`)
	initialRe        = regexp.MustCompile(`^-?[A-Z\x{400}-\x{42f}]$`)
	dashRe           = regexp.MustCompile(`\s*([-\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])\s*`)
	nameLeadRe       = regexp.MustCompile(`^[\s.]+`)
	nameTailRe       = regexp.MustCompile(`[\s,]+$`)
	nameSplitRe      = regexp.MustCompile(`[,،] ?`)
)

func cleanAuthor(author, creatorType string, useComma bool) map[string]any {
	author = authorTrimLeadRe.ReplaceAllString(author, "")
	author = authorTrimTailRe.ReplaceAllString(author, "")
	author = replaceFirst(authorSpaceRe, author, " ")

	lastName := ""
	firstName := ""
	if useComma {
		author = replaceFirst(authorPeriodRe, author, ". $1")
		parts := splitNames(author)
		if len(parts) > 1 {
			lastName = parts[0]
			firstName = parts[1]
		} else {
			lastName = author
		}
	} else {
		index := len(author)
		for {
			index = strings.LastIndex(author[:index], " ")
			if index < 0 {
				lastName = author
				firstName = ""
				break
			}
			lastName = author[index+1:]
			firstName = author[:index]
			if index == 0 || (lastName != "" && isLetter(rune(lastName[0]))) {
				break
			}
		}
	}

	if firstName != "" && allCapsRe.MatchString(firstName) && len(firstName) < 4 &&
		(len(firstName) == 1 || strings.ToUpper(lastName) != lastName) {
		var builder strings.Builder
		for _, r := range firstName {
			builder.WriteString(" ")
			builder.WriteRune(r)
			builder.WriteString(".")
		}
		firstName = strings.TrimPrefix(builder.String(), " ")
	}

	if firstName != "" {
		trimmed := nameLeadRe.ReplaceAllString(firstName, "")
		trimmed = nameTailRe.ReplaceAllString(trimmed, "")
		trimmed = replaceFirst(dashRe, trimmed, "-")
		var builder strings.Builder
		for _, token := range splitNameTokens(trimmed) {
			builder.WriteString(token)
			if initialRe.MatchString(token) {
				builder.WriteString(".")
			}
			builder.WriteString(" ")
		}
		firstName = strings.ReplaceAll(builder.String(), " -", "-")
		firstName = strings.TrimSpace(firstName)
	}

	return map[string]any{
		"firstName":   firstName,
		"lastName":    lastName,
		"creatorType": creatorType,
	}
}

func replaceFirst(re *regexp.Regexp, value, replacement string) string {
	index := re.FindStringSubmatchIndex(value)
	if index == nil {
		return value
	}
	expanded := re.ExpandString(nil, replacement, value, index)
	out := value[:index[0]] + string(expanded) + value[index[1]:]
	return out
}

func splitNames(value string) []string {
	return nameSplitRe.Split(value, -1)
}

func splitNameTokens(value string) []string {
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, r := range value {
		switch {
		case r == '.' || unicode.IsSpace(r):
			flush()
		case r == '-':
			flush()
			current.WriteRune(r)
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func isLetter(r rune) bool {
	return unicode.IsLetter(r)
}
