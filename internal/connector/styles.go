package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gotero/internal/cite"
	"gotero/web"
)

var cslTitleRe = regexp.MustCompile(`(?s)<title[^>]*>(.*?)</title>`)

type TitleStyleInstaller struct{}

var ErrInvalidStyle = errors.New("Invalid style")

var ErrStyleNotFound = errors.New("Style not found")

func (TitleStyleInstaller) InstallStyle(_ context.Context, style, origin string) (string, error) {
	if !strings.Contains(style, "<style") || !strings.Contains(style, "purl.org/net/xbiblio/csl") {
		return "", ErrInvalidStyle
	}
	m := cslTitleRe.FindStringSubmatch(style)
	if len(m) != 2 {
		return "", ErrInvalidStyle
	}
	title := strings.TrimSpace(m[1])
	if title == "" {
		return "", ErrInvalidStyle
	}
	return title, nil
}

type StyleFetcher interface {
	FetchStyle(ctx context.Context, styleID string) ([]byte, error)
}

type StyleFetcherFunc func(ctx context.Context, styleID string) ([]byte, error)

func (f StyleFetcherFunc) FetchStyle(ctx context.Context, styleID string) ([]byte, error) {
	return f(ctx, styleID)
}

type HTTPStyleFetcher struct {
	BaseURL    string
	HTTPClient *http.Client
}

func NewHTTPStyleFetcher(baseURL string, client *http.Client) *HTTPStyleFetcher {
	return &HTTPStyleFetcher{
		BaseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTPClient: client,
	}
}

func (f *HTTPStyleFetcher) FetchStyle(ctx context.Context, styleID string) ([]byte, error) {
	if f == nil || f.BaseURL == "" {
		return nil, ErrStyleNotFound
	}
	slug, err := cleanStyleSlug(styleID)
	if err != nil {
		return nil, err
	}
	client := f.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.BaseURL+"/"+slug+".csl", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s", ErrStyleNotFound, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, cite.MaxStyleFileBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > cite.MaxStyleFileBytes {
		return nil, ErrInvalidStyle
	}
	return raw, nil
}

func cleanStyleSlug(styleID string) (string, error) {
	s := strings.TrimSpace(styleID)
	if s == "" {
		return "", ErrInvalidStyle
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		if idx := strings.LastIndex(s, "/"); idx >= 0 {
			s = s[idx+1:]
		}
	}
	s = strings.TrimSuffix(s, ".csl")
	if s == "" || strings.ContainsAny(s, "/\\?#%\x00 \t\r\n") || strings.Contains(s, "..") || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") {
		return "", fmt.Errorf("%w: %q", ErrInvalidStyle, styleID)
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '+' {
			continue
		}
		return "", fmt.Errorf("%w: %q", ErrInvalidStyle, styleID)
	}
	return s, nil
}

func styleShortSlug(id string) string {
	s := strings.TrimSpace(id)
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.TrimSuffix(s, ".csl")
}

var (
	bundledStylesOnce sync.Once
	bundledStylesByID map[string]*cite.Style
	bundledStylesList []*cite.Style
)

func loadBundledStyles() {
	bundledStylesOnce.Do(func() {
		bundledStylesByID = map[string]*cite.Style{}
		names, err := fs.Glob(web.CiteStyles, "*.csl")
		if err != nil {
			return
		}
		for _, name := range names {
			raw, err := fs.ReadFile(web.CiteStyles, name)
			if err != nil {
				continue
			}
			st, err := cite.ParseStyle(string(raw))
			if err != nil {
				continue
			}
			st.FileName = name
			bundledStylesByID[st.ID] = st
			bundledStylesList = append(bundledStylesList, st)
		}
	})
}

func lookupBundledStyle(id string) *cite.Style {
	loadBundledStyles()
	if st, ok := bundledStylesByID[id]; ok {
		return st
	}
	want := styleShortSlug(id)
	if want == "" {
		return nil
	}
	for _, st := range bundledStylesList {
		if styleShortSlug(st.ID) == want || strings.TrimSuffix(st.FileName, ".csl") == want {
			return st
		}
	}
	return nil
}

type StyleRegistry struct {
	mu        sync.RWMutex
	installed map[string]*cite.Style
	cache     map[string]*cite.Style
	alias     map[string]string
	store     cite.StyleStore
	fetcher   StyleFetcher
}

func NewStyleRegistry(fetcher StyleFetcher) *StyleRegistry {
	return &StyleRegistry{
		installed: map[string]*cite.Style{},
		cache:     map[string]*cite.Style{},
		alias:     map[string]string{},
		fetcher:   fetcher,
	}
}

func (r *StyleRegistry) SetFetcher(fetcher StyleFetcher) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fetcher = fetcher
}

func (r *StyleRegistry) SetStore(store cite.StyleStore) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.store = store
}

func (r *StyleRegistry) InstallStyle(ctx context.Context, styleXML, origin string) (string, error) {
	title, err := (TitleStyleInstaller{}).InstallStyle(ctx, styleXML, origin)
	if err != nil {
		return "", err
	}
	parsed, err := cite.ParseStyle(styleXML)
	if err != nil {
		return title, nil
	}
	r.mu.Lock()
	r.installed[parsed.ID] = parsed
	delete(r.cache, parsed.ID)
	stStore := r.store
	r.mu.Unlock()
	if stStore != nil {
		if err := stStore.Put(ctx, parsed); err != nil {
			return "", err
		}
	}
	return parsed.Title, nil
}

