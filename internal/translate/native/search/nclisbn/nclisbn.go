package nclisbn

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"
	"time"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/names"
)

const (
	id    = "b3d1c2e4-8a6f-4f0e-9a1c-5c7f3e2d9a01"
	label = "National Library of China ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 105,
		Accepts: func(identifier map[string]string) bool {
			return isChineseISBN(cleanISBN(identifier["ISBN"]))
		},
		Lookup: Lookup,
	})
}

var chinesePrefixes = []string{"9787", "978986", "978957", "978988", "978962"}

func isChineseISBN(isbn string) bool {
	if isbn == "" {
		return false
	}
	for _, prefix := range chinesePrefixes {
		if strings.HasPrefix(isbn, prefix) {
			return true
		}
	}
	return false
}

var (
	throttleMu  sync.Mutex
	lastRequest time.Time
	minInterval = 4 * time.Second
)

func throttle(ctx context.Context) error {
	throttleMu.Lock()
	defer throttleMu.Unlock()
	if !lastRequest.IsZero() {
		if delay := minInterval - time.Since(lastRequest); delay > 0 {
			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	lastRequest = time.Now()
	return nil
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	isbn := cleanISBN(identifier["ISBN"])
	if isbn == "" {
		return nil, nil
	}
	if err := throttle(ctx); err != nil {
		return nil, err
	}
	url := "http://opac.nlc.cn/F?func=find-b&find_code=ISB&local_base=NLC01&request=" + isbn
	request := translate.HTTPRequest{Method: "GET", URL: url, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (bibliographic lookup)"}}
	res, err := fetch.Do(ctx, request)
	if err != nil {
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		res, err = fetch.Do(ctx, request)
		if err != nil {
			return nil, err
		}
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("nlc isbn: unexpected status %d", res.Status)
	}
	item := buildItem(res.Text, isbn)
	if item == nil {
		return nil, nil
	}
	return native.APIJSONAll([]map[string]any{item}), nil
}

func buildItem(page, isbn string) map[string]any {
	rows := labelRows(page)
	titleText := rows["题名与责任"]
	if titleText == "" {
		return nil
	}
	title, responsibility := splitTitle(titleText)
	if title == "" {
		return nil
	}
	item := map[string]any{"itemType": "book", "title": title, "libraryCatalog": label}
	if creators := names.Responsibility(responsibility); len(creators) > 0 {
		item["creators"] = creators
	}
	if place, publisher, year := imprint(rows["出版项"]); publisher != "" || year != "" {
		if place != "" {
			item["place"] = place
		}
		if publisher != "" {
			item["publisher"] = publisher
		}
		if year != "" {
			item["date"] = year
		}
	}
	if edition := rows["版本项"]; edition != "" {
		item["edition"] = edition
	}
	if series := rows["丛编项"]; series != "" {
		item["series"] = series
	}
	if pages := rows["载体形态项"]; pages != "" {
		if match := pageCountRe.FindStringSubmatch(pages); match != nil {
			item["numPages"] = match[1]
		}
	}
	if summary := rows["内容提要"]; summary != "" {
		item["abstractNote"] = summary
	}
	if lang := rows["语言"]; lang != "" {
		item["language"] = langCode(lang)
	}
	if call := rows["中图分类号"]; call != "" {
		item["callNumber"] = call
	}
	item["ISBN"] = isbn
	return item
}

var (
	tagRe       = regexp.MustCompile(`(?s)<[^>]*>`)
	rowRe       = regexp.MustCompile(`(?s)<tr>\s*<td[^>]*class=td1[^>]*>\s*(?:<[^>]+>\s*)*([^<]{1,20}?)\s*</td>\s*<td[^>]*class=td1[^>]*>(.*?)</td>`)
	bracketRe   = regexp.MustCompile(`\s*\[[^\]]*\]\s*`)
	spaceRe     = regexp.MustCompile(`\s+`)
	yearRe      = regexp.MustCompile(`(1[0-9]{3}|20[0-9]{2})`)
	pageCountRe = regexp.MustCompile(`([0-9]+)\s*页`)
)

func labelRows(page string) map[string]string {
	out := map[string]string{}
	for _, match := range rowRe.FindAllStringSubmatch(page, -1) {
		label := cleanHTML(match[1])
		value := cleanHTML(match[2])
		if label == "" || value == "" {
			continue
		}
		if _, ok := out[label]; !ok {
			out[label] = value
		}
	}
	return out
}

func cleanHTML(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\u00a0", " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func splitTitle(value string) (string, string) {
	title := value
	responsibility := ""
	if i := strings.Index(title, " / "); i >= 0 {
		responsibility = title[i+3:]
		title = title[:i]
	}
	title = bracketRe.ReplaceAllString(title, " ")
	if i := strings.Index(title, " = "); i >= 0 {
		title = title[:i]
	}
	return strings.TrimSpace(cleanHTML(title)), strings.TrimSpace(responsibility)
}

func imprint(value string) (string, string, string) {
	text := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(value), ")"))
	place := ""
	if i := strings.Index(text, " : "); i >= 0 {
		place = strings.TrimSpace(text[:i])
		text = strings.TrimSpace(text[i+3:])
	}
	publisher := text
	year := ""
	if i := strings.Index(text, ","); i >= 0 {
		publisher = strings.TrimSpace(text[:i])
		year = yearRe.FindString(text[i+1:])
	}
	if year == "" {
		year = yearRe.FindString(value)
	}
	return place, publisher, year
}

func langCode(code string) string {
	table := map[string]string{
		"chi": "zh", "zho": "zh", "eng": "en", "spa": "es", "fre": "fr", "fra": "fr",
		"ger": "de", "deu": "de", "jpn": "ja", "rus": "ru", "ita": "it", "por": "pt",
		"kor": "ko", "lat": "la", "cat": "ca", "mul": "",
	}
	key := strings.ToLower(strings.TrimSpace(code))
	if short, ok := table[key]; ok {
		return short
	}
	if len(key) > 3 {
		if short, ok := table[key[:3]]; ok {
			return short
		}
		return key[:3]
	}
	return key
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
