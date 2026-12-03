package citations

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	SourceOpenAlex = "OpenAlex"
	SourceCrossref = "Crossref"
)

type Status int

const (
	None Status = iota
	Pending
	Found
	Missing
	Failed
)

type Query struct {
	DOI    string
	Title  string
	Author string
	Year   string
}

type Work struct {
	DOI   string
	Title string
	Cited int
}

type Entry struct {
	Status Status
	Count  int
	Source string
	DOI    string
	At     time.Time
}

func (q Query) Key() string {
	if d := NormalizeDOI(q.DOI); d != "" {
		return "doi:" + d
	}
	title, author, year := cleanTitle(q.Title), cleanText(q.Author), strings.TrimSpace(q.Year)
	if title == "" || author == "" || len(year) != 4 {
		return ""
	}
	if _, err := strconv.Atoi(year); err != nil {
		return ""
	}
	return "t:" + title + "|" + author + "|" + year
}

func NormalizeDOI(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, p := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/", "doi:"} {
		if strings.HasPrefix(v, p) {
			v = v[len(p):]
			break
		}
	}
	v = strings.TrimSpace(v)
	v = strings.TrimRight(v, ".,;")
	return strings.Join(strings.Fields(v), "")
}

func cleanTitle(v string) string {
	return cleanText(v)
}

func cleanText(v string) string {
	v = norm.NFD.String(strings.ToLower(strings.TrimSpace(v)))
	var b strings.Builder
	for _, r := range v {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r), unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func searchText(v string) string {
	var b strings.Builder
	for _, r := range v {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == ' ':
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func familyName(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if head, _, ok := strings.Cut(v, ","); ok {
		return cleanText(head)
	}
	return cleanText(v)
}

func AuthorFamily(creators string) string {
	first, _, _ := strings.Cut(creators, ";")
	return familyName(first)
}
