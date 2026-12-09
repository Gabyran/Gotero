package webcapture

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/connector"
)

const (
	MaxRuleBundleBytes  = 4 << 20
	maxRulePatternBytes = 2048
	maxRuleCount        = 4096
)

type RulePack struct {
	Version   int        `json:"version"`
	UpdatedAt string     `json:"updatedAt,omitempty"`
	Rules     []SiteRule `json:"rules"`
}

type SiteRule struct {
	ID         string                    `json:"id"`
	Name       string                    `json:"name"`
	URLPattern string                    `json:"urlPattern"`
	ItemType   string                    `json:"itemType"`
	Fields     map[string]FieldExtractor `json:"fields"`
}

type FieldExtractor struct {
	Sources      []string `json:"sources"`
	CreatorSplit string   `json:"creatorSplit,omitempty"`
}

type SignedBundle struct {
	Payload   json.RawMessage `json:"payload"`
	SHA256    string          `json:"sha256"`
	Signature string          `json:"signature"`
}

type RuleMatch struct {
	RuleID   string
	RuleName string
	ItemType string
	Title    string
	Creators []connector.Creator
	Tags     []connector.Tag
	URL      string
	Fields   map[string]string
}

type CompiledRuleSet struct {
	Version   int
	UpdatedAt string
	rules     []compiledSiteRule
}

type compiledSiteRule struct {
	id       string
	name     string
	urlRe    *regexp.Regexp
	itemType string
	fields   map[string]compiledFieldExtractor
}

type compiledFieldExtractor struct {
	sources      []compiledSource
	creatorSplit string
}

type compiledSource struct {
	kind   string
	target string
	re     *regexp.Regexp
}

type RuleUpdater = RuleStore

type RuleStore struct {
	mu        sync.RWMutex
	cachePath string
	pub       ed25519.PublicKey
	current   *CompiledRuleSet
	etag      string
}

func NewRuleStore(cachePath string, pub ed25519.PublicKey) *RuleStore {
	pubCopy := append(ed25519.PublicKey(nil), pub...)
	return &RuleStore{
		cachePath: cachePath,
		pub:       pubCopy,
	}
}

func (s *RuleStore) LoadCache() error {
	if s == nil {
		return errors.New("webcapture: nil rule store")
	}
	if s.cachePath == "" {
		return errors.New("webcapture: empty rule cache path")
	}
	raw, err := os.ReadFile(s.cachePath)
	if err != nil {
		return err
	}
	rs, err := VerifyAndParseBundle(raw, s.pub)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.current = rs
	s.mu.Unlock()
	return nil
}

func (s *RuleStore) Refresh(ctx context.Context, feedURL string, client *http.Client) error {
	if s == nil {
		return errors.New("webcapture: nil rule store")
	}
	if strings.TrimSpace(feedURL) == "" {
		return errors.New("webcapture: empty rule feed url")
	}
	if client == nil {
		client = http.DefaultClient
	}

	s.mu.RLock()
	etag := s.etag
	s.mu.RUnlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("webcapture: rule refresh HTTP %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxRuleBundleBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > MaxRuleBundleBytes {
		return fmt.Errorf("webcapture: rule bundle exceeds %d bytes", MaxRuleBundleBytes)
	}

	rs, err := VerifyAndParseBundle(raw, s.pub)
	if err != nil {
		return err
	}

	if s.cachePath != "" {
		if err := writeFileAtomic(s.cachePath, raw); err != nil {
			return err
		}
	}

	s.mu.Lock()
	s.current = rs
	if newETag := strings.TrimSpace(resp.Header.Get("ETag")); newETag != "" {
		s.etag = newETag
	}
	s.mu.Unlock()
	return nil
}

func (s *RuleStore) Current() *CompiledRuleSet {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	rs := s.current
	s.mu.RUnlock()
	return rs
}

func (s *RuleStore) ETag() string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	etag := s.etag
	s.mu.RUnlock()
	return etag
}

func (s *RuleStore) Extract(pageURL, htmlContent string) (RuleMatch, bool) {
	rs := s.Current()
	if rs == nil {
		return RuleMatch{}, false
	}
	return rs.Extract(pageURL, htmlContent)
}

