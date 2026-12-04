package csl

import (
	"strconv"
	"strings"
)

func (c *ctx) renderDate(n *node) *rt {
	varName := n.attr("variable")
	if varName == "" {
		return nil
	}
	if c.usedVars[varName] {
		return nil
	}
	if c.justLooking && varName == "accessed" {
		return nil
	}
	d, ok := c.variableDate(varName)
	if !ok || d == nil {
		c.markVar(false)
		return nil
	}
	if d.literal != "" {
		if c.substitute {
			if c.usedVars == nil {
				c.usedVars = map[string]bool{}
			}
			c.usedVars[varName] = true
		}
		c.markVar(true)
		return c.finish(n, txt(d.literal))
	}
	parts := n.kidsNamed("date-part")
	delim := n.attr("delimiter")
	if form := n.attr("form"); form != "" {
		if ln := c.loc.dateFormat(form); ln != nil {
			parts = mergeDateParts(ln.kidsNamed("date-part"), parts)
			if delim == "" {
				delim = ln.attr("delimiter")
			}
		}
	}
	if c.sortKey {
		var names []string
		limit := n.attr("date-parts")
		for _, p := range parts {
			switch p.attr("name") {
			case "year", "month", "day":
				if datePartsAllowed(limit, p.attr("name")) {
					names = append(names, p.attr("name"))
				}
			}
		}
		return c.finish(n, txt(c.dateSortKeyFrom(d, names)))
	}
	limit := n.attr("date-parts")
	var inner *rt
	if d.hasRange {
		inner = c.renderDateRange(n, parts, d, limit, delim)
	} else {
		inner = c.renderDateParts(parts, d.from, limit, delim)
	}
	if inner == nil {
		c.markVar(false)
		return nil
	}
	if c.substitute {
		if c.usedVars == nil {
			c.usedVars = map[string]bool{}
		}
		c.usedVars[varName] = true
	}
	c.markVar(true)
	return c.finish(n, inner)
}

func mergeDateParts(locale, explicit []*node) []*node {
	if len(explicit) == 0 {
		return locale
	}
	overrides := map[string]*node{}
	for _, p := range explicit {
		overrides[p.attr("name")] = p
	}
	out := make([]*node, 0, len(locale))
	for _, p := range locale {
		cp := &node{name: p.name, attrs: map[string]string{}}
		for k, v := range p.attrs {
			cp.attrs[k] = v
		}
		if o, ok := overrides[p.attr("name")]; ok {
			for k, v := range o.attrs {
				if k == "name" {
					continue
				}
				cp.attrs[k] = v
			}
		}
		out = append(out, cp)
	}
	return out
}

