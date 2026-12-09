package cite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"gotero/internal/csl"
)

const (
	DefaultStyleRepoIndexURL   = "https://api.github.com/repos/citation-style-language/styles/git/trees/master"
	DefaultStyleRepoRawBaseURL = "https://raw.githubusercontent.com/citation-style-language/styles/master"
	MaxStyleFileBytes    int64 = 2 << 20
	DefaultStyleRepoCacheTTL   = 24 * time.Hour
	maxRepoIndexBytes    int64 = 16 << 20
)

type RepoEntry struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

type PreviewResult struct {
	StyleID      string
	StyleTitle   string
	Locale       string
	Citation     string
	Bibliography string
}

type RepoClient struct {
	IndexURL    string
	RawBaseURL  string
	HTTPClient  *http.Client
	CachePath   string
	CacheTTL    time.Duration
	MaxBytes    int64
	MinInterval time.Duration

	mu        sync.Mutex
	lastFetch time.Time
}

type repoIndexCache struct {
	FetchedAt time.Time   `json:"fetchedAt"`
	Entries   []RepoEntry `json:"entries"`
}

func NewRepoClient(cachePath string) *RepoClient {
	return &RepoClient{
		IndexURL:   DefaultStyleRepoIndexURL,
		RawBaseURL: DefaultStyleRepoRawBaseURL,
		HTTPClient: &http.Client{Timeout: 20 * time.Second},
		CachePath:  cachePath,
		CacheTTL:   DefaultStyleRepoCacheTTL,
		MaxBytes:   MaxStyleFileBytes,
	}
}

func (c *RepoClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func (c *RepoClient) indexURL() string {
	if strings.TrimSpace(c.IndexURL) != "" {
		return c.IndexURL
	}
	return DefaultStyleRepoIndexURL
}

func (c *RepoClient) rawBaseURL() string {
	if strings.TrimSpace(c.RawBaseURL) != "" {
		return c.RawBaseURL
	}
	return DefaultStyleRepoRawBaseURL
}

func (c *RepoClient) cacheTTL() time.Duration {
	if c.CacheTTL > 0 {
		return c.CacheTTL
	}
	return DefaultStyleRepoCacheTTL
}

func (c *RepoClient) maxStyleBytes() int64 {
	if c.MaxBytes > 0 && c.MaxBytes <= MaxStyleFileBytes {
		return c.MaxBytes
	}
	return MaxStyleFileBytes
}

func (c *RepoClient) FetchIndex(ctx context.Context) ([]RepoEntry, error) {
	cached, hasCache := c.readIndexCache()
	if hasCache && len(cached.Entries) > 0 && time.Since(cached.FetchedAt) < c.cacheTTL() {
		return cached.Entries, nil
	}
	entries, err := c.fetchIndexRemote(ctx)
	if err != nil {
		if hasCache && len(cached.Entries) > 0 {
			return cached.Entries, nil
		}
		return nil, err
	}
	_ = c.writeIndexCache(entries)
	return entries, nil
}

func (c *RepoClient) RefreshIndex(ctx context.Context) ([]RepoEntry, error) {
	entries, err := c.fetchIndexRemote(ctx)
	if err != nil {
		return nil, err
	}
	_ = c.writeIndexCache(entries)
	return entries, nil
}

func (c *RepoClient) fetchIndexRemote(ctx context.Context) ([]RepoEntry, error) {
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.indexURL(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json, application/json")
	req.Header.Set("User-Agent", "Gotero")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cite: style index request failed: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRepoIndexBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxRepoIndexBytes {
		return nil, errors.New("cite: style index exceeds size limit")
	}
	return parseRepoIndex(raw)
}

func parseRepoIndex(raw []byte) ([]RepoEntry, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, errors.New("cite: empty style index")
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
			Name  string `json:"name"`
			Path  string `json:"path"`
			Type  string `json:"type"`
		}
		if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
			return nil, fmt.Errorf("cite: invalid style index JSON: %w", err)
		}
		entries := make([]RepoEntry, 0, len(list))
		for _, item := range list {
			if item.Slug != "" {
				slug, err := validateStyleSlug(item.Slug)
				if err != nil {
					continue
				}
				title := strings.TrimSpace(item.Title)
				if title == "" {
					title = slug
				}
				entries = append(entries, RepoEntry{Slug: slug, Title: title})
				continue
			}
			if item.Type != "" && item.Type != "file" && item.Type != "blob" {
				continue
			}
			p := item.Path
			if p == "" {
				p = item.Name
			}
			if slug, ok := rootCSLSlug(p); ok {
				entries = append(entries, RepoEntry{Slug: slug, Title: slug})
			}
		}
		return sortAndDedupeRepoEntries(entries), nil
	}

	var treeResp struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.Unmarshal([]byte(trimmed), &treeResp); err != nil {
		return nil, fmt.Errorf("cite: invalid style index JSON: %w", err)
	}
	entries := make([]RepoEntry, 0, len(treeResp.Tree))
	for _, node := range treeResp.Tree {
		if node.Type != "" && node.Type != "blob" {
			continue
		}
		if slug, ok := rootCSLSlug(node.Path); ok {
			entries = append(entries, RepoEntry{Slug: slug, Title: slug})
		}
	}
	return sortAndDedupeRepoEntries(entries), nil
}

