package harvardisbn

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/search/names"
)

const (
	id    = "6a9d6e2c-1c5f-4a02-9f6b-3a1f2c9d4b11"
	label = "Harvard LibraryCloud ISBN"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 103,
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
	url := "https://api.lib.harvard.edu/v2/items.json?identifier=" + isbn + "&limit=1"
	res, err := fetch.Do(ctx, translate.HTTPRequest{Method: "GET", URL: url, Headers: map[string]string{"User-Agent": "gotero-translate/0.1 (ISBN lookup)"}})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("harvard isbn: unexpected status %d", res.Status)
	}
	var payload struct {
		Pagination struct {
			NumFound int `json:"numFound"`
		} `json:"pagination"`
		Items json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(res.Text), &payload); err != nil {
		return nil, fmt.Errorf("harvard isbn: %w", err)
	}
	if payload.Pagination.NumFound == 0 {
		return nil, nil
	}
	mods := firstMods(payload.Items)
	if len(mods) == 0 {
		return nil, nil
	}
	item := map[string]any{"itemType": "book", "libraryCatalog": label, "ISBN": isbn}
	if title := pickTitle(mods["titleInfo"]); title != "" {
		item["title"] = title
	}
	if creators := creatorsOf(mods["name"]); len(creators) > 0 {
		item["creators"] = creators
	}
	if pub, place, date, edition := publication(mods["originInfo"]); pub != "" || place != "" || date != "" {
		if pub != "" {
			item["publisher"] = pub
		}
		if place != "" {
			item["place"] = place
		}
		if date != "" {
			item["date"] = date
		}
		if edition != "" {
			item["edition"] = edition
		}
	}
	if series := pickSeries(mods["relatedItem"]); series != "" {
		item["series"] = series
	}
	if lang := languageOf(mods["language"]); lang != "" {
		item["language"] = lang
	}
	if pages := pagesOf(mods["physicalDescription"]); pages != "" {
		item["numPages"] = pages
	}
	title, _ := item["title"].(string)
	if strings.TrimSpace(title) == "" {
		return nil, nil
	}
	return native.APIJSONAll([]map[string]any{item}), nil
}

func firstMods(raw json.RawMessage) map[string]json.RawMessage {
	var list []json.RawMessage
	if s := strings.TrimSpace(string(raw)); s != "" && s != "null" && s[0] == '[' {
		json.Unmarshal(raw, &list)
	} else if s != "" && s != "null" {
		list = []json.RawMessage{raw}
	}
	for _, entry := range list {
		var wrapper struct {
			Mods map[string]json.RawMessage `json:"mods"`
		}
		if err := json.Unmarshal(entry, &wrapper); err == nil && len(wrapper.Mods) > 0 {
			return wrapper.Mods
		}
		var direct map[string]json.RawMessage
		if err := json.Unmarshal(entry, &direct); err == nil && direct["titleInfo"] != nil {
			return direct
		}
	}
	return nil
}

func rawList(raw json.RawMessage) []json.RawMessage {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	if s[0] == '[' {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil
		}
		return list
	}
	return []json.RawMessage{raw}
}

func textOf(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		if t, ok := obj["#text"].(string); ok {
			return t
		}
	}
	return ""
}

type titleInfo struct {
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	Type        string `json:"@type"`
	AltRepGroup string `json:"@altRepGroup"`
}

func pickTitle(raw json.RawMessage) string {
	var titles []titleInfo
	for _, entry := range rawList(raw) {
		var t titleInfo
		if err := json.Unmarshal(entry, &t); err == nil && t.Title != "" {
			titles = append(titles, t)
		}
	}
	pick := -1
	for i, t := range titles {
		if names.HasCJK(t.Title) {
			pick = i
			break
		}
	}
	if pick < 0 {
		for i, t := range titles {
			if t.Type != "uniform" && t.AltRepGroup == "" {
				pick = i
				break
			}
		}
	}
	if pick < 0 && len(titles) > 0 {
		pick = 0
	}
	if pick < 0 {
		return ""
	}
	title := titles[pick].Title
	if titles[pick].Subtitle != "" {
		title += ": " + titles[pick].Subtitle
	}
	return cleanText(title)
}

func creatorsOf(raw json.RawMessage) []any {
	var out []any
	for _, entry := range rawList(raw) {
		var person struct {
			Type     string          `json:"@type"`
			Usage    string          `json:"@usage"`
			NamePart json.RawMessage `json:"namePart"`
			Role     struct {
				RoleTerm json.RawMessage `json:"roleTerm"`
			} `json:"role"`
		}
		if err := json.Unmarshal(entry, &person); err != nil || person.Type != "personal" {
			continue
		}
		var parts []string
		for _, part := range rawList(person.NamePart) {
			var obj map[string]any
			if err := json.Unmarshal(part, &obj); err == nil && obj["@type"] == "date" {
				continue
			}
			if value := strings.TrimSpace(textOf(part)); value != "" {
				parts = append(parts, value)
			}
		}
		name := strings.Join(parts, " ")
		creator := names.Person(name)
		if creator == nil {
			continue
		}
		kind := names.Kind(textOf(person.Role.RoleTerm))
		if term := textOf(person.Role.RoleTerm); term == "creator" || term == "author" {
			kind = "author"
		}
		creator["creatorType"] = kind
		out = append(out, creator)
	}
	return out
}

