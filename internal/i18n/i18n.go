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

// Locale describes a supported application UI language.
type Locale struct {
	Code     string
	Name     string // Endonym shown in language selectors (e.g. "简体中文", "English").
	Fallback string // Optional fallback locale code before DefaultLocale.
}

var supportedLocales = []Locale{
	{Code: ZhCN, Name: "简体中文"},
	{Code: EnUS, Name: "English"},
}

//go:embed locales/*.json
var localeFS embed.FS

// Catalog holds an immutable message map for a single locale.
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

// T translates msg using this catalog (falling back through fallback chain, then msg).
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

// Tf formats a translated format string.
func (c *Catalog) Tf(format string, args ...any) string {
	return fmt.Sprintf(c.T(format), args...)
}

// TCtx translates msg in the given disambiguation context, falling back to T(msg).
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

// Has reports whether this catalog defines an explicit entry for key.
func (c *Catalog) Has(key string) bool {
	if c == nil {
		return false
	}
	v, ok := c.messages[key]
	return ok && v != ""
}

// Messages returns a shallow copy of the catalog's own translation map.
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

// Supported returns a copy of the supported UI locales in display order.
func Supported() []Locale {
	out := make([]Locale, len(supportedLocales))
	copy(out, supportedLocales)
	return out
}

// IsSupported reports whether code is a canonical supported locale.
func IsSupported(code string) bool {
	for _, loc := range supportedLocales {
		if loc.Code == code {
			return true
		}
	}
	return false
}

// CatalogFor returns the immutable catalog for a canonical or normalized locale code.
func CatalogFor(code string) *Catalog {
	norm := Normalize(code)
	if IsSupported(norm) {
		return loadCatalog(norm)
	}
	return loadCatalog(DefaultLocale)
}

// Normalize maps a BCP-47 or POSIX locale string (e.g. "en_US.UTF-8", "zh-Hans-CN", "auto")
// to a canonical supported locale code, "auto", or "" if unrecognized/empty.
func Normalize(tag string) string {
	s := strings.TrimSpace(tag)
	if s == "" {
		return ""
	}
	if strings.EqualFold(s, Auto) || strings.EqualFold(s, "system") {
		return Auto
	}
	// Strip encoding / modifier suffixes like ".UTF-8" or "@euro".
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
	// Primary language subtag matching.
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

// Resolve turns a requested preference ("", "auto", "zh-CN", "en-US", …) and a
// detected system locale into a canonical supported locale code.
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
		// Strip encoding/modifier to check POSIX C/POSIX sentinel.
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
		// Any recognized non-Chinese system locale (e.g. ja-JP, de-DE, fr-FR) falls back to English.
		return EnUS
	default:
		if IsSupported(req) {
			return req
		}
		return DefaultLocale
	}
}

// SetLocale resolves requested against the OS locale and activates it globally.
// Returns the effective canonical locale code.
func SetLocale(requested string) string {
	return SetLocaleWithSystem(requested, DetectSystemLocale())
}

// SetLocaleWithSystem resolves requested against an explicit system locale and activates it.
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

// Current returns the active effective locale code (e.g. "zh-CN" or "en-US").
func Current() string {
	return active.Load().effective
}

// Requested returns the active requested locale preference ("auto", "zh-CN", "en-US").
func Requested() string {
	return active.Load().requested
}

// T translates msg using the currently active locale.
func T(msg string) string {
	return active.Load().catalog.T(msg)
}

// Tf translates format using the currently active locale and applies fmt.Sprintf.
func Tf(format string, args ...any) string {
	return active.Load().catalog.Tf(format, args...)
}

// TCtx translates msg in the given context using the currently active locale.
func TCtx(ctx, msg string) string {
	return active.Load().catalog.TCtx(ctx, msg)
}
