package sync

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL    = "https://api.zotero.org/"
	DefaultAPIVersion = "3"

	downloadBatchSize = 50
)

var (
	ErrPrecondition     = errors.New("sync: precondition failed (412)")
	ErrDeleteLogExpired = errors.New("sync: since is earlier than the beginning of the delete log")
	ErrForbidden        = errors.New("sync: forbidden (403)")
	ErrQuotaExceeded    = errors.New("sync: storage quota exceeded (413)")
)

type APIError struct {
	Status int
	Method string
	URL    string
	Body   string
}

func (e *APIError) Error() string {
	body := strings.TrimSpace(e.Body)
	if len(body) > 300 {
		body = body[:300]
	}
	return fmt.Sprintf("zotero api: %s %s: %d %s", e.Method, e.URL, e.Status, body)
}

func IsStatus(err error, code int) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status == code
	}
	return false
}

type Client struct {
	BaseURL       string
	APIKey        string
	APIVersion    string
	SchemaVersion string
	UserAgent     string
	HTTP          *http.Client
	MaxRetries    int
	RetryBase     time.Duration
	RetryMax      time.Duration
	Sleep         func(ctx context.Context, d time.Duration) error
	OnBackoff     func(d time.Duration)
	NewWriteToken func() string
}

func NewClient(apiKey string) *Client {
	return &Client{
		BaseURL:    DefaultBaseURL,
		APIKey:     apiKey,
		APIVersion: DefaultAPIVersion,
		UserAgent:  "gotero-sync/1",
		HTTP:       &http.Client{Timeout: 120 * time.Second},
		MaxRetries: 6,
		RetryBase:  200 * time.Millisecond,
		RetryMax:   30 * time.Second,
		Sleep:      sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) base() string {
	u := c.BaseURL
	if u == "" {
		u = DefaultBaseURL
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

func (c *Client) apiVersion() string {
	if c.APIVersion == "" {
		return DefaultAPIVersion
	}
	return c.APIVersion
}

func (c *Client) sleep(ctx context.Context, d time.Duration) error {
	if c.Sleep == nil {
		return sleepCtx(ctx, d)
	}
	return c.Sleep(ctx, d)
}

func (c *Client) backoff(ctx context.Context, d time.Duration) error {
	if c.OnBackoff != nil {
		c.OnBackoff(d)
	}
	return c.sleep(ctx, d)
}

func (c *Client) retryDelay(attempt int) time.Duration {
	base := c.RetryBase
	if base <= 0 {
		base = 200 * time.Millisecond
	}
	max := c.RetryMax
	if max <= 0 {
		max = 30 * time.Second
	}
	d := base << uint(attempt)
	if d > max {
		d = max
	}
	return d
}

func (c *Client) writeToken() string {
	if c.NewWriteToken != nil {
		return c.NewWriteToken()
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

type RequestOptions struct {
	Headers     map[string]string
	Body        []byte
	ContentType string
	NoAuth      bool
	Success     []int
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
	URL    string
}

func (r *Response) LastModifiedVersion() (int, error) {
	v := r.Header.Get("Last-Modified-Version")
	if v == "" {
		return 0, fmt.Errorf("zotero api: Last-Modified-Version not provided")
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("zotero api: invalid Last-Modified-Version %q", v)
	}
	return n, nil
}

func (r *Response) JSON(v any) error {
	if len(r.Body) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(r.Body))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("zotero api: decode response: %w", err)
	}
	return nil
}

func successes(opts RequestOptions) map[int]bool {
	if len(opts.Success) == 0 {
		return map[int]bool{200: true, 201: true, 204: true, 304: true}
	}
	m := make(map[int]bool, len(opts.Success))
	for _, s := range opts.Success {
		m[s] = true
	}
	return m
}

func (c *Client) Do(ctx context.Context, method, rawURL string, opts RequestOptions) (*Response, error) {
	if c.APIKey == "" && !opts.NoAuth {
		return nil, errors.New("zotero api: API key not set")
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 120 * time.Second}
	}
	ok := successes(opts)
	var lastErr error
	attempts := c.MaxRetries
	if attempts <= 0 {
		attempts = 6
	}
	for attempt := 0; attempt <= attempts; attempt++ {
		var body io.Reader
		if opts.Body != nil {
			body = bytes.NewReader(opts.Body)
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Zotero-API-Version", c.apiVersion())
		if !opts.NoAuth {
			req.Header.Set("Zotero-API-Key", c.APIKey)
		}
		if c.SchemaVersion != "" {
			req.Header.Set("Zotero-Schema-Version", c.SchemaVersion)
		}
		req.Header.Set("Accept", "application/json")
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}
		if opts.ContentType != "" {
			req.Header.Set("Content-Type", opts.ContentType)
		}
		for k, v := range opts.Headers {
			req.Header.Set(k, v)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			if attempt == attempts {
				break
			}
			if err := c.sleep(ctx, c.retryDelay(attempt)); err != nil {
				return nil, err
			}
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt == attempts {
				break
			}
			if err := c.sleep(ctx, c.retryDelay(attempt)); err != nil {
				return nil, err
			}
			continue
		}

		if d, ok := parseSecondsHeader(resp.Header.Get("Backoff")); ok {
			if err := c.backoff(ctx, d); err != nil {
				return nil, err
			}
		}

		result := &Response{Status: resp.StatusCode, Header: resp.Header, Body: data, URL: rawURL}
		if ok[resp.StatusCode] {
			if resp.StatusCode == 412 {
				return result, ErrPrecondition
			}
			return result, nil
		}

		switch resp.StatusCode {
		case 429:
			d := c.retryDelay(attempt)
			if retry, ok := parseSecondsHeader(resp.Header.Get("Retry-After")); ok {
				d = retry
			}
			if attempt == attempts {
				return result, &APIError{Status: 429, Method: method, URL: rawURL, Body: string(data)}
			}
			if err := c.sleep(ctx, d); err != nil {
				return nil, err
			}
			continue
		case 503:
			if retry, ok := parseSecondsHeader(resp.Header.Get("Retry-After")); ok {
				if attempt == attempts {
					return result, &APIError{Status: 503, Method: method, URL: rawURL, Body: string(data)}
				}
				if err := c.sleep(ctx, retry); err != nil {
					return nil, err
				}
				continue
			}
			lastErr = &APIError{Status: 503, Method: method, URL: rawURL, Body: string(data)}
			if attempt == attempts {
				return result, lastErr
			}
			if err := c.sleep(ctx, c.retryDelay(attempt)); err != nil {
				return nil, err
			}
			continue
		case 500, 502, 504:
			lastErr = &APIError{Status: resp.StatusCode, Method: method, URL: rawURL, Body: string(data)}
			if attempt == attempts {
				return result, lastErr
			}
			if err := c.sleep(ctx, c.retryDelay(attempt)); err != nil {
				return nil, err
			}
			continue
		}

		apiErr := &APIError{Status: resp.StatusCode, Method: method, URL: rawURL, Body: string(data)}
		switch resp.StatusCode {
		case 403:
			return result, fmt.Errorf("%w: %w", ErrForbidden, apiErr)
		case 412:
			return result, ErrPrecondition
		case 413:
			return result, fmt.Errorf("%w: %w", ErrQuotaExceeded, apiErr)
		}
		return result, apiErr
	}
	if lastErr == nil {
		lastErr = errors.New("zotero api: request failed")
	}
	return nil, lastErr
}

func parseSecondsHeader(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(n) * time.Second, true
}

func (c *Client) url(path string, q url.Values) string {
	u := c.base() + strings.TrimPrefix(path, "/")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func libPath(lib Library, target string) string {
	return lib.Prefix() + "/" + target
}

func (c *Client) GetKeyInfo(ctx context.Context, includeEmails bool) (*KeyInfo, error) {
	q := url.Values{}
	if includeEmails {
		q.Set("includeEmails", "1")
	}
	resp, err := c.Do(ctx, http.MethodGet, c.url("keys/current", q), RequestOptions{Success: []int{200, 403, 404}})
	if err != nil {
		return nil, err
	}
	if resp.Status == 403 {
		return nil, fmt.Errorf("%w: invalid API key", ErrForbidden)
	}
	var info KeyInfo
	if err := resp.JSON(&info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *Client) GetGroupVersions(ctx context.Context, userID int64) (map[string]int, error) {
	q := url.Values{"format": {"versions"}}
	resp, err := c.Do(ctx, http.MethodGet, c.url(fmt.Sprintf("users/%d/groups", userID), q), RequestOptions{})
	if err != nil {
		return nil, err
	}
	var versions map[string]int
	if err := resp.JSON(&versions); err != nil {
		return nil, err
	}
	return versions, nil
}

type SettingsResult struct {
	Settings       map[string]Setting
	LibraryVersion int
	Unmodified     bool
}

func (c *Client) GetSettings(ctx context.Context, lib Library, since int) (*SettingsResult, error) {
	q := url.Values{}
	if since > 0 {
		q.Set("since", strconv.Itoa(since))
	}
	opts := RequestOptions{Success: []int{200, 304}}
	if since > 0 {
		opts.Headers = map[string]string{"If-Modified-Since-Version": strconv.Itoa(since)}
	}
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, "settings"), q), opts)
	if err != nil {
		return nil, err
	}
	if resp.Status == 304 {
		return &SettingsResult{Unmodified: true, LibraryVersion: since}, nil
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, err
	}
	var raw map[string]struct {
		Value   any  `json:"value"`
		Version *int `json:"version"`
	}
	if err := resp.JSON(&raw); err != nil {
		return nil, err
	}
	settings := make(map[string]Setting, len(raw))
	for key, s := range raw {
		v := 0
		if s.Version != nil {
			v = *s.Version
		}
		settings[key] = Setting{Value: s.Value, Version: v, Synced: true}
	}
	return &SettingsResult{Settings: settings, LibraryVersion: version}, nil
}

func (c *Client) UploadSettings(ctx context.Context, lib Library, libraryVersion int, settings map[string]any) (*UploadResult, int, error) {
	body, err := json.Marshal(settings)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.Do(ctx, http.MethodPost, c.url(libPath(lib, "settings"), nil), RequestOptions{
		Headers:     map[string]string{"If-Unmodified-Since-Version": strconv.Itoa(libraryVersion)},
		Body:        body,
		ContentType: "application/json",
		Success:     []int{200, 204, 412},
	})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status == 412 {
		return nil, 0, ErrPrecondition
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, 0, err
	}
	var result UploadResult
	if resp.Status == 200 {
		if err := resp.JSON(&result); err != nil {
			return nil, 0, err
		}
	}
	return &result, version, nil
}

func (c *Client) DeleteSettings(ctx context.Context, lib Library, libraryVersion int, keys []string) (int, error) {
	q := url.Values{"settingKey": {strings.Join(keys, ",")}}
	resp, err := c.Do(ctx, http.MethodDelete, c.url(libPath(lib, "settings"), q), RequestOptions{
		Headers: map[string]string{"If-Unmodified-Since-Version": strconv.Itoa(libraryVersion)},
		Success: []int{204, 412},
	})
	if err != nil {
		return 0, err
	}
	if resp.Status == 412 {
		return 0, ErrPrecondition
	}
	return resp.LastModifiedVersion()
}

type DeletedResult struct {
	Deleted        *Deleted
	LibraryVersion int
}

func (c *Client) GetDeleted(ctx context.Context, lib Library, since int) (*DeletedResult, error) {
	q := url.Values{"since": {strconv.Itoa(since)}}
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, "deleted"), q), RequestOptions{Success: []int{200, 409}})
	if err != nil {
		return nil, err
	}
	if resp.Status == 409 {
		return nil, ErrDeleteLogExpired
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, err
	}
	var deleted Deleted
	if err := resp.JSON(&deleted); err != nil {
		return nil, err
	}
	return &DeletedResult{Deleted: &deleted, LibraryVersion: version}, nil
}

