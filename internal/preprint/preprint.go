package preprint

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	defaultCrossrefBaseURL = "https://api.crossref.org"
	defaultBioRxivBaseURL  = "https://api.biorxiv.org"
	defaultArXivBaseURL    = "https://export.arxiv.org"
	defaultUserAgent       = "gotero/0.1 (https://github.com/Gabyran/gotero)"
	defaultHTTPTimeout     = 15 * time.Second
	maxResponseBytes       = 4 << 20
)

var (
	ErrNetworkDisabled = errors.New("external network disabled in tests")
	errNotFound        = errors.New("not found")
	reModernArXiv      = regexp.MustCompile(`^\d{4}\.\d{4,5}(?:v\d+)?$`)
	reOldArXiv         = regexp.MustCompile(`^[a-z-]+(?:\.[a-z-]+)?/\d{7}(?:v\d+)?$`)
	reVersionSfx       = regexp.MustCompile(`(?i)v\d+$`)
	reBioDOI           = regexp.MustCompile(`(?i)(10\.1101/[^/?#\s]+)`)
)

type PreprintRef struct {
	Kind    string
	DOI     string
	ArXivID string
	URL     string
}

func (r PreprintRef) LookupDOI() string {
	if d := NormalizeDOI(r.DOI); d != "" {
		return d
	}
	if id := stripArXivVersion(r.ArXivID); id != "" {
		return "10.48550/arXiv." + id
	}
	return ""
}

type PublishedVersion struct {
	DOI     string
	Title   string
	Journal string
	Date    string
	Volume  string
	Issue   string
	Pages   string
	URL     string
}

type cacheEntry struct {
	pub   PublishedVersion
	found bool
}

type inflightCall struct {
	done chan struct{}
	pub  PublishedVersion
	ok   bool
	err  error
}

type Checker struct {
	CrossrefBaseURL string
	BioRxivBaseURL  string
	ArXivBaseURL    string
	HTTPClient      *http.Client

	mu       sync.Mutex
	cache    map[string]cacheEntry
	inflight map[string]*inflightCall
}

func NewChecker() *Checker {
	return &Checker{
		CrossrefBaseURL: defaultCrossrefBaseURL,
		BioRxivBaseURL:  defaultBioRxivBaseURL,
		ArXivBaseURL:    defaultArXivBaseURL,
		HTTPClient:      &http.Client{Timeout: defaultHTTPTimeout},
		cache:           map[string]cacheEntry{},
		inflight:        map[string]*inflightCall{},
	}
}

func NormalizeDOI(raw string) string {
	s := strings.TrimSpace(raw)
	for {
		prev := s
		low := strings.ToLower(s)
		for _, prefix := range []string{
			"https://doi.org/",
			"http://doi.org/",
			"https://dx.doi.org/",
			"http://dx.doi.org/",
			"doi.org/",
			"dx.doi.org/",
			"doi:",
			"doi ",
		} {
			if strings.HasPrefix(low, prefix) {
				s = s[len(prefix):]
				break
			}
		}
		s = strings.TrimSpace(s)
		if s == prev {
			break
		}
	}
	s = strings.TrimRight(s, " \t\r\n.,;\"'")
	return strings.TrimSpace(s)
}

func isPreprintDOI(doi string) bool {
	low := strings.ToLower(NormalizeDOI(doi))
	return strings.HasPrefix(low, "10.48550/arxiv.") || strings.HasPrefix(low, "10.1101/")
}

func firstField(fields map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(fields[k]); v != "" {
			return v
		}
	}
	return ""
}

func stripArXivVersion(id string) string {
	id = strings.TrimSpace(id)
	return reVersionSfx.ReplaceAllString(id, "")
}

func extractArXivID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 6 && strings.EqualFold(s[:6], "arxiv:") {
		s = strings.TrimSpace(s[6:])
	}
	if idx := strings.IndexAny(s, " \t\r\n["); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimRight(s, ".,;)]")
	if strings.HasSuffix(strings.ToLower(s), ".pdf") {
		s = s[:len(s)-4]
	}
	if reModernArXiv.MatchString(s) || reOldArXiv.MatchString(s) {
		return stripArXivVersion(s)
	}
	return ""
}

func extractArXivFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "arxiv.org" && host != "www.arxiv.org" && host != "export.arxiv.org" {
		return ""
	}
	p := strings.Trim(u.Path, "/")
	for _, prefix := range []string{"abs/", "pdf/", "html/", "e-print/"} {
		if strings.HasPrefix(strings.ToLower(p), prefix) {
			return extractArXivID(p[len(prefix):])
		}
	}
	return ""
}

func extractBioMedRxivFromURL(rawURL string) (string, string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", "", false
	}
	host := strings.ToLower(u.Hostname())
	kind := ""
	switch {
	case host == "biorxiv.org" || strings.HasSuffix(host, ".biorxiv.org"):
		kind = "biorxiv"
	case host == "medrxiv.org" || strings.HasSuffix(host, ".medrxiv.org"):
		kind = "medrxiv"
	default:
		return "", "", false
	}
	m := reBioDOI.FindStringSubmatch(u.Path)
	if len(m) < 2 {
		return kind, "", true
	}
	doi := m[1]
	for _, sfx := range []string{".article-metrics", ".article-info", ".abstract", ".full", ".pdf"} {
		if strings.HasSuffix(strings.ToLower(doi), sfx) {
			doi = doi[:len(doi)-len(sfx)]
		}
	}
	doi = reVersionSfx.ReplaceAllString(doi, "")
	return kind, NormalizeDOI(doi), true
}

func parseExtraLineKV(line string) (string, string, bool) {
	idx := strings.IndexByte(line, ':')
	if idx <= 0 {
		return "", "", false
	}
	key := strings.ToLower(strings.TrimSpace(line[:idx]))
	val := strings.TrimSpace(line[idx+1:])
	return key, val, true
}

func extraHasKey(extra, wantKey string) bool {
	want := strings.ToLower(strings.TrimSpace(wantKey))
	for _, line := range strings.Split(extra, "\n") {
		if k, _, ok := parseExtraLineKV(line); ok && k == want {
			return true
		}
	}
	return false
}

func extractExtraField(extra, wantKey string) string {
	want := strings.ToLower(strings.TrimSpace(wantKey))
	for _, line := range strings.Split(extra, "\n") {
		if k, v, ok := parseExtraLineKV(line); ok && k == want {
			return v
		}
	}
	return ""
}

func DetectPreprint(itemType string, fields map[string]string) (PreprintRef, bool) {
	typ := strings.TrimSpace(itemType)
	doi := NormalizeDOI(firstField(fields, "DOI", "doi"))
	urlRaw := firstField(fields, "url", "URL")
	archiveID := firstField(fields, "archiveID", "archiveId")
	extra := firstField(fields, "extra", "Extra")
	repo := strings.ToLower(firstField(fields, "repository"))

	if doi == "" && extra != "" {
		if extraDOI := extractExtraField(extra, "DOI"); extraDOI != "" {
			doi = NormalizeDOI(extraDOI)
		}
	}

	if strings.EqualFold(typ, "journalArticle") {
		if extraHasKey(extra, "Preprint DOI") {
			return PreprintRef{}, false
		}
		if doi != "" && !isPreprintDOI(doi) {
			return PreprintRef{}, false
		}
	}

	ref := PreprintRef{
		DOI: doi,
		URL: urlRaw,
	}

	if strings.HasPrefix(strings.ToLower(doi), "10.48550/arxiv.") {
		ref.Kind = "arxiv"
		ref.ArXivID = extractArXivID(doi[len("10.48550/arxiv."):])
	}

	if ref.ArXivID == "" && urlRaw != "" {
		if id := extractArXivFromURL(urlRaw); id != "" {
			ref.Kind = "arxiv"
			ref.ArXivID = id
		}
	}

	if urlKind, urlDOI, ok := extractBioMedRxivFromURL(urlRaw); ok {
		if ref.Kind == "" {
			ref.Kind = urlKind
		}
		if ref.DOI == "" && urlDOI != "" {
			ref.DOI = urlDOI
		}
	}

	if strings.HasPrefix(strings.ToLower(ref.DOI), "10.1101/") && ref.Kind == "" {
		if strings.Contains(repo, "medrxiv") || strings.Contains(strings.ToLower(urlRaw), "medrxiv.org") {
			ref.Kind = "medrxiv"
		} else {
			ref.Kind = "biorxiv"
		}
	}

	if ref.ArXivID == "" && archiveID != "" {
		if id := extractArXivID(archiveID); id != "" {
			ref.Kind = "arxiv"
			ref.ArXivID = id
		}
	}

	if ref.ArXivID == "" && extra != "" {
		if v := extractExtraField(extra, "arXiv"); v != "" {
			if id := extractArXivID(v); id != "" {
				ref.Kind = "arxiv"
				ref.ArXivID = id
			}
		}
	}

	if ref.Kind == "" {
		if strings.EqualFold(typ, "preprint") {
			ref.Kind = "preprint"
		} else {
			return PreprintRef{}, false
		}
	}

	return ref, true
}

