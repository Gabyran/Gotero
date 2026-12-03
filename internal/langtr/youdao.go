package langtr

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const youdaoEndpoint = "https://openapi.youdao.com/api"

type youdao struct {
	client    *http.Client
	endpoint  string
	appKey    string
	appSecret string
	now       func() time.Time
}

func newYoudao(opts Options) (*youdao, error) {
	appKey := strings.TrimSpace(opts.Cred.AppID)
	secret := strings.TrimSpace(opts.Cred.Key)
	if appKey == "" || secret == "" {
		return nil, &Error{Kind: ErrConfig, Service: "youdao"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = youdaoEndpoint
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &youdao{client: opts.Client, endpoint: endpoint, appKey: appKey, appSecret: secret, now: now}, nil
}

func (s *youdao) Name() string { return "youdao" }

func (s *youdao) ChunkRunes() int { return 2000 }

func (s *youdao) Translate(ctx context.Context, req Request) (Result, error) {
	salt := strconv.FormatInt(s.now().UnixMilli(), 10)
	curtime := strconv.FormatInt(s.now().Unix(), 10)
	form := url.Values{}
	form.Set("q", req.Text)
	form.Set("from", youdaoLang(req.From))
	form.Set("to", youdaoLang(req.To))
	form.Set("appKey", s.appKey)
	form.Set("salt", salt)
	form.Set("curtime", curtime)
	form.Set("signType", "v3")
	form.Set("sign", youdaoSign(s.appKey, req.Text, salt, curtime, s.appSecret))
	r, err := formRequest(ctx, s.endpoint, form)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		ErrorCode   string   `json:"errorCode"`
		Query       string   `json:"query"`
		Translation []string `json:"translation"`
		Lang        string   `json:"l"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.ErrorCode != "" && out.ErrorCode != "0" {
		return Result{}, youdaoError(out.ErrorCode)
	}
	if len(out.Translation) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	detected := ""
	if i := strings.Index(out.Lang, "2"); i > 0 {
		detected = out.Lang[:i]
	}
	return Result{Text: strings.TrimSpace(strings.Join(out.Translation, "")), Detected: detected}, nil
}

func youdaoSign(appKey, text, salt, curtime, secret string) string {
	return sha256Hex(appKey + youdaoTail(text) + salt + curtime + secret)
}

func youdaoTail(q string) string {
	if utf8.RuneCountInString(q) <= 20 {
		return q
	}
	r := []rune(q)
	n := len(r)
	return string(r[:10]) + strconv.Itoa(n) + string(r[n-10:])
}

func youdaoLang(lang string) string {
	switch normalizeLang(lang) {
	case "auto":
		return "auto"
	case "zh-CN":
		return "zh-CHS"
	case "zh-TW":
		return "zh-CHT"
	}
	return baseLang(lang)
}

func youdaoError(code string) error {
	kind := ErrOther
	switch code {
	case "108", "110", "111", "112", "202", "203", "205", "206", "207":
		kind = ErrAuth
	case "401":
		kind = ErrQuota
	case "411", "412", "1411", "2411", "3411", "4411", "5411", "9411", "10411", "11411":
		kind = ErrRateLimit
	case "102", "116", "309":
		kind = ErrUnsupported
	case "101", "103", "113", "1301":
		kind = ErrBadRequest
	case "303", "304", "2301":
		kind = ErrNetwork
	}
	return &Error{Kind: kind, Service: "youdao", Detail: code}
}
