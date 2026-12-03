package ris

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
)

var pagesSplitRe = regexp.MustCompile(`(?s)(.+?)[\x{2D}\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}\s]+(.+)`)

const newLineChar = "\r\n"

func exportAll(ctx context.Context, in native.ExportInput) (string, error) {
	var b strings.Builder
	exportNotes := truthy(in.Options["exportNotes"])
	for _, raw := range in.Items {
		item := legacyItem(raw)
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		typ := risExportTypeMap[itemType]
		if typ == "" {
			typ = "GEN"
		}
		addTag(&b, "TY", []string{typ})

		pdfs, htmls, others := splitAttachments(item["attachments"])

		order := exportOrderDefault
		if itemType == "bill" {
			order = exportOrderBill
		}
		for _, tag := range order {
			field := exportFields.getField(itemType, tag)
			if field == "" {
				continue
			}
			parts := strings.Split(field, "/")
			var values []string
			skip := false
			switch parts[0] {
			case "creators":
				role := ""
				if len(parts) > 1 {
					role = parts[1]
				}
				for _, c := range creatorsOf(item) {
					typeName, _ := c["creatorType"].(string)
					if typeName != role {
						continue
					}
					name := toString(c["lastName"])
					if first := toString(c["firstName"]); first != "" {
						name += ", " + first
					}
					values = append(values, name)
				}
			case "notes":
				if exportNotes {
					var notes []string
					for _, n := range listOf(item["notes"]) {
						note, _ := n.(map[string]any)
						text := toString(note["note"])
						text = strings.ReplaceAll(text, "\r\n", "\n")
						text = strings.ReplaceAll(text, "\r", "\n")
						notes = append(notes, strings.ReplaceAll(text, "\n", "\r\n"))
					}
					values = notes
				}
			case "tags":
				var tags []string
				for _, t := range listOf(item["tags"]) {
					switch v := t.(type) {
					case map[string]any:
						tags = append(tags, toString(v["tag"]))
					case string:
						tags = append(tags, v)
					}
				}
				values = []string{strings.Join(tags, ",")}
			case "attachments":
				var group []any
				switch {
				case len(parts) > 1 && parts[1] == "PDF":
					group = pdfs
				case len(parts) > 1 && parts[1] == "HTML":
					group = htmls
				default:
					group = others
				}
				for _, a := range group {
					att, _ := a.(map[string]any)
					if path := toString(att["defaultPath"]); path != "" {
						values = append(values, path)
					} else {
						values = append(values, toString(att["url"]))
					}
				}
			case "pages":
				if tag == "SP" {
					pages := toString(item[parts[0]])
					if pages == "" {
						skip = true
						break
					}
					if m := pagesSplitRe.FindStringSubmatch(strings.TrimSpace(pages)); m != nil {
						addTag(&b, "SP", []string{m[1]})
						addTag(&b, "EP", []string{m[2]})
						skip = true
						break
					}
					values = []string{pages}
				} else {
					skip = true
				}
			default:
				values = []string{toString(item[parts[0]])}
			}
			if skip {
				continue
			}

			switch tag {
			case "PY":
				year, _, _, _, _, _ := dateParse(toString(item[parts[0]]))
				if year != "" {
					values = []string{padLeft(year, 4)}
				} else {
					values = []string{toString(item[parts[0]])}
				}
			case "Y2", "DA":
				year, month, hasMonth, day, hasDay, part := dateParse(toString(item[parts[0]]))
				if year != "" {
					monthText := ""
					if hasMonth {
						monthText = padLeft(itoa(month+1), 2)
					}
					dayText := ""
					if hasDay {
						dayText = padLeft(itoa(day), 2)
					}
					values = []string{padLeft(year, 4) + "/" + monthText + "/" + dayText + "/" + part}
				} else {
					values = []string{toString(item[parts[0]])}
				}
			}
			addTag(&b, tag, values)
		}
		b.WriteString("ER  - " + newLineChar + newLineChar)
	}
	return b.String(), nil
}

func addTag(b *strings.Builder, tag string, values []string) {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		b.WriteString(tag + "  - " + v + newLineChar)
	}
}

func toString(v any) string {
	s, _ := v.(string)
	return s
}

func listOf(v any) []any {
	l, _ := v.([]any)
	return l
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func splitAttachments(v any) (pdfs, htmls, others []any) {
	for _, a := range listOf(v) {
		att, _ := a.(map[string]any)
		switch toString(att["mimeType"]) {
		case "application/pdf":
			pdfs = append(pdfs, a)
		case "text/html":
			htmls = append(htmls, a)
		default:
			others = append(others, a)
		}
	}
	return
}

func creatorsOf(item map[string]any) []map[string]any {
	var out []map[string]any
	for _, c := range listOf(item["creators"]) {
		if m, ok := c.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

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
