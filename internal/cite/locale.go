package cite

import (
	"embed"
	"path"
	"sort"
	"strings"
)

//go:embed data/locales/*.xml
var embeddedLocales embed.FS

type LocaleStore interface {
	Available() []string
	Locale(lang string) (string, bool)
}

type EmbeddedLocales struct{}

func (EmbeddedLocales) Available() []string {
	entries, err := embeddedLocales.ReadDir("data/locales")
	if err != nil {
		return nil
	}
	langs := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".xml") {
			continue
		}
		langs = append(langs, strings.TrimSuffix(strings.TrimPrefix(name, "locales-"), ".xml"))
	}
	sort.Strings(langs)
	return langs
}

func (EmbeddedLocales) Locale(lang string) (string, bool) {
	content, err := embeddedLocales.ReadFile(path.Join("data/locales", "locales-"+lang+".xml"))
	if err != nil {
		return "", false
	}
	return string(content), true
}

type MapLocales map[string]string

func (m MapLocales) Available() []string {
	langs := make([]string, 0, len(m))
	for lang := range m {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	return langs
}

func (m MapLocales) Locale(lang string) (string, bool) {
	value, ok := m[lang]
	return value, ok
}

func localeBundle(store LocaleStore, wanted ...string) (map[string]string, string) {
	available := store.Available()
	if len(available) == 0 {
		return nil, ""
	}
	resolved := ResolveLocale(available, wanted[0])
	names := []string{resolved}
	if len(resolved) >= 2 {
		names = append(names, resolved[:2])
	}
	names = append(names, "en-US")
	for _, extra := range wanted[1:] {
		if extra != "" {
			names = append(names, ResolveLocale(available, extra))
		}
	}
	bundle := make(map[string]string, len(names))
	for _, name := range names {
		if _, ok := bundle[name]; ok {
			continue
		}
		if xml, ok := store.Locale(name); ok {
			bundle[name] = xml
		}
	}
	if _, ok := bundle[resolved]; !ok {
		return nil, ""
	}
	return bundle, resolved
}
