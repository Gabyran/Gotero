package bibtex

import (
	"regexp"
	"strings"
	"sync"
)

var (
	accentPairRe   = regexp.MustCompile("{?(\\\\[`\"'^~=]){?\\\\?([A-Za-z])}")
	accentLetterRe = regexp.MustCompile(`(\\[a-z]){(\\?[A-Za-z])}`)
	textitRe       = regexp.MustCompile(`\\textit\{([^}]+)\}`)
	textbfRe       = regexp.MustCompile(`\\textbf\{([^}]+)\}`)
	subRe          = regexp.MustCompile(`\$([^{$]*)_\{([^}]+)\}\$`)
	subTextrmRe    = regexp.MustCompile(`\$([^{$]*)_\{\\textrm\{([^}$]+)\}\}\$`)
	supRe          = regexp.MustCompile(`\$([^{$]*)\^\{([^}]+)\}\$`)
	supTextrmRe    = regexp.MustCompile(`\$([^{$]*)\^\{\\textrm\{([^}]+)\}\}\$`)
	textscRe       = regexp.MustCompile(`\\textsc\{([^}]+)`)
	dollarRe       = regexp.MustCompile(`\$([^$]+)\$`)
	killBracesRe   = regexp.MustCompile(`([^\\])[{}]+`)
	chopSlashRe    = regexp.MustCompile(`([^\\])\\([#$%&~_^\\{}])`)
	doubleSlashRe  = regexp.MustCompile(`\\\\`)

	italicMarkupRe   = regexp.MustCompile(`\{\\textless\}i\{\\textgreater\}(.+?)\{\\textless\}/i\{\\textgreater\}`)
	boldMarkupRe     = regexp.MustCompile(`\{\\textless\}b\{\\textgreater\}(.+?)\{\\textless\}/b\{\\textgreater\}`)
	supMarkupRe      = regexp.MustCompile(`\{\\textless\}sup\{\\textgreater\}(.+?)\{\\textless\}/sup\{\\textgreater\}`)
	subMarkupRe      = regexp.MustCompile(`\{\\textless\}sub\{\\textgreater\}(.+?)\{\\textless\}/sub\{\\textgreater\}`)
	spanCapsMarkupRe = regexp.MustCompile(`\{\\textless\}span\sstyle="small-caps"\{\\textgreater\}(.+?)\{\\textless\}/span\{\\textgreater\}`)
	scMarkupRe       = regexp.MustCompile(`\{\\textless\}sc\{\\textgreater\}(.+?)\{\\textless\}/sc\{\\textgreater\}`)

	emptyParagraphRe = regexp.MustCompile(`<p>\s*</p>`)
)

var texToUnicodeIndex = func() map[string]string {
	m := make(map[string]string, len(texToUnicode))
	for _, pair := range texToUnicode {
		if _, ok := m[pair.tex]; !ok {
			m[pair.tex] = pair.value
		}
	}
	return m
}()

func texLookup(tex string) (string, bool) {
	value, ok := texToUnicodeIndex[tex]
	return value, ok
}

func xcase(prefix, cased, tag, tex string) string {
	out := ""
	if prefix != "" {
		out = "$" + prefix + "$"
	}
	if value, ok := texLookup("$" + tex + "{" + cased + "}$"); ok {
		return out + value
	}
	return out + "<" + tag + ">" + cased + "</" + tag + ">"
}

func mapTeXmarkup(tex string) string {
	tex = textitRe.ReplaceAllString(tex, "<i>$1</i>")
	tex = textbfRe.ReplaceAllString(tex, "<b>$1</b>")
	tex = subRe.ReplaceAllStringFunc(tex, func(m string) string {
		g := subRe.FindStringSubmatch(m)
		return xcase(g[1], g[2], "sub", "_")
	})
	tex = subTextrmRe.ReplaceAllStringFunc(tex, func(m string) string {
		g := subTextrmRe.FindStringSubmatch(m)
		return xcase(g[1], g[2], "sub", "_")
	})
	tex = supRe.ReplaceAllStringFunc(tex, func(m string) string {
		g := supRe.FindStringSubmatch(m)
		return xcase(g[1], g[2], "sup", "^")
	})
	tex = supTextrmRe.ReplaceAllStringFunc(tex, func(m string) string {
		g := supTextrmRe.FindStringSubmatch(m)
		return xcase(g[1], g[2], "sup", "^")
	})
	tex = textscRe.ReplaceAllString(tex, `<span style="small-caps">$1</span>`)
	return tex
}

