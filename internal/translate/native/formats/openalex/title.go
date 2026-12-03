package openalex

import (
	"regexp"
	"strings"
)

var (
	titleTrimRe      = regexp.MustCompile(`\s+`)
	titleColonRe     = regexp.MustCompile(` : `)
	htmlTagRe        = regexp.MustCompile(`<[^>]+>`)
	titleDelimiterRe = regexp.MustCompile(`([ /\x{2D}\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}])`)
	leadingPunctRe   = regexp.MustCompile(`^['"¡¿“‘„«\s]+`)
	colonPunctRe     = regexp.MustCompile(`[:?!]`)
	nonLetterRe      = regexp.MustCompile(`[^a-zA-Z]+`)
)

var skipWords = map[string]bool{
	"but": true, "or": true, "yet": true, "so": true, "for": true, "and": true,
	"nor": true, "a": true, "an": true, "the": true, "at": true, "by": true,
	"from": true, "in": true, "into": true, "of": true, "on": true, "to": true,
	"with": true, "up": true, "down": true, "as": true,
}

func capitalizeTitle(title string) string {
	title = strings.TrimSpace(titleTrimRe.ReplaceAllString(title, " "))
	title = titleColonRe.ReplaceAllString(title, ": ")
	if title == "" {
		return ""
	}

	type tagPosition struct {
		match  string
		offset int
	}
	var tags []tagPosition
	var cleaned strings.Builder
	cursor := 0
	for _, location := range htmlTagRe.FindAllStringIndex(title, -1) {
		cleaned.WriteString(title[cursor:location[0]])
		tags = append(tags, tagPosition{title[location[0]:location[1]], cleaned.Len()})
		cursor = location[1]
	}
	cleaned.WriteString(title[cursor:])
	text := cleaned.String()

	words := splitKeepingDelimiters(text)
	isUpperCase := strings.ToUpper(text) == text

	var out strings.Builder
	lastWordIndex := len(words) - 1
	previousWordIndex := -1
	for i, word := range words {
		if word != "" && (len(word) != 1 || !titleDelimiterRe.MatchString(word)) {
			lower := strings.ToLower(word)
			if isUpperCase || word == lower {
				skipWord := skipWords[nonLetterRe.ReplaceAllString(lower, "")]
				afterColon := previousWordIndex != -1 && colonPunctRe.MatchString(lastRune(words[previousWordIndex]))
				if skipWord && i != 0 && i != lastWordIndex && !afterColon {
					words[i] = lower
				} else {
					runes := []rune(word)
					cut := 1
					if punct := leadingPunctRe.FindString(word); punct != "" {
						cut = len([]rune(punct)) + 1
					}
					if cut > len(runes) {
						cut = len(runes)
					}
					words[i] = strings.ToUpper(string(runes[:cut])) + strings.ToLower(string(runes[cut:]))
				}
			}
			previousWordIndex = i
		}
		out.WriteString(words[i])
	}

	result := out.String()
	for _, tag := range tags {
		if tag.offset > len(result) {
			result += tag.match
			continue
		}
		result = result[:tag.offset] + tag.match + result[tag.offset:]
	}
	return result
}

func splitKeepingDelimiters(value string) []string {
	var out []string
	cursor := 0
	for _, location := range titleDelimiterRe.FindAllStringIndex(value, -1) {
		out = append(out, value[cursor:location[0]])
		out = append(out, value[location[0]:location[1]])
		cursor = location[1]
	}
	out = append(out, value[cursor:])
	return out
}

func lastRune(value string) string {
	if value == "" {
		return ""
	}
	runes := []rune(value)
	return string(runes[len(runes)-1])
}
