package xpi

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"gotero/internal/i18n"
)

func l10nLangOrderFor(locale string) []string {
	if locale == i18n.EnUS {
		return []string{"en-US", "en", "zh-CN", "zh"}
	}
	return []string{"zh-CN", "zh", "en-US", "en"}
}

type l10nIndexKey struct {
	p      *Plugin
	locale string
}

type l10nIndex struct {
	langs   []string
	dirs    map[string][]string
	bundles map[string]*ftlBundle
	props   map[string]map[string]string
	files   map[string]map[string]string
	all     map[string]string
}

var l10nIndexes sync.Map

var localeRegRe = regexp.MustCompile(`\[\s*["']locale["']\s*,\s*["'][^"']*["']\s*,\s*["']([^"']+)["']\s*,\s*["']([^"']+)["']\s*\]`)

func (p *Plugin) l10nIndex() *l10nIndex {
	loc := i18n.Current()
	key := l10nIndexKey{p: p, locale: loc}
	if v, ok := l10nIndexes.Load(key); ok {
		return v.(*l10nIndex)
	}
	idx := p.buildL10nIndex(loc)
	if v, loaded := l10nIndexes.LoadOrStore(key, idx); loaded {
		return v.(*l10nIndex)
	}
	return idx
}

func (p *Plugin) buildL10nIndex(activeLocale string) *l10nIndex {
	idx := &l10nIndex{
		dirs:    map[string][]string{},
		bundles: map[string]*ftlBundle{},
		props:   map[string]map[string]string{},
		files:   map[string]map[string]string{},
	}
	addDir := func(lang, dir string) {
		lang = strings.TrimSpace(lang)
		dir = strings.Trim(strings.TrimSpace(dir), "/")
		if lang == "" || dir == "" {
			return
		}
		for _, d := range idx.dirs[lang] {
			if d == dir {
				return
			}
		}
		idx.dirs[lang] = append(idx.dirs[lang], dir)
	}
	names := make([]string, 0, len(p.arch.files))
	for name := range p.arch.files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		segs := strings.Split(name, "/")
		for i := 0; i+2 < len(segs); i++ {
			if segs[i] == "locale" {
				addDir(segs[i+1], strings.Join(segs[:i+2], "/"))
				break
			}
		}
	}
	p.addRegisteredLocaleDirs(addDir)
	langOrder := l10nLangOrderFor(activeLocale)
	for _, lang := range langOrder {
		if _, ok := idx.dirs[lang]; ok {
			idx.langs = append(idx.langs, lang)
		}
	}
	var rest []string
	for lang := range idx.dirs {
		known := false
		for _, want := range langOrder {
			if lang == want {
				known = true
				break
			}
		}
		if !known {
			rest = append(rest, lang)
		}
	}
	sort.Strings(rest)
	idx.langs = append(idx.langs, rest...)

	for _, lang := range idx.langs {
		bundle := newFTLBundle()
		for _, dir := range idx.dirs[lang] {
			prefix := dir + "/"
			for _, name := range names {
				if !strings.HasPrefix(name, prefix) {
					continue
				}
				switch strings.ToLower(path.Ext(name)) {
				case ".ftl":
					bundle.merge(parseFTL(string(p.arch.files[name])))
				case ".properties":
					m := parseProperties(string(p.arch.files[name]))
					idx.files[name] = m
					if idx.props[lang] == nil {
						idx.props[lang] = map[string]string{}
					}
					for k, v := range m {
						idx.props[lang][k] = v
					}
				}
			}
		}
		idx.bundles[lang] = bundle
	}
	idx.all = map[string]string{}
	for i := len(idx.langs) - 1; i >= 0; i-- {
		for k, v := range idx.props[idx.langs[i]] {
			idx.all[k] = v
		}
	}
	return idx
}

func (p *Plugin) addRegisteredLocaleDirs(add func(lang, dir string)) {
	if src, ok := p.arch.resolve(p.rootURI + "bootstrap.js"); ok {
		for _, m := range localeRegRe.FindAllStringSubmatch(src, -1) {
			add(m[1], m[2])
		}
	}
	if src, ok := p.arch.resolve("chrome.manifest"); ok {
		for _, line := range strings.Split(src, "\n") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 4 && fields[0] == "locale" {
				add(fields[2], fields[3])
			}
		}
	}
}

