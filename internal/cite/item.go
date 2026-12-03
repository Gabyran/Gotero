package cite

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	isbnRe          = regexp.MustCompile(`(?i)^(?:97[89]-?)?(?:[0-9]-?){9}[0-9x]`)
	noteBlockRe     = regexp.MustCompile(`(</(h[0-9]|p|div)+>)`)
	noteBreakRe     = regexp.MustCompile(`<br\s*/?>`)
	noteOpenTagRe   = regexp.MustCompile(`^<[^>\n]+[^/]>\n`)
	extraDateLineRe = regexp.MustCompile(`^([-_a-z]+|[A-Z]+):\s*([^}]+)$`)
	htmlTagRe       = regexp.MustCompile(`<[^>]+>`)
	multiSpaceRe    = regexp.MustCompile(` {2,}`)
)

var extraDateVariables = map[string]bool{
	"issued": true, "event-date": true, "original-date": true,
	"publication-date": true, "available-date": true, "submitted": true,
}

type Converter struct {
	schema *schema
	dates  *DateParser

	IncludeJournalArticleURL bool
}

func NewConverter(locale string) (*Converter, error) {
	parsedSchema, err := getSchema()
	if err != nil {
		return nil, err
	}
	dates, err := NewDateParser(locale)
	if err != nil {
		return nil, err
	}
	return &Converter{schema: parsedSchema, dates: dates}, nil
}

func (c *Converter) ItemToCSL(item map[string]any) (map[string]any, error) {
	data := item
	if nested, ok := item["data"].(map[string]any); ok && nested != nil {
		data = nested
	}
	itemType, _ := data["itemType"].(string)
	if itemType == "" {
		return nil, errors.New("cite: item has no itemType")
	}
	cslType, ok := c.schema.cslType(itemType)
	if !ok {
		return nil, fmt.Errorf("cite: unexpected Zotero item type %q", itemType)
	}
	id := itemID(item, data)
	result := map[string]any{
		"id":   id,
		"type": cslType,
	}

	for _, variable := range c.schema.textOrder {
		if variable == "shortTitle" {
			continue
		}
		fields := c.schema.textFields[variable]
		if itemType == "audioRecording" || itemType == "presentation" || itemType == "videoRecording" {
			if variable == "event-place" {
				fields = []string{"place"}
			} else if variable == "publisher-place" {
				continue
			}
		}
		for _, field := range fields {
			value, ok := c.fieldValue(data, itemType, field)
			if !ok {
				continue
			}
			text, ok := value.(string)
			if !ok || text == "" {
				continue
			}
			if field == "ISBN" {
				text = firstISBN(text)
			} else if field == "extra" {
				text = ExtraToCSL(text)
			}
			if len(text) > 1 && text[0] == '"' && text[len(text)-1] == '"' {
				text = text[1 : len(text)-1]
			}
			result[variable] = text
			break
		}
	}

	if itemType != "attachment" && itemType != "note" {
		primary := c.schema.primaryCreator[itemType]
		creators, _ := data["creators"].([]any)
		for _, rawCreator := range creators {
			creator, ok := rawCreator.(map[string]any)
			if !ok {
				continue
			}
			creatorType, _ := creator["creatorType"].(string)
			cslCreatorType, ok := c.schema.nameToCSL[creatorType]
			if !ok && creatorType == primary {
				cslCreatorType = "author"
			}
			if cslCreatorType == "" {
				continue
			}
			literal, _ := creator["name"].(string)
			lastName, _ := creator["lastName"].(string)
			firstName, _ := creator["firstName"].(string)
			fieldMode := numberOf(creator["fieldMode"])
			var name map[string]any
			switch {
			case literal != "":
				name = map[string]any{"literal": literal}
			case fieldMode == 1 && lastName != "" && firstName == "":
				name = map[string]any{"literal": lastName}
			case lastName != "" || firstName != "":
				name = map[string]any{"family": lastName, "given": firstName}
				family, _ := name["family"].(string)
				given, _ := name["given"].(string)
				if family != "" && given != "" {
					if len(family) > 1 && family[0] == '"' && family[len(family)-1] == '"' {
						name["family"] = family[1 : len(family)-1]
					} else {
						ParseParticles(name)
					}
				}
			default:
				continue
			}
			list, _ := result[cslCreatorType].([]any)
			result[cslCreatorType] = append(list, name)
		}
	}

	for _, variable := range c.schema.dateOrder {
		field := c.schema.dateFields[variable]
		value, ok := c.fieldValue(data, itemType, field)
		if !ok {
			continue
		}
		text, ok := value.(string)
		if !ok || text == "" {
			continue
		}
		result[variable] = c.dates.DateToCSL(text, field == "accessDate")
	}

	if note, ok := result["note"].(string); ok {
		result["note"] = c.applyExtraDates(note, result)
	}

	if !c.IncludeJournalArticleURL {
		switch itemType {
		case "journalArticle", "newspaperArticle", "magazineArticle":
			if pages, _ := data["pages"].(string); pages != "" {
				delete(result, "URL")
				delete(result, "accessed")
			}
		}
	}

	if itemType == "note" {
		if note, ok := data["note"].(string); ok && note != "" {
			result["title"] = noteToTitle(note)
		}
	}
	return result, nil
}

