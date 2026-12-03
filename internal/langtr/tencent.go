package langtr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	tencentEndpoint  = "https://tmt.tencentcloudapi.com"
	tencentService   = "tmt"
	tencentAPIAction = "TextTranslate"
	tencentVersion   = "2018-03-21"
	tencentHost      = "tmt.tencentcloudapi.com"
	tc3ContentType   = "application/json; charset=utf-8"
)

type tc3Input struct {
	Service string
	Host    string
	Action  string
	Version string
	Payload string
	Time    time.Time
}

type tencent struct {
	client    *http.Client
	endpoint  string
	secretID  string
	secretKey string
	region    string
	now       func() time.Time
	host      string
}

func newTencent(opts Options) (*tencent, error) {
	secretID := strings.TrimSpace(opts.Cred.SecretID)
	secretKey := strings.TrimSpace(opts.Cred.SecretKey)
	if secretID == "" || secretKey == "" {
		return nil, &Error{Kind: ErrConfig, Service: "tencent"}
	}
	endpoint := opts.Endpoint
	if endpoint == "" {
		endpoint = tencentEndpoint
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &tencent{
		client:    opts.Client,
		endpoint:  endpoint,
		secretID:  secretID,
		secretKey: secretKey,
		region:    strings.TrimSpace(opts.Cred.BaseURL),
		now:       now,
		host:      tencentHost,
	}, nil
}

func (s *tencent) Name() string { return "tencent" }

func (s *tencent) ChunkRunes() int { return 4000 }

func (s *tencent) Translate(ctx context.Context, req Request) (Result, error) {
	payload, err := json.Marshal(map[string]any{
		"SourceText": req.Text,
		"Source":     tencentLang(req.From),
		"Target":     tencentLang(req.To),
		"ProjectId":  0,
	})
	if err != nil {
		return Result{}, &Error{Kind: ErrOther, Service: s.Name(), Err: err}
	}
	now := s.now()
	auth := tc3Authorization(s.secretID, s.secretKey, tc3Input{
		Service: tencentService,
		Host:    s.host,
		Action:  tencentAPIAction,
		Version: tencentVersion,
		Payload: string(payload),
		Time:    now,
	})
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	r.Header.Set("Content-Type", tc3ContentType)
	r.Header.Set("Authorization", auth)
	r.Header.Set("X-TC-Action", tencentAPIAction)
	r.Header.Set("X-TC-Version", tencentVersion)
	r.Header.Set("X-TC-Timestamp", strconv.FormatInt(now.Unix(), 10))
	if s.region != "" {
		r.Header.Set("X-TC-Region", s.region)
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Response struct {
			TargetText string `json:"TargetText"`
			Source     string `json:"Source"`
			Target     string `json:"Target"`
			RequestID  string `json:"RequestId"`
			Error      *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
		} `json:"Response"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if e := out.Response.Error; e != nil && e.Code != "" {
		return Result{}, tencentError(e.Code)
	}
	if strings.TrimSpace(out.Response.TargetText) == "" {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: strings.TrimSpace(out.Response.TargetText), Detected: out.Response.Source}, nil
}

func tencentLang(lang string) string {
	switch normalizeLang(lang) {
	case "auto":
		return "auto"
	case "zh-CN":
		return "zh"
	case "zh-TW":
		return "zh-TW"
	}
	return baseLang(lang)
}

func tencentError(code string) error {
	kind := ErrOther
	switch {
	case strings.Contains(code, "AuthFailure"), strings.Contains(code, "SignatureFailure"), strings.Contains(code, "InvalidSecretId"), strings.Contains(code, "UnauthorizedOperation"):
		kind = ErrAuth
	case strings.Contains(code, "InsufficientBalance"), strings.Contains(code, "ResourceUnavailable"):
		kind = ErrQuota
	case strings.Contains(code, "RequestLimitExceeded"), strings.Contains(code, "LimitExceeded"):
		kind = ErrRateLimit
	case strings.Contains(code, "UnsupportedOperation"), strings.Contains(code, "InvalidParameterValue"):
		kind = ErrUnsupported
	case strings.Contains(code, "InternalError"):
		kind = ErrNetwork
	}
	return &Error{Kind: kind, Service: "tencent", Detail: code}
}

func tc3CanonicalRequest(in tc3Input) string {
	headers := "content-type:" + tc3ContentType + "\n" +
		"host:" + strings.ToLower(in.Host) + "\n" +
		"x-tc-action:" + strings.ToLower(in.Action) + "\n"
	signed := "content-type;host;x-tc-action"
	return "POST\n/\n\n" + headers + "\n" + signed + "\n" + sha256Hex(in.Payload)
}

func tc3StringToSign(in tc3Input, hashedCanonical string) string {
	scope := in.Time.UTC().Format("2006-01-02") + "/" + in.Service + "/tc3_request"
	return "TC3-HMAC-SHA256\n" + strconv.FormatInt(in.Time.Unix(), 10) + "\n" + scope + "\n" + hashedCanonical
}

func tc3SigningKey(secretKey, date, service string) []byte {
	secretDate := hmacSHA256([]byte("TC3"+secretKey), date)
	secretService := hmacSHA256(secretDate, service)
	return hmacSHA256(secretService, "tc3_request")
}

func tc3Signature(signingKey []byte, stringToSign string) string {
	return hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
}

func tc3Authorization(secretID, secretKey string, in tc3Input) string {
	date := in.Time.UTC().Format("2006-01-02")
	scope := date + "/" + in.Service + "/tc3_request"
	canonical := tc3CanonicalRequest(in)
	toSign := tc3StringToSign(in, sha256Hex(canonical))
	signature := tc3Signature(tc3SigningKey(secretKey, date, in.Service), toSign)
	return "TC3-HMAC-SHA256 Credential=" + secretID + "/" + scope +
		", SignedHeaders=content-type;host;x-tc-action, Signature=" + signature
}
