package findpdf

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
)

const (
	defaultDOIBaseURL      = "https://doi.org/"
	defaultOASearchURL     = "https://services.zotero.org/oa/search"
	defaultTimeout         = 30 * time.Second
	oaTimeout              = 10 * time.Second
	defaultMaxSize         = 100 << 20
	defaultMaxRedirects    = 10
	defaultSameDomainDelay = time.Second
	defaultUserAgent       = "gotero/0.1"
	maxOACandidates        = 6
)

var doiPattern = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)

var (
	ErrNotFound         = errors.New("findpdf: no available PDF found")
	ErrTooLarge         = errors.New("findpdf: file exceeds size limit")
	ErrTooManyRedirects = errors.New("findpdf: too many redirects")
)

type Input struct {
	DOI string
	URL string
}

type Options struct {
	Client          *http.Client
	DOIBaseURL      string
	OASearchURL     string
	Timeout         time.Duration
	MaxSize         int64
	MaxRedirects    int
	SameDomainDelay time.Duration
	UserAgent       string
	TempDir         string
}

type Result struct {
	Data    []byte
	Path    string
	URL     string
	Method  string
	Version string
}

type finder struct {
	opt     Options
	client  *http.Client
	tried   map[string]bool
	lastReq map[string]time.Time
	fails   []string
}

type response struct {
	body        []byte
	contentType string
	url         string
}

type oaResult struct {
	URL     string `json:"url"`
	PageURL string `json:"pageURL"`
	Version string `json:"version"`
}

func (o Options) withDefaults() Options {
	if o.DOIBaseURL == "" {
		o.DOIBaseURL = defaultDOIBaseURL
	}
	if o.OASearchURL == "" {
		o.OASearchURL = defaultOASearchURL
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.MaxSize <= 0 {
		o.MaxSize = defaultMaxSize
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = defaultMaxRedirects
	}
	if o.SameDomainDelay == 0 {
		o.SameDomainDelay = defaultSameDomainDelay
	} else if o.SameDomainDelay < 0 {
		o.SameDomainDelay = 0
	}
	if o.UserAgent == "" {
		o.UserAgent = defaultUserAgent
	}
	return o
}

func Find(ctx context.Context, in Input, opt Options) (Result, error) {
	opt = opt.withDefaults()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	f := &finder{
		opt:     opt,
		client:  newClient(opt),
		tried:   map[string]bool{},
		lastReq: map[string]time.Time{},
	}
	doi := cleanDOI(in.DOI)

	if doi != "" {
		res, ok, err := f.page(ctx, opt.DOIBaseURL+doi, "doi")
		if err != nil {
			return Result{}, err
		}
		if ok {
			return res, nil
		}
	}

	if raw := strings.TrimSpace(in.URL); raw != "" {
		res, ok, err := f.page(ctx, raw, "url")
		if err != nil {
			return Result{}, err
		}
		if ok {
			return res, nil
		}
	}

	if doi != "" {
		items, err := f.openAccess(ctx, doi)
		if err != nil {
			if f.fatal(ctx, err) {
				return Result{}, err
			}
			f.note(err)
		}
		for _, item := range items {
			if item.URL != "" {
				res, ok, err := f.file(ctx, item.URL, item.PageURL, "oa")
				if err != nil {
					return Result{}, err
				}
				if ok {
					res.Version = item.Version
					return res, nil
				}
			}
			if item.PageURL != "" {
				res, ok, err := f.page(ctx, item.PageURL, "oa")
				if err != nil {
					return Result{}, err
				}
				if ok {
					res.Version = item.Version
					return res, nil
				}
			}
		}
	}

	if len(f.fails) == 0 {
		f.fails = append(f.fails, "no DOI or URL to look up")
	}
	return Result{}, fmt.Errorf("%w: %s", ErrNotFound, strings.Join(f.fails, "; "))
}

func newClient(opt Options) *http.Client {
	var c http.Client
	if opt.Client != nil {
		c = *opt.Client
	}
	max := opt.MaxRedirects
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return fmt.Errorf("findpdf: redirect to unsupported scheme %q", req.URL.Scheme)
		}
		if len(via) > max {
			return ErrTooManyRedirects
		}
		return nil
	}
	return &c
}

func (f *finder) fatal(ctx context.Context, err error) bool {
	return ctx.Err() != nil
}

func (f *finder) note(err error) {
	if len(f.fails) < 5 {
		f.fails = append(f.fails, err.Error())
	}
}

func (f *finder) page(ctx context.Context, raw, method string) (Result, bool, error) {
	key := normalizeURL(raw)
	if f.tried[key] {
		return Result{}, false, nil
	}
	f.tried[key] = true

	resp, err := f.get(ctx, raw, "")
	if err != nil {
		if f.fatal(ctx, err) {
			return Result{}, false, err
		}
		f.note(err)
		return Result{}, false, nil
	}
	f.tried[normalizeURL(resp.url)] = true

	if isPDF(resp.body) {
		res, err := f.save(resp.body, resp.url, method)
		return res, err == nil, err
	}
	if !isHTML(resp.contentType) {
		f.note(fmt.Errorf("%s: not an HTML page or PDF", raw))
		return Result{}, false, nil
	}

	link := citationPDFURL(resp.body)
	if link == "" {
		f.note(fmt.Errorf("%s: no citation_pdf_url", raw))
		return Result{}, false, nil
	}
	target := resolveURL(resp.url, link)
	if target == "" {
		f.note(fmt.Errorf("%s: invalid citation_pdf_url %q", raw, link))
		return Result{}, false, nil
	}
	return f.file(ctx, target, resp.url, method)
}