func (r *StyleRegistry) InstalledStyles() []string {
	r.mu.RLock()
	seen := make(map[string]bool, len(r.installed))
	for id := range r.installed {
		seen[id] = true
	}
	stStore := r.store
	r.mu.RUnlock()
	if stStore != nil {
		if list, err := stStore.List(context.Background()); err == nil {
			for _, st := range list {
				seen[st.ID] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (r *StyleRegistry) CachedStyles() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.cache))
	for id := range r.cache {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (r *StyleRegistry) HasInstalledStyle(id string) bool {
	r.mu.RLock()
	found := lookupStyleInMap(r.installed, id) != nil
	r.mu.RUnlock()
	if found {
		return true
	}
	return r.lookupStoreStyle(context.Background(), id) != nil
}

func (r *StyleRegistry) lookupStoreStyle(ctx context.Context, id string) *cite.Style {
	r.mu.RLock()
	stStore := r.store
	r.mu.RUnlock()
	if stStore == nil {
		return nil
	}
	if st, err := stStore.Get(ctx, id); err == nil && st != nil {
		return st
	}
	want := styleShortSlug(id)
	if want == "" {
		return nil
	}
	list, err := stStore.List(ctx)
	if err != nil {
		return nil
	}
	for _, st := range list {
		if styleShortSlug(st.ID) == want || strings.TrimSuffix(st.FileName, ".csl") == want {
			return st
		}
	}
	return nil
}

func lookupStyleInMap(m map[string]*cite.Style, id string) *cite.Style {
	if st, ok := m[id]; ok {
		return st
	}
	want := styleShortSlug(id)
	if want == "" {
		return nil
	}
	for k, st := range m {
		if styleShortSlug(k) == want {
			return st
		}
	}
	return nil
}

func (r *StyleRegistry) ResolveStyle(ctx context.Context, styleID string) (*cite.Style, error) {
	bundle, err := r.resolveBundle(ctx, styleID, 0)
	if err != nil {
		return nil, err
	}
	return bundle[0], nil
}

func (r *StyleRegistry) resolveBundle(ctx context.Context, styleID string, depth int) ([]*cite.Style, error) {
	if depth > 4 {
		return nil, ErrInvalidStyle
	}
	key := strings.TrimSpace(styleID)
	if key == "" {
		return nil, ErrInvalidStyle
	}

	r.mu.RLock()
	if st := lookupStyleInMap(r.installed, key); st != nil {
		r.mu.RUnlock()
		return r.withParent(ctx, st, depth)
	}
	r.mu.RUnlock()

	if st := r.lookupStoreStyle(ctx, key); st != nil {
		return r.withParent(ctx, st, depth)
	}

	r.mu.RLock()
	if resolvedID, ok := r.alias[key]; ok {
		if st := r.cache[resolvedID]; st != nil {
			r.mu.RUnlock()
			return r.withParent(ctx, st, depth)
		}
	}
	if st := lookupStyleInMap(r.cache, key); st != nil {
		r.mu.RUnlock()
		return r.withParent(ctx, st, depth)
	}
	fetcher := r.fetcher
	r.mu.RUnlock()

	if st := lookupBundledStyle(key); st != nil {
		return r.withParent(ctx, st, depth)
	}

	if fetcher == nil {
		return nil, ErrStyleNotFound
	}
	raw, err := fetcher.FetchStyle(ctx, key)
	if err != nil {
		return nil, err
	}
	parsed, err := cite.ParseStyle(string(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidStyle, err)
	}

	r.mu.Lock()
	r.cache[parsed.ID] = parsed
	r.alias[key] = parsed.ID
	if slug := styleShortSlug(key); slug != "" {
		r.alias[slug] = parsed.ID
	}
	r.mu.Unlock()

	return r.withParent(ctx, parsed, depth)
}

func (r *StyleRegistry) withParent(ctx context.Context, st *cite.Style, depth int) ([]*cite.Style, error) {
	out := []*cite.Style{st}
	if st.IsDependent() {
		parentBundle, err := r.resolveBundle(ctx, st.Parent, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, parentBundle...)
	}
	return out, nil
}

var (
	serverStyleMu sync.Mutex
	serverStyles  = map[*Server]*StyleRegistry{}
)

func (s *Server) StyleRegistry() *StyleRegistry {
	if reg, ok := s.styles.(*StyleRegistry); ok {
		return reg
	}
	serverStyleMu.Lock()
	defer serverStyleMu.Unlock()
	if reg, ok := serverStyles[s]; ok {
		return reg
	}
	reg := NewStyleRegistry(nil)
	if ss, ok := s.store.(cite.StyleStore); ok {
		reg.SetStore(ss)
	}
	serverStyles[s] = reg
	return reg
}

func (s *Server) SetStyleFetcher(fetcher StyleFetcher) {
	s.StyleRegistry().SetFetcher(fetcher)
}
