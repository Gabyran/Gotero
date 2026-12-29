package cite

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type Style struct {
	ID              string
	Title           string
	Class           string
	Version         string
	DefaultLocale   string
	LayoutLocales   []string
	Parent          string
	URL             string
	Updated         string
	Categories      []string
	HasBibliography bool
	XML             string
	Hidden          bool
	FileName        string
}

func (s *Style) IsDependent() bool {
	return s.Parent != "" && s.Parent != s.ID
}

type cslStyleXML struct {
	XMLName       xml.Name `xml:"style"`
	Class         string   `xml:"class,attr"`
	Version       string   `xml:"version,attr"`
	DefaultLocale string   `xml:"default-locale,attr"`
	Info          struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Updated string `xml:"updated"`
		Links   []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Categories []struct {
			CitationFormat string `xml:"citation-format,attr"`
			Term           string `xml:"term,attr"`
		} `xml:"category"`
	} `xml:"info"`
	Citation     cslAreaXML  `xml:"citation"`
	Bibliography *cslAreaXML `xml:"bibliography"`
}

type cslAreaXML struct {
	Layouts []struct {
		Locale string `xml:"locale,attr"`
	} `xml:"layout"`
}

func (parsed *cslStyleXML) layoutLocales() []string {
	areas := []cslAreaXML{parsed.Citation}
	if parsed.Bibliography != nil {
		areas = append(areas, *parsed.Bibliography)
	}
	var out []string
	for _, area := range areas {
		for _, layout := range area.Layouts {
			if tags := strings.Fields(layout.Locale); len(tags) > 0 {
				out = append(out, tags[0])
			}
		}
	}
	return out
}

func ParseStyle(xmlText string) (*Style, error) {
	if strings.TrimSpace(xmlText) == "" {
		return nil, errors.New("cite: empty style")
	}
	var parsed cslStyleXML
	if err := xml.Unmarshal([]byte(xmlText), &parsed); err != nil {
		return nil, fmt.Errorf("cite: invalid style XML: %w", err)
	}
	if parsed.XMLName.Local != "style" {
		return nil, errors.New("cite: not a CSL style")
	}
	if parsed.Info.ID == "" || parsed.Info.Title == "" {
		return nil, errors.New("cite: style id or title missing")
	}
	style := &Style{
		ID:              strings.TrimSpace(parsed.Info.ID),
		Title:           strings.TrimSpace(parsed.Info.Title),
		Class:           parsed.Class,
		Version:         parsed.Version,
		DefaultLocale:   parsed.DefaultLocale,
		LayoutLocales:   parsed.layoutLocales(),
		Updated:         parsed.Info.Updated,
		HasBibliography: parsed.Bibliography != nil,
		XML:             xmlText,
	}
	for _, link := range parsed.Info.Links {
		switch link.Rel {
		case "self":
			style.URL = link.Href
		case "source", "independent-parent":
			if style.Parent == "" {
				style.Parent = link.Href
			}
		}
	}
	if style.Parent == style.ID {
		return nil, fmt.Errorf("cite: style %s references itself as source", style.ID)
	}
	for _, category := range parsed.Info.Categories {
		if category.CitationFormat != "" {
			style.Categories = append(style.Categories, category.CitationFormat)
		} else if category.Term != "" {
			style.Categories = append(style.Categories, category.Term)
		}
	}
	return style, nil
}

type StyleStore interface {
	List(ctx context.Context) ([]*Style, error)
	Get(ctx context.Context, id string) (*Style, error)
	Put(ctx context.Context, style *Style) error
	Delete(ctx context.Context, id string) error
}

type MemoryStyleStore struct {
	mu     sync.RWMutex
	styles map[string]*Style
}

func NewMemoryStyleStore() *MemoryStyleStore {
	return &MemoryStyleStore{styles: make(map[string]*Style)}
}

func (s *MemoryStyleStore) List(ctx context.Context) ([]*Style, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Style, 0, len(s.styles))
	for _, style := range s.styles {
		out = append(out, style)
	}
	return out, nil
}

func (s *MemoryStyleStore) Get(ctx context.Context, id string) (*Style, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if style, ok := s.styles[id]; ok {
		return style, nil
	}
	return nil, ErrStyleNotFound
}

func (s *MemoryStyleStore) Put(ctx context.Context, style *Style) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.styles[style.ID] = style
	return nil
}

func (s *MemoryStyleStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.styles, id)
	return nil
}

var ErrStyleNotFound = errors.New("cite: style not found")

type StyleManager struct {
	store StyleStore
}

func NewStyleManager(store StyleStore) *StyleManager {
	return &StyleManager{store: store}
}

func (m *StyleManager) Install(ctx context.Context, xmlText string) (*Style, error) {
	style, err := ParseStyle(xmlText)
	if err != nil {
		return nil, err
	}
	if style.IsDependent() {
		if _, err := m.store.Get(ctx, style.Parent); err != nil {
			return nil, fmt.Errorf("cite: style references %s, but this style is not installed", style.Parent)
		}
	}
	if err := m.store.Put(ctx, style); err != nil {
		return nil, err
	}
	return style, nil
}

