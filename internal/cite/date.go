package cite

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type monthNames struct {
	Short []string `json:"short"`
	Long  []string `json:"long"`
}

var (
	dateFormats     map[string]monthNames
	dateFormatsOnce sync.Once
	dateFormatsErr  error
	parsers         sync.Map
)

func loadDateFormats() (map[string]monthNames, error) {
	dateFormatsOnce.Do(func() {
		var parsed map[string]monthNames
		if err := json.Unmarshal(dateFormatsJSON, &parsed); err != nil {
			dateFormatsErr = fmt.Errorf("cite: parse date formats: %w", err)
			return
		}
		dateFormats = parsed
	})
	return dateFormats, dateFormatsErr
}

type DateParser struct {
	locale  string
	months  []string
	monthRe *regexp.Regexp
}

func NewDateParser(locale string) (*DateParser, error) {
	if locale == "" {
		locale = "en-US"
	}
	if cached, ok := parsers.Load(locale); ok {
		return cached.(*DateParser), nil
	}
	formats, err := loadDateFormats()
	if err != nil {
		return nil, err
	}
	resolved := resolveDateLocale(formats, locale)
	own := formats[resolved]
	months := append([]string{}, own.Short...)
	months = append(months, own.Long...)
	if !strings.HasPrefix(resolved, "en") {
		months = append(months, formats["en-US"].Short...)
		months = append(months, formats["en-US"].Long...)
	}
	for i, name := range months {
		months[i] = strings.ToLower(name)
	}
	quoted := make([]string, len(months))
	for i, month := range months {
		quoted[i] = regexp.QuoteMeta(month)
	}
	pattern := `(?i)(.*)(?:^|[^\p{L}])` + `(` + strings.Join(quoted, "|") + `)[^ ]*(?: (.*)$|$)`
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("cite: month regex: %w", err)
	}
	parser := &DateParser{locale: locale, months: months, monthRe: compiled}
	parsers.Store(locale, parser)
	return parser, nil
}

func resolveDateLocale(formats map[string]monthNames, locale string) string {
	if _, ok := formats[locale]; ok {
		return locale
	}
	if len(locale) >= 2 {
		short := locale[:2]
		if _, ok := formats[short]; ok {
			return short
		}
		withRegion := short + "-" + strings.ToUpper(short)
		if _, ok := formats[withRegion]; ok {
			return withRegion
		}
		for candidate := range formats {
			if strings.HasPrefix(candidate, short) {
				return candidate
			}
		}
	}
	return "en-US"
}

func (p *DateParser) country() string {
	if len(p.locale) >= 5 && p.locale[2] == '-' {
		return p.locale[3:]
	}
	return "US"
}

type datePart struct {
	Part   string
	Before any
	After  any
}

type dateResult struct {
	Year     string
	Month    int
	Day      int
	HasMonth bool
	HasDay   bool
	Part     string
	Order    string
}

var (
	slashDateRe = regexp.MustCompile(`^(.*?)\b([0-9]{1,4})(?:([\-\/\.\x{5e74}])([0-9]{1,2}))?(?:([\-\/\.\x{6708}])([0-9]{1,4}))?((?:\b|[^0-9]).*?)$`)
	yearRe      = regexp.MustCompile(`(?i)^(.*?)\b((?:circa |around |about |c\.? ?)?[0-9]{1,4}(?: ?B\.? ?C\.?(?: ?E\.?)?| ?C\.? ?E\.?| ?A\.? ?D\.?)|[0-9]{3,4})\b(.*?)$`)
	dayRe       = regexp.MustCompile(`(?i)\b([0-9]{1,2})(?:(?:st|nd|rd|th))?\b(.*)`)
	trimAlnumRe = regexp.MustCompile(`^[^A-Za-z0-9]+|[^A-Za-z0-9]+$`)
)

