package bibmerge

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gotero/internal/citations"
	"gotero/internal/connector"
	"gotero/internal/translate/native/formats/bibtex"
)

var (
	markupTagRe = regexp.MustCompile(`(?i)</?(i|b|sub|sup|span|em|strong)\b[^>]*>`)
	dashRe      = regexp.MustCompile(`\s*[-\x{2010}-\x{2015}\x{2212}]+\s*`)
	extraLineRe = regexp.MustCompile(`^([^:\s][^:]*?)\s*:\s*(.*)$`)
	plainText   = strings.NewReplacer("\u2018", "'", "\u2019", "'", "\u201c", `"`, "\u201d", `"`, "\u00a0", " ")
)

func stripTags(text string) string {
	return markupTagRe.ReplaceAllString(text, "")
}

func normalText(text string) string {
	text = plainText.Replace(norm.NFC.String(stripTags(text)))
	return strings.Join(strings.Fields(dashRe.ReplaceAllStringFunc(text, plainDash)), " ")
}

func plainDash(dash string) string {
	trimmed := strings.TrimSpace(dash)
	return strings.Replace(dash, trimmed, "-", 1)
}

func foldText(text string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(stripTags(text))) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func unspaced(text string) string {
	return strings.ReplaceAll(foldText(text), " ", "")
}

func equalValues(base, old, next string) bool {
	if old == "" {
		return next == ""
	}
	switch base {
	case "date":
		a, b := bibtex.StrToISO(old), bibtex.StrToISO(next)
		return a != "" && (a == b || b != "" && strings.HasPrefix(a, b+"-")) || normalText(old) == normalText(next)
	case "pages":
		return dashRe.ReplaceAllString(old, "-") == dashRe.ReplaceAllString(next, "-")
	case "DOI":
		return citations.NormalizeDOI(old) == citations.NormalizeDOI(next)
	case "url":
		return plainURL(old) == plainURL(next)
	case "ISBN", "ISSN":
		return unspaced(old) == unspaced(next)
	}
	return normalText(old) == normalText(next)
}

func plainURL(url string) string {
	url = strings.TrimSpace(url)
	if _, rest, ok := strings.Cut(url, "://"); ok {
		url = rest
	}
	return strings.TrimSuffix(url, "/")
}

func sameCreators(old, next []connector.Creator) bool {
	if n := len(next); n > 0 && foldText(wholeName(next[n-1])) == "others" {
		next = next[:n-1]
		if len(next) > len(old) {
			return false
		}
		old = old[:len(next)]
	}
	if len(old) != len(next) {
		return false
	}
	for i := range next {
		if !sameName(old[i], next[i]) {
			return false
		}
	}
	return true
}

func sameName(old, next connector.Creator) bool {
	if unspaced(wholeName(old)) == unspaced(wholeName(next)) {
		return true
	}
	if old.LastName == "" || next.LastName == "" || foldText(old.LastName) != foldText(next.LastName) {
		return false
	}
	have, given := strings.Fields(foldText(old.FirstName)), strings.Fields(foldText(next.FirstName))
	if len(given) > len(have) {
		return false
	}
	for i := range given {
		if !strings.HasPrefix(have[i], given[i]) {
			return false
		}
	}
	return true
}

func wholeName(c connector.Creator) string {
	if c.Name != "" {
		return c.Name
	}
	return c.LastName + " " + c.FirstName
}

type extraLine struct {
	label string
	value string
}

func parseExtra(extra string) []extraLine {
	var out []extraLine
	for _, line := range strings.Split(strings.ReplaceAll(extra, "\r", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := extraLineRe.FindStringSubmatch(line); m != nil && m[2] != "" && !strings.HasPrefix(m[2], "//") {
			out = append(out, extraLine{label: m[1], value: m[2]})
			continue
		}
		out = append(out, extraLine{value: line})
	}
	return out
}

func extraValue(extra, label string) (string, bool) {
	for _, line := range parseExtra(extra) {
		if line.label != "" && sameLabel(line.label, label) {
			return line.value, true
		}
	}
	return "", false
}

func sameLabel(a, b string) bool {
	return strings.ReplaceAll(strings.ToLower(a), " ", "-") == strings.ReplaceAll(strings.ToLower(b), " ", "-")
}

func hasExtraLine(extra, text string) bool {
	for _, line := range parseExtra(extra) {
		if line.label == "" && normalText(line.value) == normalText(text) {
			return true
		}
	}
	return false
}

func withExtraLine(extra, label, value string) string {
	text := value
	if label != "" {
		text = label + ": " + value
		lines := strings.Split(extra, "\n")
		for i, line := range lines {
			parsed := parseExtra(line)
			if len(parsed) == 1 && parsed[0].label != "" && sameLabel(parsed[0].label, label) {
				lines[i] = text
				return strings.Join(lines, "\n")
			}
		}
	}
	if strings.TrimSpace(extra) == "" {
		return text
	}
	return strings.TrimRight(extra, "\n") + "\n" + text
}
