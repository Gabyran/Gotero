package csljson

import (
	"strconv"
	"strings"
)

var longMonths = []string{
	"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December",
}

func lpad(value any, pad string, length int) string {
	text := toText(value)
	for len(text) < length {
		text = pad + text
	}
	return text
}

func toText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}

type dateParts struct {
	year    any
	month   int
	day     int
	season  string
	hasYear bool
}

func parseDateParts(cslDate map[string]any) dateParts {
	var out dateParts
	if season, ok := cslDate["season"].(string); ok {
		out.season = season
	}
	parts, _ := cslDate["date-parts"].([]any)
	if len(parts) == 0 {
		return out
	}
	first, _ := parts[0].([]any)
	if len(first) > 0 && !isEmptyValue(first[0]) {
		out.year = first[0]
		out.hasYear = true
	}
	if len(first) > 1 && !isEmptyValue(first[1]) {
		out.month = intValue(first[1])
	}
	if len(first) > 2 && !isEmptyValue(first[2]) {
		out.day = intValue(first[2])
	}
	return out
}

func isEmptyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case float64:
		return typed == 0
	case int:
		return typed == 0
	}
	return false
}

func intValue(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case string:
		parsed, err := strconv.Atoi(typed)
		if err != nil {
			return 0
		}
		return parsed
	}
	return 0
}

func formatDate(parts dateParts) string {
	var builder strings.Builder
	if parts.season != "" {
		builder.WriteString(parts.season)
		builder.WriteString(" ")
	}
	if parts.month > 0 && parts.month <= len(longMonths) {
		builder.WriteString(longMonths[parts.month-1])
		if parts.day != 0 {
			builder.WriteString(" ")
			builder.WriteString(strconv.Itoa(parts.day))
			builder.WriteString(", ")
		} else {
			builder.WriteString(" ")
		}
	}
	if parts.hasYear {
		builder.WriteString(toText(parts.year))
	}
	return builder.String()
}

func dateToSQL(parts dateParts) string {
	if !parts.hasYear {
		return ""
	}
	date := lpad(parts.year, "0", 4)
	if parts.month != 0 {
		date += "-" + lpad(parts.month, "0", 2)
		if parts.day != 0 {
			date += "-" + lpad(parts.day, "0", 2)
		}
	}
	return date
}

func stringValueOf(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case bool:
		return "true", typed
	}
	return "", false
}
