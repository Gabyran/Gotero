package doicn

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/formats/datacite"
	"gotero/internal/translate/native/formats/unixref"
	"gotero/internal/zschema"
)

const (
	id               = "b28d0d42-8549-4c6d-83fc-8382874a5cb9"
	label            = "DOI Content Negotiation"
	dataciteFormatID = "b5b5808b-1c61-473d-9a02-e1f5ba7b8eef"
	acceptHeader     = "application/vnd.datacite.datacite+json, application/vnd.crossref.unixref+xml, application/vnd.citationstyles.csl+json"
)

func init() {
	native.RegisterSearch(native.Search{
		ID:       id,
		Label:    label,
		Priority: 100,
		Accepts: func(identifier map[string]string) bool {
			return identifier["DOI"] != ""
		},
		Lookup: Lookup,
	})
}

func Lookup(ctx context.Context, fetch native.Fetcher, identifier map[string]string) ([]translate.Item, error) {
	doi := cleanDOI(identifier["DOI"])
	if doi == "" {
		return nil, nil
	}
	res, err := fetch.Do(ctx, translate.HTTPRequest{
		Method:          "GET",
		URL:             "https://doi.org/" + url.PathEscape(doi),
		Headers:         map[string]string{"Accept": acceptHeader},
		FollowRedirects: true,
	})
	if err != nil {
		return nil, err
	}
	if res.Status < 200 || res.Status >= 300 {
		return nil, fmt.Errorf("doi content negotiation: unexpected status %d", res.Status)
	}
	body := res.Text
	if strings.Contains(body, "<crossref") {
		items, err := unixref.Parse(body)
		if err != nil {
			return nil, fmt.Errorf("doi content negotiation: %w", err)
		}
		out := native.APIJSONAll(items)
		setCatalog(out, "DOI.org (Crossref)")
		return out, nil
	}
	if strings.Contains(body, "http://datacite.org/schema") ||
		strings.Contains(body, `"agency": "DataCite"`) ||
		strings.Contains(body, `"providerId": `) {
		format, ok := native.FormatByID(dataciteFormatID)
		if !ok {
			return nil, fmt.Errorf("doi content negotiation: datacite format is not registered")
		}
		imported, err := format.Import(ctx, native.ImportInput{Text: body})
		if err != nil {
			return nil, fmt.Errorf("doi content negotiation: %w", err)
		}
		if imported == nil {
			return nil, nil
		}
		setCatalog(imported.Items, "DOI.org (Datacite)")
		return imported.Items, nil
	}
	csl, err := parseCSL(body)
	if err != nil {
		return nil, err
	}
	item := fromCSLJSON(csl)
	if item == nil {
		return nil, nil
	}
	return native.APIJSON(item), nil
}

func setCatalog(items []translate.Item, catalog string) {
	for _, item := range items {
		if item["itemType"] == "note" {
			continue
		}
		item["libraryCatalog"] = catalog
	}
}

func parseCSL(text string) (map[string]any, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, fmt.Errorf("doi content negotiation: empty response")
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []map[string]any
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("doi content negotiation: %w", err)
		}
		if len(list) == 0 {
			return nil, nil
		}
		return list[0], nil
	}
	var item map[string]any
	if err := json.Unmarshal([]byte(trimmed), &item); err != nil {
		return nil, fmt.Errorf("doi content negotiation: %w", err)
	}
	return item, nil
}

var (
	mappingsOnce sync.Once
	textMappings map[string][]string
	nameMappings map[string]string
	dateMappings map[string]string
)

func loadMappings() {
	mappingsOnce.Do(func() {
		schema := native.Schema()
		textMappings = map[string][]string{}
		if group, ok := schema.CSL.Fields["text"].(map[string]any); ok {
			for variable, raw := range group {
				list, _ := raw.([]any)
				for _, entry := range list {
					if field, ok := entry.(string); ok {
						textMappings[variable] = append(textMappings[variable], field)
					}
				}
			}
		}
		dateMappings = map[string]string{}
		if group, ok := schema.CSL.Fields["date"].(map[string]any); ok {
			for variable, raw := range group {
				if field, ok := raw.(string); ok {
					dateMappings[variable] = field
				}
			}
		}
		nameMappings = map[string]string{}
		for creatorType, variable := range schema.CSL.Names {
			nameMappings[creatorType] = variable
		}
	})
}

func cslTextMappings() map[string][]string {
	loadMappings()
	return textMappings
}

func cslDateMappings() map[string]string {
	loadMappings()
	return dateMappings
}

var eventPlaceTypes = map[string]bool{
	"audioRecording": true,
	"presentation":   true,
	"videoRecording": true,
}

