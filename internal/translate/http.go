package translate

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/text/encoding/htmlindex"
)

type HTTPRequest struct {
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers"`
	Body            *string           `json:"body"`
	Timeout         int               `json:"timeout"`
	FollowRedirects bool              `json:"followRedirects"`
	ResponseCharset string            `json:"responseCharset"`
}

type HTTPResponse struct {
	Status     int                 `json:"status"`
	StatusText string              `json:"statusText"`
	URL        string              `json:"url"`
	Headers    map[string][]string `json:"headers"`
	Body       string              `json:"body"`
	Text       string              `json:"text"`
}

type HTTPFetcher struct {
	Client    *http.Client
	UserAgent string
	MaxBody   int64
	Allow     func(*url.URL) bool
}

func NewHTTPFetcher() *HTTPFetcher {
	return &HTTPFetcher{
		Client:    &http.Client{Timeout: 60 * time.Second},
		UserAgent: "gotero-translate/0.1",
		MaxBody:   20 << 20,
	}
}

func (f *HTTPFetcher) Do(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		return nil, fmt.Errorf("translate: invalid url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("translate: only http and https are allowed")
	}
	if f.Allow != nil && !f.Allow(parsed) {
		return nil, errors.New("translate: request blocked by policy")
	}

	var body io.Reader
	if req.Body != nil {
		body = strings.NewReader(*req.Body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, strings.ToUpper(req.Method), req.URL, body)
	if err != nil {
		return nil, err
	}
	for key, value := range req.Headers {
		if strings.EqualFold(key, "host") || strings.EqualFold(key, "content-length") {
			continue
		}
		httpReq.Header.Set(key, value)
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", f.UserAgent)
	}

	client := f.Client
	if client == nil {
		client = http.DefaultClient
	}
	if req.Timeout > 0 {
		clone := *client
		clone.Timeout = time.Duration(req.Timeout) * time.Millisecond
		client = &clone
	}
	if req.FollowRedirects {
		clone := *client
		clone.CheckRedirect = nil
		client = &clone
	} else {
		clone := *client
		clone.CheckRedirect = func(r *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		client = &clone
	}

	res, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("translate: request timed out")
		}
		return nil, fmt.Errorf("translate: request failed: %w", err)
	}
	defer res.Body.Close()

	limit := f.MaxBody
	if limit <= 0 {
		limit = 20 << 20
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("translate: read response: %w", err)
	}

	text := decodeBody(data, req.ResponseCharset, res.Header.Get("Content-Type"))

	return &HTTPResponse{
		Status:     res.StatusCode,
		StatusText: res.Status,
		URL:        res.Request.URL.String(),
		Headers:    res.Header,
		Body:       base64.StdEncoding.EncodeToString(data),
		Text:       text,
	}, nil
}

func decodeBody(data []byte, override, contentType string) string {
	label := override
	if label == "" {
		if _, params, err := mime.ParseMediaType(contentType); err == nil {
			label = params["charset"]
		}
	}
	if label == "" {
		label = "utf-8"
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		enc = nil
	}
	if enc == nil {
		return string(data)
	}
	decoded, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return string(data)
	}
	return strings.TrimPrefix(string(decoded), "\ufeff")
}
