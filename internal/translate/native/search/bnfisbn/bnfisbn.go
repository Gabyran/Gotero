package bnfisbn

import (
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/marc"
)

const (
	id    = "f349954c-9957-4b5f-be24-1a8bb52f7fbd"
	label = "BnF ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 98,
		Accepts: func(identifier map[string]string) bool {
			return cleanISBN(identifier["ISBN"]) != ""
		},
		Lookup: Lookup,
	})
}

type sruResponse struct {
	Records []struct {
		RecordSchema string `xml:"recordSchema"`
		RecordData   struct {
			Inner string `xml:",innerxml"`
		} `xml:"recordData"`
	} `xml:"records>record"`
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	isbn := cleanISBN(identifier["ISBN"])
	if isbn == "" {
		return nil, nil
	}
	url := `https://catalogue.bnf.fr/api/SRU?version=1.2&operation=searchRetrieve&query=bib.isbn%20all%20%22` + isbn + `%22`
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("bnf isbn: unexpected status %d", res.Status)
	}
	var payload sruResponse
	if err := xml.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("bnf isbn: %w", err)
	}
	var items []translate.Item
	for _, record := range payload.Records {
		if !strings.EqualFold(strings.TrimSpace(record.RecordSchema), "marcxchange") {
			continue
		}
		for _, text := range marcExchangeRecords(record.RecordData.Inner) {
			parsed, err := marc.ParseMARCXML(text)
			if err != nil {
				return nil, fmt.Errorf("bnf isbn: %w", err)
			}
			for _, item := range parsed {
				item["libraryCatalog"] = label
			}
			items = append(items, native.APIJSONAll(parsed)...)
		}
	}
	return items, nil
}

var marcExchangeRecord = regexp.MustCompile(`(?s)<mxc:record\b.*?</mxc:record>`)

func marcExchangeRecords(inner string) []string {
	var out []string
	for _, match := range marcExchangeRecord.FindAllString(inner, -1) {
		text := strings.ReplaceAll(match, "<mxc:", "<marc:")
		text = strings.ReplaceAll(text, "</mxc:", "</marc:")
		text = strings.ReplaceAll(text, `xmlns:mxc="info:lc/xmlns/marcxchange-v2"`, `xmlns:marc="http://www.loc.gov/MARC21/slim"`)
		out = append(out, text)
	}
	return out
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
