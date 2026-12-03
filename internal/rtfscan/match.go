package rtfscan

import (
	"regexp"
	"strings"
)

var (
	etAlSuffixRe   = regexp.MustCompile(`(?i)[,]? et al\.?$`)
	creatorSplitRe = regexp.MustCompile(`(?:,| *(?:and|&)) +`)
	initialNameRe  = regexp.MustCompile(`^(?:\p{L}\.? ?)+$`)
	nonInitialRe   = regexp.MustCompile(`[^\p{L}]`)
)

type Creator struct {
	First string
	Last  string
}

func SplitCreatorNames(creators string) ([]string, bool) {
	text := strings.TrimSpace(creators)
	etAl := false
	if loc := etAlSuffixRe.FindStringIndex(text); loc != nil && loc[0] > 0 {
		etAl = true
		text = strings.TrimSpace(text[:loc[0]])
	}
	if text == "" {
		return nil, etAl
	}
	parts := creatorSplitRe.Split(text, -1)
	names := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			names = append(names, part)
		}
	}
	return names, etAl
}

func LastName(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndexByte(name, ' '); i >= 0 {
		return strings.TrimSpace(name[i+1:])
	}
	return name
}

func MatchesCreator(name string, c Creator) bool {
	last := strings.ToLower(c.Last)
	if last == "" {
		return false
	}
	low := strings.ToLower(name)
	if !strings.HasSuffix(low, last) {
		return false
	}
	if len(name) <= len(c.Last) {
		return true
	}
	first := strings.TrimSpace(name[:len(name)-len(c.Last)])
	if first == "" {
		return true
	}
	if initialNameRe.MatchString(first) {
		initials := nonInitialRe.ReplaceAllString(first, "")
		var b strings.Builder
		for _, word := range strings.Fields(c.First) {
			b.WriteString(strings.ToUpper(string([]rune(word)[0])))
		}
		return strings.EqualFold(initials, b.String())
	}
	firstWord := strings.ToLower(strings.SplitN(first, " ", 2)[0])
	itemFirst := ""
	if fields := strings.Fields(c.First); len(fields) > 0 {
		itemFirst = strings.ToLower(fields[0])
	}
	if itemFirst == "" {
		return false
	}
	return strings.HasPrefix(itemFirst, firstWord)
}

func MatchesCreators(names []string, creators, primary []Creator, etAl bool) bool {
	list := creators
	if len(primary) == len(names) || etAl {
		list = primary
	}
	if len(list) != len(names) && !(etAl && len(list) > len(names)) {
		return false
	}
	if len(list) < len(names) {
		return false
	}
	for i, name := range names {
		if !MatchesCreator(name, list[i]) {
			return false
		}
	}
	return true
}
