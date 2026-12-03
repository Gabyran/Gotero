package langtr

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	edgeAuthEndpoint     = "https://edge.microsoft.com/translate/auth"
	edgeTraslateEndpoint = "https://api-edge.cognitive.microsofttranslator.com/translate"
)

type edge struct {
	client    *http.Client
	authURL   string
	endpoint  string
	now       func() time.Time
	mu        sync.Mutex
	cached    string
	expiresAt time.Time
}

func newEdge(opts Options) *edge {
	authURL := opts.Endpoint
	if authURL == "" {
		authURL = edgeAuthEndpoint
	}
	endpoint := edgeTraslateEndpoint
	if opts.Cred.BaseURL != "" {
		endpoint = opts.Cred.BaseURL
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &edge{client: opts.Client, authURL: authURL, endpoint: endpoint, now: now}
}

func (s *edge) Name() string { return "edge" }

func (s *edge) ChunkRunes() int { return 3000 }

func (s *edge) Translate(ctx context.Context, req Request) (Result, error) {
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