func (c *Checker) crossrefBaseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.CrossrefBaseURL), "/")
	if b == "" {
		return defaultCrossrefBaseURL
	}
	return b
}

func (c *Checker) bioRxivBaseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.BioRxivBaseURL), "/")
	if b == "" {
		return defaultBioRxivBaseURL
	}
	return b
}

func (c *Checker) arXivBaseURL() string {
	b := strings.TrimRight(strings.TrimSpace(c.ArXivBaseURL), "/")
	if b == "" {
		return defaultArXivBaseURL
	}
	return b
}

func (c *Checker) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: defaultHTTPTimeout}
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func (c *Checker) checkTestNetworkAllowed(endpoint string) error {
	if !testing.Testing() {
		return nil
	}
	if c.HTTPClient != nil && c.HTTPClient.Transport != nil {
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return ErrNetworkDisabled
	}
	if !isLoopbackHost(u.Hostname()) {
		return ErrNetworkDisabled
	}
	return nil
}

func escapeDOIPath(doi string) string {
	parts := strings.Split(doi, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

type crossrefDate struct {
	DateParts [][]int `json:"date-parts"`
}

type crossrefRelation struct {
	IDType string `json:"id-type"`
	ID     string `json:"id"`
}

type crossrefMessage struct {
	DOI             string                        `json:"DOI"`
	Title           []string                      `json:"title"`
	ContainerTitle  []string                      `json:"container-title"`
	Volume          string                        `json:"volume"`
	Issue           string                        `json:"issue"`
	Page            string                        `json:"page"`
	URL             string                        `json:"URL"`
	PublishedPrint  *crossrefDate                 `json:"published-print"`
	Published       *crossrefDate                 `json:"published"`
	PublishedOnline *crossrefDate                 `json:"published-online"`
	Issued          *crossrefDate                 `json:"issued"`
	Relation        map[string][]crossrefRelation `json:"relation"`
}

type crossrefResponse struct {
	Message crossrefMessage `json:"message"`
}

type bioRxivDetailsResponse struct {
	Collection []struct {
		DOI       string `json:"doi"`
		Version   string `json:"version"`
		Published string `json:"published"`
	} `json:"collection"`
}

type arxivAtomFeed struct {
	Entries []struct {
		DOI string `xml:"http://arxiv.org/schemas/atom doi"`
	} `xml:"entry"`
}

func (c *Checker) doGet(ctx context.Context, endpoint, accept string) ([]byte, error) {
	if err := c.checkTestNetworkAllowed(endpoint); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
}

func (c *Checker) fetchWork(ctx context.Context, doi string) (crossrefMessage, error) {
	endpoint := c.crossrefBaseURL() + "/works/" + escapeDOIPath(doi)
	body, err := c.doGet(ctx, endpoint, "application/json")
	if err != nil {
		return crossrefMessage{}, err
	}
	var payload crossrefResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return crossrefMessage{}, err
	}
	return payload.Message, nil
}

func (c *Checker) lookupBioRxivTarget(ctx context.Context, server, doi string) (string, error) {
	endpoint := c.bioRxivBaseURL() + "/details/" + url.PathEscape(server) + "/" + escapeDOIPath(doi)
	body, err := c.doGet(ctx, endpoint, "application/json")
	if err != nil {
		if errors.Is(err, errNotFound) {
			return "", nil
		}
		return "", err
	}
	var payload bioRxivDetailsResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	for i := len(payload.Collection) - 1; i >= 0; i-- {
		raw := strings.TrimSpace(payload.Collection[i].Published)
		if raw == "" || strings.EqualFold(raw, "NA") {
			continue
		}
		cand := NormalizeDOI(raw)
		if cand == "" || strings.EqualFold(cand, doi) || isPreprintDOI(cand) {
			continue
		}
		return cand, nil
	}
	return "", nil
}

func (c *Checker) lookupArXivTarget(ctx context.Context, arxivID, lookupDOI string) (string, error) {
	endpoint := c.arXivBaseURL() + "/api/query?id_list=" + url.QueryEscape(arxivID)
	body, err := c.doGet(ctx, endpoint, "application/atom+xml")
	if err != nil {
		if errors.Is(err, errNotFound) {
			return "", nil
		}
		return "", err
	}
	var feed arxivAtomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return "", err
	}
	for _, entry := range feed.Entries {
		cand := NormalizeDOI(entry.DOI)
		if cand == "" || strings.EqualFold(cand, lookupDOI) || isPreprintDOI(cand) {
			continue
		}
		return cand, nil
	}
	return "", nil
}

