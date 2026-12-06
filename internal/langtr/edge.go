package langtr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	edgeAuthEndpoint     = "https://edge.microsoft.com/translate/auth"
	edgeTraslateEndpoint = "https://api-edge.cognitive.microsofttranslator.com/translate"
	bingWebTranslatorURL = "https://cn.bing.com/translator"
	bingWebUserAgent     = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	reBingIG    = regexp.MustCompile(`IG:"([^"]+)"`)
	reBingIID   = regexp.MustCompile(`data-iid="([^"]+)"`)
	reBingAbuse = regexp.MustCompile(`params_AbusePreventionHelper\s*=\s*\[(\d+)\s*,\s*"([^"]+)"\s*,\s*(\d+)\]`)
)

type bingWebSession struct {
	host      string
	referer   string
	ig        string
	iid       string
	key       string
	token     string
	expiresAt time.Time
}

type edge struct {
	client    *http.Client
	webClient *http.Client
	authURL   string
	endpoint  string
	webURL    string
	legacy    bool
	now       func() time.Time
	mu        sync.Mutex
	cached    string
	expiresAt time.Time
	web       bingWebSession
	webSeq    atomic.Int64
}

func newEdge(opts Options) *edge {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	legacy := opts.Endpoint != "" && opts.Cred.BaseURL != ""
	authURL := opts.Endpoint
	if authURL == "" {
		authURL = edgeAuthEndpoint
	}
	endpoint := edgeTraslateEndpoint
	if opts.Cred.BaseURL != "" {
		endpoint = opts.Cred.BaseURL
	}
	webURL := bingWebTranslatorURL
	if !legacy && opts.Endpoint != "" {
		webURL = opts.Endpoint
	}
	e := &edge{
		client:   opts.Client,
		authURL:  authURL,
		endpoint: endpoint,
		webURL:   webURL,
		legacy:   legacy,
		now:      now,
	}
	e.webClient = buildCookieClient(opts.Client)
	return e
}

func buildCookieClient(base *http.Client) *http.Client {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{
		Jar:     jar,
		Timeout: 25 * time.Second,
	}
	if base != nil {
		c.Transport = base.Transport
		if base.Timeout > 0 {
			c.Timeout = base.Timeout
		}
	}
	return c
}

func (s *edge) Name() string { return "edge" }

func (s *edge) ChunkRunes() int { return 3000 }

func (s *edge) Translate(ctx context.Context, req Request) (Result, error) {
	if s.legacy {
		return s.translateLegacy(ctx, req)
	}
	res, err := s.translateBingWeb(ctx, req, false)
	if err == nil {
		return res, nil
	}
	// Refresh Bing web session once on auth/empty failure (expired token or cookie reset).
	if ctx.Err() == nil {
		return s.translateBingWeb(ctx, req, true)
	}
	return Result{}, err
}