func publication(raw json.RawMessage) (string, string, string, string) {
	var publisher, place, date, edition string
	for _, entry := range rawList(raw) {
		var origin struct {
			EventType  string          `json:"@eventType"`
			Publisher  json.RawMessage `json:"publisher"`
			DateIssued json.RawMessage `json:"dateIssued"`
			Edition    string          `json:"edition"`
			Place      json.RawMessage `json:"place"`
		}
		if err := json.Unmarshal(entry, &origin); err != nil {
			continue
		}
		pub := cleanText(textOf(origin.Publisher))
		issued := yearOf(textOf(origin.DateIssued))
		loc := placeOf(origin.Place)
		if origin.EventType == "publication" {
			publisher, place = pub, loc
			if issued != "" {
				date = issued
			}
			edition = cleanText(origin.Edition)
			continue
		}
		if publisher == "" && pub != "" {
			publisher = pub
		}
		if place == "" && loc != "" {
			place = loc
		}
		if date == "" && issued != "" {
			date = issued
		}
		if edition == "" {
			edition = cleanText(origin.Edition)
		}
	}
	return publisher, place, date, edition
}

func placeOf(raw json.RawMessage) string {
	var texts []string
	var walk func(json.RawMessage)
	walk = func(value json.RawMessage) {
		s := strings.TrimSpace(string(value))
		if s == "" || s == "null" {
			return
		}
		switch s[0] {
		case '[':
			for _, entry := range rawList(value) {
				walk(entry)
			}
		case '{':
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(value, &obj); err != nil {
				return
			}
			if term, ok := obj["placeTerm"]; ok {
				walk(term)
				return
			}
			if typ, ok := obj["@type"]; ok && strings.Trim(string(typ), `"`) == "text" {
				if text := strings.TrimSpace(textOf(value)); text != "" {
					texts = append(texts, text)
				}
			}
		default:
			if text := strings.TrimSpace(textOf(value)); text != "" {
				texts = append(texts, text)
			}
		}
	}
	walk(raw)
	if len(texts) == 0 {
		return ""
	}
	return cleanText(strings.TrimRight(texts[len(texts)-1], ":： "))
}

func pickSeries(raw json.RawMessage) string {
	for _, entry := range rawList(raw) {
		var related struct {
			OtherType string          `json:"@otherType"`
			TitleInfo json.RawMessage `json:"titleInfo"`
		}
		if err := json.Unmarshal(entry, &related); err != nil || related.OtherType != "" {
			continue
		}
		if title := pickTitle(related.TitleInfo); title != "" {
			return title
		}
	}
	return ""
}

func languageOf(raw json.RawMessage) string {
	var holder struct {
		Term json.RawMessage `json:"languageTerm"`
	}
	if err := json.Unmarshal(raw, &holder); err != nil {
		return ""
	}
	for _, entry := range rawList(holder.Term) {
		var obj struct {
			Type string `json:"@type"`
			Text string `json:"#text"`
		}
		if err := json.Unmarshal(entry, &obj); err == nil && obj.Type == "code" && obj.Text != "" {
			return langCode(obj.Text)
		}
	}
	return ""
}

func pagesOf(raw json.RawMessage) string {
	var holder struct {
		Extent string `json:"extent"`
	}
	if err := json.Unmarshal(raw, &holder); err != nil {
		return ""
	}
	if strings.Contains(strings.ToLower(holder.Extent), "online resource") {
		return ""
	}
	return pageRe.FindString(holder.Extent)
}

var (
	spaceRe = regexp.MustCompile(`\s+`)
	yearRe  = regexp.MustCompile(`(1[0-9]{3}|20[0-9]{2})`)
	pageRe  = regexp.MustCompile(`[0-9]+`)
)

func cleanText(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), ",;"))
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func yearOf(s string) string {
	return yearRe.FindString(s)
}

func langCode(code string) string {
	table := map[string]string{
		"chi": "zh", "zho": "zh", "eng": "en", "spa": "es", "fre": "fr", "fra": "fr",
		"ger": "de", "deu": "de", "jpn": "ja", "rus": "ru", "ita": "it", "por": "pt",
		"kor": "ko", "lat": "la", "cat": "ca",
	}
	if short, ok := table[strings.ToLower(code)]; ok {
		return short
	}
	return strings.ToLower(code)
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