type preparedTexPair struct {
	tex          string
	bare         string
	value        string
	hasBackslash bool
	hasDollar    bool
}

var (
	preparedTexOnce  sync.Once
	preparedTexAll   []preparedTexPair
	preparedTexPlain []preparedTexPair
)

func ensurePreparedTex() {
	preparedTexOnce.Do(func() {
		stripBraces := strings.NewReplacer("{", "", "}", "")
		preparedTexAll = make([]preparedTexPair, 0, len(texToUnicode))
		for _, pair := range texToUnicode {
			bare := stripBraces.Replace(pair.tex)
			if bare == pair.tex {
				bare = ""
			}
			p := preparedTexPair{
				tex:          pair.tex,
				bare:         bare,
				value:        pair.value,
				hasBackslash: strings.IndexByte(pair.tex, '\\') >= 0,
				hasDollar:    strings.IndexByte(pair.tex, '$') >= 0,
			}
			preparedTexAll = append(preparedTexAll, p)
			if !p.hasBackslash && !p.hasDollar {
				preparedTexPlain = append(preparedTexPlain, p)
			}
		}
	})
}

func needsSpaceCollapse(s string) bool {
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return true
		}
		if c == ' ' {
			if prevSpace {
				return true
			}
			prevSpace = true
			continue
		}
		if c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' {
			return true
		}
		prevSpace = false
	}
	return false
}

