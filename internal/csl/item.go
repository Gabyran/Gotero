package csl

import (
	"strconv"
	"strings"
)

var nameVariables = map[string]bool{
	"author": true, "chair": true, "collection-editor": true, "compiler": true,
	"composer": true, "container-author": true, "contributor": true, "curator": true,
	"director": true, "editor": true, "editorial-director": true, "editor-translator": true,
	"executive-producer": true, "guest": true, "host": true, "illustrator": true,
	"interviewer": true, "narrator": true, "organizer": true, "original-author": true,
	"performer": true, "producer": true, "recipient": true, "reviewed-author": true,
	"script-writer": true, "series-creator": true, "translator": true,
}

var dateVariables = map[string]bool{
	"accessed": true, "available-date": true, "event-date": true, "issued": true,
	"original-date": true, "submitted": true,
}

type nameValue struct {
	literal             string
	family              string
	given               string
	suffix              string
	droppingParticle    string
	nonDroppingParticle string
	commaSuffix         bool
	staticOrdering      bool
	reverseOrdering     bool
	isInstitution       bool
}

type datePart struct {
	year, month, day int
	hasYear          bool
	hasMonth         bool
	hasDay           bool
	season           int
}

type dateValue struct {
	literal  string
	circa    bool
	from     datePart
	to       datePart
	hasRange bool
}

type item struct {
	id     string
	typ    string
	fields map[string]string
	names  map[string][]*nameValue
	dates  map[string]*dateValue

	layoutLang string
}

func jsonString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case nil:
		return ""
	case []any:
		var parts []string
		for _, x := range t {
			if s := jsonString(x); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if s, ok := t["literal"]; ok {
			return jsonString(s)
		}
		if s, ok := t["part"]; ok {
			return jsonString(s)
		}
	}
	return ""
}

func newItem(raw map[string]any, parseNames bool) *item {
	it := &item{
		fields: map[string]string{},
		names:  map[string][]*nameValue{},
		dates:  map[string]*dateValue{},
	}
	for k, v := range raw {
		switch {
		case k == "id":
			it.id = jsonString(v)
		case k == "type":
			it.typ = jsonString(v)
		case nameVariables[k]:
			it.names[k] = parseNameList(v, parseNames)
		case dateVariables[k]:
			if d := parseDate(v); d != nil {
				it.dates[k] = d
			}
		default:
			it.fields[k] = jsonString(v)
		}
	}
	if v, ok := it.fields["shortTitle"]; ok {
		if _, exists := it.fields["title-short"]; !exists {
			it.fields["title-short"] = v
		}
	}
	it.parseNoteFields()
	if v, ok := it.fields["journalAbbreviation"]; ok {
		if _, exists := it.fields["container-title-short"]; !exists {
			it.fields["container-title-short"] = v
		}
	}
	return it
}

func (it *item) parseNoteFields() {
	note := it.fields["note"]
	if note == "" {
		return
	}
	lines := strings.Split(note, "\n")
	names := map[string][]*nameValue{}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		colon := strings.Index(trimmed, ":")
		if colon <= 0 {
			if i == 0 {
				continue
			}
			break
		}
		key := trimmed[:colon]
		val := strings.TrimSpace(trimmed[colon+1:])
		if val == "" {
			break
		}
		ok := true
		for _, r := range key {
			if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && r != '-' && r != '_' {
				ok = false
				break
			}
		}
		if !ok {
			if i == 0 {
				continue
			}
			break
		}
		if key == "type" {
			it.typ = val
			lines[i] = ""
			continue
		}
		if nameVariables[key] {
			if len(it.names[key]) == 0 && len(names[key]) == 0 {
				parts := strings.Split(val, "||")
				nv := &nameValue{}
				if len(parts) == 2 {
					nv.family = strings.TrimSpace(parts[0])
					nv.given = strings.TrimSpace(parts[1])
				} else {
					nv.literal = strings.TrimSpace(parts[0])
				}
				names[key] = append(names[key], nv)
			}
			lines[i] = ""
			continue
		}
		if dateVariables[key] {
			if _, exists := it.dates[key]; !exists {
				if d := parseEDTFDate(val); d != nil {
					it.dates[key] = d
				}
			}
			lines[i] = ""
			continue
		}
		if _, exists := it.fields[key]; !exists {
			it.fields[key] = val
			lines[i] = ""
		}
	}
	for key, list := range names {
		it.names[key] = list
	}
	it.fields["note"] = strings.TrimSpace(strings.Join(lines, "\n"))
}

func parseNameList(v any, parseNames bool) []*nameValue {
	var list []*nameValue
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			if nm := parseName(x); nm != nil {
				if parseNames {
					parseNameParticles(nm)
				}
				list = append(list, nm)
			}
		}
	case map[string]any:
		if nm := parseName(t); nm != nil {
			if parseNames {
				parseNameParticles(nm)
			}
			list = append(list, nm)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return list
}

