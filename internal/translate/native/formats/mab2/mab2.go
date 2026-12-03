package mab2

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate/native"
)

const formatID = "91acf493-0de7-4473-8b62-89fd141e6c74"

const (
	fieldTerminator  = "\x1E"
	recordTerminator = "\x1D"
	subfieldDelim    = "\x1F"
)

var mab2LeaderRe = regexp.MustCompile(`^[0-9]{3}[a-z ]{2}[a-z ]{3}$`)

type field struct {
	indicators string
	value      string
}

type record struct {
	leader             string
	indicatorLength    int
	subfieldCodeLength int
	fields             map[int][]field
}

func newRecord() *record {
	return &record{
		indicatorLength:    2,
		subfieldCodeLength: 2,
		fields:             map[int][]field{},
	}
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

func (r *record) importBinary(text string) {
	directory := text
	if i := strings.Index(text, fieldTerminator); i >= 0 {
		directory = text[:i]
	}
	if len(directory) > 24 {
		r.leader = directory[:24]
		directory = directory[24:]
	} else {
		r.leader = directory
		directory = ""
	}
	if len(r.leader) >= 12 {
		if n := atoi(r.leader[10:11]); n > 0 {
			r.indicatorLength = n
		}
		if n := atoi(r.leader[11:12]); n > 0 {
			r.subfieldCodeLength = n
		}
	}
	baseAddress := 0
	if len(r.leader) >= 17 {
		baseAddress = atoi(r.leader[12:17])
	}
	content := ""
	if baseAddress > 0 && baseAddress < len(text) {
		content = text[baseAddress:]
	} else if baseAddress == 0 {
		content = text
	}
	for i := 0; i+12 <= len(directory); i += 12 {
		tag := atoi(directory[i : i+3])
		length := atoi(directory[i+3 : i+7])
		position := atoi(directory[i+7 : i+12])
		if position < 0 || position > len(content) || length <= 0 {
			continue
		}
		end := position + length
		if end > len(content) {
			end = len(content)
		}
		chunk := content[position:end]
		indicatorEnd := r.indicatorLength
		if indicatorEnd > len(chunk) {
			indicatorEnd = len(chunk)
		}
		value := ""
		if len(chunk) > r.indicatorLength {
			value = chunk[r.indicatorLength:]
			if value != "" {
				value = value[:len(value)-1]
			}
			value = strings.ReplaceAll(value, "\x00", "")
		}
		r.fields[tag] = append(r.fields[tag], field{indicators: chunk[:indicatorEnd], value: value})
	}
}

func (r *record) getFieldSubfields(tag int) []map[string]string {
	fields := r.fields[tag]
	out := make([]map[string]string, 0, len(fields))
	codeLen := r.subfieldCodeLength - 1
	if codeLen < 1 {
		codeLen = 1
	}
	for _, f := range fields {
		entry := map[string]string{}
		parts := strings.Split(f.value, subfieldDelim)
		if len(parts) == 1 {
			entry["?"] = f.value
			out = append(out, entry)
			continue
		}
		for _, part := range parts {
			if part == "" || len(part) < codeLen {
				continue
			}
			code := part[:codeLen]
			if _, exists := entry[code]; !exists {
				entry[code] = part[codeLen:]
			}
		}
		out = append(out, entry)
	}
	return out
}

func (r *record) associate(item map[string]any, fieldNo int, part, name string, transform func(string) string) {
	for _, f := range r.getFieldSubfields(fieldNo) {
		value := ""
		for i := 0; i < len(part); i++ {
			v := f[part[i:i+1]]
			if v == "" {
				continue
			}
			if value == "" {
				value = v
			} else {
				value += " " + v
			}
		}
		if value == "" {
			continue
		}
		value = clean(value)
		if transform != nil {
			value = transform(value)
		}
		if value == "" {
			continue
		}
		item[name] = value
		return
	}
}

func (r *record) associateTags(item map[string]any, fieldNo int, part string) {
	for _, f := range r.getFieldSubfields(fieldNo) {
		for i := 0; i < len(part); i++ {
			if v := f[part[i:i+1]]; v != "" {
				list, _ := item["tags"].([]any)
				item["tags"] = append(list, cleanTag(v))
			}
		}
	}
}

func (r *record) translate(item map[string]any) {
	itemType := "book"
	if r.leader != "" && len(r.leader) > 6 {
		switch r.leader[6:7] {
		case "g":
			itemType = "film"
		case "k", "e", "f":
			itemType = "artwork"
		case "t":
			itemType = "manuscript"
		}
	}
	item["itemType"] = itemType

	for tag := 100; tag <= 196; tag++ {
		subfields := r.getFieldSubfields(tag)
		if len(subfields) == 0 {
			continue
		}
		authorField := "a"
		name := subfields[0]["a"]
		if name == "" {
			name = subfields[0]["p"]
			authorField = "p"
		}
		authType := subfields[0]["b"]
		for _, f := range subfields {
			value := f[authorField]
			if value == "" {
				continue
			}
			list, _ := item["creators"].([]any)
			item["creators"] = append(list, authorMab(clean(value), authType))
			break
		}
	}

	if v, _ := item["language"].(string); v == "" {
		r.associate(item, 37, "a", "language", nil)
	}
	for _, f := range r.getFieldSubfields(200) {
		value := clean(f["a"])
		if value == "" {
			continue
		}
		list, _ := item["creators"].([]any)
		item["creators"] = append(list, corpAuthor(value))
	}
	if v, _ := item["title"].(string); v == "" {
		r.associate(item, 331, "a", "title", nil)
	}
	r.associate(item, 304, "a", "extra", nil)
	if fields := r.getFieldSubfields(335); len(fields) > 0 {
		title, _ := item["title"].(string)
		item["title"] = title + ": " + fields[0]["a"]
	}
	if v, _ := item["edition"].(string); v == "" {
		r.associate(item, 403, "a", "edition", nil)
	}
	if v, _ := item["place"].(string); v == "" {
		r.associate(item, 410, "a", "place", nil)
	}
	if v, _ := item["publisher"].(string); v == "" {
		r.associate(item, 412, "a", "publisher", nil)
	}
	if v, _ := item["title"].(string); v == "" {
		r.associate(item, 1300, "a", "title", nil)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 425, "a", "date", pullNumber)
	}
	if v, _ := item["pages"].(string); v == "" {
		r.associate(item, 433, "a", "pages", pullNumber)
	}
	if v, _ := item["series"].(string); v == "" {
		r.associate(item, 451, "a", "series", nil)
	}
	r.associate(item, 501, "a", "extra", nil)
	r.associate(item, 519, "a", "extra", nil)
	if v, _ := item["edition"].(string); v == "" {
		r.associate(item, 523, "a", "edition", nil)
	}
	if v, _ := item["ISBN"].(string); v == "" {
		r.associate(item, 540, "a", "ISBN", pullISBN)
	}
	if v, _ := item["date"].(string); v == "" {
		r.associate(item, 595, "a", "date", pullNumber)
	}
	if v, _ := item["url"].(string); v == "" {
		r.associate(item, 655, "u", "url", nil)
	}

	for _, tag := range []int{902, 907, 912, 917, 922, 927, 932, 937, 942} {
		r.associateTags(item, tag, "acfgpkstz")
	}
}

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "MAB2",
		Target:   "mab2",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	if len(text) < 8 {
		return false
	}
	return mab2LeaderRe.MatchString(text[:8])
}

func Parse(text string) []map[string]any {
	items := []map[string]any{}
	parts := strings.Split(text, recordTerminator)
	if len(parts) <= 1 {
		return items
	}
	for _, part := range parts[:len(parts)-1] {
		if part == "" {
			continue
		}
		rec := newRecord()
		rec.importBinary(part)
		item := map[string]any{
			"creators": []any{},
			"tags":     []any{},
			"notes":    []any{},
		}
		rec.translate(item)
		items = append(items, item)
	}
	return items
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	return &native.ImportOutput{Items: native.APIJSONAll(Parse(in.Text))}, nil
}