func VerifyAndParseBundle(raw []byte, pub ed25519.PublicKey) (*CompiledRuleSet, error) {
	if len(raw) == 0 {
		return nil, errors.New("webcapture: empty rule bundle")
	}
	if len(raw) > MaxRuleBundleBytes {
		return nil, fmt.Errorf("webcapture: rule bundle exceeds %d bytes", MaxRuleBundleBytes)
	}
	if len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("webcapture: invalid ed25519 public key")
	}

	var bundle SignedBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, fmt.Errorf("webcapture: invalid signed bundle json: %w", err)
	}
	if len(bundle.Payload) == 0 {
		return nil, errors.New("webcapture: empty bundle payload")
	}

	wantDigest, err := hex.DecodeString(strings.TrimSpace(bundle.SHA256))
	if err != nil || len(wantDigest) != sha256.Size {
		return nil, errors.New("webcapture: invalid bundle sha256")
	}
	gotDigest := sha256.Sum256(bundle.Payload)
	if subtle.ConstantTimeCompare(gotDigest[:], wantDigest) != 1 {
		return nil, errors.New("webcapture: bundle sha256 mismatch")
	}

	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(bundle.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, errors.New("webcapture: invalid bundle signature encoding")
	}
	if !ed25519.Verify(pub, bundle.Payload, sig) {
		return nil, errors.New("webcapture: bundle signature verification failed")
	}

	var pack RulePack
	if err := json.Unmarshal(bundle.Payload, &pack); err != nil {
		return nil, fmt.Errorf("webcapture: invalid rule pack json: %w", err)
	}
	if pack.Version < 1 {
		return nil, fmt.Errorf("webcapture: invalid rule pack version %d", pack.Version)
	}
	if len(pack.Rules) > maxRuleCount {
		return nil, fmt.Errorf("webcapture: too many rules (%d)", len(pack.Rules))
	}

	compiled := &CompiledRuleSet{
		Version:   pack.Version,
		UpdatedAt: pack.UpdatedAt,
		rules:     make([]compiledSiteRule, 0, len(pack.Rules)),
	}
	for _, r := range pack.Rules {
		cr, err := compileSiteRule(r)
		if err != nil {
			return nil, err
		}
		compiled.rules = append(compiled.rules, cr)
	}
	return compiled, nil
}

func compileSiteRule(r SiteRule) (compiledSiteRule, error) {
	if strings.TrimSpace(r.ID) == "" {
		return compiledSiteRule{}, errors.New("webcapture: rule id is required")
	}
	if strings.TrimSpace(r.URLPattern) == "" {
		return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q empty urlPattern", r.ID)
	}
	if len(r.URLPattern) > maxRulePatternBytes {
		return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q urlPattern exceeds max length", r.ID)
	}
	urlRe, err := regexp.Compile(r.URLPattern)
	if err != nil {
		return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q invalid urlPattern: %w", r.ID, err)
	}

	fields := make(map[string]compiledFieldExtractor, len(r.Fields))
	for fieldName, fe := range r.Fields {
		if strings.TrimSpace(fieldName) == "" {
			return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q has empty field name", r.ID)
		}
		if len(fe.Sources) == 0 {
			return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q field %q has no sources", r.ID, fieldName)
		}
		sources := make([]compiledSource, 0, len(fe.Sources))
		for _, rawSrc := range fe.Sources {
			cs, err := compileExtractorSource(rawSrc)
			if err != nil {
				return compiledSiteRule{}, fmt.Errorf("webcapture: rule %q field %q: %w", r.ID, fieldName, err)
			}
			sources = append(sources, cs)
		}
		fields[fieldName] = compiledFieldExtractor{
			sources:      sources,
			creatorSplit: fe.CreatorSplit,
		}
	}

	return compiledSiteRule{
		id:       r.ID,
		name:     r.Name,
		urlRe:    urlRe,
		itemType: strings.TrimSpace(r.ItemType),
		fields:   fields,
	}, nil
}

func compileExtractorSource(raw string) (compiledSource, error) {
	switch {
	case strings.HasPrefix(raw, "meta:"):
		target := strings.TrimSpace(strings.TrimPrefix(raw, "meta:"))
		if target == "" {
			return compiledSource{}, errors.New("empty meta source name")
		}
		return compiledSource{kind: "meta", target: target}, nil
	case strings.HasPrefix(raw, "jsonld:"):
		target := strings.TrimSpace(strings.TrimPrefix(raw, "jsonld:"))
		if target == "" {
			return compiledSource{}, errors.New("empty jsonld source path")
		}
		return compiledSource{kind: "jsonld", target: target}, nil
	case strings.HasPrefix(raw, "regex:"):
		pattern := strings.TrimPrefix(raw, "regex:")
		if pattern == "" {
			return compiledSource{}, errors.New("empty regex pattern")
		}
		if len(pattern) > maxRulePatternBytes {
			return compiledSource{}, errors.New("regex pattern exceeds max length")
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return compiledSource{}, fmt.Errorf("invalid regex %q: %w", pattern, err)
		}
		return compiledSource{kind: "regex", re: re}, nil
	default:
		return compiledSource{}, fmt.Errorf("unsupported extractor source %q", raw)
	}
}