func (p *Plugin) l10nLookup(id string, args map[string]any) (string, map[string]string, bool) {
	if id == "" {
		return id, nil, false
	}
	idx := p.l10nIndex()
	for _, lang := range idx.langs {
		bundle := idx.bundles[lang]
		if bundle == nil {
			continue
		}
		msg, ok := bundle.messages[id]
		if !ok {
			continue
		}
		text := bundle.formatPattern(msg.value, args, lang, 0)
		var attrs map[string]string
		if len(msg.attrs) > 0 {
			attrs = make(map[string]string, len(msg.attrs))
			for name, pattern := range msg.attrs {
				attrs[name] = bundle.formatPattern(pattern, args, lang, 0)
			}
		}
		return text, attrs, true
	}
	return id, nil, false
}

func (p *Plugin) l10n(id string, args map[string]any) (string, map[string]string) {
	text, attrs, _ := p.l10nLookup(id, args)
	return text, attrs
}

func (p *Plugin) propertyBundle(ref string) map[string]string {
	idx := p.l10nIndex()
	rel := chromeRel(ref)
	base := path.Base(rel)
	for _, lang := range idx.langs {
		for _, dir := range idx.dirs[lang] {
			if m, ok := idx.files[path.Join(dir, base)]; ok {
				return m
			}
		}
	}
	if m, ok := idx.files[rel]; ok {
		return m
	}
	return nil
}

func chromeRel(ref string) string {
	s := strings.TrimSpace(ref)
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			s = rest[j+1:]
		} else {
			s = ""
		}
	}
	return strings.TrimPrefix(s, "/")
}

func parseProperties(src string) map[string]string {
	out := map[string]string{}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimLeft(lines[i], " \t\f")
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		for endsWithOddBackslash(line) && i+1 < len(lines) {
			i++
			line = line[:len(line)-1] + strings.TrimLeft(lines[i], " \t\f")
		}
		key, value := splitProperty(line)
		if key == "" {
			continue
		}
		out[unescapeProperty(key)] = unescapeProperty(value)
	}
	return out
}

func endsWithOddBackslash(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

func splitProperty(line string) (string, string) {
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\\' {
			i++
			continue
		}
		if c == '=' || c == ':' {
			return strings.TrimSpace(line[:i]), strings.TrimLeft(line[i+1:], " \t\f")
		}
		if c == ' ' || c == '\t' || c == '\f' {
			key := line[:i]
			rest := strings.TrimLeft(line[i:], " \t\f")
			if strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, ":") {
				rest = strings.TrimLeft(rest[1:], " \t\f")
			}
			return key, rest
		}
	}
	return line, ""
}

func unescapeProperty(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			break
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 < len(s) {
				n, err := strconv.ParseUint(s[i+1:i+5], 16, 32)
				if err == nil {
					b.WriteRune(rune(n))
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

type l10nReply struct {
	Value      string            `json:"value"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		h.Set("l10n", func(id string, argsJSON string) string {
			var args map[string]any
			if argsJSON != "" {
				_ = json.Unmarshal([]byte(argsJSON), &args)
			}
			text, attrs, ok := p.l10nLookup(id, args)
			if !ok {
				return ""
			}
			raw, err := json.Marshal(l10nReply{Value: text, Attributes: attrs})
			if err != nil {
				return ""
			}
			return string(raw)
		})
		h.Set("bundle", func(ref string) string {
			m := p.propertyBundle(ref)
			if m == nil {
				return ""
			}
			raw, err := json.Marshal(m)
			if err != nil {
				return ""
			}
			return string(raw)
		})
		h.Set("locale", func() string {
			return i18n.Current()
		})
		h.Set("intlAll", func() string {
			raw, err := json.Marshal(p.l10nIndex().all)
			if err != nil {
				return "{}"
			}
			return string(raw)
		})
	})
}
