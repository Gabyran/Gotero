package csl

import (
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/language"
)

type localizedLayout struct {
	node *node
	tags []string
	loc  *localeSet
}

type areaLayouts struct {
	main      *node
	localized []localizedLayout
}

func newAreaLayouts(area *node) *areaLayouts {
	nodes := area.kidsNamed("layout")
	if len(nodes) == 0 {
		return &areaLayouts{}
	}
	out := &areaLayouts{main: nodes[len(nodes)-1]}
	for _, n := range nodes[:len(nodes)-1] {
		if tags := strings.Fields(n.attr("locale")); len(tags) > 0 {
			out.localized = append(out.localized, localizedLayout{node: n, tags: tags})
		}
	}
	return out
}

func (e *engine) prepareLayouts(locales map[string]string) {
	e.layouts = map[string]*areaLayouts{
		"citation":     newAreaLayouts(e.style.citation),
		"bibliography": newAreaLayouts(e.style.bibliography),
	}
	if !e.hasLocalizedLayouts() && langFamily(e.style.defaultLocale) == "zh" && langFamily(e.loc.primary) == "zh" {
		for _, set := range e.layouts {
			if set.main != nil {
				set.localized = []localizedLayout{{node: set.main, tags: []string{"en"}}}
			}
		}
	}
	loaded := map[string]*localeSet{}
	for _, set := range e.layouts {
		for i := range set.localized {
			name := localeNameFor(set.localized[i].tags[0], locales)
			if loaded[name] == nil {
				loc, err := newLocaleSet(e.style, name, locales, true)
				if err != nil {
					loc = e.loc
				} else {
					loc.inheritOption("punctuation-in-quote", e.loc)
				}
				loaded[name] = loc
			}
			set.localized[i].loc = loaded[name]
		}
	}
}

func (e *engine) hasLocalizedLayouts() bool {
	for _, set := range e.layouts {
		if len(set.localized) > 0 {
			return true
		}
	}
	return false
}

func (e *engine) layoutFor(area string, it *item) (*node, *localeSet) {
	set := e.layouts[area]
	if set == nil {
		return nil, e.loc
	}
	if it == nil || it.layoutLang == "" || it.layoutLang == canonicalLang(e.loc.primary) {
		return set.main, e.loc
	}
	for _, l := range set.localized {
		for _, tag := range l.tags {
			if layoutTagMatches(tag, it.layoutLang) {
				return l.node, l.loc
			}
		}
	}
	return set.main, e.loc
}

func (l *localeSet) inheritOption(name string, from *localeSet) {
	if value, ok := from.options[name]; ok {
		l.options[name] = value
		return
	}
	delete(l.options, name)
}

func layoutTagMatches(tag, lang string) bool {
	if canonicalLang(tag) == lang {
		return true
	}
	return !strings.ContainsAny(tag, "-_") && strings.EqualFold(tag, langFamily(lang))
}

func canonicalLang(s string) string {
	tag, err := language.Parse(strings.ReplaceAll(strings.TrimSpace(s), "_", "-"))
	if err != nil {
		return ""
	}
	base, confidence := tag.Base()
	if confidence == language.No {
		return ""
	}
	region, _ := tag.Region()
	return base.String() + "-" + region.String()
}

func localeNameFor(tag string, locales map[string]string) string {
	canonical := canonicalLang(tag)
	if canonical == "" {
		return tag
	}
	family := langFamily(canonical)
	for _, name := range []string{canonical, family} {
		if _, ok := locales[name]; ok {
			return name
		}
	}
	var related []string
	for name := range locales {
		if langFamily(name) == family {
			related = append(related, name)
		}
	}
	if len(related) == 0 {
		return canonical
	}
	sort.Strings(related)
	return related[0]
}

func (e *engine) layoutLang(it *item) string {
	if !e.hasLocalizedLayouts() {
		return ""
	}
	if lang := canonicalLang(it.field("language")); lang != "" {
		return lang
	}
	return langFromTitle(it.field("title"), langFamily(e.loc.primary))
}

func langFromTitle(title, styleLang string) string {
	han, otherAsian, latin := false, false, false
	for _, r := range title {
		switch {
		case unicode.Is(unicode.Han, r):
			han = true
		case unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			otherAsian = true
		case unicode.Is(unicode.Latin, r):
			latin = true
		}
	}
	switch styleLang {
	case "zh", "ja", "ko":
		if latin && !han && !otherAsian {
			return "en-US"
		}
	default:
		if han && !otherAsian {
			return "zh-CN"
		}
	}
	return ""
}