func fromCSLJSON(csl map[string]any) map[string]any {
	cslType, _ := csl["type"].(string)
	if cslType == "" {
		return nil
	}
	itemType := zoteroType(cslType, csl)
	item := map[string]any{"itemType": itemType, "libraryCatalog": "DOI.org (CSL JSON)"}

	if eventPlaceTypes[itemType] {
		if place, ok := csl["event-place"]; ok {
			csl["publisher-place"] = place
			delete(csl, "event-place")
		}
	}

	loadMappings()
	schema := native.Schema()

	textFields := cslTextMappings()
	variables := make([]string, 0, len(textFields))
	for variable := range textFields {
		variables = append(variables, variable)
	}
	sort.Strings(variables)
	for _, variable := range variables {
		value, ok := csl[variable]
		if !ok {
			continue
		}
		text := textValue(value)
		if text == "" {
			continue
		}
		for _, field := range textFields[variable] {
			target := fieldFor(schema, itemType, field)
			if target == "" {
				continue
			}
			item[target] = text
			break
		}
	}

	names := nameMappings
	creatorTypes := make([]string, 0, len(names))
	for creatorType := range names {
		creatorTypes = append(creatorTypes, creatorType)
	}
	sort.Strings(creatorTypes)
	done := map[string]bool{}
	creators := []any{}
	for _, creatorType := range creatorTypes {
		variable := names[creatorType]
		if done[variable] {
			continue
		}
		done[variable] = true
		raw, ok := csl[variable]
		if !ok {
			continue
		}
		list, _ := raw.([]any)
		role := creatorType
		if !schema.ValidCreatorType(itemType, role) {
			role = schema.PrimaryCreatorType(itemType)
		}
		for _, entry := range list {
			c, _ := entry.(map[string]any)
			if c == nil {
				continue
			}
			family, _ := c["family"].(string)
			given, _ := c["given"].(string)
			literal, _ := c["literal"].(string)
			creator := map[string]any{"creatorType": role}
			if family != "" || given != "" {
				creator["lastName"] = family
				creator["firstName"] = given
			} else if literal != "" {
				creator["lastName"] = literal
				creator["fieldMode"] = 1
			} else {
				continue
			}
			creators = append(creators, creator)
		}
	}
	item["creators"] = creators

	for variable, field := range cslDateMappings() {
		raw, ok := csl[variable]
		if !ok {
			continue
		}
		target := fieldFor(schema, itemType, field)
		if target == "" {
			continue
		}
		if value := cslDateValue(variable, raw); value != "" {
			item[target] = value
		}
	}

	for key, value := range item {
		if text, ok := value.(string); ok {
			item[key] = fixEncoding(text)
		}
	}
	return item
}

func zoteroType(cslType string, csl map[string]any) string {
	switch {
	case cslType == "bill" && (hasValue(csl["publisher"]) || hasValue(csl["number-of-volumes"])):
		return "hearing"
	case cslType == "broadcast" && (hasValue(csl["archive"]) || hasValue(csl["archive_location"]) ||
		hasValue(csl["container-title"]) || hasValue(csl["event-place"]) ||
		hasValue(csl["publisher"]) || hasValue(csl["publisher-place"]) || hasValue(csl["source"])):
		if hasValue(csl["author"]) && hasValue(csl["director"]) {
			return "radioBroadcast"
		}
		return "tvBroadcast"
	case cslType == "book" && hasValue(csl["version"]):
		return "computerProgram"
	case cslType == "song" && hasValue(csl["number"]):
		return "podcast"
	case cslType == "motion_picture" && (hasValue(csl["collection-title"]) || hasValue(csl["volume"]) ||
		hasValue(csl["number-of-volumes"]) || hasValue(csl["ISBN"])):
		return "videoRecording"
	}
	if schema, err := zschema.Load(); err == nil {
		if names, ok := schema.CSL.Types[cslType]; ok && len(names) > 0 {
			return names[0]
		}
	}
	return "document"
}

func hasValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case bool:
		return x
	case float64:
		return x != 0
	}
	return true
}

func fieldFor(schema *zschema.Schema, itemType, field string) string {
	if schema.ValidField(itemType, field) {
		return field
	}
	return schema.FieldForBase(itemType, field)
}

func textValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
	case []any:
		var parts []string
		for _, entry := range x {
			if text := textValue(entry); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if text, ok := x["literal"].(string); ok {
			return text
		}
	}
	return ""
}

var months = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func cslDateValue(variable string, raw any) string {
	value, _ := raw.(map[string]any)
	if value == nil {
		return ""
	}
	if literal, _ := value["literal"].(string); literal != "" {
		return literal
	}
	if raw, _ := value["raw"].(string); raw != "" {
		return raw
	}
	parts, _ := value["date-parts"].([]any)
	if len(parts) == 0 {
		return ""
	}
	first, _ := parts[0].([]any)
	if len(first) == 0 {
		return ""
	}
	year := intOf(first[0])
	if year == 0 {
		return ""
	}
	month := 0
	day := 0
	if len(first) > 1 {
		month = intOf(first[1])
	}
	if len(first) > 2 {
		day = intOf(first[2])
	}
	if variable == "accessed" {
		out := fmt.Sprintf("%04d", year)
		if month > 0 {
			out += fmt.Sprintf("-%02d", month)
			if day > 0 {
				out += fmt.Sprintf("-%02d", day)
			}
		}
		return out
	}
	if month > 0 && month <= 12 {
		if day > 0 {
			return fmt.Sprintf("%s %d, %d", months[month-1], day, year)
		}
		return fmt.Sprintf("%s %d", months[month-1], year)
	}
	return strconv.Itoa(year)
}

func intOf(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

func fixEncoding(text string) string {
	hasControl := false
	for _, r := range text {
		if r >= 0x7F && r <= 0x9F {
			hasControl = true
			break
		}
	}
	if !hasControl {
		return text
	}
	raw := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xFF {
			raw = nil
			break
		}
		raw = append(raw, byte(r))
	}
	if raw != nil && utf8.Valid(raw) {
		return string(raw)
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7F && r <= 0x9F {
			return -1
		}
		return r
	}, text)
}

func cleanDOI(x string) string {
	if x == "" {
		return ""
	}
	if strings.HasPrefix(x, "http:") || strings.HasPrefix(x, "https:") {
		if decoded, err := url.PathUnescape(x); err == nil {
			x = decoded
		}
	}
	loc := doiPattern.FindStringIndex(x)
	if loc == nil {
		return ""
	}
	return x[loc[0]:loc[1]]
}

var doiPattern = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s\.,]`)
