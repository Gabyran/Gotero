package itemdata

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type titleTokenKind int

const (
	tokOther titleTokenKind = iota
	tokWord
	tokSubPunct
)

type titleToken struct {
	kind titleTokenKind
	text string
}

var minorWords = map[string]bool{
	"a":    true,
	"an":   true,
	"the":  true,
	"and":  true,
	"but":  true,
	"for":  true,
	"nor":  true,
	"or":   true,
	"so":   true,
	"yet":  true,
	"as":   true,
	"at":   true,
	"by":   true,
	"in":   true,
	"of":   true,
	"off":  true,
	"on":   true,
	"per":  true,
	"to":   true,
	"up":   true,
	"via":  true,
	"vs":   true,
	"with": true,
	"from": true,
	"into": true,
	"over": true,
}

func IsTitleTransformField(field string) bool {
	switch field {
	case "title", "shortTitle", "publicationTitle", "bookTitle", "proceedingsTitle":
		return true
	}
	return false
}

func ToTitleCase(s string) string {
	return transformTitle(s, true)
}

func ToSentenceCase(s string) string {
	return transformTitle(s, false)
}

func transformTitle(s string, titleCase bool) string {
	if s == "" {
		return ""
	}
	tokens := tokenizeTitle(s)
	firstWordIdx, lastWordIdx := -1, -1
	for i, tok := range tokens {
		if tok.kind == tokWord {
			if firstWordIdx < 0 {
				firstWordIdx = i
			}
			lastWordIdx = i
		}
	}
	if firstWordIdx < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	nextSubStart := false
	for i, tok := range tokens {
		switch tok.kind {
		case tokSubPunct:
			nextSubStart = true
			b.WriteString(tok.text)
		case tokOther:
			b.WriteString(tok.text)
		case tokWord:
			isFirst := i == firstWordIdx
			isLast := i == lastWordIdx
			isSubStart := nextSubStart
			nextSubStart = false
			b.WriteString(transformTitleWord(tok.text, titleCase, isFirst, isLast, isSubStart))
		}
	}
	return b.String()
}

func transformTitleWord(word string, titleCase, isFirst, isLast, isSubStart bool) string {
	stem, suffix := splitContraction(word)
	if isPreservedProperOrAcronym(stem) || stem == "I" {
		return stem + suffix
	}
	if titleCase {
		if !isFirst && !isLast && !isSubStart && suffix == "" && minorWords[strings.ToLower(stem)] {
			return strings.ToLower(stem)
		}
		return capitalizeTitleStem(stem) + suffix
	}
	if isFirst || isSubStart {
		return capitalizeTitleStem(stem) + suffix
	}
	return strings.ToLower(stem) + suffix
}

func isCJKScript(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func isTransformWordRune(r rune) bool {
	if unicode.IsDigit(r) {
		return true
	}
	return unicode.IsLetter(r) && !isCJKScript(r)
}

func tokenizeTitle(s string) []titleToken {
	var tokens []titleToken
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		if isTransformWordRune(r) {
			j := i + w
			for j < len(s) {
				nr, nw := utf8.DecodeRuneInString(s[j:])
				if isTransformWordRune(nr) {
					j += nw
					continue
				}
				if (nr == '\'' || nr == '’' || nr == '.') && j+nw < len(s) {
					nnr, _ := utf8.DecodeRuneInString(s[j+nw:])
					if isTransformWordRune(nnr) {
						j += nw
						continue
					}
				}
				break
			}
			tokens = append(tokens, titleToken{kind: tokWord, text: s[i:j]})
			i = j
			continue
		}
		switch r {
		case ':', '：', '?', '？', '!', '！', '—':
			tokens = append(tokens, titleToken{kind: tokSubPunct, text: s[i : i+w]})
			i += w
		case '-':
			j := i + w
			for j < len(s) && s[j] == '-' {
				j++
			}
			if j-i >= 2 {
				tokens = append(tokens, titleToken{kind: tokSubPunct, text: s[i:j]})
			} else {
				tokens = append(tokens, titleToken{kind: tokOther, text: s[i:j]})
			}
			i = j
		default:
			tokens = append(tokens, titleToken{kind: tokOther, text: s[i : i+w]})
			i += w
		}
	}
	return tokens
}

func splitContraction(word string) (string, string) {
	idx := strings.LastIndexAny(word, "'’")
	if idx <= 0 {
		return word, ""
	}
	_, qw := utf8.DecodeRuneInString(word[idx:])
	tail := strings.ToLower(word[idx+qw:])
	switch tail {
	case "s", "t", "d", "m", "re", "ve", "ll":
		return word[:idx], strings.ToLower(word[idx:])
	}
	return word, ""
}

func isPreservedProperOrAcronym(stem string) bool {
	var letterCount, upperCount, lowerCount int
	var hasDigit, internalUpper bool
	runeIdx := 0
	for _, r := range stem {
		if unicode.IsDigit(r) {
			hasDigit = true
		} else if unicode.IsLetter(r) {
			letterCount++
			if unicode.IsUpper(r) {
				upperCount++
				if runeIdx > 0 {
					internalUpper = true
				}
			} else if unicode.IsLower(r) {
				lowerCount++
			}
		}
		runeIdx++
	}
	if letterCount == 0 {
		return true
	}
	if internalUpper && lowerCount > 0 {
		return true
	}
	if upperCount > 0 && lowerCount == 0 && (letterCount >= 2 || hasDigit) {
		return true
	}
	return false
}

func capitalizeTitleStem(stem string) string {
	r, w := utf8.DecodeRuneInString(stem)
	if r == utf8.RuneError && w == 0 {
		return ""
	}
	if unicode.IsLetter(r) {
		return string(unicode.ToUpper(r)) + strings.ToLower(stem[w:])
	}
	return strings.ToLower(stem)
}