func (s *edge) translateBingWeb(ctx context.Context, req Request, forceRefresh bool) (Result, error) {
	sess, err := s.bingSession(ctx, forceRefresh)
	if err != nil {
		return Result{}, err
	}
	from := edgeLang(req.From)
	if from == "" {
		from = "auto-detect"
	}
	to := edgeLang(req.To)
	if to == "" {
		to = "zh-Hans"
	}
	seq := s.webSeq.Add(1)
	targetURL := fmt.Sprintf("https://%s/ttranslatev3?isVertical=1&IG=%s&IID=%s.%d",
		sess.host, url.QueryEscape(sess.ig), url.QueryEscape(sess.iid), seq)
	// Preserve http:// scheme for local httptest.Server unit tests.
	if strings.HasPrefix(sess.referer, "http://") {
		targetURL = fmt.Sprintf("http://%s/ttranslatev3?isVertical=1&IG=%s&IID=%s.%d",
			sess.host, url.QueryEscape(sess.ig), url.QueryEscape(sess.iid), seq)
	}

	form := url.Values{
		"fromLang": {from},
		"to":       {to},
		"text":     {req.Text},
		"token":    {sess.token},
		"key":      {sess.key},
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	httpReq.Header.Set("User-Agent", bingWebUserAgent)
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Referer", sess.referer)
	originScheme := "https://"
	if strings.HasPrefix(sess.referer, "http://") {
		originScheme = "http://"
	}
	httpReq.Header.Set("Origin", originScheme+sess.host)

	body, err := doRequest(ctx, s.webClient, httpReq, s.Name())
	if err != nil {
		return Result{}, err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	var out []struct {
		DetectedLanguage struct {
			Language string `json:"language"`
		} `json:"detectedLanguage"`
		Translations []struct {
			Text string `json:"text"`
			To   string `json:"to"`
		} `json:"translations"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if len(out) == 0 || len(out[0].Translations) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	var sb strings.Builder
	for _, t := range out[0].Translations {
		sb.WriteString(t.Text)
	}
	text := strings.TrimSpace(sb.String())
	if text == "" {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: text, Detected: out[0].DetectedLanguage.Language}, nil
}

func (s *edge) bingSession(ctx context.Context, forceRefresh bool) (bingWebSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !forceRefresh && s.web.token != "" && s.now().Before(s.web.expiresAt) {
		return s.web, nil
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, s.webURL, nil)
	if err != nil {
		return bingWebSession{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	httpReq.Header.Set("User-Agent", bingWebUserAgent)
	httpReq.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := s.webClient.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return bingWebSession{}, ctxError(s.Name(), ctx.Err())
		}
		return bingWebSession{}, &Error{Kind: ErrNetwork, Service: s.Name(), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return bingWebSession{}, statusError(s.Name(), resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		if ctx.Err() != nil {
			return bingWebSession{}, ctxError(s.Name(), ctx.Err())
		}
		return bingWebSession{}, &Error{Kind: ErrNetwork, Service: s.Name(), Err: err}
	}
	html := string(raw)
	igMatch := reBingIG.FindStringSubmatch(html)
	abMatch := reBingAbuse.FindStringSubmatch(html)
	if len(igMatch) < 2 || len(abMatch) < 4 {
		return bingWebSession{}, &Error{Kind: ErrNetwork, Service: s.Name()}
	}
	iid := "translator.5023"
	if m := reBingIID.FindStringSubmatch(html); len(m) >= 2 {
		iid = m[1]
	}
	ttlMs, _ := strconv.ParseInt(abMatch[3], 10, 64)
	ttl := time.Duration(ttlMs) * time.Millisecond
	if ttl <= 0 || ttl > 50*time.Minute {
		ttl = 45 * time.Minute
	} else if ttl > 2*time.Minute {
		ttl -= 2 * time.Minute
	}
	finalURL := resp.Request.URL
	sess := bingWebSession{
		host:      finalURL.Host,
		referer:   finalURL.String(),
		ig:        igMatch[1],
		iid:       iid,
		key:       abMatch[1],
		token:     abMatch[2],
		expiresAt: s.now().Add(ttl),
	}
	s.web = sess
	return sess, nil
}

func (s *edge) translateLegacy(ctx context.Context, req Request) (Result, error) {
	token, err := s.token(ctx)
	if err != nil {
		return Result{}, err
	}
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	q := u.Query()
	q.Set("api-version", "3.0")
	q.Set("to", edgeLang(req.To))
	if from := normalizeLang(req.From); from != "auto" {
		q.Set("from", edgeLang(from))
	}
	u.RawQuery = q.Encode()
	r, err := jsonRequest(ctx, http.MethodPost, u.String(), []map[string]string{{"Text": req.Text}})
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	r.Header.Set("Authorization", "Bearer "+token)
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out []struct {
		DetectedLanguage struct {
			Language string `json:"language"`
		} `json:"detectedLanguage"`
		Translations []struct {
			Text string `json:"text"`
			To   string `json:"to"`
		} `json:"translations"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if len(out) == 0 || len(out[0].Translations) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	var sb strings.Builder
	for _, t := range out[0].Translations {
		sb.WriteString(t.Text)
	}
	return Result{Text: strings.TrimSpace(sb.String()), Detected: out[0].DetectedLanguage.Language}, nil
}

func (s *edge) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	token, until := s.cached, s.expiresAt
	s.mu.Unlock()
	if token != "" && s.now().Before(until) {
		return token, nil
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, s.authURL, nil)
	if err != nil {
		return "", &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return "", err
	}
	fresh := strings.TrimSpace(string(body))
	if fresh == "" || strings.Contains(fresh, " ") {
		return "", &Error{Kind: ErrNetwork, Service: s.Name()}
	}
	s.mu.Lock()
	s.cached = fresh
	s.expiresAt = s.now().Add(8 * time.Minute)
	s.mu.Unlock()
	return fresh, nil
}

func edgeLang(lang string) string {
	switch normalizeLang(lang) {
	case "zh-CN":
		return "zh-Hans"
	case "zh-TW":
		return "zh-Hant"
	case "auto":
		return ""
	}
	return normalizeLang(lang)
}