func rootCSLSlug(pathStr string) (string, bool) {
	if strings.Contains(pathStr, "/") || strings.Contains(pathStr, "\\") {
		return "", false
	}
	if !strings.HasSuffix(strings.ToLower(pathStr), ".csl") {
		return "", false
	}
	rawSlug := pathStr[:len(pathStr)-4]
	slug, err := validateStyleSlug(rawSlug)
	if err != nil {
		return "", false
	}
	return slug, true
}

func sortAndDedupeRepoEntries(entries []RepoEntry) []RepoEntry {
	seen := make(map[string]RepoEntry, len(entries))
	for _, entry := range entries {
		key := strings.ToLower(entry.Slug)
		if _, exists := seen[key]; !exists {
			seen[key] = entry
		}
	}
	out := make([]RepoEntry, 0, len(seen))
	for _, entry := range seen {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		ti := strings.ToLower(out[i].Title)
		tj := strings.ToLower(out[j].Title)
		if ti != tj {
			return ti < tj
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

func (c *RepoClient) readIndexCache() (repoIndexCache, bool) {
	if strings.TrimSpace(c.CachePath) == "" {
		return repoIndexCache{}, false
	}
	raw, err := os.ReadFile(c.CachePath)
	if err != nil {
		return repoIndexCache{}, false
	}
	var cached repoIndexCache
	if err := json.Unmarshal(raw, &cached); err != nil {
		return repoIndexCache{}, false
	}
	return cached, len(cached.Entries) > 0
}

func (c *RepoClient) writeIndexCache(entries []RepoEntry) error {
	if strings.TrimSpace(c.CachePath) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.CachePath), 0o755); err != nil {
		return err
	}
	payload, err := json.Marshal(repoIndexCache{
		FetchedAt: time.Now().UTC(),
		Entries:   entries,
	})
	if err != nil {
		return err
	}
	tmp := c.CachePath + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.CachePath)
}

func (c *RepoClient) throttle(ctx context.Context) error {
	if c.MinInterval <= 0 {
		return nil
	}
	c.mu.Lock()
	wait := time.Until(c.lastFetch.Add(c.MinInterval))
	c.lastFetch = time.Now()
	c.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func validateStyleSlug(slug string) (string, error) {
	if slug == "" {
		return "", errors.New("cite: empty style slug")
	}
	if strings.ContainsAny(slug, "/\\?#%\x00 \t\r\n") {
		return "", fmt.Errorf("cite: invalid style slug %q", slug)
	}
	if strings.Contains(slug, "..") || strings.HasPrefix(slug, ".") || strings.HasSuffix(slug, ".") {
		return "", fmt.Errorf("cite: invalid style slug %q", slug)
	}
	for _, r := range slug {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' || r == '+' {
			continue
		}
		return "", fmt.Errorf("cite: invalid character in style slug %q", slug)
	}
	return slug, nil
}

func (c *RepoClient) FetchStyleXML(ctx context.Context, slug string) ([]byte, *Style, error) {
	cleanSlug, err := validateStyleSlug(slug)
	if err != nil {
		return nil, nil, err
	}
	if err := c.throttle(ctx); err != nil {
		return nil, nil, err
	}
	url := strings.TrimRight(c.rawBaseURL(), "/") + "/" + cleanSlug + ".csl"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", "Gotero")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("cite: fetch style %s failed: %s", cleanSlug, resp.Status)
	}
	maxBytes := c.maxStyleBytes()
	if resp.ContentLength > maxBytes {
		return nil, nil, fmt.Errorf("cite: style %s exceeds %d byte limit", cleanSlug, maxBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, nil, fmt.Errorf("cite: style %s exceeds %d byte limit", cleanSlug, maxBytes)
	}
	style, err := ParseStyle(string(raw))
	if err != nil {
		return nil, nil, err
	}
	if !style.IsDependent() && (style.Class == "" || style.Version == "") {
		return nil, nil, fmt.Errorf("cite: style %s is missing class or version", cleanSlug)
	}
	return raw, style, nil
}

