package cite

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	bceMarker = `B\.?\s?C\.?(?:\s?E\.?)?`
	ceMarker  = `C\.?\s?E\.?|A\.?\s?D\.?`
)

var (
	circaPrefixRe  = regexp.MustCompile(`(?i)^(?:~|circa |ca\.? ?|c\. ?|about |around )\s*`)
	bceMarkerRe    = regexp.MustCompile(`(?i)^` + bceMarker + `$`)
	eraYearRe      = regexp.MustCompile(`(?i)^(?:(` + ceMarker + `)\s*)?([0-9]{1,4})(?:\s*(` + bceMarker + `|` + ceMarker + `))?$`)
	eraRangeRe     = regexp.MustCompile(`(?i)^(?:(` + ceMarker + `)\s*)?([0-9]{1,4})(?:\s*(` + bceMarker + `|` + ceMarker + `))?\s*-\s*([0-9]{1,4})(?:\s*(` + bceMarker + `|` + ceMarker + `))?$`)
	eraMarkerRe    = regexp.MustCompile(`(?i)[0-9]\s*(?:` + bceMarker + `|` + ceMarker + `)|(?:` + ceMarker + `)\s*[0-9]`)
	negativeYearRe = regexp.MustCompile(`(?:^|/)-[0-9]`)
	eraMarkersRe   = regexp.MustCompile(`(?i)` + bceMarker + `|` + ceMarker)
	edtfCharsRe    = regexp.MustCompile(`(?i)^[-0-9T:+Z~?%/\s.]*$`)
	edtfShapeRe    = regexp.MustCompile(`^-?[0-9]{4}[-0-9~?%]*(?:/-?[0-9]{4}[-0-9~?%]*)?$`)
	edtfStartRe    = regexp.MustCompile(`^[-0-9]\S*$`)
	edtfDateRe     = regexp.MustCompile(`^(-?[0-9]{4})(?:-([0-9]{2})(?:-([0-9]{2}))?)?([~?%])?$`)
	condensedRe    = regexp.MustCompile(`^([0-9]{4})-([0-9]{2}|[0-9]{4})([~?%]?)$`)
	unpaddedYearRe = regexp.MustCompile(`(^|/)-([0-9]{1,3})([-~?%/]|$)`)
)

type EDTFParts struct {
	Year     int
	Month    int
	Day      int
	HasMonth bool
	HasDay   bool
}

type EDTFDate struct {
	Begin EDTFParts
	End   *EDTFParts
	Circa bool
}

func normalizeDashes(value string) string {
	value = strings.NewReplacer("\u2013", "-", "\u2014", "-", "\u2212", "-").Replace(value)
	for strings.Contains(value, "--") {
		value = strings.ReplaceAll(value, "--", "-")
	}
	return value
}

func edtfYear(year int) string {
	sign := ""
	if year < 0 {
		sign = "-"
		year = -year
	}
	digits := strconv.Itoa(year)
	for len(digits) < 4 {
		digits = "0" + digits
	}
	return sign + digits
}

func eraToEDTF(value string) (string, bool) {
	match := eraRangeRe.FindStringSubmatch(value)
	rangeMatch := match != nil
	if !rangeMatch {
		match = eraYearRe.FindStringSubmatch(value)
	}
	if match == nil {
		return "", false
	}
	var prefix, beginYear, beginMarker, endYear, endMarker string
	if rangeMatch {
		prefix, beginYear, beginMarker, endYear, endMarker = match[1], match[2], match[3], match[4], match[5]
	} else {
		prefix, beginYear, beginMarker = match[1], match[2], match[3]
	}
	if prefix != "" && beginMarker != "" {
		return "", false
	}
	if prefix != "" {
		beginMarker = prefix
	}
	if beginMarker == "" && endMarker == "" {
		return "", false
	}
	if allZeroes(beginYear) || (endYear != "" && allZeroes(endYear)) {
		return "", false
	}
	marker := beginMarker
	if marker == "" {
		marker = endMarker
	}
	result := toEDTFYear(beginYear, marker)
	if endYear != "" {
		endMarkerValue := endMarker
		if endMarkerValue == "" {
			endMarkerValue = beginMarker
		}
		result += "/" + toEDTFYear(endYear, endMarkerValue)
	}
	return result, true
}

func allZeroes(value string) bool {
	for _, c := range value {
		if c != '0' {
			return false
		}
	}
	return value != ""
}

