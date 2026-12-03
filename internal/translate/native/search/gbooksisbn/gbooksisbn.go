package gbooksisbn

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/names"
)

const (
	id    = "4b8f0c1a-7d3e-4f2b-9c6a-1e5d8b0a2f03"
	label = "Google Books ISBN"
)

var APIKey func() string

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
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
	key := ""
	if APIKey != nil {
		key = strings.TrimSpace(APIKey())
	}
	if key != "" {
		items, err := lookupAPI(ctx, fetch, isbn, key)
		if err == nil && len(items) > 0 {
			return items, nil
		}
	}
	return lookupFeed(ctx, fetch, isbn)
}

func lookupAPI(ctx context.Context, fetch native.Fetcher, isbn, key string) ([]translate.Item, error) {
	request := "https://www.googleapis.com/books/v1/volumes?q=isbn:" + isbn + "&key=" + url.QueryEscape(key) + "&country=US"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: request, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (ISBN lookup)"}})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("google books isbn: unexpected status %d", res.Status)
	}
	var payload struct {
		Items []struct {
			VolumeInfo struct {
				Title       string   `json:"title"`
				Subtitle    string   `json:"subtitle"`
				Authors     []string `json:"authors"`
				Publisher   string   `json:"publisher"`
				PublishedAt string   `json:"publishedDate"`
				PageCount   int      `json:"pageCount"`
				Language    string   `json:"language"`
			} `json:"volumeInfo"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("google books isbn: %w", err)
	}
	for _, entry := range payload.Items {
		info := entry.VolumeInfo
		if strings.TrimSpace(info.Title) == "" {
			continue
		}
		item := map[string]any{"itemType": "book", "ISBN": isbn, "libraryCatalog": label}
		title := info.Title
		if info.Subtitle != "" {
			title += ": " + info.Subtitle
		}
		item["title"] = cleanText(title)
		var creators []any
		for _, name := range info.Authors {
			if person := names.Person(name); person != nil {
				creators = append(creators, person)
			}
		}
		if len(creators) > 0 {
			item["creators"] = creators
		}
		if info.Publisher != "" {
			item["publisher"] = cleanText(info.Publisher)
		}
		if year := yearOf(info.PublishedAt); year != "" {
			item["date"] = year
		}
		if info.PageCount > 0 {
			item["numPages"] = strconv.Itoa(info.PageCount)
		}
		if info.Language != "" {
			item["language"] = langCode(info.Language)
		}
		return native.APIJSONAll([]map[string]any{item}), nil
	}
	return nil, nil
}

type atomFeed struct {
	Entries []struct {
		AtomTitle   string   `xml:"http://www.w3.org/2005/Atom title"`
		DCTitles    []string `xml:"http://purl.org/dc/terms title"`
		Creators    []string `xml:"http://purl.org/dc/terms creator"`
		Publisher   string   `xml:"http://purl.org/dc/terms publisher"`
		Date        string   `xml:"http://purl.org/dc/terms date"`
		Formats     []string `xml:"http://purl.org/dc/terms format"`
		Identifiers []string `xml:"http://purl.org/dc/terms identifier"`
	} `xml:"http://www.w3.org/2005/Atom entry"`
}

func lookupFeed(ctx context.Context, fetch native.Fetcher, isbn string) ([]translate.Item, error) {
	request := "https://books.google.com/books/feeds/volumes?q=isbn:" + isbn
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: request, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (ISBN lookup)"}})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("google books isbn: unexpected status %d", res.Status)
	}
	var payload atomFeed
	if err := xml.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("google books isbn: %w", err)
	}
	for _, entry := range payload.Entries {
		title := feedTitle(entry.AtomTitle, entry.DCTitles)
		if title == "" {
			continue
		}
		item := map[string]any{"itemType": "book", "title": title, "ISBN": isbn, "libraryCatalog": label}
		var creators []any
		for _, name := range entry.Creators {
			if person := names.Person(name); person != nil {
				creators = append(creators, person)
			}
		}
		if len(creators) > 0 {
			item["creators"] = creators
		}
		if publisher := cleanText(entry.Publisher); publisher != "" {
			item["publisher"] = publisher
		}
		if year := yearOf(entry.Date); year != "" {
			item["date"] = year
		}
		for _, format := range entry.Formats {
			if pages := pageRe.FindString(format); pages != "" {
				item["numPages"] = pages
				break
			}
		}
		return native.APIJSONAll([]map[string]any{item}), nil
	}
	return nil, nil
}

func feedTitle(atom string, dc []string) string {
	title := cleanText(atom)
	for i, value := range dc {
		value = cleanText(value)
		if value == "" || value == title {
			continue
		}
		if i == 0 {
			title = value
			continue
		}
		if title != "" && !strings.Contains(title, ": ") {
			title += ": " + value
		}
	}
	return title
}

var (
	spaceRe = regexp.MustCompile(`\s+`)
	yearRe  = regexp.MustCompile(`(1[0-9]{3}|20[0-9]{2})`)
	pageRe  = regexp.MustCompile(`[0-9]+`)
)

func cleanText(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(strings.TrimSpace(s), " "))
}

func yearOf(s string) string {
	return yearRe.FindString(s)
}

func langCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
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
