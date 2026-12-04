package csl

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	reNumberToken  = regexp.MustCompile(`^([0-9]*[a-zA-Z]+0*)?([0-9]+[a-zA-Z]*)$`)
	rePageRange    = regexp.MustCompile(`(?:[0-9]*[a-zA-Z]+0*)?[0-9]+[a-z]*\s*[-–]\s*(?:[0-9]*[a-zA-Z]+0*)?[0-9]+[a-z]*`)
	reSpacedHyphen = regexp.MustCompile(`\s*[-–]\s*`)
	reDigitHyphen  = regexp.MustCompile(`([0-9]+)\s*-\s*([0-9]+)`)
	reNumberSplit  = regexp.MustCompile(`\s*&\s*|\s*[,;]\s*|\s+and\s+|\s*[-–]\s*`)
)

func (c *ctx) renderNumber(n *node) *rt {
	varName := n.attr("variable")
	if varName == "" {
		return nil
	}
	if c.usedVars[varName] {
		return nil
	}
	val, ok := c.variableString(varName, "")
	c.markVar(ok && val != "")
	if !ok || val == "" {
		return nil
	}
	if c.substitute {
		if c.usedVars == nil {
			c.usedVars = map[string]bool{}
		}
		c.usedVars[varName] = true
	}
	form := n.attr("form")
	if form == "" {
		form = "numeric"
	}
	gender := ""
	if c.loc != nil {
		gender = c.loc.termGenderAttr(varName, "long")
	}
	out := c.formatNumberValue(varName, val, form, gender)
	if out == "" {
		return nil
	}
	return c.finish(n, txt(out))
}

func (c *ctx) formatNumberValue(varName, val, form, gender string) string {
	if varName == "page" {
		val = c.manglePage(val)
	} else if isNumeric(val) {
		val = reDigitHyphen.ReplaceAllString(val, "${1}\u2013${2}")
	}
	switch form {
	case "ordinal", "long-ordinal":
		return c.mapNumbers(varName, val, form, gender)
	case "roman":
		return c.mapNumbers(varName, val, "roman", gender)
	default:
		return val
	}
}

