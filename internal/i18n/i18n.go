package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	Auto          = "auto"
	DefaultLocale = "zh-CN"
	ZhCN          = "zh-CN"
	EnUS          = "en-US"
)

const ctxSeparator = "\x04"

type Locale struct {
	Code     string
	Name     string
	Fallback string
}

var supportedLocales = []Locale{
	{Code: ZhCN, Name: "简体中文"},
	{Code: EnUS, Name: "English"},
}

//go:embed locales/*.json
var localeFS embed.FS

type Catalog struct {
	code     string
	messages map[string]string
	fallback *Catalog
}

func (c *Catalog) Code() string {
	if c == nil {
		return DefaultLocale
	}
	return c.code
}

func (c *Catalog) T(msg string) string {
	if msg == "" || c == nil {
		return msg
	}
	if v, ok := c.messages[msg]; ok && v != "" {
		return v
	}
	if c.fallback != nil {
		return c.fallback.T(msg)
	}
	return msg
}

func (c *Catalog) Tf(format string, args ...any) string {
	return fmt.Sprintf(c.T(format), args...)
}

func (c *Catalog) TCtx(ctx, msg string) string {
	if msg == "" || c == nil {
		return msg
	}
	if ctx != "" {
		key := ctx + ctxSeparator + msg
		if v, ok := c.messages[key]; ok && v != "" {
			return v
		}
		if c.fallback != nil {
			if v, ok := c.fallback.messages[key]; ok && v != "" {
				return v
			}
		}
	}
	return c.T(msg)
}

func (c *Catalog) Has(key string) bool {
	if c == nil {
		return false
	}
	v, ok := c.messages[key]
	return ok && v != ""
}

func (c *Catalog) Messages() map[string]string {
	if c == nil || len(c.messages) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(c.messages))
	for k, v := range c.messages {
		out[k] = v
	}
	return out
}

type activeState struct {
	requested string
	effective string
	catalog   *Catalog
}

var (
	catalogsMu  sync.Mutex
	catalogsMap = map[string]*Catalog{}
	active      atomic.Pointer[activeState]
)

func init() {
	active.Store(&activeState{
		requested: DefaultLocale,
		effective: DefaultLocale,
		catalog:   loadCatalog(DefaultLocale),
	})
}

func loadCatalog(code string) *Catalog {
	catalogsMu.Lock()
	defer catalogsMu.Unlock()
	return loadCatalogLocked(code)
}

func loadCatalogLocked(code string) *Catalog {
	if c, ok := catalogsMap[code]; ok {
		return c
	}
	var loc Locale
	found := false
	for _, l := range supportedLocales {
		if l.Code == code {
			loc = l
			found = true
			break
		}
	}
	if !found {
		if code == DefaultLocale {
			c := &Catalog{code: DefaultLocale}
			catalogsMap[DefaultLocale] = c
			return c
		}
		return loadCatalogLocked(DefaultLocale)
	}
	var msgs map[string]string
	if data, err := localeFS.ReadFile("locales/" + loc.Code + ".json"); err == nil {
		msgs = map[string]string{}
		if err := json.Unmarshal(data, &msgs); err != nil {
			panic("i18n: invalid locale catalog " + loc.Code + ": " + err.Error())
		}
	}
	overlays, _ := fs.Glob(localeFS, "locales/"+loc.Code+".*.json")
	sort.Strings(overlays)
	for _, name := range overlays {
		data, err := localeFS.ReadFile(name)
		if err != nil {
			continue
		}
		extra := map[string]string{}
		if err := json.Unmarshal(data, &extra); err != nil {
			panic("i18n: invalid locale overlay " + name + ": " + err.Error())
		}
		if msgs == nil {
			msgs = make(map[string]string, len(extra))
		}
		for k, v := range extra {
			msgs[k] = v
		}
	}
	c := &Catalog{
		code:     loc.Code,
		messages: msgs,
	}
	catalogsMap[loc.Code] = c
	if loc.Fallback != "" {
		c.fallback = loadCatalogLocked(loc.Fallback)
	}
	return c
}

func Supported() []Locale {
	out := make([]Locale, len(supportedLocales))
	copy(out, supportedLocales)
	return out
}

func IsSupported(code string) bool {
	for _, loc := range supportedLocales {
		if loc.Code == code {
			return true
		}
	}
	return false
}

func CatalogFor(code string) *Catalog {
	norm := Normalize(code)
	if IsSupported(norm) {
		return loadCatalog(norm)
	}
	return loadCatalog(DefaultLocale)
}

func Normalize(tag string) string {
	s := strings.TrimSpace(tag)
	if s == "" {
		return ""
	}
	if strings.EqualFold(s, Auto) || strings.EqualFold(s, "system") {
		return Auto
	}

	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "_", "-")
	lower := strings.ToLower(s)
	if lower == "c" || lower == "posix" {
		return ""
	}
	for _, loc := range supportedLocales {
		if strings.EqualFold(loc.Code, s) {
			return loc.Code
		}
	}

	primary := lower
	if i := strings.IndexByte(primary, '-'); i >= 0 {
		primary = primary[:i]
	}
	switch primary {
	case "zh":
		return ZhCN
	case "en":
		return EnUS
	}
	return ""
}

func Resolve(requested, systemLocale string) string {
	req := Normalize(requested)
	switch req {
	case "":
		return DefaultLocale
	case Auto:
		sys := strings.TrimSpace(systemLocale)
		if sys == "" {
			return DefaultLocale
		}

		base := sys
		if i := strings.IndexAny(base, ".@"); i >= 0 {
			base = base[:i]
		}
		if strings.EqualFold(base, "c") || strings.EqualFold(base, "posix") {
			return DefaultLocale
		}
		if norm := Normalize(sys); norm != "" && norm != Auto {
			return norm
		}

		return EnUS
	default:
		if IsSupported(req) {
			return req
		}
		return DefaultLocale
	}
}

func SetLocale(requested string) string {
	return SetLocaleWithSystem(requested, DetectSystemLocale())
}

func SetLocaleWithSystem(requested, systemLocale string) string {
	req := Normalize(requested)
	if req == "" {
		req = DefaultLocale
	}
	eff := Resolve(req, systemLocale)
	cat := loadCatalog(eff)
	if cat == nil {
		cat = loadCatalog(DefaultLocale)
		eff = DefaultLocale
	}
	active.Store(&activeState{
		requested: req,
		effective: eff,
		catalog:   cat,
	})
	return eff
}

func Current() string {
	return active.Load().effective
}

func Requested() string {
	return active.Load().requested
}

func T(msg string) string {
	return active.Load().catalog.T(msg)
}

func Tf(format string, args ...any) string {
	return active.Load().catalog.Tf(format, args...)
}

func TCtx(ctx, msg string) string {
	return active.Load().catalog.TCtx(ctx, msg)
}
