package adsbibcode

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/formats/ris"
)

const (
	id           = "09bd8037-a9bb-4f9a-b3b9-d18b2564b49e"
	label        = "ADS Bibcode"
	risFormatID  = "32d59d2d-b65a-4da4-b0a3-bdd3cfb979e7"
	bootstrapURL = "https://api.adsabs.harvard.edu/v1/accounts/bootstrap"
	exportURL    = "https://api.adsabs.harvard.edu/v1/export/ris"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
		Accepts: func(identifier map[string]string) bool {
			return bibcodePattern.MatchString(strings.TrimSpace(identifier["adsBibcode"]))
		},
		Lookup: Lookup,
	})
}

var (
	bibcodePattern = regexp.MustCompile(`^[0-9]{4}\D\S{13}[A-Z.:]$`)
	absIDPattern   = regexp.MustCompile(`/abs/([^/]+)`)
)

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	bibcode := strings.TrimSpace(identifier["adsBibcode"])
	if !bibcodePattern.MatchString(bibcode) {
		return nil, nil
	}
	bootstrap, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: bootstrapURL, Headers: map[string]string{"Accept": "application/json"}})
	if err != nil {
		return nil, err
	}
	if bootstrap.Status < 200 || bootstrap.Status >= 300 {
		return nil, fmt.Errorf("ads bibcode: unexpected status %d", bootstrap.Status)
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal([]byte(bootstrap.Text), &token); err != nil {
		return nil, fmt.Errorf("ads bibcode: %w", err)
	}
	if token.AccessToken == "" {
		return nil, fmt.Errorf("ads bibcode: cannot obtain access token")
	}

	request, err := json.Marshal(map[string]any{"bibcode": []string{bibcode}, "sort": []string{"no sort"}})
	if err != nil {
		return nil, err
	}
	body := string(request)
	res, err := fetch.Do(ctx, translate.HTTPRequest{
		Method: "POST",
		URL:    exportURL,
		Headers: map[string]string{
			"Accept":        "application/json",
			"Authorization": "Bearer " + token.AccessToken,
			"Content-Type":  "application/json",
		},
		Body: &body,
	})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("ads bibcode: unexpected status %d", res.Status)
	}
	var exported struct {
		Export string `json:"export"`
	}
	if err := json.Unmarshal([]byte(res.Text), &exported); err != nil {
		return nil, fmt.Errorf("ads bibcode: %w", err)
	}
	if strings.TrimSpace(exported.Export) == "" {
		return nil, nil
	}

	format, ok := native.FormatByID(risFormatID)
	if !ok || format.Import == nil {
		return nil, fmt.Errorf("ads bibcode: ris format is not registered")
	}
	imported, err := format.Import(ctx, native.ImportInput{Text: exported.Export})
	if err != nil {
		return nil, fmt.Errorf("ads bibcode: %w", err)
	}
	if imported == nil {
		return nil, nil
	}
	for _, item := range imported.Items {
		if item["itemType"] == "note" {
			continue
		}
		process(item)
	}
	return imported.Items, nil
}

func process(item translate.Item) {
	url, _ := item["url"].(string)
	match := absIDPattern.FindStringSubmatch(url)
	if len(match) < 2 {
		return
	}
	absID := match[1]
	stem := absID
	if len(stem) > 4 {
		stem = stem[4:]
	}

	if itemType, _ := item["itemType"].(string); itemType != "" {
		if real := realType(stem, itemType); real != itemType {
			item["itemType"] = real
		}
	}

	doi, _ := item["DOI"].(string)
	if strings.HasPrefix(doi, "10.48550/") || strings.HasPrefix(stem, "arXiv") {
		item["itemType"] = "preprint"
		item["publisher"] = "arXiv"
		delete(item, "pages")
		delete(item, "publicationTitle")
		delete(item, "journalAbbreviation")
	}

	extra, _ := item["extra"].(string)
	if extra != "" {
		extra += "\n"
	}
	item["extra"] = extra + "ADS Bibcode: " + absID

	if item["itemType"] == "thesis" {
		switch {
		case strings.HasPrefix(stem, "PhDT"):
			item["thesisType"] = "Ph.D. thesis"
		case strings.HasPrefix(stem, "MsT"):
			item["thesisType"] = "Masters thesis"
		}
		delete(item, "journalAbbreviation")
		delete(item, "publicationTitle")
	}

	if journal, _ := item["journalAbbreviation"].(string); journal != "" {
		if publication, _ := item["publicationTitle"].(string); journal == publication {
			delete(item, "journalAbbreviation")
		}
	}

	if date, _ := item["date"].(string); date != "" {
		item["date"] = strToISO(date)
	}

	item["libraryCatalog"] = "NASA ADS"
}

func realType(stem, exportType string) string {
	if strings.HasPrefix(stem, "PhDT") || strings.HasPrefix(stem, "MsT") {
		return "thesis"
	}
	if len(stem) >= 9 && stem[5:9] == "conf" && exportType == "journalArticle" {
		return "book"
	}
	return exportType
}

func strToISO(value string) string {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, "/", 3)
	if len(parts) != 3 || len(parts[0]) != 4 {
		return value
	}
	year, month, day := parts[0], parts[1], parts[2]
	if len(month) == 1 {
		month = "0" + month
	}
	if len(day) == 1 {
		day = "0" + day
	}
	return year + "-" + month + "-" + day
}
