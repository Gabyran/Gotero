package csl

import (
	"errors"
	"strings"
)

type termValue struct {
	single    string
	multiple  string
	hasSingle bool
	hasMulti  bool
	gender    string
}

type localeData struct {
	lang    string
	terms   map[string]*termValue
	dates   map[string]*node
	options map[string]string
}

func termKey(name, form, gender string) string {
	return name + "\x00" + form + "\x00" + gender
}

func newLocaleData(root *node) *localeData {
	l := &localeData{
		lang:    root.attr("xml:lang"),
		terms:   map[string]*termValue{},
		dates:   map[string]*node{},
		options: map[string]string{},
	}
	for _, c := range root.kids {
		switch c.name {
		case "terms":
			for _, t := range c.kids {
				if t.name != "term" {
					continue
				}
				if t.has("__self-closed") {
					continue
				}
				name := t.attr("name")
				if name == "" {
					continue
				}
				form := t.attr("form")
				if form == "" {
					form = "long"
				}
				gender := t.attr("gender-form")
				v := &termValue{gender: t.attr("gender")}
				single := t.kid("single")
				multi := t.kid("multiple")
				if single != nil || multi != nil {
					if single != nil {
						v.single = textOf(single)
						v.hasSingle = true
					}
					if multi != nil {
						v.multiple = textOf(multi)
						v.hasMulti = true
					}
				} else {
					v.single = textOf(t)
					v.hasSingle = true
				}
				l.terms[termKey(name, form, gender)] = v
			}
		case "date":
			form := c.attr("form")
			if form != "" {
				l.dates[form] = c
			}
		case "style-options":
			for k, v := range c.attrs {
				l.options[k] = v
			}
		}
		if c.name == "dates" {
			for _, d := range c.kids {
				if d.name == "date" {
					if form := d.attr("form"); form != "" {
						l.dates[form] = d
					}
				}
			}
		}
	}
	return l
}

func textOf(n *node) string {
	return strings.Trim(n.text, "\r\n\t")
}

func termText(n *node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.Trim(n.text, "\r\n\t"))
	for _, k := range n.kids {
		b.WriteString("<")
		b.WriteString(k.name)
		for name, val := range k.attrs {
			b.WriteString(" ")
			b.WriteString(name)
			b.WriteString("=\"")
			b.WriteString(val)
			b.WriteString("\"")
		}
		b.WriteString(">")
		b.WriteString(termText(k))
		b.WriteString("</")
		b.WriteString(k.name)
		b.WriteString(">")
	}
	return b.String()
}

type localeSet struct {
	chain   []*localeData
	options map[string]string
	primary string
	langLen int
}

func langMatches(rule, lang string) bool {
	if rule == "" {
		return true
	}
	if rule == lang {
		return true
	}
	if !strings.Contains(rule, "-") && (lang == rule || strings.HasPrefix(lang, rule+"-")) {
		return true
	}
	return false
}

func langFamily(lang string) string {
	if i := strings.Index(lang, "-"); i > 0 {
		return lang[:i]
	}
	return lang
}

func newLocaleSet(s *style, lang string, locales map[string]string, forceLocale bool) (*localeSet, error) {
	primary := lang
	if !forceLocale && s.defaultLocale != "" {
		primary = s.defaultLocale
	}
	if primary == "" {
		primary = "en-US"
	}
	ls := &localeSet{options: map[string]string{}, primary: primary}
	var langSpecific, generic []*localeData
	for _, n := range s.localeNodes {
		if !langMatches(n.attr("xml:lang"), primary) {
			continue
		}
		if n.attr("xml:lang") == "" {
			generic = append(generic, newLocaleData(n))
		} else {
			langSpecific = append(langSpecific, newLocaleData(n))
		}
	}
	ls.chain = append(ls.chain, langSpecific...)
	ls.chain = append(ls.chain, generic...)
	ls.langLen = len(ls.chain)
	var langs []string
	add := func(l string) {
		if l == "" {
			return
		}
		for _, x := range langs {
			if x == l {
				return
			}
		}
		langs = append(langs, l)
	}
	add(primary)
	add(langFamily(primary))
	add(lang)
	add(langFamily(lang))
	add("en-US")
	for i, l := range langs {
		xml, ok := locales[l]
		if !ok {
			continue
		}
		root, err := parseTree([]byte(xml))
		if err != nil {
			continue
		}
		ls.chain = append(ls.chain, newLocaleData(root))
		if i == 0 && l == primary {
			ls.langLen = len(ls.chain)
		}
	}
	if len(ls.chain) == 0 {
		return nil, errors.New("locale not provided: " + primary)
	}
	for i := len(ls.chain) - 1; i >= 0; i-- {
		for k, v := range ls.chain[i].options {
			ls.options[k] = v
		}
	}
	return ls, nil
}

func (l *localeSet) term(name, form string, plural bool) (string, bool) {
	return l.termGender(name, form, plural, "")
}

func (l *localeSet) termGender(name, form string, plural bool, gender string) (string, bool) {
	return l.termGenderLimit(name, form, plural, gender, len(l.chain))
}

func (l *localeSet) termGenderLimit(name, form string, plural bool, gender string, limit int) (string, bool) {
	if form == "" {
		form = "long"
	}
	chain := l.chain
	if limit > 0 && limit < len(chain) {
		chain = chain[:limit]
	}
	forms := formChain(form)
	for _, loc := range chain {
		for _, f := range forms {
			for _, g := range []string{gender, ""} {
				if v, ok := loc.terms[termKey(name, f, g)]; ok {
					if plural {
						if v.hasMulti {
							return v.multiple, true
						}
						if v.hasSingle {
							return v.single, true
						}
					} else if v.hasSingle {
						return v.single, true
					} else if v.hasMulti {
						return v.multiple, true
					}
				}
			}
			if f == "long" {
				break
			}
		}
	}
	return "", false
}

func formChain(form string) []string {
	switch form {
	case "symbol":
		return []string{"symbol", "short", "long"}
	case "verb-short":
		return []string{"verb-short", "verb", "long"}
	case "long", "":
		return []string{"long"}
	}
	return []string{form, "long"}
}

func (l *localeSet) hasTerm(name, form string) bool {
	_, ok := l.term(name, form, false)
	return ok
}

func (l *localeSet) exactTerm(name, form string) (string, bool) {
	if l == nil {
		return "", false
	}
	for _, loc := range l.chain {
		if v, ok := loc.terms[termKey(name, form, "")]; ok && v.hasSingle {
			return v.single, true
		}
	}
	return "", false
}

func (l *localeSet) termGenderAttr(name, form string) string {
	if form == "" {
		form = "long"
	}
	for _, loc := range l.chain {
		for _, f := range []string{form, "long"} {
			if v, ok := loc.terms[termKey(name, f, "")]; ok {
				return v.gender
			}
			if f == "long" {
				break
			}
		}
	}
	return ""
}

func (l *localeSet) dateFormat(form string) *node {
	for _, loc := range l.chain {
		if d, ok := loc.dates[form]; ok {
			return d
		}
	}
	return nil
}

func (l *localeSet) opt(name string) (string, bool) {
	v, ok := l.options[name]
	return v, ok
}

func (l *localeSet) boolOpt(name string) bool {
	v, ok := l.options[name]
	if !ok {
		return false
	}
	return v == "true"
}