func parseName(v any) *nameValue {
	m, ok := v.(map[string]any)
	if !ok {
		if s := jsonString(v); s != "" {
			return &nameValue{literal: s}
		}
		return nil
	}
	nv := &nameValue{
		literal:             jsonString(m["literal"]),
		family:              jsonString(m["family"]),
		given:               jsonString(m["given"]),
		suffix:              jsonString(m["suffix"]),
		droppingParticle:    jsonString(m["dropping-particle"]),
		nonDroppingParticle: jsonString(m["non-dropping-particle"]),
		isInstitution:       m["isInstitution"] == true || jsonString(m["isInstitution"]) == "true",
		staticOrdering:      m["static-ordering"] == true,
		reverseOrdering:     m["reverse-ordering"] == true,
		commaSuffix:         m["comma-suffix"] == true,
	}
	if nv.family == "" && nv.given == "" && nv.literal == "" {
		return nil
	}
	if nv.literal == "" && nv.family != "" && nv.given == "" && nv.isInstitution {
		nv.literal = nv.family
		nv.family = ""
	}
	return nv
}

func parseDate(v any) *dateValue {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	d := &dateValue{}
	if lit, ok := m["literal"]; ok {
		d.literal = jsonString(lit)
	}
	if c, ok := m["circa"]; ok {
		d.circa = c == true || jsonString(c) == "true"
		if n, err := strconv.Atoi(jsonString(c)); err == nil && n != 0 {
			d.circa = true
		}
	}
	if dpRaw, ok := m["date-parts"]; ok {
		if dp, ok := dpRaw.([]any); ok && len(dp) > 0 {
			d.from = parseDatePart(dp[0])
			if len(dp) > 1 {
				d.to = parseDatePart(dp[1])
				d.hasRange = true
			}
		}
	} else {
		if _, ok := m["year"]; ok {
			d.from = datePartFromMap(m, "")
		}
	}
	if s, ok := m["season"]; ok {
		d.from.season = parseSeason(s)
	}
	if d.literal == "" && !d.from.hasYear && !d.from.hasMonth && !d.from.hasDay && d.from.season == 0 {
		if raw := jsonString(m["raw"]); raw != "" {
			d.literal = raw
			return d
		}
		return nil
	}
	return d
}

func parseSeason(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		switch strings.ToLower(t) {
		case "spring":
			return 1
		case "summer":
			return 2
		case "autumn", "fall":
			return 3
		case "winter":
			return 4
		}
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return 0
}

func datePartFromMap(m map[string]any, suffix string) datePart {
	var dp datePart
	if v, ok := m["year"+suffix]; ok {
		if n, err := strconv.Atoi(jsonString(v)); err == nil && jsonString(v) != "" {
			dp.year = n
			dp.hasYear = true
		}
	}
	if v, ok := m["month"+suffix]; ok {
		if n, err := strconv.Atoi(jsonString(v)); err == nil && jsonString(v) != "" {
			dp.month = n
			dp.hasMonth = true
		}
	}
	if v, ok := m["day"+suffix]; ok {
		if n, err := strconv.Atoi(jsonString(v)); err == nil && jsonString(v) != "" {
			dp.day = n
			dp.hasDay = true
		}
	}
	return dp
}

func parseDatePart(v any) datePart {
	var dp datePart
	arr, ok := v.([]any)
	if !ok {
		return dp
	}
	names := []string{"year", "month", "day"}
	for i, x := range arr {
		if i >= len(names) {
			break
		}
		s := jsonString(x)
		if s == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			continue
		}
		switch i {
		case 0:
			if n != 0 {
				dp.year = n
				dp.hasYear = true
			}
		case 1:
			if n >= 13 && n <= 24 {
				dp.season = ((n - 13) % 4) + 1
				break
			}
			if n >= 1 && n <= 12 {
				dp.month = n
				dp.hasMonth = true
			}
		case 2:
			if n != 0 {
				dp.day = n
				dp.hasDay = true
			}
		}
	}
	return dp
}

func (it *item) field(name string) string {
	if it == nil {
		return ""
	}
	return it.fields[name]
}

func parseEDTFDate(raw string) *dateValue {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	d := &dateValue{}
	if strings.HasSuffix(raw, "~") || strings.HasSuffix(raw, "?") {
		d.circa = true
		raw = strings.TrimRight(raw, "~?")
	}
	parts := strings.SplitN(raw, "/", 2)
	from, ok := parseEDTFPart(parts[0])
	if !ok {
		return &dateValue{literal: raw}
	}
	d.from = from
	if len(parts) == 2 {
		if to, ok2 := parseEDTFPart(parts[1]); ok2 {
			d.to = to
			d.hasRange = true
		}
	}
	return d
}

func parseEDTFPart(s string) (datePart, bool) {
	s = strings.TrimSpace(strings.TrimRight(s, "~?"))
	if s == "" {
		return datePart{}, false
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	segs := strings.Split(s, "-")
	y, err := strconv.Atoi(segs[0])
	if err != nil {
		return datePart{}, false
	}
	if neg {
		y = -y
	}
	dp := datePart{year: y, hasYear: true}
	if len(segs) >= 2 {
		if m, err := strconv.Atoi(segs[1]); err == nil {
			if m >= 1 && m <= 12 {
				dp.month = m
				dp.hasMonth = true
			} else if m >= 21 && m <= 24 {
				dp.season = m - 20
			}
		}
	}
	if len(segs) >= 3 {
		if day, err := strconv.Atoi(segs[2]); err == nil && day >= 1 && day <= 31 {
			dp.day = day
			dp.hasDay = true
		}
	}
	return dp, true
}