func (c *Converter) fieldValue(data map[string]any, itemType, field string) (any, bool) {
	name := field
	if field == "versionNumber" {
		name = "version"
	}
	if value, ok := data[name]; ok && !isEmpty(value) {
		return value, true
	}
	if specific := c.schema.specificField(itemType, name); specific != "" {
		if value, ok := data[specific]; ok && !isEmpty(value) {
			return value, true
		}
	}
	if specific := c.schema.specificField(itemType, field); specific != "" {
		if value, ok := data[field]; ok && !isEmpty(value) {
			return value, true
		}
	}
	return nil, false
}

func (c *Converter) applyExtraDates(note string, result map[string]any) string {
	lines := strings.Split(note, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		match := extraDateLineRe.FindStringSubmatch(line)
		if match == nil {
			if i == 0 {
				continue
			}
			break
		}
		if !extraDateVariables[match[1]] {
			continue
		}
		value := strings.TrimSpace(match[2])
		if quoted := quotedDateRe.FindStringSubmatch(value); quoted != nil {
			result[match[1]] = map[string]any{"literal": quoted[1]}
			lines[i] = ""
			continue
		}
		if parsed, ok := ParseEDTF(value); ok {
			result[match[1]] = edtfToCSL(parsed)
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

func itemID(item, data map[string]any) any {
	for _, source := range []map[string]any{item, data} {
		if key, ok := source["key"].(string); ok && key != "" {
			return key
		}
	}
	if id, ok := data["id"]; ok {
		return id
	}
	return ""
}

func isEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case float64:
		return typed == 0
	case int:
		return typed == 0
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	}
	return false
}

func numberOf(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case string:
		if typed == "1" {
			return 1
		}
	}
	return 0
}

func firstISBN(value string) string {
	match := isbnRe.FindString(value)
	if match == "" {
		return value
	}
	rest := value[len(match):]
	if rest != "" && rest[0] == '-' {
		return value
	}
	return match
}

func noteToTitle(text string) string {
	const maxTitleLength = 120
	original := text
	text = strings.TrimSpace(text)
	text = noteBlockRe.ReplaceAllString(text, "$1\n")
	text = noteBreakRe.ReplaceAllString(text, " ")
	text = htmlTagRe.ReplaceAllString(text, "")
	text = html.UnescapeString(text)
	text = multiSpaceRe.ReplaceAllString(text, " ")
	if noteOpenTagRe.MatchString(original) {
		text = strings.TrimSpace(text)
	}
	if utf8.RuneCountInString(text) > maxTitleLength {
		text = string([]rune(text)[:maxTitleLength])
	}
	if index := strings.Index(text, "\n"); index > -1 && index < maxTitleLength {
		text = text[:index]
	}
	return text
}
