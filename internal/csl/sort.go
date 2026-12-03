package csl

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

type nameSortOptions struct {
	hasMin      bool
	min         int
	hasUseFirst bool
	useFirst    int
	hasUseLast  bool
	useLast     bool
}

func nameSortOptionsFromKey(kn *node) *nameSortOptions {
	if kn == nil {
		return nil
	}
	opts := &nameSortOptions{}
	if v := kn.attr("names-min"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			opts.hasMin = true
			opts.min = n
		}
	}
	if v := kn.attr("names-use-first"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			opts.hasUseFirst = true
			opts.useFirst = n
		}
	}
	if v := kn.attr("names-use-last"); v != "" {
		opts.hasUseLast = true
		opts.useLast = v == "true"
	}
	if !opts.hasMin && !opts.hasUseFirst && !opts.hasUseLast {
		return nil
	}
	return opts
}

func (e *engine) collator() *collate.Collator {
	if e.coll == nil {
		lang := "en-US"
		if e.loc != nil && e.loc.primary != "" {
			lang = e.loc.primary
		}
		e.coll = collate.New(language.Make(lang), collate.IgnoreCase, collate.IgnoreDiacritics, collate.Numeric)
	}
	return e.coll
}

func sortKeyText(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

func (e *engine) compareSortKey(a, b string) int {
	ka := sortKeyText(a)
	kb := sortKeyText(b)
	if e.hanFirst() {
		ha, hb := startsHan(ka), startsHan(kb)
		if ha != hb {
			if ha {
				return -1
			}
			return 1
		}
	}
	return e.collator().CompareString(ka, kb)
}

func (e *engine) hanFirst() bool {
	if e.loc == nil {
		return false
	}
	switch langFamily(e.loc.primary) {
	case "zh", "ja":
		return true
	}
	return false
}

func startsHan(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r)
	}
	return false
}

func (e *engine) compareSortKeys(a, b string, descending bool) int {
	if a == "" || b == "" {
		switch {
		case a == "" && b == "":
			return 0
		case a == "":
			return 1
		}
		return -1
	}
	r := e.compareSortKey(a, b)
	if descending {
		return -r
	}
	return r
}

func sortCompare(a, b string) int {
	return sortKeyTextCompare(a, b)
}

func sortKeyTextCompare(a, b string) int {
	ea := sortKeyText(a)
	eb := sortKeyText(b)
	if ea == "" || eb == "" {
		switch {
		case ea == "" && eb == "":
			return 0
		case ea == "":
			return 1
		}
		return -1
	}
	return defaultCollator().CompareString(ea, eb)
}

var sharedCollator *collate.Collator

func defaultCollator() *collate.Collator {
	if sharedCollator == nil {
		sharedCollator = collate.New(language.AmericanEnglish, collate.IgnoreCase, collate.IgnoreDiacritics, collate.Numeric)
	}
	return sharedCollator
}

func (e *engine) sortKeyValue(it *item, area string, kn *node) string {
	c := &ctx{
		e:          e,
		it:         it,
		loc:        e.loc,
		area:       area,
		areaNode:   e.style.area(area),
		sortKey:    true,
		noDisambig: !e.sortUsesGivens(),
		usedNames:  map[string]bool{},
		nameSort:   nameSortOptionsFromKey(kn),
	}
	if v := kn.attr("variable"); v != "" {
		switch {
		case nameVariables[v]:
			return c.nameSortKey(v)
		case dateVariables[v]:
			return c.dateSortKey(v)
		default:
			val, ok := c.variableString(v, "")
			if !ok {
				return ""
			}
			return renderedSortText(val)
		}
	}
	if m := kn.attr("macro"); m != "" {
		r := c.renderMacroByName(m)
		if r == nil {
			return ""
		}
		return r.plain()
	}
	return ""
}

func renderedSortText(val string) string {
	if r := parseRichText(val); r != nil {
		return r.plain()
	}
	return val
}

func (c *ctx) nameSortKey(varName string) string {
	names := c.it.names[varName]
	if len(names) == 0 {
		return ""
	}
	n := &node{name: "names", attrs: map[string]string{}}
	nameNode := &node{name: "name", attrs: map[string]string{
		"name-as-sort-order": "all",
		"sort-separator":     " ",
	}}
	r := c.renderNameList(n, nameNode, names, varName)
	if r == nil {
		return ""
	}
	return r.plain()
}

func (c *ctx) dateSortKey(varName string) string {
	d, ok := c.it.dates[varName]
	if !ok || d == nil {
		return ""
	}
	return c.dateSortKeyFrom(d, []string{"year", "month", "day"})
}

func (c *ctx) dateSortKeyFrom(d *dateValue, parts []string) string {
	if !d.from.hasYear {
		return ""
	}
	var b strings.Builder
	write := func(dp datePart, has bool) {
		if has {
			prefix := "1"
			year := dp.year
			if year < 0 {
				prefix = "0"
				year = 9999 + year
			}
			str := strconv.Itoa(year)
			for len(str) < 4 {
				str = "0" + str
			}
			b.WriteString(prefix)
			b.WriteString(str)
		} else {
			b.WriteString("10000")
		}
		if dp.hasMonth {
			b.WriteString(twoDigit(dp.month))
		} else {
			b.WriteString("00")
		}
		if dp.hasDay {
			b.WriteString(twoDigit(dp.day))
		} else {
			b.WriteString("00")
		}
	}
	hasPart := func(name string) bool {
		for _, p := range parts {
			if p == name {
				return true
			}
		}
		return false
	}
	from := d.from
	if !hasPart("year") {
		return ""
	}
	if !hasPart("month") {
		from.hasMonth = false
	}
	if !hasPart("day") {
		from.hasDay = false
	}
	write(from, true)
	to := d.to
	to.hasYear = d.hasRange && hasPart("year") && to.hasYear
	to.hasMonth = to.hasYear && hasPart("month") && to.hasMonth
	to.hasDay = to.hasYear && hasPart("day") && to.hasDay
	write(to, to.hasYear)
	return b.String()
}

type sortKeyPair struct {
	it   *item
	keys []string
}

func (e *engine) sortItems(items []*item, area string, sortNode *node) []*item {
	if sortNode == nil {
		return items
	}
	keys := sortNode.kidsNamed("key")
	if len(keys) == 0 {
		return items
	}
	pairs := make([]*sortKeyPair, 0, len(items))
	for _, it := range items {
		p := &sortKeyPair{it: it}
		for _, kn := range keys {
			p.keys = append(p.keys, e.sortKeyValue(it, area, kn))
		}
		pairs = append(pairs, p)
	}
	sort.SliceStable(pairs, func(x, y int) bool {
		a, b := pairs[x], pairs[y]
		for i := range keys {
			r := e.compareSortKeys(a.keys[i], b.keys[i], keys[i].attr("sort") == "descending")
			if r != 0 {
				return r < 0
			}
		}
		return false
	})
	out := make([]*item, len(pairs))
	for i, p := range pairs {
		out[i] = p.it
	}
	return out
}
