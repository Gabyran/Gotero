package bibmerge

import (
	"slices"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/zschema"
)

var ignoredFields = map[string]bool{
	"accessDate": true, "libraryCatalog": true, "citationKey": true, "extra": true, "title": true,
}

var fieldOrder = []string{
	"title", "creators", "publicationTitle", "conferenceName", "eventPlace", "date", "volume", "issue", "pages",
	"publisher", "place", "series", "seriesNumber", "edition", "journalAbbreviation", "DOI", "ISBN", "ISSN", "url",
}

var homelessLabels = map[string]string{
	"publicationTitle": "container-title",
	"conferenceName":   "event-title",
	"eventPlace":       "event-place",
	"place":            "publisher-place",
	"publisher":        "publisher",
	"pages":            "page",
	"volume":           "volume",
	"issue":            "issue",
	"series":           "collection-title",
	"seriesNumber":     "collection-number",
	"edition":          "edition",
	"DOI":              "DOI",
	"ISBN":             "ISBN",
	"ISSN":             "ISSN",
}

var fieldForLabel = map[string]string{
	"event-place": "eventPlace",
	"doi":         "DOI",
	"pmid":        "PMID",
	"pmcid":       "PMCID",
}

type incomingValue struct {
	field string
	value string
}

func compare(schema *zschema.Schema, current, next connector.ItemData, takenKeys map[string]bool) []Change {
	values, lines := incomingValues(schema, current.ItemType, next)
	var changes []Change
	for _, v := range values {
		base := baseField(schema, current.ItemType, v.field)
		old, inExtra := currentValue(current, v.field, base)
		if equalValues(base, old, v.value) {
			continue
		}
		if inExtra {
			changes = append(changes, Change{Field: "extra", Label: homelessLabels[base], Old: old, New: v.value})
			continue
		}
		changes = append(changes, Change{Field: v.field, Old: old, New: v.value})
	}
	changes = append(changes, compareCreators(current.Creators, next.Creators)...)
	slices.SortStableFunc(changes, func(a, b Change) int {
		return fieldRank(schema, current.ItemType, a.Field) - fieldRank(schema, current.ItemType, b.Field)
	})
	if key := citationKey(next); key != "" && citationKey(current) == "" && !takenKeys[key] {
		changes = append(changes, Change{Field: "citationKey", New: strings.TrimSpace(next.Field("citationKey"))})
		takenKeys[key] = true
	}
	return append(changes, compareExtra(current, lines)...)
}

func fieldRank(schema *zschema.Schema, itemType, field string) int {
	if i := slices.Index(fieldOrder, baseField(schema, itemType, field)); i >= 0 {
		return i
	}
	return len(fieldOrder)
}

func baseField(schema *zschema.Schema, itemType, field string) string {
	if base := schema.BaseField(itemType, field); base != "" {
		return base
	}
	return field
}

func incomingValues(schema *zschema.Schema, targetType string, next connector.ItemData) ([]incomingValue, []extraLine) {
	var values []incomingValue
	var lines []extraLine
	place := func(field, value string) bool {
		value = strings.TrimSpace(value)
		target := field
		if !schema.ValidField(targetType, field) {
			target = schema.FieldForBase(targetType, baseField(schema, next.ItemType, field))
		}
		if target == "" {
			return false
		}
		for _, v := range values {
			if v.field == target {
				return true
			}
		}
		values = append(values, incomingValue{field: target, value: value})
		return true
	}
	place("title", next.Title)
	for _, field := range schema.Fields(next.ItemType) {
		value := strings.TrimSpace(next.Field(field))
		if ignoredFields[field] || value == "" || place(field, value) {
			continue
		}
		if label := homelessLabels[baseField(schema, next.ItemType, field)]; label != "" {
			lines = append(lines, extraLine{label: label, value: value})
		}
	}
	for _, line := range parseExtra(next.Field("extra")) {
		if field := fieldForLabel[strings.ToLower(line.label)]; field != "" && schema.ValidField(targetType, field) {
			place(field, line.value)
			continue
		}
		lines = append(lines, line)
	}
	return slices.DeleteFunc(values, func(v incomingValue) bool { return v.value == "" }), lines
}

func currentValue(current connector.ItemData, field, base string) (string, bool) {
	if value := strings.TrimSpace(current.Field(field)); value != "" {
		return cite.MultipartToStr(value), false
	}
	if label := homelessLabels[base]; label != "" {
		if value, ok := extraValue(current.Field("extra"), label); ok && value != "" {
			return value, true
		}
	}
	return "", false
}

func compareExtra(current connector.ItemData, lines []extraLine) []Change {
	var changes []Change
	extra := current.Field("extra")
	for _, line := range lines {
		if line.label == "" {
			if !hasExtraLine(extra, line.value) {
				changes = append(changes, Change{Field: "extra", New: line.value})
			}
			continue
		}
		old, ok := extraValue(extra, line.label)
		if ok && old != "" {
			if normalText(old) != normalText(line.value) {
				changes = append(changes, Change{Field: "extra", Label: line.label, Old: old, New: line.value})
			}
			continue
		}
		if recordedElsewhere(current, line.value) {
			continue
		}
		changes = append(changes, Change{Field: "extra", Label: line.label, New: line.value})
	}
	return changes
}

func recordedElsewhere(current connector.ItemData, value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) < 5 {
		return false
	}
	for field := range current.Extra {
		if field != "extra" && field != "abstractNote" && strings.Contains(strings.ToLower(current.Field(field)), value) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(current.URL), value)
}

func compareCreators(current, next []connector.Creator) []Change {
	var changes []Change
	for _, role := range creatorRoles(next) {
		old, new := ofRole(current, role), ofRole(next, role)
		if sameCreators(old, new) {
			continue
		}
		changes = append(changes, Change{
			Field: "creators", Label: role, Old: creatorsText(old), New: creatorsText(new), creators: new,
		})
	}
	return changes
}

func creatorRoles(creators []connector.Creator) []string {
	var roles []string
	for _, c := range creators {
		if !slices.Contains(roles, c.CreatorType) {
			roles = append(roles, c.CreatorType)
		}
	}
	return roles
}

func ofRole(creators []connector.Creator, role string) []connector.Creator {
	var out []connector.Creator
	for _, c := range creators {
		if c.CreatorType == role {
			out = append(out, c)
		}
	}
	return out
}

func replaceRole(current []connector.Creator, role string, next []connector.Creator) []connector.Creator {
	var out []connector.Creator
	placed := false
	for _, c := range current {
		if c.CreatorType != role {
			out = append(out, c)
			continue
		}
		if !placed {
			out = append(out, next...)
			placed = true
		}
	}
	if !placed {
		out = append(out, next...)
	}
	return out
}

func creatorsText(creators []connector.Creator) string {
	names := make([]string, 0, len(creators))
	for _, c := range creators {
		switch {
		case c.Name != "":
			names = append(names, c.Name)
		case c.FirstName == "":
			names = append(names, c.LastName)
		default:
			names = append(names, c.LastName+", "+c.FirstName)
		}
	}
	return strings.Join(names, "; ")
}