func pluralTarget(typ ObjectType, top bool) string {
	target := typ.Plural()
	if top && typ == TypeItem {
		target += "/top"
	}
	return target
}

func (c *Client) GetVersions(ctx context.Context, lib Library, typ ObjectType, since int, top bool) (map[string]int, int, error) {
	q := url.Values{"format": {"versions"}}
	if since > 0 {
		q.Set("since", strconv.Itoa(since))
	}
	if typ == TypeItem {
		q.Set("includeTrashed", "1")
	}
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, pluralTarget(typ, top)), q), RequestOptions{Success: []int{200, 304}})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status == 304 {
		return map[string]int{}, since, nil
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, 0, err
	}
	raw := map[string]json.Number{}
	if err := resp.JSON(&raw); err != nil {
		return nil, 0, err
	}
	versions := make(map[string]int, len(raw))
	for key, n := range raw {
		v, err := n.Int64()
		if err != nil {
			return nil, 0, fmt.Errorf("zotero api: invalid version for %s", key)
		}
		versions[key] = int(v)
	}
	return versions, version, nil
}

func (c *Client) DownloadObjects(ctx context.Context, lib Library, typ ObjectType, keys []string) ([]RemoteObject, error) {
	var out []RemoteObject
	for start := 0; start < len(keys); start += downloadBatchSize {
		end := start + downloadBatchSize
		if end > len(keys) {
			end = len(keys)
		}
		batch := keys[start:end]
		q := url.Values{typ.KeyParam(): {strings.Join(batch, ",")}}
		if typ == TypeItem {
			q.Set("includeTrashed", "1")
		}
		resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, typ.Plural()), q), RequestOptions{})
		if err != nil {
			return out, err
		}
		var objs []RemoteObject
		if err := resp.JSON(&objs); err != nil {
			return out, err
		}
		out = append(out, objs...)
	}
	return out, nil
}

