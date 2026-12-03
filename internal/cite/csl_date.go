package cite

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	quotedDateRe       = regexp.MustCompile(`^["“](.+)["”]$`)
	sqlDateRe          = regexp.MustCompile(`^-?[0-9]{4}-(0[1-9]|10|11|12)-(0[1-9]|[1-2][0-9]|30|31)$`)
	sqlDateTimeRe      = regexp.MustCompile(`^-?[0-9]{4}-(0[1-9]|10|11|12)-(0[1-9]|[1-2][0-9]|30|31) ([0-1][0-9]|2[0-3]):([0-5][0-9]):([0-5][0-9])$`)
	sqlDateTimeNoSecRe = regexp.MustCompile(`^-?[0-9]{4}-(0[1-9]|10|11|12)-(0[1-9]|[1-2][0-9]|30|31) ([0-1][0-9]|2[0-3]):([0-5][0-9])$`)
	isoDateRe          = regexp.MustCompile(`^([0-9]{4})(-([0-9]{2})(-([0-9]{2})(T([0-9]{2}):([0-9]{2})(:([0-9]{2})(\.([0-9]+))?)?(Z|(([-+])([0-9]{2}):([0-9]{2})))?)?)?)?$`)
)

func isSQLDate(value string) bool {
	return sqlDateRe.MatchString(value)
}

func isISODate(value string) bool {
	return isoDateRe.MatchString(value)
}

func dateToSQL(value time.Time, utc bool) string {
	if utc {
		value = value.UTC()
	} else {
		value = value.Local()
	}
	return value.Format("2006-01-02 15:04:05")
}

func parseSQLDate(value string, utc bool) (time.Time, bool) {
	if !isSQLDate(value) && !sqlDateTimeRe.MatchString(value) && !sqlDateTimeNoSecRe.MatchString(value) {
		return time.Time{}, false
	}
	datePart, timePart, hasTime := strings.Cut(value, " ")
	dateBits := strings.Split(datePart, "-")
	if len(dateBits) != 3 {
		return time.Time{}, false
	}
	year, err1 := strconv.Atoi(dateBits[0])
	month, err2 := strconv.Atoi(dateBits[1])
	day, err3 := strconv.Atoi(dateBits[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return time.Time{}, false
	}
	hour, minute, second := 0, 0, 0
	if hasTime {
		bits := strings.Split(timePart, ":")
		if len(bits) < 2 {
			return time.Time{}, false
		}
		hour, err1 = strconv.Atoi(bits[0])
		minute, err2 = strconv.Atoi(bits[1])
		if err1 != nil || err2 != nil {
			return time.Time{}, false
		}
		if len(bits) > 2 {
			second, err3 = strconv.Atoi(bits[2])
			if err3 != nil {
				return time.Time{}, false
			}
		}
	}
	location := time.Local
	if utc {
		location = time.UTC
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, location), true
}

func parseISO(value string) (time.Time, bool) {
	if !isISODate(value) {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func (p *DateParser) normalizeAccessDate(value string) string {
	if isSQLDate(value) {
		return value
	}
	parsed, ok := parseISO(value)
	if !ok {
		return value
	}
	sql := dateToSQL(parsed, true)
	local, ok := parseSQLDate(sql, true)
	if !ok {
		return value
	}
	return dateToSQL(local, false)
}

func edtfToCSL(parsed *EDTFDate) map[string]any {
	convert := func(parts EDTFParts) []any {
		out := []any{parts.Year}
		if parts.HasMonth {
			out = append(out, parts.Month+1)
			if parts.HasDay {
				out = append(out, parts.Day)
			}
		}
		return out
	}
	dateParts := []any{convert(parsed.Begin)}
	if parsed.End != nil {
		dateParts = append(dateParts, convert(*parsed.End))
	}
	result := map[string]any{"date-parts": dateParts}
	if parsed.Circa {
		result["circa"] = true
	}
	return result
}

func (p *DateParser) DateToCSL(value string, accessDate bool) map[string]any {
	if accessDate {
		value = p.normalizeAccessDate(value)
	}
	if !accessDate {
		if match := quotedDateRe.FindStringSubmatch(strings.TrimSpace(value)); match != nil {
			return map[string]any{"literal": match[1]}
		}
		if parsed, ok := ParseEDTF(value); ok {
			return edtfToCSL(parsed)
		}
		if LooksLikeEDTF(value) {
			return map[string]any{"literal": value}
		}
	}
	date := p.StrToDate(value)
	if date.Year == "" {
		return map[string]any{"literal": value}
	}
	parts := []any{date.Year}
	if year, ok := ParseEraYear(date.Year); ok {
		parts[0] = year
	}
	if date.HasMonth {
		parts = append(parts, date.Month+1)
		if date.Day != 0 {
			parts = append(parts, date.Day)
		}
	}
	result := map[string]any{"date-parts": []any{parts}}
	if date.Part != "" && !date.HasMonth {
		result["season"] = date.Part
	}
	return result
}
