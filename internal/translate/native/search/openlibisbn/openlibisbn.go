package openlibisbn

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/names"
)

const (
	id    = "0f6a6c55-2b8f-4f5e-9d4e-2a0a37c4d700"
	label = "Open Library ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 101,
		Accepts: func(identifier map[string]string) bool {
			return cleanISBN(identifier["ISBN"]) != ""
		},
		Lookup: Lookup,
	})
}

type book struct {
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	PublishDate string `json:"publish_date"`
	PublishPlac []struct {
		Name string `json:"name"`
	} `json:"publish_places"`
	Authors []struct {
		Name string `json:"name"`
	} `json:"authors"`
	Publishers []struct {
		Name string `json:"name"`
	} `json:"publishers"`
	NumberOfPages int `json:"number_of_pages"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	isbn := cleanISBN(identifier["ISBN"])
	if isbn == "" {
		return nil, nil
	}
	url := "https://openlibrary.org/api/books?bibkeys=ISBN:" + isbn + "&format=json&jscmd=data"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (ISBN lookup)"}})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("open library isbn: unexpected status %d", res.Status)
	}
	var payload map[string]book
	if err := json.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("open library isbn: %w", err)
	}
	entry, ok := payload["ISBN:"+isbn]
	if !ok || entry.Title == "" {
		return nil, nil
	}
	item := map[string]any{"itemType": "book", "libraryCatalog": label}
	title := entry.Title
	if entry.Subtitle != "" {
		title += ": " + entry.Subtitle
	}
	item["title"] = cleanText(title)
	var creators []any
	for _, a := range entry.Authors {
		if person := names.Person(a.Name); person != nil {
			creators = append(creators, person)
		}
	}
	if len(creators) > 0 {
		item["creators"] = creators
	}
	if len(entry.Publishers) > 0 {
		item["publisher"] = cleanText(entry.Publishers[0].Name)
	}
	if len(entry.PublishPlac) > 0 {
		item["place"] = cleanText(entry.PublishPlac[0].Name)
	}
	if year := yearOf(entry.PublishDate); year != "" {
		item["date"] = year
	}
	if entry.NumberOfPages > 0 {
		item["numPages"] = strconv.Itoa(entry.NumberOfPages)
	}
	item["ISBN"] = isbn
	return native.APIJSONAll([]map[string]any{item}), nil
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