func (m *StyleManager) Update(ctx context.Context, xmlText string) (*Style, error) {
	style, err := ParseStyle(xmlText)
	if err != nil {
		return nil, err
	}
	if _, err := m.store.Get(ctx, style.ID); err != nil {
		return nil, err
	}
	if style.IsDependent() {
		if _, err := m.store.Get(ctx, style.Parent); err != nil {
			return nil, fmt.Errorf("cite: style references %s, but this style is not installed", style.Parent)
		}
	}
	if err := m.store.Put(ctx, style); err != nil {
		return nil, err
	}
	return style, nil
}

func (m *StyleManager) Remove(ctx context.Context, id string) error {
	return m.store.Delete(ctx, id)
}

func (m *StyleManager) List(ctx context.Context) ([]*Style, error) {
	styles, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Style, 0, len(styles))
	for _, style := range styles {
		if !style.Hidden {
			out = append(out, style)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out, nil
}

func (m *StyleManager) Get(ctx context.Context, id string) (*Style, error) {
	return m.store.Get(ctx, id)
}

type ResolvedStyle struct {
	Style              *Style
	Independent        *Style
	Locale             string
	ForceLocale        bool
	UppercaseSubtitles bool
}

func (r *ResolvedStyle) wantedLocales() []string {
	return append([]string{r.Locale, r.Independent.DefaultLocale}, r.Independent.LayoutLocales...)
}

var uppercaseSubtitleStyles = []string{"apa", "academy-of-management", "freshwater-science"}

func (m *StyleManager) Resolve(ctx context.Context, id, locale string) (*ResolvedStyle, error) {
	style, err := m.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	independent := style
	forceLocale := false
	if style.IsDependent() {
		parent, err := m.store.Get(ctx, style.Parent)
		if err != nil {
			return nil, fmt.Errorf("cite: style references %s, but this style is not installed", style.Parent)
		}
		independent = parent
		if style.DefaultLocale != "" {
			forceLocale = true
			locale = style.DefaultLocale
		}
	}
	if locale == "" {
		locale = style.DefaultLocale
	}
	if locale == "" {
		locale = independent.DefaultLocale
	}
	if locale == "" {
		locale = "en-US"
	}
	result := &ResolvedStyle{
		Style:       style,
		Independent: independent,
		Locale:      locale,
		ForceLocale: forceLocale,
	}
	if matchesUppercaseStyle(style.ID) || matchesUppercaseStyle(independent.ID) {
		result.UppercaseSubtitles = true
	}
	return result, nil
}

func matchesUppercaseStyle(id string) bool {
	short := id
	if index := strings.LastIndex(id, "/"); index >= 0 {
		short = id[index+1:]
	}
	for _, prefix := range uppercaseSubtitleStyles {
		if short == prefix || strings.HasPrefix(short, prefix+"-") {
			return true
		}
	}
	return false
}

func ResolveLocale(available []string, want string) string {
	if want == "" {
		want = "en-US"
	}
	for _, locale := range available {
		if strings.EqualFold(locale, want) {
			return locale
		}
	}
	if len(want) >= 2 {
		language := want[:2]
		for _, locale := range available {
			if strings.EqualFold(locale, language) {
				return locale
			}
		}
		upper := language + "-" + strings.ToUpper(language)
		for _, locale := range available {
			if strings.EqualFold(locale, upper) {
				return locale
			}
		}
		for _, locale := range available {
			if strings.HasPrefix(strings.ToLower(locale), strings.ToLower(language)+"-") {
				return locale
			}
		}
	}
	for _, locale := range available {
		if strings.EqualFold(locale, "en-US") {
			return locale
		}
	}
	if len(available) > 0 {
		return available[0]
	}
	return "en-US"
}

type StyleFetcher interface {
	Fetch(ctx context.Context, url string) ([]byte, error)
}

type StyleUpdate struct {
	StyleID string `json:"styleID"`
	Title   string `json:"title"`
	Updated bool   `json:"updated"`
	Err     string `json:"error,omitempty"`
}

func (m *StyleManager) UpdateAll(ctx context.Context, fetcher StyleFetcher) ([]StyleUpdate, error) {
	if fetcher == nil {
		return nil, errors.New("cite: no style fetcher")
	}
	styles, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(styles, func(i, j int) bool { return styles[i].ID < styles[j].ID })
	results := make([]StyleUpdate, 0, len(styles))
	for _, installed := range styles {
		if installed.IsDependent() || installed.URL == "" || !strings.HasPrefix(installed.URL, "http") {
			continue
		}
		result := StyleUpdate{StyleID: installed.ID, Title: installed.Title}
		raw, err := fetcher.Fetch(ctx, installed.URL)
		if err != nil {
			result.Err = err.Error()
			results = append(results, result)
			continue
		}
		updated, err := ParseStyle(string(raw))
		if err != nil {
			result.Err = err.Error()
			results = append(results, result)
			continue
		}
		if updated.ID != installed.ID {
			result.Err = "downloaded style id does not match"
			results = append(results, result)
			continue
		}
		if err := m.store.Put(ctx, updated); err != nil {
			result.Err = err.Error()
			results = append(results, result)
			continue
		}
		result.Updated = true
		result.Title = updated.Title
		results = append(results, result)
	}
	return results, nil
}