func (c *ctx) mapNumbers(varName, val, form, gender string) string {
	var parts []string
	var b strings.Builder
	for i := 0; i < len(val); {
		if val[i] >= '0' && val[i] <= '9' {
			j := i
			for j < len(val) && val[j] >= '0' && val[j] <= '9' {
				j++
			}
			k := j
			for k < len(val) && ((val[k] >= 'a' && val[k] <= 'z') || (val[k] >= 'A' && val[k] <= 'Z')) {
				k++
			}
			if k > j {
				b.WriteString(val[i:k])
				i = k
				continue
			}
			num, err := strconv.Atoi(val[i:j])
			if err == nil {
				b.WriteString(c.formatNumber(num, form, gender))
			} else {
				b.WriteString(val[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(val[i])
		i++
	}
	_ = parts
	return b.String()
}

func (c *ctx) formatNumber(num int, form, gender string) string {
	switch form {
	case "ordinal":
		return strconv.Itoa(num) + c.ordinalSuffix(num, gender)
	case "long-ordinal":
		return c.longOrdinal(num, gender)
	case "roman":
		return romanNumeral(num)
	}
	return strconv.Itoa(num)
}

func twoDigit(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func (c *ctx) ordinalSuffix(num int, gender string) string {
	if c.loc == nil {
		return ""
	}
	abs := num
	if abs < 0 {
		abs = -abs
	}
	k := abs % 100
	name := ""
	if _, ok := c.loc.termGenderLimit("ordinal", "long", false, gender, c.loc.langLen); !ok {
		return ""
	}
	if (k >= 11 && k <= 13) || k%10 == 0 || k%10 > 4 {
		name = "ordinal-" + twoDigit(k)
		if _, ok := c.loc.termGenderLimit(name, "long", false, gender, c.loc.langLen); !ok {
			name = "ordinal"
		}
	} else {
		name = "ordinal-0" + strconv.Itoa(k%10)
		if _, ok := c.loc.termGenderLimit(name, "long", false, gender, c.loc.langLen); !ok {
			name = "ordinal"
		}
	}
	if v, ok := c.loc.termGenderLimit(name, "long", false, gender, c.loc.langLen); ok {
		return v
	}
	return ""
}

func (c *ctx) longOrdinal(num int, gender string) string {
	if c.loc != nil && num >= 1 && num <= 10 {
		name := "long-ordinal-" + twoDigit(num)
		if v, ok := c.loc.termGender(name, "long", false, gender); ok {
			return v
		}
	}
	if c.loc != nil {
		if v, ok := c.loc.termGender("long-ordinal", "long", false, gender); ok {
			return v
		}
	}
	return strconv.Itoa(num) + c.ordinalSuffix(num, gender)
}

func romanNumeral(num int) string {
	if num <= 0 || num >= 4000 {
		return strconv.Itoa(num)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b strings.Builder
	for i, v := range vals {
		for num >= v {
			b.WriteString(syms[i])
			num -= v
		}
	}
	return b.String()
}

func (c *ctx) pageRangeDelimiter() string {
	if c.loc != nil {
		if v, ok := c.loc.term("page-range-delimiter", "long", false); ok && v != "" {
			return v
		}
	}
	return "–"
}

func (c *ctx) manglePage(v string) string {
	if v == "" {
		return v
	}
	if strings.Contains(v, "\\-") {
		parts := strings.Split(v, "\\-")
		for i, p := range parts {
			parts[i] = c.manglePage(p)
		}
		return strings.Join(parts, "-")
	}
	delim := c.pageRangeDelimiter()
	format := ""
	if c.e != nil && c.e.style != nil {
		format = c.e.style.pageRangeFormat
	}
	var b strings.Builder
	last := 0
	for _, loc := range rePageRange.FindAllStringIndex(v, -1) {
		b.WriteString(c.mangleText(v[last:loc[0]], delim))
		b.WriteString(c.mangleRange(v[loc[0]:loc[1]], format, delim))
		last = loc[1]
	}
	b.WriteString(c.mangleText(v[last:], delim))
	return b.String()
}

func (c *ctx) mangleText(s, delim string) string {
	if s == "" || !strings.Contains(s, "-") {
		return s
	}
	var b strings.Builder
	parts := strings.Split(s, "-")
	for i, p := range parts {
		if i > 0 && isPageRangePart(parts[i-1]) && isPageRangePart(p) {
			b.WriteString(delim)
		} else if i > 0 {
			b.WriteString("-")
		}
		b.WriteString(p)
	}
	return b.String()
}

func isPageRangePart(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if reNumberToken.MatchString(s) {
		return true
	}
	for _, r := range s {
		switch {
		case r == 'i' || r == 'v' || r == 'x' || r == 'l' || r == 'c' || r == 'd' || r == 'm':
		case r == 'I' || r == 'V' || r == 'X' || r == 'L' || r == 'C' || r == 'D' || r == 'M':
		default:
			return false
		}
	}
	return true
}

func (c *ctx) mangleRange(rng, format, delim string) string {
	parts := reSpacedHyphen.Split(rng, -1)
	if len(parts) != 2 {
		return strings.TrimSpace(rng)
	}
	begin := strings.TrimSpace(parts[0])
	end := strings.TrimSpace(parts[1])
	mb := reNumberToken.FindStringSubmatch(begin)
	me := reNumberToken.FindStringSubmatch(end)
	if mb == nil || me == nil {
		return c.mangleText(begin+"-"+end, delim)
	}
	p1, d1 := mb[1], mb[2]
	p2, d2 := me[1], me[2]
	if p1 != p2 {
		return p1 + d1 + "-" + p2 + d2
	}
	if !isAllDigits(d1) || !isAllDigits(d2) {
		return p1 + d1 + delim + p2 + d2
	}
	if format == "" {
		return p1 + d1 + delim + p2 + d2
	}
	bnum, _ := strconv.Atoi(d1)
	enum, _ := strconv.Atoi(d2)
	rawEnd := d2
	if len(d2) < len(d1) {
		d2 = d1[:len(d1)-len(d2)] + d2
		if n, err := strconv.Atoi(d2); err == nil {
			enum = n
		}
	}
	if bnum >= enum {
		return p1 + d1 + delim + p2 + rawEnd
	}
	switch format {
	case "minimal":
		return p1 + d1 + delim + minimizeDigits(d1, d2, 0)
	case "minimal-two":
		return p1 + d1 + delim + minimizeDigits(d1, d2, 2)
	case "chicago", "chicago-15":
		return p1 + d1 + delim + chicago15Digits(bnum, enum)
	case "chicago-16":
		return p1 + d1 + delim + chicago16Digits(bnum, enum)
	}
	return p1 + d1 + delim + p2 + d2
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func minimizeDigits(begin, end string, minchars int) string {
	b := []byte(begin)
	e := []byte(end)
	ret := make([]byte, 0, len(e))
	for i := len(e) - 1; i >= 0; i-- {
		ret = append(ret, e[i])
	}
	if len(b) == len(e) {
		for i := 0; i < len(b); i++ {
			if b[i] == e[i] && len(ret) > minchars {
				ret = ret[:len(ret)-1]
			} else {
				break
			}
		}
	}
	for i, j := 0, len(ret)-1; i < j; i, j = i+1, j-1 {
		ret[i], ret[j] = ret[j], ret[i]
	}
	return string(ret)
}

func chicago15Digits(begin, end int) string {
	if begin > 100 && begin%100 != 0 && begin/100 == end/100 {
		return strconv.Itoa(end % 100)
	}
	if begin >= 10000 {
		if begin/1000 == end/1000 {
			return strconv.Itoa(end % 1000)
		}
		return strconv.Itoa(end % 10000)
	}
	return strconv.Itoa(end)
}

func chicago16Digits(begin, end int) string {
	if begin > 100 && begin%100 != 0 {
		for i := 2; i < 12; i++ {
			div := intPow(10, i)
			if begin/div == end/div {
				return strconv.Itoa(end % div)
			}
		}
	}
	return strconv.Itoa(end)
}

func intPow(a, b int) int {
	r := 1
	for i := 0; i < b; i++ {
		r *= a
	}
	return r
}

func pluralFromValue(v string, numeric bool) bool {
	if v == "" {
		return false
	}
	escaped := strings.ReplaceAll(v, "\\-", "\uE000")
	var b strings.Builder
	for _, r := range escaped {
		switch r {
		case '&', ';', ',':
			b.WriteRune('\uE001')
		default:
			b.WriteRune(r)
		}
	}
	fields := strings.Split(b.String(), "\uE001")
	count := 0
	for _, f := range fields {
		for _, part := range strings.Split(f, "\uE001") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if lhs, rhs, ok := splitPageRange(part); ok {
				if isPageRangePart(lhs) && isPageRangePart(rhs) {
					count += 2
					continue
				}
			}
			count++
		}
	}
	if count > 1 {
		return true
	}
	return false
}

func splitPageRange(s string) (string, string, bool) {
	if i := strings.Index(s, "\u2013"); i >= 0 {
		return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+len("\u2013"):]), true
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), true
	}
	return "", "", false
}

var labelTermAliases = map[string]string{
	"number-of-pages":   "page",
	"number-of-volumes": "volume",
	"locator":           "page",
}

func (c *ctx) andNormalized(v string) string {
	if c.loc == nil {
		return v
	}
	for _, form := range []string{"long", "symbol"} {
		if t, ok := c.loc.term("and", form, false); ok && t != "" {
			v = strings.ReplaceAll(v, " "+t+" ", " ")
		}
	}
	return v
}

func (c *ctx) labelTermName(varName string) string {
	if v, ok := labelTermAliases[varName]; ok {
		return v
	}
	return varName
}

func (c *ctx) renderLabel(n *node) *rt {
	varName := n.attr("variable")
	if varName == "" {
		return nil
	}
	form := n.attr("form")
	pluralAttr := n.attr("plural")

	termName := c.labelTermName(varName)
	var plural bool
	switch {
	case nameVariables[varName]:
		names := c.it.names[varName]
		if len(names) == 0 {
			c.markVar(false)
			return nil
		}
		plural = len(names) > 1
	case varName == "locator":
		if c.cite == nil || strings.TrimSpace(c.cite.locator) == "" {
			c.markVar(false)
			return nil
		}
		label := strings.ReplaceAll(c.cite.label, " ", "-")
		if label == "" {
			label = "page"
		}
		if (c.cite.label == "" || label == "page") && c.hasLeadingLocatorLabel(c.cite.locator) {
			c.markVar(true)
			return nil
		}
		termName = label
		plural = c.pluralFromLocator(c.cite.locator)
	case dateVariables[varName]:
		if _, ok := c.it.dates[varName]; !ok {
			c.markVar(false)
			return nil
		}
		return nil
	default:
		v, ok := c.variableString(varName, "")
		c.markVar(ok && v != "")
		if !ok || v == "" {
			return nil
		}
		if varName == "page" {
			v = c.manglePage(v)
		}
		if strings.HasPrefix(varName, "number-of-") {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				plural = n > 1
			} else {
				plural = pluralFromValue(v, isNumeric(v))
			}
		} else {
			plural = c.pluralFromLocator(v)
		}
	}
	switch pluralAttr {
	case "always":
		plural = true
	case "never":
		plural = false
	}
	val, ok := c.loc.term(termName, form, plural)
	if !ok || val == "" {
		return nil
	}
	return c.finishTermLabel(n, val)
}

func (c *ctx) labelText(termName, form string, plural bool) *rt {
	if c.loc == nil {
		return nil
	}
	val, ok := c.loc.term(termName, form, plural)
	if !ok || val == "" {
		return nil
	}
	return txt(val)
}

var locatorTermNames = []string{
	"book", "chapter", "column", "figure", "folio", "issue", "line", "note",
	"opus", "page", "paragraph", "part", "section", "sub-verbo", "verse", "volume",
}

func (c *ctx) hasLeadingLocatorLabel(raw string) bool {
	if c.loc == nil {
		return false
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	for _, name := range locatorTermNames {
		for _, form := range []string{"long", "short", "symbol"} {
			for _, plural := range []bool{false, true} {
				t, ok := c.loc.term(name, form, plural)
				if !ok || t == "" || len(s) <= len(t) {
					continue
				}
				if strings.EqualFold(s[:len(t)], t) && (s[len(t)] == ' ' || s[len(t)] == '\u00a0') {
					return true
				}
			}
		}
	}
	return false
}

func (c *ctx) mangleLocator(raw string) string {
	v := c.manglePage(strings.TrimSpace(raw))
	if c.loc != nil {
		if amp, ok := c.loc.exactTerm("and", "symbol"); ok && amp != "" && amp != "&" {
			v = strings.ReplaceAll(v, " & ", " "+amp+" ")
		}
	}
	return v
}

func (c *ctx) pluralFromLocator(v string) bool {
	if c.loc != nil {
		for _, form := range []string{"long", "symbol"} {
			if t, ok := c.loc.term("and", form, false); ok && t != "" {
				v = strings.ReplaceAll(v, " "+t+" ", "\uE001")
			}
		}
	}
	return pluralFromValue(v, false)
}
