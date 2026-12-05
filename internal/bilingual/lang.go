package bilingual

import (
	"strings"
	"unicode"
)

type scriptCount struct {
	han, kana, hangul, cyrillic, latin, arabic, greek, thai, other int
}

func (c scriptCount) total() int {
	return c.han + c.kana + c.hangul + c.cyrillic + c.latin + c.arabic + c.greek + c.thai + c.other
}

func countScripts(s string) scriptCount {
	var c scriptCount
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			c.han++
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			c.kana++
		case unicode.Is(unicode.Hangul, r):
			c.hangul++
		case unicode.Is(unicode.Cyrillic, r):
			c.cyrillic++
		case unicode.Is(unicode.Arabic, r):
			c.arabic++
		case unicode.Is(unicode.Greek, r):
			c.greek++
		case unicode.Is(unicode.Thai, r):
			c.thai++
		case unicode.Is(unicode.Latin, r):
			c.latin++
		case unicode.IsLetter(r):
			c.other++
		}
	}
	return c
}

var stopwords = map[string][]string{
	"en": {"the", "and", "of", "to", "in", "is", "that", "for", "with", "are", "this", "we", "on", "by", "as", "be", "from", "which", "an", "it"},
	"fr": {"le", "la", "les", "des", "et", "est", "une", "dans", "que", "pour", "du", "au", "sur", "pas", "avec", "nous", "sont", "cette"},
	"de": {"der", "die", "das", "und", "ist", "nicht", "mit", "ein", "eine", "auf", "für", "von", "dem", "den", "wir", "sich", "auch", "zu"},
	"es": {"el", "los", "las", "del", "y", "que", "en", "una", "por", "con", "para", "es", "se", "su", "como", "más", "este", "al"},
	"it": {"il", "di", "che", "della", "e", "per", "una", "sono", "con", "non", "gli", "nel", "alla", "anche", "questo", "lo", "dei"},
	"pt": {"o", "os", "da", "do", "das", "dos", "que", "em", "uma", "para", "com", "não", "por", "mais", "como", "ao", "se"},
}

func latinLang(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	if len(words) == 0 {
		return ""
	}
	best, bestN := "", 0
	for lang, sw := range stopwords {
		set := map[string]bool{}
		for _, w := range sw {
			set[w] = true
		}
		n := 0
		for _, w := range words {
			if set[w] {
				n++
			}
		}
		if n > bestN || (n == bestN && lang == "en" && n > 0) {
			best, bestN = lang, n
		}
	}
	if bestN < 2 && len(words) > 4 {
		return ""
	}
	if bestN == 0 {
		return ""
	}
	return best
}

func Detect(s string) string {
	c := countScripts(s)
	t := c.total()
	if t == 0 {
		return ""
	}
	frac := func(n int) float64 { return float64(n) / float64(t) }
	switch {
	case c.kana > 0 && frac(c.kana+c.han) > 0.5:
		return "ja"
	case frac(c.hangul) > 0.4:
		return "ko"
	case frac(c.han) > 0.4:
		return "zh"
	case frac(c.cyrillic) > 0.5:
		return "ru"
	case frac(c.arabic) > 0.5:
		return "ar"
	case frac(c.greek) > 0.5:
		return "el"
	case frac(c.thai) > 0.5:
		return "th"
	case frac(c.latin) > 0.6:
		if l := latinLang(s); l != "" {
			return l
		}
		return "latin"
	}
	return ""
}

func baseLang(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if i := strings.IndexAny(code, "-_"); i > 0 {
		code = code[:i]
	}
	return code
}

func AlreadyIn(text, target string) bool {
	d := Detect(text)
	if d == "" {
		return false
	}
	t := baseLang(target)
	if t == "uk" || t == "be" || t == "bg" || t == "sr" {
		return d == "ru" && t == "ru"
	}
	return d == t
}

func Translatable(text string) bool {
	letters := 0
	nonSpace := 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			continue
		}
		nonSpace++
		if unicode.IsLetter(r) {
			letters++
		}
	}
	c := countScripts(text)
	cjk := c.han + c.kana + c.hangul
	if cjk >= 2 {
		return true
	}
	if letters < 3 {
		return false
	}
	if cjk == 0 {
		words := 0
		for _, f := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
			if len([]rune(f)) >= 3 {
				words++
			}
		}
		if words < 1 {
			return false
		}
	}
	return float64(letters) >= float64(nonSpace)*0.35
}

var langNames = map[string]string{
	"zh-CN": "Simplified Chinese",
	"zh-TW": "Traditional Chinese",
	"zh":    "Chinese",
	"en":    "English",
	"ja":    "Japanese",
	"ko":    "Korean",
	"fr":    "French",
	"de":    "German",
	"es":    "Spanish",
	"it":    "Italian",
	"pt":    "Portuguese",
	"ru":    "Russian",
	"ar":    "Arabic",
	"el":    "Greek",
	"th":    "Thai",
	"vi":    "Vietnamese",
	"la":    "Latin",
}

func LangName(code string) string {
	if n, ok := langNames[code]; ok {
		return n
	}
	if n, ok := langNames[baseLang(code)]; ok {
		return n
	}
	return code
}
