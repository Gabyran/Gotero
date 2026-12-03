package langtr

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const baiduEndpoint = "https://fanyi-api.baidu.com/api/trans/vip/translate"

type baidu struct {
	client   *http.Client
	endpoint string
	appID    string
	key      string
	now      func() time.Time
}

func newBaidu(opts Options) (*baidu, error) {
	appID := strings.TrimSpace(opts.Cred.AppID)
	key := strings.TrimSpace(opts.Cred.Key)
	if appID == "" || key == "" {
		return nil, &Error{Kind: ErrConfig, Service: "baidu"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = baiduEndpoint
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &baidu{client: opts.Client, endpoint: endpoint, appID: appID, key: key, now: now}, nil
}

func (s *baidu) Name() string { return "baidu" }

func (s *baidu) ChunkRunes() int { return 2000 }

func (s *baidu) Translate(ctx context.Context, req Request) (Result, error) {
	salt := strconv.FormatInt(s.now().UnixMilli(), 10)
	form := url.Values{}
	form.Set("q", req.Text)
	form.Set("from", baiduLang(req.From))
	form.Set("to", baiduLang(req.To))
	form.Set("appid", s.appID)
	form.Set("salt", salt)
	form.Set("sign", baiduSign(s.appID, req.Text, salt, s.key))
	r, err := formRequest(ctx, s.endpoint, form)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		From        string `json:"from"`
		To          string `json:"to"`
		ErrorCode   string `json:"error_code"`
		ErrorMsg    string `json:"error_msg"`
		TransResult []struct {
			Src string `json:"src"`
			Dst string `json:"dst"`
		} `json:"trans_result"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.ErrorCode != "" {
		return Result{}, baiduError(out.ErrorCode)
	}
	if len(out.TransResult) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	var sb strings.Builder
	for i, t := range out.TransResult {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(t.Dst)
	}
	return Result{Text: strings.TrimSpace(sb.String()), Detected: out.From}, nil
}

func baiduSign(appID, text, salt, key string) string {
	return md5Hex(appID + text + salt + key)
}

func baiduLang(lang string) string {
	switch normalizeLang(lang) {
	case "auto":
		return "auto"
	case "zh-CN":
		return "zh"
	case "zh-TW":
		return "cht"
	case "es":
		return "spa"
	case "ja":
		return "jp"
	case "ko":
		return "kor"
	case "fr":
		return "fra"
	case "de":
		return "de"
	case "ru":
		return "ru"
	case "pt":
		return "pt"
	case "it":
		return "it"
	}
	return baseLang(lang)
}

func baiduError(code string) error {
	kind := ErrOther
	switch code {
	case "52001", "52002":
		kind = ErrNetwork
	case "52003", "54001", "58000", "90107":
		kind = ErrAuth
	case "54003", "54005":
		kind = ErrRateLimit
	case "54004":
		kind = ErrQuota
	case "54000":
		kind = ErrBadRequest
	case "58001":
		kind = ErrUnsupported
	case "58002":
		kind = ErrNetwork
	}
	return &Error{Kind: kind, Service: "baidu", Detail: code}
}