func trimInternal(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func (p *DateParser) StrToDate(input string) dateResult {
	var date dateResult
	str := trimInternal(input)
	if str == "" {
		return date
	}
	parts := []datePart{}

	if m := slashDateRe.FindStringSubmatch(str); m != nil {
		saneSeparators := m[5] == "" || m[3] == "" || m[3] == m[5] || (m[3] == "年" && m[5] == "月")
		allParts := m[2] != "" && m[4] != "" && m[6] != ""
		wholeString := m[1] == "" && m[7] == ""
		if saneSeparators && (allParts || wholeString) {
			switch {
			case len(m[2]) == 3 || len(m[2]) == 4 || m[3] == "年":
				date.Year = m[2]
				date.Month = atoiOrZero(m[4])
				date.HasMonth = m[4] != ""
				date.Day = atoiOrZero(m[6])
				date.HasDay = m[6] != ""
				date.Order += orderPart(m[2] != "", "y")
				date.Order += orderPart(m[4] != "", "m")
				date.Order += orderPart(m[6] != "", "d")
			case m[2] != "" && m[4] == "" && m[6] != "":
				date.Month = atoiOrZero(m[2])
				date.HasMonth = true
				date.Year = m[6]
				date.Order += "m" + "y"
			default:
				country := p.country()
				if country == "US" || country == "FM" || country == "PW" || country == "PH" {
					date.Month = atoiOrZero(m[2])
					date.HasMonth = m[2] != ""
					date.Day = atoiOrZero(m[4])
					date.HasDay = m[4] != ""
					date.Order += orderPart(m[2] != "", "m") + orderPart(m[4] != "", "d")
				} else {
					date.Month = atoiOrZero(m[4])
					date.HasMonth = m[4] != ""
					date.Day = atoiOrZero(m[2])
					date.HasDay = m[2] != ""
					date.Order += orderPart(m[2] != "", "d") + orderPart(m[4] != "", "m")
				}
				date.Year = m[6]
				if m[6] != "" {
					date.Order += "y"
				}
			}

			longYear := len(date.Year) > 2
			if date.HasMonth && date.Month > 12 {
				date.Day, date.Month = date.Month, date.Day
				date.HasDay, date.HasMonth = true, date.Day != 0
				date.Order = strings.NewReplacer("m", "D", "d", "M", "D", "d", "M", "m").Replace(date.Order)
			}
			valid := (!date.HasMonth || date.Month <= 12) && (!date.HasDay || date.Day <= 31)
			if valid {
				if date.Year != "" {
					year, _ := strconv.Atoi(date.Year)
					if year < 100 && !longYear {
						now := time.Now().Year()
						twoDigit := now % 100
						century := now - twoDigit
						if year <= twoDigit {
							year = century + year
						} else {
							year = century - 100 + year
						}
						date.Year = strconv.Itoa(year)
					}
				}
				if date.HasMonth {
					date.Month--
				}
				parts = append(parts, datePart{Part: m[1], Before: true}, datePart{Part: m[7]})
			} else {
				date = dateResult{}
				parts = append(parts, datePart{Part: str})
			}
		} else {
			parts = append(parts, datePart{Part: str})
		}
	} else {
		parts = append(parts, datePart{Part: str})
	}

	if date.Year == "" {
		for i, part := range parts {
			m := yearRe.FindStringSubmatch(part.Part)
			if m == nil {
				continue
			}
			date.Year = m[2]
			date.Order = insertDateOrder(date.Order, "y", part)
			parts = splice(parts, i, datePart{Part: m[1], Before: true}, datePart{Part: m[3]})
			break
		}
	}

	if !date.HasMonth {
		for i, part := range parts {
			m := p.monthRe.FindStringSubmatch(part.Part)
			if m == nil {
				continue
			}
			index := indexOf(p.months, strings.ToLower(m[2]))
			date.Month = ((index % 12) + 12) % 12
			date.HasMonth = true
			date.Order = insertDateOrder(date.Order, "m", part)
			parts = splice(parts, i, datePart{Part: m[1], Before: "m"}, datePart{Part: m[3], After: "m"})
			break
		}
	}

	if !date.HasDay || date.Day == 0 {
		for i, part := range parts {
			m := dayRe.FindStringSubmatch(part.Part)
			if m == nil {
				continue
			}
			day, _ := strconv.Atoi(m[1])
			if day > 31 {
				continue
			}
			date.Day = day
			date.HasDay = true
			date.Order = insertDateOrder(date.Order, "d", part)
			var text string
			if m[0] != m[2] {
				index := strings.Index(part.Part, m[0])
				if index > 0 {
					text = part.Part[:index]
					if m[2] != "" {
						text += " " + m[2]
					}
				} else {
					text = m[2]
				}
			}
			parts = splice(parts, i, datePart{Part: text})
			break
		}
	}

	var text strings.Builder
	for _, part := range parts {
		text.WriteString(part.Part)
		text.WriteString(" ")
	}
	date.Part = trimAlnumRe.ReplaceAllString(text.String(), "")
	return date
}

func atoiOrZero(value string) int {
	if value == "" {
		return 0
	}
	n, _ := strconv.Atoi(value)
	return n
}

func orderPart(include bool, value string) string {
	if include {
		return value
	}
	return ""
}

func indexOf(values []string, want string) int {
	for i, value := range values {
		if value == want {
			return i
		}
	}
	return -1
}

func splice(parts []datePart, index int, replacements ...datePart) []datePart {
	out := make([]datePart, 0, len(parts)+len(replacements)-1)
	out = append(out, parts[:index]...)
	out = append(out, replacements...)
	out = append(out, parts[index+1:]...)
	return out
}

func insertDateOrder(order, part string, partOrder datePart) string {
	if order == "" {
		return part
	}
	if before, ok := partOrder.Before.(bool); ok && before {
		return part + order
	}
	if after, ok := partOrder.After.(bool); ok && after {
		return order + part
	}
	if before, ok := partOrder.Before.(string); ok {
		pos := strings.Index(order, before)
		if pos == -1 {
			return order
		}
		return order[:pos] + part + order[pos:pos+len(before)] + order[pos+len(before):]
	}
	if after, ok := partOrder.After.(string); ok {
		pos := strings.Index(order, after)
		if pos == -1 {
			return order + part
		}
		end := pos + len(after)
		return order[:end] + part + order[end:]
	}
	return order + part
}