func (c *Checker) lookupCrossrefTarget(ctx context.Context, lookupDOI string) (string, error) {
	preMsg, err := c.fetchWork(ctx, lookupDOI)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return "", nil
		}
		return "", err
	}
	for _, rel := range preMsg.Relation["is-preprint-of"] {
		if !strings.EqualFold(strings.TrimSpace(rel.IDType), "doi") {
			continue
		}
		cand := NormalizeDOI(rel.ID)
		if cand == "" || strings.EqualFold(cand, lookupDOI) {
			continue
		}
		return cand, nil
	}
	return "", nil
}

func formatCrossrefDate(dates ...*crossrefDate) string {
	for _, d := range dates {
		if d == nil || len(d.DateParts) == 0 || len(d.DateParts[0]) == 0 {
			continue
		}
		parts := d.DateParts[0]
		if parts[0] <= 0 {
			continue
		}
		switch len(parts) {
		case 1:
			return fmt.Sprintf("%04d", parts[0])
		case 2:
			return fmt.Sprintf("%04d-%02d", parts[0], parts[1])
		default:
			return fmt.Sprintf("%04d-%02d-%02d", parts[0], parts[1], parts[2])
		}
	}
	return ""
}

func firstNonEmptySlice(items []string) string {
	for _, item := range items {
		if s := strings.TrimSpace(item); s != "" {
			return s
		}
	}
	return ""
}

func (c *Checker) Check(ctx context.Context, ref PreprintRef) (PublishedVersion, bool, error) {
	lookupDOI := ref.LookupDOI()
	if lookupDOI == "" {
		return PublishedVersion{}, false, nil
	}
	key := strings.ToLower(ref.Kind + "|" + lookupDOI)

	c.mu.Lock()
	if c.cache == nil {
		c.cache = map[string]cacheEntry{}
	}
	if c.inflight == nil {
		c.inflight = map[string]*inflightCall{}
	}
	if entry, ok := c.cache[key]; ok {
		c.mu.Unlock()
		return entry.pub, entry.found, nil
	}
	if call, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		select {
		case <-call.done:
			return call.pub, call.ok, call.err
		case <-ctx.Done():
			return PublishedVersion{}, false, ctx.Err()
		}
	}
	call := &inflightCall{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	pub, ok, err := c.checkUncached(ctx, ref, lookupDOI)

	c.mu.Lock()
	delete(c.inflight, key)
	if err == nil {
		c.cache[key] = cacheEntry{pub: pub, found: ok}
	}
	call.pub = pub
	call.ok = ok
	call.err = err
	close(call.done)
	c.mu.Unlock()

	return pub, ok, err
}