func unescapeBibTeX(value string) string {
	if len(value) < 2 {
		return value
	}
	hasBackslash := strings.IndexByte(value, '\\') >= 0
	hasDollar := strings.IndexByte(value, '$') >= 0
	if hasBackslash {
		value = accentPairRe.ReplaceAllStringFunc(value, func(m string) string {
			g := accentPairRe.FindStringSubmatch(m)
			return "{" + g[1] + g[2] + "}"
		})
		value = accentLetterRe.ReplaceAllStringFunc(value, func(m string) string {
			g := accentLetterRe.FindStringSubmatch(m)
			return "{" + g[1] + " " + g[2] + "}"
		})
	}
	if hasBackslash || hasDollar {
		value = mapTeXmarkup(value)
		hasBackslash = strings.IndexByte(value, '\\') >= 0
		hasDollar = strings.IndexByte(value, '$') >= 0
	}
	ensurePreparedTex()
	pairs := preparedTexPlain
	if hasBackslash || hasDollar {
		pairs = preparedTexAll
	}
	for _, pair := range pairs {
		if pair.hasBackslash && !hasBackslash {
			continue
		}
		if pair.hasDollar && !hasDollar {
			continue
		}
		for strings.Contains(value, pair.tex) {
			value = strings.ReplaceAll(value, pair.tex, pair.value)
		}
		if pair.bare != "" {
			for strings.Contains(value, pair.bare) {
				value = strings.ReplaceAll(value, pair.bare, pair.value)
			}
		}
	}
	if strings.IndexByte(value, '$') >= 0 {
		if loc := dollarRe.FindStringIndex(value); loc != nil {
			value = value[:loc[0]] + value[loc[0]+1:loc[1]-1] + value[loc[1]:]
		}
	}
	if strings.IndexByte(value, '{') >= 0 || strings.IndexByte(value, '}') >= 0 {
		value = killBracesRe.ReplaceAllString(value, "$1")
		if len(value) > 0 && value[0] == '{' {
			value = value[1:]
		}
	}
	if strings.IndexByte(value, '\\') >= 0 {
		value = chopSlashRe.ReplaceAllString(value, "$1$2")
		value = chopSlashRe.ReplaceAllString(value, "$1$2")
		runes := []rune(value)
		if len(runes) > 1 && runes[0] == '\\' && strings.ContainsRune("#$%&~_^\\{}", runes[1]) {
			runes = runes[1:]
		}
		if len(runes) > 1 && runes[len(runes)-1] == '\\' && strings.ContainsRune("#$%&~_^\\{}", runes[len(runes)-2]) {
			runes = runes[:len(runes)-1]
		}
		value = doubleSlashRe.ReplaceAllString(string(runes), `\`)
	}
	if needsSpaceCollapse(value) {
		return jsSpaceRunRe.ReplaceAllString(value, " ")
	}
	return value
}

var (
	hashDollarRe  = regexp.MustCompile(`([#$%&_])`)
	protectCapsRe = regexp.MustCompile(`(.)\b([\p{L}\d]*\p{Lu}[\p{L}\d]*)|^([\p{L}\d]+\p{Lu}[\p{L}\d]*)`)
)

var alwaysMap = map[rune]string{
	'|':  "{\\textbar}",
	'<':  "{\\textless}",
	'>':  "{\\textgreater}",
	'~':  "{\\textasciitilde}",
	'^':  "{\\textasciicircum}",
	'\\': "{\\textbackslash}",
	'{':  "\\{\\vphantom{\\}}",
	'}':  "\\vphantom{\\{}\\}",
}

const (
	vphantomOpen  = `\vphantom{\{}`
	vphantomClose = `\vphantom{\}}`
)

func collapseVphantom(s string) string {
	type token struct {
		start, end int
		open       bool
	}
	for {
		var tokens []token
		for i := 0; i < len(s); {
			if strings.HasPrefix(s[i:], vphantomOpen) {
				tokens = append(tokens, token{i, i + len(vphantomOpen), true})
				i += len(vphantomOpen)
				continue
			}
			if strings.HasPrefix(s[i:], vphantomClose) {
				tokens = append(tokens, token{i, i + len(vphantomClose), false})
				i += len(vphantomClose)
				continue
			}
			i++
		}
		paired := false
		for i := 0; i+1 < len(tokens); i++ {
			if !tokens[i].open && tokens[i+1].open {
				s = s[:tokens[i].start] + s[tokens[i].end:tokens[i+1].start] + s[tokens[i+1].end:]
				paired = true
				break
			}
		}
		if !paired {
			return s
		}
	}
}

func escapeSpecialCharacters(str string) string {
	var b strings.Builder
	for _, r := range str {
		if mapped, ok := alwaysMap[r]; ok {
			b.WriteString(mapped)
			continue
		}
		b.WriteRune(r)
	}
	newStr := hashDollarRe.ReplaceAllString(b.String(), "\\$1")
	if strings.Contains(newStr, "\\vphantom") {
		newStr = collapseVphantom(newStr)
	}
	return newStr
}

func mapHTMLmarkup(characters string) string {
	characters = italicMarkupRe.ReplaceAllString(characters, `\textit{$1}`)
	characters = boldMarkupRe.ReplaceAllString(characters, `\textbf{$1}`)
	characters = supMarkupRe.ReplaceAllString(characters, `$$^{\textrm{$1}}$$`)
	characters = subMarkupRe.ReplaceAllString(characters, `$$_{\textrm{$1}}$$`)
	characters = spanCapsMarkupRe.ReplaceAllString(characters, `\textsc{$1}`)
	characters = scMarkupRe.ReplaceAllString(characters, `\textsc{$1}`)
	return characters
}

func protectCaps(value string) string {
	return protectCapsRe.ReplaceAllString(value, "${1}{${2}${3}}")
}

func mapAccents(value string) string {
	var b strings.Builder
	var u2t map[rune]string
	for _, r := range value {
		if r >= 0x80 && r <= 0xFFFF {
			if u2t == nil {
				u2t = unicodeToTexMap()
			}
			if mapped, ok := u2t[r]; ok {
				b.WriteString(mapped)
			} else {
				b.WriteString("?")
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

var htmlEntityRe = regexp.MustCompile(`&lt;ZOTERO([^/]+)/&gt;`)

func htmlSpecialChars(str string) string {
	if str == "" {
		return ""
	}
	str = strings.ReplaceAll(str, "&", "&amp;")
	str = strings.ReplaceAll(str, "\"", "&quot;")
	str = strings.ReplaceAll(str, "'", "&apos;")
	str = strings.ReplaceAll(str, "<", "&lt;")
	str = strings.ReplaceAll(str, ">", "&gt;")
	return htmlEntityRe.ReplaceAllStringFunc(str, func(m string) string {
		name := htmlEntityRe.FindStringSubmatch(m)[1]
		switch name {
		case "BREAK":
			return "<br/>"
		case "HELLIP":
			return "&#8230;"
		}
		return name
	})
}

func text2html(str string) string {
	str = htmlSpecialChars(str)
	str = strings.ReplaceAll(str, "\n\n", "</p><p>")
	str = strings.ReplaceAll(str, "\n", "<br/>")
	str = strings.ReplaceAll(str, "  ", "&nbsp; ")
	str = "<p>" + str + "</p>"
	return emptyParagraphRe.ReplaceAllString(str, "<p>&nbsp;</p>")
}