func (c *Client) UploadObjects(ctx context.Context, lib Library, typ ObjectType, libraryVersion int, objects []map[string]any) (*UploadResult, int, error) {
	body, err := json.Marshal(objects)
	if err != nil {
		return nil, 0, err
	}
	headers := map[string]string{"If-Unmodified-Since-Version": strconv.Itoa(libraryVersion)}
	if libraryVersion <= 0 {
		headers["Zotero-Write-Token"] = c.writeToken()
	}
	resp, err := c.Do(ctx, http.MethodPost, c.url(libPath(lib, typ.Plural()), nil), RequestOptions{
		Headers:     headers,
		Body:        body,
		ContentType: "application/json",
		Success:     []int{200, 412},
	})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status == 412 {
		return nil, 0, ErrPrecondition
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, 0, err
	}
	var result UploadResult
	if err := resp.JSON(&result); err != nil {
		return nil, 0, err
	}
	return &result, version, nil
}

func (c *Client) UploadDeletions(ctx context.Context, lib Library, typ ObjectType, libraryVersion int, keys []string) (int, error) {
	q := url.Values{typ.KeyParam(): {strings.Join(keys, ",")}}
	resp, err := c.Do(ctx, http.MethodDelete, c.url(libPath(lib, typ.Plural()), q), RequestOptions{
		Headers: map[string]string{"If-Unmodified-Since-Version": strconv.Itoa(libraryVersion)},
		Success: []int{204, 412},
	})
	if err != nil {
		return 0, err
	}
	if resp.Status == 412 {
		return 0, ErrPrecondition
	}
	return resp.LastModifiedVersion()
}

