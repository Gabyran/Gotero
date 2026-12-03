package ndlisbn

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/names"
)

const (
	id    = "9f4c3a6e-2d1b-4c7a-8e5f-7b2a6c1d3e02"
	label = "National Diet Library ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 104,
		Accepts: func(identifier map[string]string) bool {
			return cleanISBN(identifier["ISBN"]) != ""
		},
		Lookup: Lookup,
	})
}

type feed struct {
	Items []struct {
		Title       string   `xml:"title"`
		Creators    []string `xml:"creator"`
		Publisher   string   `xml:"publisher"`
		Issued      string   `xml:"issued"`
		Identifiers []string `xml:"identifier"`
		Description string   `xml:"description"`
	} `xml:"channel>item"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	isbn := cleanISBN(identifier["ISBN"])
	if isbn == "" {
		return nil, nil
	}
	url := "https://ndlsearch.ndl.go.jp/api/opensearch?isbn=" + isbn + "&cnt=5"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (ISBN lookup)"}})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("ndl isbn: unexpected status %d", res.Status)
	}
	var payload feed
	if err := xml.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("ndl isbn: %w", err)
	}
	for _, entry := range payload.Items {
		title := cleanText(entry.Title)
		if title == "" {
			continue
		}
		item := map[string]any{"itemType": "book", "title": title, "ISBN": isbn, "libraryCatalog": label}
		var creators []any
		for _, raw := range entry.Creators {
			raw = cleanText(raw)
			if raw == "" || len([]rune(raw)) > 40 {
				continue
			}
			if person := names.Person(raw); person != nil {
				creators = append(creators, person)
			}
			if len(creators) >= 5 {
				break
			}
		}
		if len(creators) > 0 {
			item["creators"] = creators
		}
		if publisher := cleanText(entry.Publisher); publisher != "" {
			item["publisher"] = strings.TrimSuffix(publisher, ",")
		}
		if year := yearOf(entry.Issued); year != "" {
			item["date"] = year
		}
		return native.APIJSONAll([]map[string]any{item}), nil
	}
	return nil, nil
}

var (
	spaceRe = regexp.MustCompile(`\s+`)
	yearRe  = regexp.MustCompile(`(1[0-9]{3}|20[0-9]{2})`)
)

func cleanText(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(strings.TrimSpace(s), " "))
}

func yearOf(s string) string {
	return yearRe.FindString(s)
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