func (c *Checker) checkUncached(ctx context.Context, ref PreprintRef, lookupDOI string) (PublishedVersion, bool, error) {
	var (
		targetDOI string
		err       error
	)

	switch {
	case ref.Kind == "biorxiv" || ref.Kind == "medrxiv" || strings.HasPrefix(strings.ToLower(lookupDOI), "10.1101/"):
		server := "biorxiv"
		if ref.Kind == "medrxiv" {
			server = "medrxiv"
		}
		targetDOI, err = c.lookupBioRxivTarget(ctx, server, lookupDOI)
	case ref.Kind == "arxiv" || ref.ArXivID != "":
		arxivID := stripArXivVersion(ref.ArXivID)
		if arxivID == "" && strings.HasPrefix(strings.ToLower(lookupDOI), "10.48550/arxiv.") {
			arxivID = extractArXivID(lookupDOI[len("10.48550/arxiv."):])
		}
		if arxivID == "" {
			return PublishedVersion{}, false, nil
		}
		targetDOI, err = c.lookupArXivTarget(ctx, arxivID, lookupDOI)
	default:
		targetDOI, err = c.lookupCrossrefTarget(ctx, lookupDOI)
	}
	if err != nil {
		return PublishedVersion{}, false, err
	}
	if targetDOI == "" {
		return PublishedVersion{}, false, nil
	}

	pubMsg, err := c.fetchWork(ctx, targetDOI)
	if err != nil {
		if errors.Is(err, errNotFound) {
			return PublishedVersion{}, false, nil
		}
		return PublishedVersion{}, false, err
	}

	pubDOI := NormalizeDOI(pubMsg.DOI)
	if pubDOI == "" {
		pubDOI = targetDOI
	}
	pubURL := strings.TrimSpace(pubMsg.URL)
	if pubURL == "" && pubDOI != "" {
		pubURL = "https://doi.org/" + pubDOI
	}

	pub := PublishedVersion{
		DOI:     pubDOI,
		Title:   firstNonEmptySlice(pubMsg.Title),
		Journal: firstNonEmptySlice(pubMsg.ContainerTitle),
		Date:    formatCrossrefDate(pubMsg.PublishedPrint, pubMsg.Published, pubMsg.PublishedOnline, pubMsg.Issued),
		Volume:  strings.TrimSpace(pubMsg.Volume),
		Issue:   strings.TrimSpace(pubMsg.Issue),
		Pages:   strings.TrimSpace(pubMsg.Page),
		URL:     pubURL,
	}
	return pub, true, nil
}

func BuildMergePatch(existingType string, existingFields map[string]string, ref PreprintRef, pub PublishedVersion) (string, map[string]string) {
	_ = existingType
	patch := map[string]string{}

	if v := NormalizeDOI(pub.DOI); v != "" {
		patch["DOI"] = v
	}
	if v := strings.TrimSpace(pub.Title); v != "" {
		patch["title"] = v
	}
	if v := strings.TrimSpace(pub.Journal); v != "" {
		patch["publicationTitle"] = v
	}
	if v := strings.TrimSpace(pub.Date); v != "" {
		patch["date"] = v
	}
	if v := strings.TrimSpace(pub.Volume); v != "" {
		patch["volume"] = v
	}
	if v := strings.TrimSpace(pub.Issue); v != "" {
		patch["issue"] = v
	}
	if v := strings.TrimSpace(pub.Pages); v != "" {
		patch["pages"] = v
	}
	if v := strings.TrimSpace(pub.URL); v != "" {
		patch["url"] = v
	}

	extra := firstField(existingFields, "extra", "Extra")
	normExtra := strings.ReplaceAll(extra, "\r\n", "\n")
	existingLines := strings.Split(normExtra, "\n")

	var appended []string
	preprintDOI := NormalizeDOI(ref.DOI)
	if preprintDOI == "" {
		if existingDOI := NormalizeDOI(firstField(existingFields, "DOI", "doi")); isPreprintDOI(existingDOI) {
			preprintDOI = existingDOI
		}
	}
	if preprintDOI != "" && !strings.EqualFold(preprintDOI, NormalizeDOI(pub.DOI)) {
		if !extraHasKeyValue(existingLines, "preprint doi", preprintDOI) {
			appended = append(appended, "Preprint DOI: "+preprintDOI)
		}
	}

	arxivID := strings.TrimSpace(ref.ArXivID)
	if arxivID != "" {
		if !extraHasKey(normExtra, "arXiv") {
			appended = append(appended, "arXiv: "+arxivID)
		}
	}

	if len(appended) > 0 {
		trimmed := strings.TrimRight(normExtra, "\n")
		if strings.TrimSpace(trimmed) == "" {
			patch["extra"] = strings.Join(appended, "\n")
		} else {
			patch["extra"] = trimmed + "\n" + strings.Join(appended, "\n")
		}
	}

	return "journalArticle", patch
}

func extraHasKeyValue(lines []string, wantKey, wantVal string) bool {
	wantK := strings.ToLower(strings.TrimSpace(wantKey))
	wantV := strings.ToLower(strings.TrimSpace(wantVal))
	for _, line := range lines {
		k, v, ok := parseExtraLineKV(line)
		if ok && k == wantK && strings.ToLower(NormalizeDOI(v)) == wantV {
			return true
		}
	}
	return false
}