type FullTextVersions struct {
	Versions       map[string]int
	LibraryVersion int
}

func (c *Client) GetFullTextVersions(ctx context.Context, lib Library, since int) (*FullTextVersions, error) {
	q := url.Values{"format": {"versions"}}
	if since > 0 {
		q.Set("since", strconv.Itoa(since))
	}
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, "fulltext"), q), RequestOptions{})
	if err != nil {
		return nil, err
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, err
	}
	raw := map[string]json.Number{}
	if err := resp.JSON(&raw); err != nil {
		return nil, err
	}
	versions := make(map[string]int, len(raw))
	for key, n := range raw {
		v, err := n.Int64()
		if err != nil {
			return nil, fmt.Errorf("zotero api: invalid fulltext version for %s", key)
		}
		versions[key] = int(v)
	}
	return &FullTextVersions{Versions: versions, LibraryVersion: version}, nil
}

func (c *Client) GetItemFullText(ctx context.Context, lib Library, itemKey string) (map[string]any, int, error) {
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, "items/"+itemKey+"/fulltext"), nil), RequestOptions{Success: []int{200, 404}})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status == 404 {
		return nil, 0, nil
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, 0, err
	}
	var data map[string]any
	if err := resp.JSON(&data); err != nil {
		return nil, 0, err
	}
	return data, version, nil
}

