package k10plusisbn

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/marc"
)

const (
	id    = "de0eef58-cb39-4410-ada0-6b39f43383f9"
	label = "K10plus ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 99,
		Accepts: func(identifier map[string]string) bool {
			return cleanISBN(identifier["ISBN"]) != ""
		},
		Lookup: Lookup,
	})
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	isbn := cleanISBN(identifier["ISBN"])
	if isbn == "" {
		return nil, nil
	}
	url := "https://sru.k10plus.de/opac-de-627?version=1.1&operation=searchRetrieve&query=pica.isb=" + isbn + "&maximumRecords=1"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("k10plus isbn: unexpected status %d", res.Status)
	}
	items, err := marc.ParseMARCXML(normalizeMARCXML(res.Text))
	if err != nil {
		return nil, fmt.Errorf("k10plus isbn: %w", err)
	}
	for _, item := range items {
		item["libraryCatalog"] = label
		if place, ok := item["place"].(string); ok {
			item["place"] = placeSuffixRe.ReplaceAllString(place, "")
		}
		item["callNumber"] = ""
		if existing, ok := item["ISBN"].(string); ok && existing != "" {
			item["ISBN"] = isbn + " " + existing
		} else {
			item["ISBN"] = isbn
		}
		item["tags"] = []any{}
	}
	return native.APIJSONAll(items), nil
}

var (
	placeSuffixRe  = regexp.MustCompile(`\[?u\.[\s\x{A0}]?a\.\]?\s*$`)
	marcTagPattern = regexp.MustCompile(`<(/?)(record|leader|controlfield|datafield|subfield|collection)\b`)
	marcDefaultNS  = regexp.MustCompile(`xmlns=("http://www\.loc\.gov/MARC21/slim"|'http://www\.loc\.gov/MARC21/slim')`)
)

func normalizeMARCXML(text string) string {
	if !marcDefaultNS.MatchString(text) {
		return text
	}
	text = marcDefaultNS.ReplaceAllString(text, `xmlns:marc="http://www.loc.gov/MARC21/slim"`)
	return marcTagPattern.ReplaceAllString(text, "<${1}marc:${2}")
}

var isbnStripRe = regexp.MustCompile(`[\x2D\xAD\x{2010}-\x{2015}\x{2043}\x{2212}]+`)

func cleanISBN(raw string) string {
	s := strings.ToUpper(isbnStripRe.ReplaceAllString(raw, ""))
	s = strings.ReplaceAll(s, " ", "")
	if len(s) == 13 && valid13(s) {
		return s
	}
	if len(s) == 10 && valid10(s) {
		return s
	}
	return ""
}

func valid13(s string) bool {
	sum := 0
	for i := 0; i < 13; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		d := int(s[i] - '0')
		if i%2 == 1 {
			sum += d * 3
		} else {
			sum += d
		}
	}
	return sum%10 == 0
}

func valid10(s string) bool {
	sum := 0
	for i := 0; i < 10; i++ {
		var d int
		switch {
		case s[i] >= '0' && s[i] <= '9':
			d = int(s[i] - '0')
		case s[i] == 'X' && i == 9:
			d = 10
		default:
			return false
		}
		sum += d * (10 - i)
	}
	return sum%11 == 0
}