func (f *finder) file(ctx context.Context, raw, referer, method string) (Result, bool, error) {
	key := normalizeURL(raw)
	if f.tried[key] {
		f.note(fmt.Errorf("%s: already tried", raw))
		return Result{}, false, nil
	}
	f.tried[key] = true

	resp, err := f.get(ctx, raw, referer)
	if err != nil {
		if f.fatal(ctx, err) {
			return Result{}, false, err
		}
		f.note(err)
		return Result{}, false, nil
	}
	if !isPDF(resp.body) {
		f.note(fmt.Errorf("%s: downloaded file is not a PDF", raw))
		return Result{}, false, nil
	}
	res, err := f.save(resp.body, resp.url, method)
	return res, err == nil, err
}

func (f *finder) save(data []byte, source, method string) (Result, error) {
	res := Result{Data: data, URL: source, Method: method}
	if f.opt.TempDir == "" {
		return res, nil
	}
	fh, err := os.CreateTemp(f.opt.TempDir, "findpdf-*.pdf")
	if err != nil {
		return Result{}, fmt.Errorf("findpdf: create temp file: %w", err)
	}
	name := fh.Name()
	if _, err := fh.Write(data); err != nil {
		fh.Close()
		os.Remove(name)
		return Result{}, fmt.Errorf("findpdf: write temp file: %w", err)
	}
	if err := fh.Close(); err != nil {
		os.Remove(name)
		return Result{}, fmt.Errorf("findpdf: write temp file: %w", err)
	}
	res.Path = name
	res.Data = nil
	return res, nil
}

func (f *finder) get(ctx context.Context, raw, referer string) (*response, error) {
	u, err := parseHTTPURL(raw)
	if err != nil {
		return nil, err
	}
	if err := f.wait(ctx, u); err != nil {
		return nil, err
	}

	rctx, cancel := context.WithTimeout(ctx, f.opt.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("findpdf: request %s: %w", raw, err)
	}
	req.Header.Set("User-Agent", f.opt.UserAgent)
	req.Header.Set("Accept", "application/pdf,text/html;q=0.9,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, f.requestError(ctx, raw, err)
	}
	defer resp.Body.Close()

	if resp.ContentLength > f.opt.MaxSize {
		return nil, ErrTooLarge
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("findpdf: %s: status %d", raw, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, f.opt.MaxSize+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("findpdf: read %s: %w", raw, err)
	}
	if int64(len(data)) > f.opt.MaxSize {
		return nil, ErrTooLarge
	}

	final := raw
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return &response{
		body:        data,
		contentType: resp.Header.Get("Content-Type"),
		url:         final,
	}, nil
}

func (f *finder) requestError(ctx context.Context, raw string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrTooManyRedirects) {
		return fmt.Errorf("%s: %w", raw, ErrTooManyRedirects)
	}
	var uerr *url.Error
	if errors.As(err, &uerr) && uerr.Timeout() {
		return fmt.Errorf("findpdf: %s: request timed out", raw)
	}
	return fmt.Errorf("findpdf: request %s: %w", raw, err)
}

func (f *finder) wait(ctx context.Context, u *url.URL) error {
	host := u.Hostname()
	if host == "" || host == "doi.org" || f.opt.SameDomainDelay <= 0 {
		return nil
	}
	if last, ok := f.lastReq[host]; ok {
		if d := f.opt.SameDomainDelay - time.Since(last); d > 0 {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
			}
		}
	}
	f.lastReq[host] = time.Now()
	return nil
}

func (f *finder) openAccess(ctx context.Context, doi string) ([]oaResult, error) {
	if f.opt.OASearchURL == "" {
		return nil, nil
	}
	u, err := parseHTTPURL(f.opt.OASearchURL)
	if err != nil {
		return nil, err
	}
	if err := f.wait(ctx, u); err != nil {
		return nil, err
	}

	payload, err := json.Marshal(map[string]string{"doi": doi})
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithTimeout(ctx, min(f.opt.Timeout, oaTimeout))
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("findpdf: open access request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", f.opt.UserAgent)

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, f.requestError(ctx, u.String(), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("findpdf: open access lookup: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("findpdf: read open access response: %w", err)
	}
	var items []oaResult
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, fmt.Errorf("findpdf: parse open access response: %w", err)
	}
	if len(items) > maxOACandidates {
		items = items[:maxOACandidates]
	}
	return items, nil
}

func parseHTTPURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("findpdf: invalid url %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("findpdf: unsupported url %q", raw)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("findpdf: url has no host %q", raw)
	}
	return u, nil
}

func normalizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return raw
	}
	q := u.Query()
	for key := range q {
		if key != "download" {
			q.Del(key)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func resolveURL(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	r, err := url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return ""
	}
	abs := b.ResolveReference(r)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return ""
	}
	return abs.String()
}

func isPDF(body []byte) bool {
	return bytes.HasPrefix(body, []byte("%PDF"))
}

func isHTML(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/xhtml")
}

func citationPDFURL(doc []byte) string {
	z := xhtml.NewTokenizer(bytes.NewReader(doc))
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return ""
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name, _ := z.TagName()
			if string(name) != "meta" {
				continue
			}
			var key, content string
			for {
				k, v, more := z.TagAttr()
				switch string(k) {
				case "name", "property":
					if key == "" {
						key = string(v)
					}
				case "content":
					content = string(v)
				}
				if !more {
					break
				}
			}
			if strings.EqualFold(key, "citation_pdf_url") && content != "" {
				return content
			}
		}
	}
}

func cleanDOI(doi string) string {
	d := strings.TrimSpace(doi)
	if strings.HasPrefix(d, "http:") || strings.HasPrefix(d, "https:") {
		if decoded, err := url.PathUnescape(d); err == nil {
			d = decoded
		}
	}
	return doiPattern.FindString(d)
}
