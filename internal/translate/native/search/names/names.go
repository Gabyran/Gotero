package names

import (
	"regexp"
	"strings"
	"unicode"
)

type role struct {
	suffix string
	kind   string
}

var (
	countryRe = regexp.MustCompile(`^\s*[（(［\[]\s*[^）)］\]]{1,10}\s*[）)］\]]\s*`)
	cjkSepRe  = regexp.MustCompile(`[，、]\s*`)
	spaceRe   = regexp.MustCompile(`\s+`)
	particle  = map[string]bool{
		"de": true, "del": true, "dela": true, "de las": true, "de los": true,
		"la": true, "las": true, "los": true, "el": true, "y": true, "e": true,
		"van": true, "von": true, "der": true, "den": true, "da": true, "das": true,
		"dos": true, "di": true, "du": true, "le": true, "ter": true, "ten": true,
	}
	roles = []role{
		{"主编", "editor"},
		{"编选", "editor"},
		{"选编", "editor"},
		{"编著", "editor"},
		{"编译", "editor"},
		{"校注", "contributor"},
		{"译注", "translator"},
		{"整理", "contributor"},
		{"校订", "contributor"},
		{"点校", "contributor"},
		{"注释", "contributor"},
		{"翻译", "translator"},
		{"改写", "contributor"},
		{"原著", "author"},
		{"著文", "author"},
		{"摄影", "contributor"},
		{"插图", "contributor"},
		{"绘图", "contributor"},
		{"著", "author"},
		{"撰", "author"},
		{"译", "translator"},
		{"编", "editor"},
		{"续", "author"},
		{"绘", "contributor"},
	}
)

func HasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

func Person(raw string) map[string]any {
	name := cleanSpace(raw)
	if name == "" {
		return nil
	}
	if HasCJK(name) {
		if i := strings.Index(name, ","); i >= 0 {
			return map[string]any{"lastName": cleanSpace(name[:i]), "firstName": cleanSpace(name[i+1:]), "creatorType": "author"}
		}
		return map[string]any{"lastName": name, "firstName": "", "creatorType": "author"}
	}
	last, first := Split(name)
	out := map[string]any{"lastName": last, "creatorType": "author"}
	if first != "" {
		out["firstName"] = first
	}
	return out
}

func Split(raw string) (string, string) {
	name := cleanSpace(raw)
	if i := strings.Index(name, ","); i >= 0 {
		return cleanSpace(name[:i]), cleanSpace(name[i+1:])
	}
	tokens := strings.Fields(name)
	if len(tokens) <= 1 {
		return name, ""
	}
	cut := len(tokens) - 1
	for cut > 0 && particle[strings.ToLower(tokens[cut-1])] {
		cut--
	}
	return strings.Join(tokens[cut:], " "), strings.Join(tokens[:cut], " ")
}

func Responsibility(text string) []any {
	var out []any
	for _, seg := range fieldsFunc(text, func(r rune) bool { return r == '；' || r == ';' }) {
		kind := "author"
		seg = cleanSpace(seg)
		for i := 0; i < 3; i++ {
			found := false
			for _, r := range roles {
				if strings.HasSuffix(seg, r.suffix) {
					kind = r.kind
					seg = cleanSpace(strings.TrimSuffix(seg, r.suffix))
					found = true
					break
				}
			}
			if !found {
				break
			}
			seg = strings.TrimRight(seg, "/,，、 ")
			seg = cleanSpace(seg)
		}
		seg = strings.TrimSuffix(seg, "[等]")
		seg = strings.TrimSuffix(seg, "等")
		parts := []string{seg}
		if HasCJK(seg) {
			parts = cjkSepRe.Split(seg, -1)
		}
		for _, part := range parts {
			part = countryRe.ReplaceAllString(part, "")
			part = cleanSpace(part)
			person := Person(part)
			if person == nil {
				continue
			}
			person["creatorType"] = kind
			if duplicate(out, person) {
				continue
			}
			out = append(out, person)
		}
	}
	return out
}

func Kind(raw string) string {
	text := cleanSpace(raw)
	for _, r := range roles {
		if strings.HasSuffix(text, r.suffix) {
			return r.kind
		}
	}
	return "author"
}

func duplicate(list []any, person map[string]any) bool {
	for _, entry := range list {
		other, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if other["lastName"] == person["lastName"] && other["creatorType"] == person["creatorType"] {
			return true
		}
	}
	return false
}

func cleanSpace(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(strings.TrimSpace(s), " "))
}

func fieldsFunc(s string, fn func(rune) bool) []string {
	var out []string
	var cur strings.Builder
	for _, r := range s {
		if fn(r) {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	out = append(out, cur.String())
	return out
}