func SearchStyles(entries []RepoEntry, query string, limit int) []RepoEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		out := make([]RepoEntry, len(entries))
		copy(out, entries)
		if limit > 0 && len(out) > limit {
			return out[:limit]
		}
		return out
	}
	terms := strings.Fields(q)
	type scoredEntry struct {
		entry RepoEntry
		score int
	}
	matches := make([]scoredEntry, 0, len(entries))
	for _, entry := range entries {
		slug := strings.ToLower(entry.Slug)
		title := strings.ToLower(entry.Title)
		slugWords := strings.ReplaceAll(slug, "-", " ")
		if !allTermsMatch(terms, slug, title, slugWords) {
			continue
		}
		score := scoreStyleMatch(q, terms, slug, title, slugWords)
		matches = append(matches, scoredEntry{entry: entry, score: score})
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if len(matches[i].entry.Slug) != len(matches[j].entry.Slug) {
			return len(matches[i].entry.Slug) < len(matches[j].entry.Slug)
		}
		ti := strings.ToLower(matches[i].entry.Title)
		tj := strings.ToLower(matches[j].entry.Title)
		if ti != tj {
			return ti < tj
		}
		return matches[i].entry.Slug < matches[j].entry.Slug
	})
	if limit > 0 && len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]RepoEntry, len(matches))
	for i, m := range matches {
		out[i] = m.entry
	}
	return out
}

func allTermsMatch(terms []string, slug, title, slugWords string) bool {
	for _, term := range terms {
		if !strings.Contains(slug, term) && !strings.Contains(title, term) && !strings.Contains(slugWords, term) {
			return false
		}
	}
	return true
}

func scoreStyleMatch(query string, terms []string, slug, title, slugWords string) int {
	score := 0
	if slug == query || title == query {
		score += 1000
	}
	if strings.HasPrefix(slug, query) || strings.HasPrefix(title, query) {
		score += 300
	}
	if strings.Contains(title, query) || strings.Contains(slug, query) || strings.Contains(slugWords, query) {
		score += 150
	}
	for _, term := range terms {
		if hasWordPrefix(title, term) || hasWordPrefix(slugWords, term) {
			score += 40
		}
		if strings.Contains(title, term) {
			score += 20
		}
		if strings.Contains(slug, term) {
			score += 15
		}
	}
	return score
}

func hasWordPrefix(text, prefix string) bool {
	if prefix == "" {
		return false
	}
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, word := range fields {
		if strings.HasPrefix(word, prefix) {
			return true
		}
	}
	return false
}

func previewSampleItems() []map[string]any {
	return []map[string]any{
		{
			"id":   "preview-1",
			"type": "article-journal",
			"title": "Deep Learning",
			"author": []map[string]any{
				{"family": "LeCun", "given": "Yann"},
				{"family": "Bengio", "given": "Yoshua"},
				{"family": "Hinton", "given": "Geoffrey"},
			},
			"container-title": "Nature",
			"volume":          "521",
			"issue":           "7553",
			"page":            "436-444",
			"issued":          map[string]any{"date-parts": [][]int{{2015, 5, 28}}},
			"DOI":             "10.1038/nature14539",
		},
		{
			"id":   "preview-2",
			"type": "book",
			"title": "The Craft of Research",
			"author": []map[string]any{
				{"family": "Booth", "given": "Wayne C."},
				{"family": "Colomb", "given": "Gregory G."},
				{"family": "Williams", "given": "Joseph M."},
			},
			"publisher":       "University of Chicago Press",
			"publisher-place": "Chicago",
			"edition":         "4",
			"issued":          map[string]any{"date-parts": [][]int{{2016}}},
		},
	}
}

func PreviewStyle(xmlBytes []byte, locale string) (PreviewResult, error) {
	style, err := ParseStyle(string(xmlBytes))
	if err != nil {
		return PreviewResult{}, err
	}
	if style.IsDependent() {
		return PreviewResult{}, fmt.Errorf("cite: dependent style %s requires parent %s", style.Title, style.Parent)
	}
	store := NewMemoryStyleStore()
	ctx := context.Background()
	if err := store.Put(ctx, style); err != nil {
		return PreviewResult{}, err
	}
	svc := NewService(NewStyleManager(store), EmbeddedLocales{}, csl.New())
	if strings.TrimSpace(locale) == "" {
		locale = style.DefaultLocale
	}
	if strings.TrimSpace(locale) == "" {
		locale = "en-US"
	}
	eng, err := svc.Acquire(ctx, style.ID, locale, "text")
	if err != nil {
		return PreviewResult{}, err
	}
	if err := eng.Put(ctx, previewSampleItems()...); err != nil {
		return PreviewResult{}, err
	}
	citation, err := eng.Citation(ctx, []CitationItem{{ID: "preview-1"}, {ID: "preview-2"}}, "text")
	if err != nil {
		return PreviewResult{}, err
	}
	bib, err := eng.Bibliography(ctx, []string{"preview-1", "preview-2"}, "text")
	if err != nil {
		return PreviewResult{}, err
	}
	return PreviewResult{
		StyleID:      style.ID,
		StyleTitle:   style.Title,
		Locale:       eng.Locale(),
		Citation:     strings.TrimSpace(citation),
		Bibliography: strings.TrimSpace(bib.Output),
	}, nil
}