func (c *ctx) renderDateRange(n *node, parts []*node, d *dateValue, limit, delim string) *rt {
	var infos []*node
	for _, p := range parts {
		if datePartsAllowed(limit, p.attr("name")) {
			infos = append(infos, p)
		}
	}
	first, last := -1, -1
	for i, p := range infos {
		name := p.attr("name")
		fr := c.renderDatePart(p, name, d.from)
		tr := c.renderDatePart(p, name, d.to)
		ft, tt := "", ""
		if fr != nil {
			ft = fr.render(formatText)
		}
		if tr != nil {
			tt = tr.render(formatText)
		}
		if ft != tt {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return c.renderDateParts(parts, d.from, limit, delim)
	}
	rngDelim := "\u2013"
	if v, ok := c.loc.term("year-range-delimiter", "long", false); ok && v != "" {
		rngDelim = v
	}
	if rd := infos[last].attr("range-delimiter"); rd != "" {
		rngDelim = rd
	}
	var out []*rt
	var glue []bool
	add := func(r *rt, noDelim bool) {
		if r == nil {
			return
		}
		out = append(out, r)
		glue = append(glue, noDelim)
	}
	for i, p := range infos {
		name := p.attr("name")
		add(c.renderDatePart(p, name, d.from), false)
		if i == last {
			trimRightParts(out)
			add(txt(rngDelim), true)
			for j := first; j <= last; j++ {
				add(c.renderDatePart(infos[j], infos[j].attr("name"), d.to), j == first)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	var kids []*rt
	for i := range out {
		if i > 0 && !glue[i] && delim != "" {
			kids = append(kids, txt(delim))
		}
		kids = append(kids, out[i])
	}
	if len(kids) == 1 {
		return kids[0]
	}
	return &rt{kids: kids}
}

func trimRightParts(parts []*rt) []*rt {
	for i := len(parts) - 1; i >= 0; i-- {
		if trimRightRT(parts[i]) {
			return parts
		}
	}
	return parts
}

func trimRightRT(r *rt) bool {
	if r == nil {
		return false
	}
	if r.text != "" {
		r.text = strings.TrimRight(r.text, " ")
		return r.text != ""
	}
	for i := len(r.kids) - 1; i >= 0; i-- {
		if trimRightRT(r.kids[i]) {
			return true
		}
	}
	return false
}

func datePartsAllowed(limit, name string) bool {
	switch limit {
	case "year":
		return name == "year"
	case "year-month":
		return name == "year" || name == "month"
	case "year-month-day":
		return true
	}
	return true
}

func (c *ctx) renderDateParts(parts []*node, dp datePart, limit, delim string) *rt {
	var out []*rt
	for _, p := range parts {
		name := p.attr("name")
		if !datePartsAllowed(limit, name) {
			continue
		}
		if r := c.renderDatePart(p, name, dp); r != nil && !r.empty() {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return joinRT(out, delim)
}

func (c *ctx) renderDatePart(p *node, name string, dp datePart) *rt {
	form := p.attr("form")
	if form == "" {
		form = "long"
	}
	switch name {
	case "year":
		if !dp.hasYear {
			return nil
		}
		year := dp.year
		suffix := ""
		if year < 0 {
			year = -year
			if v, ok := c.loc.term("bc", "long", false); ok {
				suffix = v
			}
		} else if year > 0 && year < 500 {
			if v, ok := c.loc.term("ad", "long", false); ok {
				suffix = v
			}
		}
		str := strconv.Itoa(year)
		if form == "short" && len(str) == 4 {
			str = str[len(str)-2:]
		}
		ys := c.implicitYearSuffix()
		if ys != "" {
			if c.doneYearSuffix {
				ys = ""
			} else {
				c.doneYearSuffix = true
			}
		}
		return c.finishInner(p, concat(txt(str), txt(suffix), txt(ys)))
	case "month":
		if !dp.hasMonth {
			if dp.season > 0 {
				id := "season-" + twoDigit(dp.season)
				val, ok := c.loc.term(id, form, false)
				if !ok {
					return nil
				}
				return c.finishInner(p, txt(val))
			}
			return nil
		}
		val := ""
		switch form {
		case "long", "short":
			id := "month-" + twoDigit(dp.month)
			v, ok := c.loc.term(id, form, false)
			if !ok {
				return nil
			}
			val = v
		case "numeric":
			val = strconv.Itoa(dp.month)
		case "numeric-leading-zeros":
			val = twoDigit(dp.month)
		default:
			val = strconv.Itoa(dp.month)
		}
		return c.finishInner(p, txt(val))
	case "day":
		if !dp.hasDay {
			return nil
		}
		val := ""
		switch form {
		case "ordinal":
			if c.loc.boolOpt("limit-day-ordinals-to-day-1") && dp.day != 1 {
				val = strconv.Itoa(dp.day)
			} else {
				gender := ""
				if c.loc != nil {
					id := "month-" + twoDigit(dp.month)
					gender = c.loc.termGenderAttr(id, "long")
				}
				val = strconv.Itoa(dp.day) + c.ordinalSuffix(dp.day, gender)
			}
		case "numeric-leading-zeros":
			val = twoDigit(dp.day)
		default:
			val = strconv.Itoa(dp.day)
		}
		return c.finishInner(p, txt(val))
	}
	return nil
}

func (c *ctx) dateYearString(name string) string {
	d, ok := c.variableDate(name)
	if !ok || d == nil {
		return ""
	}
	if d.literal != "" {
		return strings.ToLower(d.literal)
	}
	if !d.from.hasYear {
		return ""
	}
	year := d.from.year
	prefix := ""
	if year < 0 {
		year = -year
		prefix = "-"
	}
	return prefix + strconv.Itoa(year)
}