func toEDTFYear(year, marker string) string {
	sign := ""
	if bceMarkerRe.MatchString(marker) {
		sign = "-"
	}
	for len(year) < 4 {
		year = "0" + year
	}
	return sign + year
}

func LooksLikeEDTF(value string) bool {
	if value == "" {
		return false
	}
	stripped := circaPrefixRe.ReplaceAllString(normalizeDashes(strings.TrimSpace(value)), "")
	return hasEraNotation(stripped) || edtfShapeRe.MatchString(stripped)
}

func hasEraNotation(value string) bool {
	return negativeYearRe.MatchString(value) ||
		(eraMarkerRe.MatchString(value) && edtfCharsRe.MatchString(eraMarkersRe.ReplaceAllString(value, "")))
}

func ParseEraYear(value string) (int, bool) {
	edtf, ok := eraToEDTF(normalizeDashes(strings.TrimSpace(value)))
	if !ok || strings.Contains(edtf, "/") {
		return 0, false
	}
	year, err := strconv.Atoi(edtf)
	if err != nil {
		return 0, false
	}
	return year, true
}

func ParseEDTF(value string) (*EDTFDate, bool) {
	if value == "" {
		return nil, false
	}
	normalized := normalizeDashes(strings.TrimSpace(value))
	circa := circaPrefixRe.MatchString(normalized)
	if circa {
		normalized = circaPrefixRe.ReplaceAllString(normalized, "")
	}
	if converted, ok := eraToEDTF(normalized); ok {
		normalized = converted
	}
	if !edtfStartRe.MatchString(normalized) {
		return nil, false
	}
	normalized = unpaddedYearRe.ReplaceAllStringFunc(normalized, func(match string) string {
		sub := unpaddedYearRe.FindStringSubmatch(match)
		year := sub[2]
		for len(year) < 4 {
			year = "0" + year
		}
		return sub[1] + "-" + year + sub[3]
	})
	if match := condensedRe.FindStringSubmatch(normalized); match != nil {
		begin, _ := strconv.Atoi(match[1])
		end, _ := strconv.Atoi(match[2])
		if len(match[2]) == 2 {
			if end > 12 {
				end = (begin/100)*100 + end
			} else {
				end = 0
			}
		}
		if end > begin {
			normalized = match[1] + "/" + edtfYear(end) + match[3]
		}
	}
	if circa && !strings.HasSuffix(normalized, "~") && !strings.HasSuffix(normalized, "?") && !strings.HasSuffix(normalized, "%") {
		normalized += "~"
	}
	if !edtfShapeRe.MatchString(normalized) {
		return nil, false
	}
	beginStr, endStr, hasEnd := strings.Cut(normalized, "/")
	begin, ok := parseEDTFDate(beginStr)
	if !ok {
		return nil, false
	}
	result := &EDTFDate{Begin: begin.Date, Circa: begin.Circa}
	if hasEnd {
		end, ok := parseEDTFDate(endStr)
		if !ok {
			return nil, false
		}
		result.End = &end.Date
		result.Circa = result.Circa || end.Circa
		if comparable(*result.End) <= comparable(result.Begin) {
			return nil, false
		}
	}
	return result, true
}

type parsedEDTFDate struct {
	Date  EDTFParts
	Circa bool
}

func parseEDTFDate(value string) (parsedEDTFDate, bool) {
	match := edtfDateRe.FindStringSubmatch(value)
	if match == nil {
		return parsedEDTFDate{}, false
	}
	year, err := strconv.Atoi(match[1])
	if err != nil {
		return parsedEDTFDate{}, false
	}
	parts := EDTFParts{Year: year}
	if match[2] != "" {
		month, _ := strconv.Atoi(match[2])
		if month < 1 || month > 12 {
			return parsedEDTFDate{}, false
		}
		parts.Month = month - 1
		parts.HasMonth = true
		if match[3] != "" {
			day, _ := strconv.Atoi(match[3])
			if day < 1 || day > daysInMonth(year, month) {
				return parsedEDTFDate{}, false
			}
			parts.Day = day
			parts.HasDay = true
		}
	}
	return parsedEDTFDate{Date: parts, Circa: match[4] != ""}, true
}

func comparable(parts EDTFParts) int {
	value := parts.Year * 10000
	if parts.HasMonth {
		value += (parts.Month + 1) * 100
	}
	if parts.HasDay {
		value += parts.Day
	}
	return value
}

func daysInMonth(year, month int) int {
	if month == 2 {
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}
		return 28
	}
	switch month {
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}
