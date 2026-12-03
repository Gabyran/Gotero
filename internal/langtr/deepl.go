package langtr

import (
	"context"
	"net/http"
	"strings"
)

const (
	deeplFreeEndpoint = "https://api-free.deepl.com/v2/translate"
	deeplProEndpoint  = "https://api.deepl.com/v2/translate"
)

type deepL struct {
	client   *http.Client
	endpoint string
	key      string
}

func newDeepL(opts Options) (*deepL, error) {
	key := strings.TrimSpace(opts.Cred.Key)
	if key == "" {
		return nil, &Error{Kind: ErrConfig, Service: "deepl"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = deeplProEndpoint
		if strings.HasSuffix(strings.ToLower(key), ":fx") {
			endpoint = deeplFreeEndpoint
		}
	}
	return &deepL{client: opts.Client, endpoint: endpoint, key: key}, nil
}

func (s *deepL) Name() string { return "deepl" }

func (s *deepL) ChunkRunes() int { return 3000 }

func (s *deepL) Translate(ctx context.Context, req Request) (Result, error) {
	payload := map[string]any{"text": []string{req.Text}, "target_lang": deeplLang(req.To)}
	if from := normalizeLang(req.From); from != "auto" {
		payload["source_lang"] = deeplLang(from)
	}
	r, err := jsonRequest(ctx, http.MethodPost, s.endpoint, payload)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	r.Header.Set("Authorization", "DeepL-Auth-Key "+s.key)
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Translations []struct {
			DetectedSourceLanguage string `json:"detected_source_language"`
			Text                   string `json:"text"`
		} `json:"translations"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if len(out.Translations) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: strings.TrimSpace(out.Translations[0].Text), Detected: out.Translations[0].DetectedSourceLanguage}, nil
}

func deeplLang(lang string) string {
	switch normalizeLang(lang) {
	case "auto":
		return ""
	case "zh-CN":
		return "ZH-HANS"
	case "zh-TW":
		return "ZH-HANT"
	case "pt":
		return "PT-PT"
	}
	return strings.ToUpper(baseLang(lang))
}
