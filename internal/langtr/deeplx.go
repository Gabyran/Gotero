package langtr

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

type deepLX struct {
	client   *http.Client
	endpoint string
	token    string
}

func newDeepLX(opts Options) (*deepLX, error) {
	endpoint := strings.TrimSpace(opts.Endpoint)
	if endpoint == "" {
		endpoint = strings.TrimSpace(opts.Cred.BaseURL)
	}
	u, err := url.Parse(endpoint)
	if endpoint == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, &Error{Kind: ErrConfig, Service: "deeplx"}
	}
	return &deepLX{client: opts.Client, endpoint: endpoint, token: strings.TrimSpace(opts.Cred.Token)}, nil
}

func (s *deepLX) Name() string { return "deeplx" }

func (s *deepLX) ChunkRunes() int { return 1500 }

func (s *deepLX) Translate(ctx context.Context, req Request) (Result, error) {
	from := "auto"
	if f := normalizeLang(req.From); f != "auto" {
		from = deeplxLang(f)
	}
	payload := map[string]any{"text": req.Text, "source_lang": from, "target_lang": deeplxLang(req.To)}
	r, err := jsonRequest(ctx, http.MethodPost, s.endpoint, payload)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	if s.token != "" {
		r.Header.Set("Authorization", "Bearer "+s.token)
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Code       int    `json:"code"`
		Data       string `json:"data"`
		SourceLang string `json:"source_lang"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.Code != 0 && out.Code != 200 {
		return Result{}, statusError(s.Name(), out.Code)
	}
	if strings.TrimSpace(out.Data) == "" {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: strings.TrimSpace(out.Data), Detected: out.SourceLang}, nil
}

func deeplxLang(lang string) string {
	switch normalizeLang(lang) {
	case "zh-CN":
		return "ZH"
	case "zh-TW":
		return "ZH-HANT"
	}
	return deeplLang(lang)
}
