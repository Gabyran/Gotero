package langtr

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const niutransEndpoint = "https://niutrans.com/niuInterface/textTranslation"

type niutrans struct {
	client   *http.Client
	endpoint string
	apiKey   string
}

func newNiutrans(opts Options) (*niutrans, error) {
	key := strings.TrimSpace(opts.Cred.Key)
	if key == "" {
		key = strings.TrimSpace(opts.Cred.Token)
	}
	if key == "" {
		return nil, &Error{Kind: ErrConfig, Service: "niutrans"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = niutransEndpoint
	}
	return &niutrans{client: opts.Client, endpoint: endpoint, apiKey: key}, nil
}

func (s *niutrans) Name() string { return "niutrans" }

func (s *niutrans) ChunkRunes() int { return 4000 }

func (s *niutrans) Translate(ctx context.Context, req Request) (Result, error) {
	u, err := url.Parse(s.endpoint)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	q := u.Query()
	q.Set("apikey", s.apiKey)
	q.Set("pluginType", "gotero")
	u.RawQuery = q.Encode()
	payload := map[string]any{
		"from":     niutransLang(req.From),
		"to":       niutransLang(req.To),
		"src_text": req.Text,
		"source":   "gotero",
	}
	r, err := jsonRequest(ctx, http.MethodPost, u.String(), payload)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Code    int    `json:"code"`
		Msg     string `json:"msg"`
		From    string `json:"from"`
		To      string `json:"to"`
		TgtText string `json:"tgt_text"`
		Error   string `json:"error_code"`
		Data    struct {
			TgtText string `json:"tgt_text"`
			From    string `json:"from"`
			From_   string `json:"from_lang"`
		} `json:"data"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.Error != "" {
		return Result{}, niutransError(out.Error)
	}
	if out.Code != 0 && out.Code != 200 {
		return Result{}, niutransError(strings.TrimSpace(out.Msg))
	}
	text := out.Data.TgtText
	if text == "" {
		text = out.TgtText
	}
	if strings.TrimSpace(text) == "" {
		return Result{}, emptyResult(s.Name())
	}
	detected := out.From
	if detected == "" {
		detected = out.Data.From
	}
	return Result{Text: strings.TrimSpace(text), Detected: detected}, nil
}

func niutransLang(lang string) string {
	if normalizeLang(lang) == "auto" {
		return "auto"
	}
	return baseLang(lang)
}

func niutransError(detail string) error {
	kind := ErrOther
	d := strings.ToLower(detail)
	switch {
	case strings.Contains(d, "key"), strings.Contains(d, "auth"), strings.Contains(d, "13001"), strings.Contains(d, "10001"):
		kind = ErrAuth
	case strings.Contains(d, "balance"), strings.Contains(d, "quota"):
		kind = ErrQuota
	case strings.Contains(d, "limit"), strings.Contains(d, "frequen"):
		kind = ErrRateLimit
	}
	return &Error{Kind: kind, Service: "niutrans"}
}
