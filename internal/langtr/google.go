package langtr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const googleEndpoint = "https://translate.googleapis.com/translate_a/single"

type google struct {
	client   *http.Client
	endpoint string
}

func newGoogle(opts Options) *google {
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = googleEndpoint
	}
	return &google{client: opts.Client, endpoint: endpoint}
}

func (s *google) Name() string { return "google" }

func (s *google) ChunkRunes() int { return 1500 }

func (s *google) Translate(ctx context.Context, req Request) (Result, error) {
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	q := u.Query()
	q.Set("client", "gtx")
	q.Set("sl", googleLang(req.From))
	q.Set("tl", googleLang(req.To))
	q.Set("dt", "t")
	q.Set("q", req.Text)
	u.RawQuery = q.Encode()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	r.Header.Set("User-Agent", "Mozilla/5.0")
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var raw []any
	if err := json.Unmarshal(body, &raw); err != nil {
		return Result{}, &Error{Kind: ErrOther, Service: s.Name(), Err: err}
	}
	if len(raw) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	var sb strings.Builder
	if segs, ok := raw[0].([]any); ok {
		for _, seg := range segs {
			arr, ok := seg.([]any)
			if !ok || len(arr) == 0 {
				continue
			}
			if t, ok := arr[0].(string); ok {
				sb.WriteString(t)
			}
		}
	}
	detected := ""
	if len(raw) > 2 {
		if d, ok := raw[2].(string); ok {
			detected = d
		}
	}
	if strings.TrimSpace(sb.String()) == "" {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: strings.TrimSpace(sb.String()), Detected: detected}, nil
}

func googleLang(lang string) string {
	l := normalizeLang(lang)
	if l == "auto" {
		return "auto"
	}
	return l
}