func (rs *CompiledRuleSet) Extract(pageURL, htmlContent string) (RuleMatch, bool) {
	if rs == nil || len(rs.rules) == 0 {
		return RuleMatch{}, false
	}
	var matched *compiledSiteRule
	for i := range rs.rules {
		if rs.rules[i].urlRe.MatchString(pageURL) {
			matched = &rs.rules[i]
			break
		}
	}
	if matched == nil {
		return RuleMatch{}, false
	}

	pm, err := parseHTMLMeta(pageURL, htmlContent)
	if err != nil {
		pm = &pageMeta{Meta: map[string][]string{}}
	}

	out := RuleMatch{
		RuleID:   matched.id,
		RuleName: matched.name,
		ItemType: matched.itemType,
		Fields:   map[string]string{},
	}

	for fieldName, fe := range matched.fields {
		vals := extractFieldValues(fe.sources, pm, htmlContent)
		if len(vals) == 0 {
			continue
		}
		switch fieldName {
		case "creators":
			for _, v := range vals {
				for _, part := range splitCreatorValues(v, fe.creatorSplit) {
					if c, ok := parseCreatorName(part, "author"); ok {
						out.Creators = append(out.Creators, c)
					}
				}
			}
		case "tags", "keywords":
			for _, v := range vals {
				if fe.creatorSplit != "" {
					out.Tags = appendTags(out.Tags, splitCreatorValues(v, fe.creatorSplit))
				} else {
					out.Tags = appendTags(out.Tags, splitKeywords(v))
				}
			}
		case "itemType":
			out.ItemType = vals[0]
		case "title":
			out.Title = vals[0]
		case "url":
			out.URL = vals[0]
		case "date":
			out.Fields["date"] = normalizeDate(vals[0])
		default:
			out.Fields[fieldName] = vals[0]
		}
	}

	return out, true
}

func extractFieldValues(sources []compiledSource, pm *pageMeta, rawHTML string) []string {
	for _, src := range sources {
		var vals []string
		switch src.kind {
		case "meta":
			vals = pm.all(src.target)
		case "jsonld":
			vals = extractJSONLDPath(pm.JSONLD, src.target)
		case "regex":
			vals = extractRegexValues(src.re, rawHTML)
		}
		if len(vals) > 0 {
			return vals
		}
	}
	return nil
}

func extractRegexValues(re *regexp.Regexp, rawHTML string) []string {
	matches := re.FindAllStringSubmatch(rawHTML, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		picked := ""
		if len(m) > 1 {
			for _, g := range m[1:] {
				if strings.TrimSpace(g) != "" {
					picked = g
					break
				}
			}
		} else if len(m) == 1 {
			picked = m[0]
		}
		cleaned := normalizeSpace(stdhtml.UnescapeString(picked))
		if cleaned != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func extractJSONLDPath(blocks []map[string]any, path string) []string {
	if len(blocks) == 0 {
		return nil
	}
	segments := strings.Split(path, ".")
	var current []any
	for _, b := range blocks {
		current = append(current, b)
	}
	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		key, idxMode, idx := parsePathSegment(seg)
		var next []any
		for _, node := range current {
			next = append(next, stepJSONLDNode(node, key, idxMode, idx)...)
		}
		current = next
		if len(current) == 0 {
			return nil
		}
	}

	var out []string
	for _, node := range current {
		out = append(out, flattenJSONLDLeaf(node)...)
	}
	return out
}

func parsePathSegment(seg string) (string, string, int) {
	open := strings.IndexByte(seg, '[')
	close := strings.LastIndexByte(seg, ']')
	if open < 0 || close <= open || close != len(seg)-1 {
		return seg, "", -1
	}
	key := seg[:open]
	inner := strings.TrimSpace(seg[open+1 : close])
	if inner == "*" {
		return key, "*", -1
	}
	idx, err := strconv.Atoi(inner)
	if err != nil || idx < 0 {
		return seg, "", -1
	}
	return key, "index", idx
}

func stepJSONLDNode(node any, key, idxMode string, idx int) []any {
	switch x := node.(type) {
	case []any:
		var out []any
		for _, elem := range x {
			out = append(out, stepJSONLDNode(elem, key, idxMode, idx)...)
		}
		return out
	case map[string]any:
		val, ok := x[key]
		if !ok || val == nil {
			return nil
		}
		if idxMode == "" {
			if arr, isArr := val.([]any); isArr {
				return arr
			}
			return []any{val}
		}
		arr, isArr := val.([]any)
		if !isArr {
			if idxMode == "*" || idx == 0 {
				return []any{val}
			}
			return nil
		}
		if idxMode == "*" {
			return arr
		}
		if idx >= 0 && idx < len(arr) {
			return []any{arr[idx]}
		}
		return nil
	default:
		return nil
	}
}

func flattenJSONLDLeaf(node any) []string {
	switch x := node.(type) {
	case string:
		if s := strings.TrimSpace(x); s != "" {
			return []string{s}
		}
	case float64:
		return []string{strconv.FormatFloat(x, 'f', -1, 64)}
	case bool:
		return []string{strconv.FormatBool(x)}
	case []any:
		var out []string
		for _, elem := range x {
			out = append(out, flattenJSONLDLeaf(elem)...)
		}
		return out
	case map[string]any:
		if name, ok := jsonLDString(x["name"]); ok {
			return []string{name}
		}
		given, _ := jsonLDString(x["givenName"])
		family, _ := jsonLDString(x["familyName"])
		if family != "" && given != "" {
			return []string{family + ", " + given}
		}
		if family != "" {
			return []string{family}
		}
		if given != "" {
			return []string{given}
		}
	}
	return nil
}

func splitCreatorValues(raw, sep string) []string {
	if sep == "" {
		if s := strings.TrimSpace(raw); s != "" {
			return []string{s}
		}
		return nil
	}
	parts := strings.Split(raw, sep)
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".rules-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
