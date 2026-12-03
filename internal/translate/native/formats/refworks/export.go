package refworks

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate/native"
)

var (
	rwPagesSplitRe = regexp.MustCompile(`(?s)(.+?)[\x{2D}\x{AD}\x{2010}-\x{2015}\x{2212}\x{2E3A}\x{2E3B}\s]+(.+)`)
	rwDateParser   *cite.DateParser
)

var rwExportOrderDefault = []string{
	"T1", "A1", "T2", "A2", "T3", "A3", "A4", "AB", "U1", "U2", "U3",
	"U4", "U5", "U6", "CN", "PP", "FD", "YR", "DO", "SL", "LL", "ED", "VO", "IS", "SP", "OP,",
	"JO", "LA", "CL", "PB", "SN", "ST", "UL", "RD", "LK", "NO", "K1",
}

var rwExportOrderBill = []string{
	"T1", "A1", "T2", "A2", "A3", "T3", "A4", "AB", "U1", "U2", "U3",
	"U4", "U5", "U6", "CN", "PP", "FD", "YR", "DO", "SL", "LL", "ED", "VO", "IS", "SP", "OP",
	"JO", "LA", "CL", "PB", "SN", "ST", "UL", "RD", "LK", "NO", "K1",
}

func strToDate(input string) (year string, month int, hasMonth bool, day int, hasDay bool, part string) {
	if rwDateParser == nil {
		rwDateParser, _ = cite.NewDateParser("en-US")
	}
	if rwDateParser == nil {
		return "", 0, false, 0, false, ""
	}
	d := rwDateParser.StrToDate(input)
	return d.Year, d.Month, d.HasMonth, d.Day, d.HasDay, d.Part
}

func exportAll(ctx context.Context, in native.ExportInput) (string, error) {
	var b strings.Builder
	for _, raw := range in.Items {
		item := legacyItem(raw)
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		typ := rwExportTypeMap[itemType]
		if typ == "" {
			typ = "Generic"
		}
		addTag(&b, "RT", []string{typ})

		order := rwExportOrderDefault
		if itemType == "bill" {
			order = rwExportOrderBill
		}
		for _, tag := range order {
			field := exportFields.first(itemType, tag)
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
					if toString(c["creatorType"]) != role {
						continue
					}
					name := toString(c["lastName"])
					if first := toString(c["firstName"]); first != "" {
						name += ", " + first
					}
					values = append(values, name)
				}
			case "notes":
				var notes []string
				for _, n := range listOf(item["notes"]) {
					note, _ := n.(map[string]any)
					text := toString(note["note"])
					text = strings.ReplaceAll(text, "\r\n", "\n")
					text = strings.ReplaceAll(text, "\r", "\n")
					notes = append(notes, strings.ReplaceAll(text, "\n", "\r\n"))
				}
				values = notes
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
				_, htmls, others := splitAttachments(item["attachments"])
				if len(parts) > 1 && parts[1] == "other" {
					group = others
				} else if len(parts) > 1 && parts[1] == "HTML" {
					group = htmls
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
				if tag == "SP" && toString(item[parts[0]]) != "" {
					if m := rwPagesSplitRe.FindStringSubmatch(trimJS(toString(item[parts[0]]))); m != nil {
						addTag(&b, "SP", []string{m[1]})
						addTag(&b, "OP", []string{m[2]})
						skip = true
					}
				}
				skip = true
			default:
				values = []string{toString(item[parts[0]])}
			}
			if skip {
				continue
			}

			switch tag {
			case "YR":
				year, _, _, _, _, _ := strToDate(toString(item[parts[0]]))
				if year != "" {
					values = []string{padLeft(year, 4)}
				} else {
					values = []string{toString(item[parts[0]])}
				}
			case "RD":
				year, month, hasMonth, day, hasDay, part := strToDate(toString(item[parts[0]]))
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
		b.WriteString("\r\n\r\n")
	}
	return b.String(), nil
}

func addTag(b *strings.Builder, tag string, values []string) {
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		b.WriteString(tag + " " + v + "\r\n")
	}
}

func padLeft(s string, width int) string {
	for len(s) < width {
		s = "0" + s
	}
	return s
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

func listOf(v any) []any {
	l, _ := v.([]any)
	return l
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
