package refworks

import "gotero/internal/translate/native"

func legacyItem(item map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range item {
		out[k] = v
	}
	itemType, _ := out["itemType"].(string)
	schema := native.Schema()
	bases := make([][2]string, 0, len(out))
	for field := range out {
		base := schema.BaseField(itemType, field)
		if base == "" || base == field {
			continue
		}
		bases = append(bases, [2]string{base, field})
	}
	for _, pair := range bases {
		out[pair[0]] = item[pair[1]]
	}
	delete(out, "version")
	if vn, ok := out["versionNumber"].(string); ok && vn != "" {
		out["version"] = vn
		delete(out, "versionNumber")
	}
	if list, ok := out["creators"].([]any); ok {
		converted := make([]any, 0, len(list))
		for _, c := range list {
			if m, ok := c.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					copied := map[string]any{}
					for k, v := range m {
						copied[k] = v
					}
					copied["fieldMode"] = 1
					copied["lastName"] = name
					copied["firstName"] = ""
					delete(copied, "name")
					converted = append(converted, copied)
					continue
				}
			}
			converted = append(converted, c)
		}
		out["creators"] = converted
	} else {
		out["creators"] = []any{}
	}
	out["sourceItemKey"] = out["parentItem"]
	if _, ok := out["tags"]; !ok || out["tags"] == nil {
		out["tags"] = []any{}
	}
	if _, ok := out["attachments"]; !ok || out["attachments"] == nil {
		out["attachments"] = []any{}
	}
	if _, ok := out["notes"]; !ok || out["notes"] == nil {
		out["notes"] = []any{}
	}
	return out
}