func (c *Client) SetFullText(ctx context.Context, lib Library, libraryVersion int, items []FullTextItem) (*UploadResult, int, error) {
	payload := make([]map[string]any, 0, len(items))
	for _, it := range items {
		m := map[string]any{
			"key":          it.Key,
			"content":      it.Content,
			"indexedChars": it.IndexedChars,
			"totalChars":   it.TotalChars,
		}
		if it.IndexedPages > 0 || it.TotalPages > 0 {
			m["indexedPages"] = it.IndexedPages
			m["totalPages"] = it.TotalPages
		}
		payload = append(payload, m)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.Do(ctx, http.MethodPost, c.url(libPath(lib, "fulltext"), nil), RequestOptions{
		Headers:     map[string]string{"If-Unmodified-Since-Version": strconv.Itoa(libraryVersion)},
		Body:        body,
		ContentType: "application/json",
		Success:     []int{200, 412},
	})
	if err != nil {
		return nil, 0, err
	}
	if resp.Status == 412 {
		return nil, 0, ErrPrecondition
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return nil, 0, err
	}
	var result UploadResult
	if resp.Status == 200 {
		if err := resp.JSON(&result); err != nil {
			return nil, 0, err
		}
	}
	return &result, version, nil
}

type FileUploadRequest struct {
	MD5      string
	Filename string
	FileSize int64
	MTime    int64
	Zip      bool
	ZipMD5   string
	ZipName  string
	IfMatch  string
}

type FileUploadAuth struct {
	Exists         bool
	URL            string
	ContentType    string
	Prefix         string
	Suffix         string
	UploadKey      string
	LibraryVersion int
}

func (c *Client) AuthorizeUpload(ctx context.Context, lib Library, itemKey string, req FileUploadRequest) (*FileUploadAuth, error) {
	form := url.Values{
		"md5":      {req.MD5},
		"filename": {req.Filename},
		"filesize": {strconv.FormatInt(req.FileSize, 10)},
		"mtime":    {strconv.FormatInt(req.MTime, 10)},
	}
	if req.Zip {
		form.Set("zip", "1")
		if req.ZipMD5 != "" {
			form.Set("zipMD5", req.ZipMD5)
		}
		if req.ZipName != "" {
			form.Set("zipFilename", req.ZipName)
		}
	}
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	if req.IfMatch != "" {
		headers["If-Match"] = req.IfMatch
	} else {
		headers["If-None-Match"] = "*"
	}
	resp, err := c.Do(ctx, http.MethodPost, c.url(libPath(lib, "items/"+itemKey+"/file"), nil), RequestOptions{
		Headers: headers,
		Body:    []byte(form.Encode()),
		Success: []int{200, 201, 204, 412},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status == 412 {
		return nil, ErrPrecondition
	}
	var raw struct {
		Exists      int    `json:"exists"`
		URL         string `json:"url"`
		ContentType string `json:"contentType"`
		Prefix      string `json:"prefix"`
		Suffix      string `json:"suffix"`
		UploadKey   string `json:"uploadKey"`
	}
	if err := resp.JSON(&raw); err != nil {
		return nil, err
	}
	if raw.UploadKey == "" && raw.Exists == 0 {
		return nil, fmt.Errorf("zotero api: invalid upload authorization response")
	}
	version := 0
	if v := resp.Header.Get("Last-Modified-Version"); v != "" {
		version, _ = strconv.Atoi(strings.TrimSpace(v))
	}
	return &FileUploadAuth{
		Exists:         raw.Exists != 0,
		URL:            raw.URL,
		ContentType:    raw.ContentType,
		Prefix:         raw.Prefix,
		Suffix:         raw.Suffix,
		UploadKey:      raw.UploadKey,
		LibraryVersion: version,
	}, nil
}

func (c *Client) UploadToStorage(ctx context.Context, uploadURL, contentType, prefix, suffix string, file io.Reader) error {
	if uploadURL == "" {
		return errors.New("zotero api: upload url not set")
	}
	body := io.MultiReader(strings.NewReader(prefix), file, strings.NewReader(suffix))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 201 && resp.StatusCode != 200 && resp.StatusCode != 204 {
		return &APIError{Status: resp.StatusCode, Method: http.MethodPost, URL: uploadURL, Body: string(data)}
	}
	return nil
}

func (c *Client) RegisterUpload(ctx context.Context, lib Library, itemKey, uploadKey, ifMatch string) (int, error) {
	form := url.Values{"upload": {uploadKey}}
	headers := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}
	if ifMatch != "" {
		headers["If-Match"] = ifMatch
	} else {
		headers["If-None-Match"] = "*"
	}
	resp, err := c.Do(ctx, http.MethodPost, c.url(libPath(lib, "items/"+itemKey+"/file"), nil), RequestOptions{
		Headers: headers,
		Body:    []byte(form.Encode()),
		Success: []int{204, 412},
	})
	if err != nil {
		return 0, err
	}
	if resp.Status == 412 {
		return 0, ErrPrecondition
	}
	version, err := resp.LastModifiedVersion()
	if err != nil {
		return 0, err
	}
	return version, nil
}

type FileDownload struct {
	URL        string
	MD5        string
	MTime      int64
	Compressed bool
	Data       []byte
}

func (c *Client) GetFileDownload(ctx context.Context, lib Library, itemKey string) (*FileDownload, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url(libPath(lib, "items/"+itemKey+"/file"), nil), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Zotero-API-Version", c.apiVersion())
	req.Header.Set("Zotero-API-Key", c.APIKey)
	req.Header.Set("User-Agent", c.UserAgent)
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 120 * time.Second}
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == 404 {
		return nil, nil
	}
	if resp.StatusCode != 302 && resp.StatusCode != 200 {
		return nil, &APIError{Status: resp.StatusCode, Method: http.MethodGet, URL: req.URL.String()}
	}
	if resp.StatusCode == 200 {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		return &FileDownload{Data: data}, nil
	}
	mtime, _ := strconv.ParseInt(resp.Header.Get("Zotero-File-Modification-Time"), 10, 64)
	return &FileDownload{
		URL:        resp.Header.Get("Location"),
		MD5:        resp.Header.Get("Zotero-File-MD5"),
		MTime:      mtime,
		Compressed: resp.Header.Get("Zotero-File-Compressed") == "Yes",
	}, nil
}

func (c *Client) DownloadContent(ctx context.Context, fileURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, err
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &APIError{Status: resp.StatusCode, Method: http.MethodGet, URL: fileURL, Body: string(data)}
	}
	return resp.Body, nil
}

type Group struct {
	ID      int64
	Version int
	Data    map[string]any
}

func (c *Client) GetGroup(ctx context.Context, groupID int64) (*Group, error) {
	resp, err := c.Do(ctx, http.MethodGet, c.url(fmt.Sprintf("groups/%d", groupID), nil), RequestOptions{Success: []int{200, 404}})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, nil
	}
	var raw struct {
		ID      int64          `json:"id"`
		Version int            `json:"version"`
		Data    map[string]any `json:"data"`
	}
	if err := resp.JSON(&raw); err != nil {
		return nil, err
	}
	return &Group{ID: raw.ID, Version: raw.Version, Data: raw.Data}, nil
}

func (c *Client) GetItem(ctx context.Context, lib Library, itemKey string) (*RemoteObject, error) {
	resp, err := c.Do(ctx, http.MethodGet, c.url(libPath(lib, "items/"+itemKey), nil), RequestOptions{Success: []int{200, 404}})
	if err != nil {
		return nil, err
	}
	if resp.Status == 404 {
		return nil, nil
	}
	var obj RemoteObject
	if err := resp.JSON(&obj); err != nil {
		return nil, err
	}
	return &obj, nil
}
