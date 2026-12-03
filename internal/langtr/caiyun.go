package langtr

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

const caiyunEndpoint = "https://api.interpreter.caiyunai.com/v1/translator"

type caiyun struct {
	client   *http.Client
	endpoint string
	token    string
}

func newCaiyun(opts Options) (*caiyun, error) {
	token := strings.TrimSpace(opts.Cred.Token)
	if token == "" {
		token = strings.TrimSpace(opts.Cred.Key)
	}
	if token == "" {
		return nil, &Error{Kind: ErrConfig, Service: "caiyun"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = caiyunEndpoint
	}
	return &caiyun{client: opts.Client, endpoint: endpoint, token: token}, nil
}

func (s *caiyun) Name() string { return "caiyun" }

func (s *caiyun) ChunkRunes() int { return 3000 }

func (s *caiyun) Translate(ctx context.Context, req Request) (Result, error) {
	payload := map[string]any{
		"source":     []string{req.Text},
		"trans_type": caiyunType(req.From, req.To),
		"request_id": "gotero",
		"detect":     true,
	}
	r, err := jsonRequest(ctx, http.MethodPost, s.endpoint, payload)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	r.Header.Set("x-authorization", "token "+s.token)
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Target     []string `json:"target"`
		Confidence float64  `json:"confidence"`
		RC         int      `json:"rc"`
		Message    string   `json:"message"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.RC != 0 {
		return Result{}, caiyunError(out.RC)
	}
	if len(out.Target) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: strings.TrimSpace(strings.Join(out.Target, "\n"))}, nil
}

func caiyunType(from, to string) string {
	f := caiyunLang(from)
	if f == "auto" {
		f = "auto"
	}
	return f + "2" + caiyunLang(to)
}

func caiyunLang(lang string) string {
	switch normalizeLang(lang) {
	case "auto":
		return "auto"
	case "zh-CN":
		return "zh"
	case "zh-TW":
		return "zh-Hant"
	}
	return baseLang(lang)
}

func caiyunError(code int) error {
	kind := ErrOther
	switch code {
	case 401, 403:
		kind = ErrAuth
	case 429:
		kind = ErrRateLimit
	}
	return &Error{Kind: kind, Service: "caiyun", Detail: strconv.Itoa(code)}
}
