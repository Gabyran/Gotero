package jrank

import (
	"regexp"
	"strings"

	"gotero/internal/store"
)

const (
	prefixName = "name:"
	prefixISSN = "issn:"
)

var (
	reSubtitle  = regexp.MustCompile(`\s*[:：]\s+.*$`)
	reParenTail = regexp.MustCompile(`\s*[（(][^（()）]*[)）]\s*$`)
	reSpaces    = regexp.MustCompile(`\s+`)
	rePunct     = regexp.MustCompile(`[.,;'’"“”«»!?¿¡]+`)
)

func dropSubtitle(s string) string {
	for {
		t := reParenTail.ReplaceAllString(s, "")
		if t == s || strings.TrimSpace(t) == "" {
			break
		}
		s = t
	}
	if t := reSubtitle.ReplaceAllString(s, ""); strings.TrimSpace(t) != "" {
		s = t
	}
	return s
}

func Normalize(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return ""
	}
	name = dropSubtitle(name)
	name = rePunct.ReplaceAllString(name, " ")
	name = strings.ReplaceAll(name, "&", " and ")
	name = reSpaces.ReplaceAllString(name, " ")
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return store.Fold(name)
}

func ISSNKey(issn string) string {
	var digits []rune
	for _, r := range issn {
		if r >= '0' && r <= '9' {
			digits = append(digits, r)
		} else if r == 'x' || r == 'X' {
			digits = append(digits, 'X')
		}
	}
	if len(digits) != 8 {
		return ""
	}
	return string(digits[:4]) + "-" + string(digits[4:])
}

func Key(name, issn string) string {
	if k := ISSNKey(issn); k != "" {
		return prefixISSN + k
	}
	if n := Normalize(name); n != "" {
		return prefixName + n
	}
	return ""
}

func legacyKey(k string) string {
	if strings.HasPrefix(k, prefixName) || strings.HasPrefix(k, prefixISSN) {
		return k
	}
	return prefixName + k
}
