package bibtex

import (
	"regexp"
	"strings"

	"gotero/internal/connector"
	native "gotero/internal/translate/native/formats/bibtex"
)

var (
	htmlTagRe   = regexp.MustCompile(`(?i)</?(?:i|b|sup|sub)\s*>`)
	upperWordRe = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9-]*`)
	upperRunRe  = regexp.MustCompile(`[A-Z]{2,}`)
	yearRe      = regexp.MustCompile(`(?:^|[^0-9])([0-9]{4})(?:[^0-9]|$)`)
	fullDateRe  = regexp.MustCompile(`^[0-9]{4}(?:-[0-9]{2}(?:-[0-9]{2})?)?$`)
)

var monthMacros = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}

func cleanMarkup(s string) string {
	return htmlTagRe.ReplaceAllString(s, "")
}

func escapeBib(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString(`\&`)
		case '%':
			b.WriteString(`\%`)
		case '$':
			b.WriteString(`\$`)
		case '#':
			b.WriteString(`\#`)
		case '_':
			b.WriteString(`\_`)
		case '{':
			b.WriteString(`\{`)
		case '}':
			b.WriteString(`\}`)
		case '~':
			b.WriteString(`\textasciitilde{}`)
		case '^':
			b.WriteString(`\textasciicircum{}`)
		case '\\':
			b.WriteString(`\textbackslash{}`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func text(s string) string {
	s = strings.TrimSpace(cleanMarkup(s))
	if s == "" {
		return ""
	}
	return escapeBib(s)
}

func plain(s string) string {
	return strings.TrimSpace(cleanMarkup(s))
}

func protectCase(s string) string {
	if s == "" {
		return ""
	}
	matches := upperWordRe.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range matches {
		word := s[m[0]:m[1]]
		if !upperRunRe.MatchString(word) {
			continue
		}
		if m[0] > 0 {
			prev := s[m[0]-1]
			if prev == '\\' || prev == '@' {
				continue
			}
		}
		b.WriteString(s[last:m[0]])
		b.WriteString("{")
		b.WriteString(word)
		b.WriteString("}")
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func yearOf(date string) string {
	m := yearRe.FindStringSubmatch(date)
	if m == nil {
		return ""
	}
	return m[1]
}

func bibDate(date string) string {
	d := strings.TrimSpace(date)
	if fullDateRe.MatchString(d) {
		return d
	}
	return yearOf(d)
}

func monthOf(date string) string {
	_, month, ok := native.StrToDate(date)
	if !ok || month < 0 || month >= len(monthMacros) {
		return ""
	}
	return monthMacros[month]
}

func pagesValue(s string) string {
	s = strings.ReplaceAll(s, "\u2013", "--")
	s = strings.ReplaceAll(s, "\u2014", "--")
	return s
}

func creatorNames(d connector.ItemData, role string) string {
	var parts []string
	for _, c := range d.Creators {
		if !strings.EqualFold(c.CreatorType, role) {
			continue
		}
		if strings.TrimSpace(c.Name) != "" {
			parts = append(parts, "{"+text(c.Name)+"}")
			continue
		}
		last := text(c.LastName)
		first := text(c.FirstName)
		switch {
		case last != "" && first != "":
			parts = append(parts, last+", "+first)
		case last != "":
			parts = append(parts, last)
		case first != "":
			parts = append(parts, first)
		}
	}
	return strings.Join(parts, " and ")
}

func tagKeywords(tags []connector.Tag) string {
	var parts []string
	for _, t := range tags {
		v := strings.TrimSpace(t.Tag)
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, ", ")
}

func bibType(itemType, thesisType string, biblatex bool) string {
	if biblatex {
		switch itemType {
		case "journalArticle":
			return "article"
		case "book":
			return "book"
		case "bookSection":
			return "incollection"
		case "conferencePaper":
			return "inproceedings"
		case "thesis":
			return "thesis"
		case "report":
			return "report"
		case "webpage", "blogPost", "forumPost":
			return "online"
		case "preprint":
			return "online"
		case "patent":
			return "patent"
		}
		return "misc"
	}
	switch itemType {
	case "journalArticle":
		return "article"
	case "book":
		return "book"
	case "bookSection":
		return "incollection"
	case "conferencePaper":
		return "inproceedings"
	case "thesis":
		if isMasterThesis(thesisType) {
			return "mastersthesis"
		}
		return "phdthesis"
	case "report":
		return "techreport"
	}
	return "misc"
}

func isMasterThesis(thesisType string) bool {
	t := strings.ToLower(plain(thesisType))
	return strings.Contains(t, "硕士") || strings.Contains(t, "master")
}
