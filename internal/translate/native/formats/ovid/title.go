package ovid

import (
	"regexp"
	"strings"
)

var (
	delimiterRe = regexp.MustCompile(`[ /\x{2D}\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}]`)
	punctRe     = regexp.MustCompile(`^['"¡¿“‘„«\s]+`)
	skipCleanRe = regexp.MustCompile(`[^a-zA-Z]+`)
)

var skipWords = map[string]bool{
	"but": true, "or": true, "yet": true, "so": true, "for": true, "and": true,
	"nor": true, "a": true, "an": true, "the": true, "at": true, "by": true,
	"from": true, "in": true, "into": true, "of": true, "on": true, "to": true,
	"with": true, "up": true, "down": true, "as": true,
}

func capitalizeTitle(s string, force bool) string {
	s = trimInternal(s)
	s = strings.ReplaceAll(s, " : ", ": ")
	if !force {
		return s
	}
	if s == "" {
		return ""
	}
	words := splitWithDelimiters(s)
	isUpperCase := strings.ToUpper(s) == s
	previousWordIndex := -1
	for i := range words {
		w := words[i]
		if len(w) == 0 || (len([]rune(w)) == 1 && delimiterRe.MatchString(w)) {
			continue
		}
		lower := strings.ToLower(w)
		if isUpperCase || w == lower {
			cleaned := skipCleanRe.ReplaceAllString(lower, "")
			afterColon := previousWordIndex == -1
			if !afterColon {
				prev := []rune(words[previousWordIndex])
				if len(prev) > 0 {
					last := string(prev[len(prev)-1])
					afterColon = strings.ContainsAny(last, ":?!")
				}
			}
			if skipWords[cleaned] && i != 0 && i != len(words)-1 && !afterColon {
				words[i] = lower
			} else {
				runes := []rune(w)
				punct := punctRe.FindString(w)
				p := 1
				if punct != "" {
					p = len([]rune(punct)) + 1
				}
				if p > len(runes) {
					p = len(runes)
				}
				words[i] = strings.ToUpper(string(runes[:p])) + strings.ToLower(string(runes[p:]))
			}
		}
		previousWordIndex = i
	}
	return strings.Join(words, "")
}

func splitWithDelimiters(s string) []string {
	var out []string
	var current strings.Builder
	for _, r := range s {
		if isDelimiterRune(r) {
			out = append(out, current.String())
			out = append(out, string(r))
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	out = append(out, current.String())
	return out
}

func isDelimiterRune(r rune) bool {
	if r == ' ' || r == '/' || r == 0x2D || r == 0xAD || r == 0x2212 || r == 0x2E3A || r == 0x2E3B {
		return true
	}
	return r >= 0x2010 && r <= 0x2015
}

func trimInternal(s string) string {
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if r == 0xA0 || r == '\r' || r == '\n' || isJSSpace(r) {
			if !prevSpace {
				b.WriteString(" ")
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return trimJS(b.String())
}
