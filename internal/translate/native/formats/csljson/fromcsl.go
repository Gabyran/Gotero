package csljson

import (
	"gotero/internal/translate/native"
)

func fromCSL(cslItem map[string]any) map[string]any {
	s := schema()
	table := native.Schema()
	itemType := zoteroType(cslItem)
	item := map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
	}
	if value, ok := cslItem["id"]; ok {
		item["itemID"] = value
	}

	switch itemType {
	case "audioRecording", "presentation", "videoRecording":
		if value, ok := cslItem["event-place"]; ok {
			cslItem = cloneObject(cslItem)
			cslItem["publisher-place"] = value
			delete(cslItem, "event-place")
		}
	}

	for _, variable := range s.textOrder {
		value, ok := cslItem[variable]
		if !ok {
			continue
		}
		for _, field := range s.text[variable] {
			if table.FieldForBase(itemType, field) == "" {
				continue
			}
			item[field] = value
			break
		}
	}

	done := map[string]bool{}
	for _, creatorType := range s.namesOrder {
		cslCreatorType := s.names[creatorType]
		if cslCreatorType == "" || done[cslCreatorType] {
			continue
		}
		done[cslCreatorType] = true
		value, ok := cslItem[cslCreatorType]
		if !ok {
			continue
		}
		role := creatorType
		if !table.ValidCreatorType(itemType, role) {
			role = table.PrimaryCreatorType(itemType)
		}
		list, _ := value.([]any)
		for _, raw := range list {
			creator := map[string]any{}
			entry, _ := raw.(map[string]any)
			family, _ := entry["family"].(string)
			given, _ := entry["given"].(string)
			literal, _ := entry["literal"].(string)
			switch {
			case family != "" || given != "":
				creator["lastName"] = family
				creator["firstName"] = given
			case literal != "":
				creator["lastName"] = literal
				creator["fieldMode"] = 1
			default:
				continue
			}
			creator["creatorType"] = role
			item["creators"] = append(item["creators"].([]any), creator)
		}
	}

	for _, variable := range s.dateOrder {
		value, ok := cslItem[variable]
		if !ok {
			continue
		}
		field := s.date[variable]
		if table.FieldForBase(itemType, field) == "" {
			continue
		}
		date := cslDateValue(variable, value)
		if date == "" {
			continue
		}
		item[field] = date
	}
	return item
}

func cslDateValue(variable string, value any) string {
	cslDate, ok := value.(map[string]any)
	if !ok {
		text, _ := stringValueOf(value)
		return text
	}
	literal, _ := cslDate["literal"].(string)
	raw, _ := cslDate["raw"].(string)
	if literal != "" || raw != "" {
		date := literal
		if date == "" {
			date = raw
		}
		return date
	}
	parts := parseDateParts(cslDate)
	if !parts.hasYear {
		return ""
	}
	if variable == "accessed" {
		return dateToSQL(parts)
	}
	formatted := formatDate(parts)
	if parts.month == 0 {
		return formatted
	}
	return formatted
}

func zoteroType(cslItem map[string]any) string {
	s := schema()
	cslType, _ := cslItem["type"].(string)
	has := func(keys ...string) bool {
		for _, key := range keys {
			if value, ok := cslItem[key]; ok && !isEmptyValue(value) {
				return true
			}
		}
		return false
	}
	switch cslType {
	case "bill":
		if has("publisher", "number-of-volumes") {
			return "hearing"
		}
	case "broadcast":
		if has("archive", "archive_location", "container-title", "event-place", "publisher", "publisher-place", "source") {
			if has("author") && has("director") {
				return "radioBroadcast"
			}
			return "tvBroadcast"
		}
	case "book":
		if has("version") {
			return "computerProgram"
		}
	case "song":
		if has("number") {
			return "podcast"
		}
	case "motion_picture":
		if has("collection-title", "volume", "number-of-volumes", "ISBN") {
			return "videoRecording"
		}
	}
	if types := s.zoteroTypes(cslType); len(types) > 0 {
		return types[0]
	}
	return "document"
}

func cloneObject(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
