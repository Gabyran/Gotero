package csljson

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "bc03b4fe-436d-4a1f-ba59-de4d2d7a63f7"
	label    = "CSL JSON"
	target   = "json"
	priority = 100
)

var cslTypes = map[string]bool{
	"article": true, "article-journal": true, "article-magazine": true,
	"article-newspaper": true, "bill": true, "book": true, "broadcast": true,
	"chapter": true, "classic": true, "collection": true, "dataset": true,
	"document": true, "entry": true, "entry-dictionary": true,
	"entry-encyclopedia": true, "event": true, "figure": true, "graphic": true,
	"hearing": true, "interview": true, "legal_case": true, "legislation": true,
	"manuscript": true, "map": true, "motion_picture": true, "musical_score": true,
	"pamphlet": true, "paper-conference": true, "patent": true,
	"performance": true, "personal_communication": true, "periodical": true,
	"post": true, "post-weblog": true, "regulation": true, "report": true,
	"review": true, "review-book": true, "song": true, "speech": true,
	"standard": true, "thesis": true, "treaty": true, "webpage": true,
}

var sqlDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`)

var isoDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?$`)

var citationKeyRe = regexp.MustCompile(`(?i)(?:^|\n)citation key\s*:\s*([^\s]+)(?:\n|$)`)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importData,
		Export:   exportData,
	})
}

func parse(text string) any {
	var data any
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		return nil
	}
	return data
}

func detect(text string) bool {
	data := parse(text)
	if data == nil {
		return false
	}
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	for _, entry := range list {
		item, ok := entry.(map[string]any)
		if !ok {
			return false
		}
		itemType, _ := item["type"].(string)
		if !cslTypes[itemType] {
			return false
		}
	}
	return true
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	data := parse(in.Text)
	if data == nil {
		return nil, nil
	}
	list, ok := data.([]any)
	if !ok {
		list = []any{data}
	}
	out := &native.ImportOutput{}
	for _, entry := range list {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if _, ok := item["type"]; !ok {
			item["type"] = "article"
		}
		converted := fromCSL(item)
		out.Items = append(out.Items, native.APIJSON(converted)...)
	}
	return out, nil
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	converter, err := cite.NewConverter("")
	if err != nil {
		return "", err
	}
	converter.IncludeJournalArticleURL = true
	data := []any{}
	for _, item := range in.Items {
		prepared := item
		citationKey := ""
		if extra, ok := item["extra"].(string); ok && extra != "" {
			if match := citationKeyRe.FindStringSubmatch(extra); match != nil {
				citationKey = match[1]
				copied := translate.Item{}
				for key, value := range item {
					copied[key] = value
				}
				copied["extra"] = strings.TrimSpace(citationKeyRe.ReplaceAllString(extra, "\n"))
				prepared = copied
			}
		}
		cslItem, err := converter.ItemToCSL(map[string]any(prepared))
		if err != nil {
			return "", err
		}
		delete(cslItem, "id")
		fixAccessDate(cslItem, map[string]any(prepared))
		if version, ok := prepared["versionNumber"].(string); ok && version != "" {
			cslItem["version"] = version
		}
		if citationKey != "" {
			cslItem["id"] = citationKey
		}
		data = append(data, orderedCSLItem(cslItem, map[string]any(prepared)))
	}
	return string(encodeJSON(data)), nil
}

func orderedCSLItem(cslItem map[string]any, item map[string]any) jsonObj {
	s := schema()
	seen := map[string]bool{}
	out := jsonObj{}
	add := func(key string) {
		value, ok := cslItem[key]
		if !ok || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, jsonKV{key, cslValue(key, value)})
	}
	add("id")
	add("type")
	for _, variable := range s.textOrder {
		add(variable)
	}
	for _, variable := range creatorVariables(item) {
		add(variable)
	}
	for _, variable := range s.dateOrder {
		add(variable)
	}
	var rest []string
	for key := range cslItem {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	for _, key := range rest {
		add(key)
	}
	return out
}

func cslValue(key string, value any) any {
	s := schema()
	if s.isDateVariable(key) {
		return dateObject(value)
	}
	if s.isNameVariable(key) {
		return nameList(value)
	}
	return value
}

func creatorVariables(item map[string]any) []string {
	s := schema()
	itemType, _ := item["itemType"].(string)
	primary := native.Schema().PrimaryCreatorType(itemType)
	creators, _ := item["creators"].([]any)
	var out []string
	seen := map[string]bool{}
	for _, raw := range creators {
		creator, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		creatorType, _ := creator["creatorType"].(string)
		variable := s.creatorVariable(creatorType, primary)
		if variable == "" || seen[variable] {
			continue
		}
		seen[variable] = true
		out = append(out, variable)
	}
	return out
}

func fixAccessDate(cslItem map[string]any, item map[string]any) {
	value, ok := item["accessDate"].(string)
	if !ok || value == "" {
		return
	}
	if sqlDateRe.MatchString(value) || isoDateRe.MatchString(value) {
		return
	}
	cslItem["accessed"] = map[string]any{"literal": ""}
}
