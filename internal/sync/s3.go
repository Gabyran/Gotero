package sync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// S3ProviderID identifies a built-in S3-compatible provider preset.
type S3ProviderID string

const (
	S3ProviderR2      S3ProviderID = "r2"
	S3ProviderAWS     S3ProviderID = "aws"
	S3ProviderB2      S3ProviderID = "b2"
	S3ProviderCOS     S3ProviderID = "cos"
	S3ProviderMinIO   S3ProviderID = "minio"
	S3ProviderCustom  S3ProviderID = "custom"
)

var (
	ErrS3EmptyBucket       = errors.New("sync: s3 bucket is empty")
	ErrS3InvalidBucket     = errors.New("sync: invalid s3 bucket name")
	ErrS3InvalidEndpoint   = errors.New("sync: invalid s3 endpoint")
	ErrS3PlaceholderValue  = errors.New("sync: s3 config contains unreplaced placeholder")
	ErrS3MissingAccessKey  = errors.New("sync: s3 access key id is empty")
	ErrS3MissingSecretKey  = errors.New("sync: s3 secret access key is empty")
)

// S3Provider describes an S3-compatible provider preset and its UI guidance.
type S3Provider struct {
	ID                  S3ProviderID
	Name                string
	EndpointPlaceholder string
	EndpointHint        string
	DefaultRegion       string
	RegionPlaceholder   string
	DefaultPathStyle    bool
	SecretHint          string
}

var s3Providers = []S3Provider{
	{
		ID:                  S3ProviderR2,
		Name:                "Cloudflare R2",
		EndpointPlaceholder: "https://<account-id>.r2.cloudflarestorage.com",
		EndpointHint:        "在 Cloudflare R2 概览页复制 S3 API 地址（区域填 auto 即可）",
		DefaultRegion:       "auto",
		RegionPlaceholder:   "auto",
		DefaultPathStyle:    true,
		SecretHint:          "在 Cloudflare R2「管理 R2 API 令牌」创建具有对象读写权限的令牌，密钥只存在这台电脑上",
	},
	{
		ID:                  S3ProviderAWS,
		Name:                "AWS S3",
		EndpointPlaceholder: "留空默认使用 AWS 官方地址（可选）",
		EndpointHint:        "使用官方 AWS S3 时 Endpoint 可留空，只需填写存储桶与区域",
		DefaultRegion:       "us-east-1",
		RegionPlaceholder:   "us-east-1",
		DefaultPathStyle:    false,
		SecretHint:          "建议使用仅授予该存储桶读写与列举权限的 IAM 密钥，密钥只存在这台电脑上",
	},
	{
		ID:                  S3ProviderB2,
		Name:                "Backblaze B2",
		EndpointPlaceholder: "https://s3.<region>.backblazeb2.com",
		EndpointHint:        "在 Backblaze B2 Bucket 详情页复制 Endpoint（如 https://s3.us-west-004.backblazeb2.com）",
		RegionPlaceholder:   "us-west-004",
		DefaultPathStyle:    false,
		SecretHint:          "在 Backblaze B2「Application Keys」生成对应存储桶的 keyID 与 applicationKey，只存在这台电脑上",
	},
	{
		ID:                  S3ProviderCOS,
		Name:                "腾讯云 COS",
		EndpointPlaceholder: "https://cos.<region>.myqcloud.com",
		EndpointHint:        "填写存储桶所属地域的 COS S3 兼容 Endpoint（如 https://cos.ap-guangzhou.myqcloud.com）",
		RegionPlaceholder:   "ap-guangzhou",
		DefaultPathStyle:    false,
		SecretHint:          "在腾讯云访问管理 CAM 创建子账号 SecretId / SecretKey，密钥只存在这台电脑上",
	},
	{
		ID:                  S3ProviderMinIO,
		Name:                "MinIO / 自建 S3",
		EndpointPlaceholder: "https://s3.example.com 或 http://nas.local:9000",
		EndpointHint:        "MinIO、RustFS、Garage、NAS 等自建服务通常需开启下方的「路径风格（Path-Style）」",
		DefaultRegion:       "us-east-1",
		RegionPlaceholder:   "us-east-1",
		DefaultPathStyle:    true,
		SecretHint:          "在自建 S3 控制台创建专用 Access Key 与 Secret Key，密钥只存在这台电脑上",
	},
	{
		ID:                  S3ProviderCustom,
		Name:                "其他 S3 兼容服务",
		EndpointPlaceholder: "https://s3.example.com",
		EndpointHint:        "支持 Wasabi、DigitalOcean Spaces、Ceph RGW 等任意 AWS SigV4 兼容对象存储",
		DefaultRegion:       "us-east-1",
		RegionPlaceholder:   "us-east-1",
		DefaultPathStyle:    false,
		SecretHint:          "填写对象存储的 Access Key ID 与 Secret Access Key，密钥只存在这台电脑上",
	},
}

// S3Providers returns all built-in S3-compatible provider presets in display order.
func S3Providers() []S3Provider {
	out := make([]S3Provider, len(s3Providers))
	copy(out, s3Providers)
	return out
}

// S3ProviderByID looks up an S3 provider preset by ID.
func S3ProviderByID(id S3ProviderID) (S3Provider, bool) {
	for _, p := range s3Providers {
		if p.ID == id {
			return p, true
		}
	}
	return S3Provider{}, false
}

// DetectS3Provider infers an S3 provider preset from an endpoint URL.
func DetectS3Provider(endpoint string) S3Provider {
	custom, _ := S3ProviderByID(S3ProviderCustom)
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		awsProv, _ := S3ProviderByID(S3ProviderAWS)
		return awsProv
	}
	parsed, err := url.Parse(ep)
	if err != nil || parsed.Host == "" {
		return custom
	}
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	var id S3ProviderID
	switch {
	case strings.HasSuffix(host, ".r2.cloudflarestorage.com") || host == "r2.cloudflarestorage.com":
		id = S3ProviderR2
	case strings.HasSuffix(host, ".amazonaws.com") || strings.HasSuffix(host, ".amazonaws.com.cn"):
		id = S3ProviderAWS
	case strings.HasSuffix(host, ".backblazeb2.com"):
		id = S3ProviderB2
	case strings.HasSuffix(host, ".myqcloud.com"):
		id = S3ProviderCOS
	case strings.Contains(host, "minio") || port == "9000" || net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".local"):
		id = S3ProviderMinIO
	default:
		id = S3ProviderCustom
	}
	if p, ok := S3ProviderByID(id); ok {
		return p
	}
	return custom
}

// DefaultS3Region infers a sensible default region from the endpoint URL.
func DefaultS3Region(endpoint string) string {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return "us-east-1"
	}
	parsed, err := url.Parse(ep)
	if err != nil || parsed.Host == "" {
		return "us-east-1"
	}
	host := strings.ToLower(parsed.Hostname())
	if strings.HasSuffix(host, ".r2.cloudflarestorage.com") {
		return "auto"
	}
	// s3.<region>.backblazeb2.com / s3.<region>.amazonaws.com / s3.<region>.wasabisys.com
	if strings.HasPrefix(host, "s3.") {
		parts := strings.Split(host, ".")
		if len(parts) >= 4 && parts[1] != "" && parts[1] != "dualstack" {
			return parts[1]
		}
	}
	// cos.<region>.myqcloud.com
	if strings.HasPrefix(host, "cos.") && strings.HasSuffix(host, ".myqcloud.com") {
		parts := strings.Split(host, ".")
		if len(parts) >= 4 && parts[1] != "" {
			return parts[1]
		}
	}
	// <region>.digitaloceanspaces.com
	if strings.HasSuffix(host, ".digitaloceanspaces.com") {
		parts := strings.Split(host, ".")
		if len(parts) >= 3 && parts[0] != "" {
			return parts[0]
		}
	}
	return "us-east-1"
}

// S3Config holds validated S3 connection settings.
type S3Config struct {
	Endpoint        string
	Bucket          string
	Prefix          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
}

var s3PlaceholderTokens = []string{
	"<account-id>", "<account>", "<region>", "<bucket>",
}

// NormalizeS3Config validates and normalizes user-supplied S3 settings.
// Bucket may also be given in s3://bucket/prefix URI form.
func NormalizeS3Config(cfg S3Config) (S3Config, error) {
	out := cfg
	out.Endpoint = strings.TrimRight(strings.TrimSpace(out.Endpoint), "/")
	out.Bucket = strings.TrimSpace(out.Bucket)
	out.Prefix = strings.Trim(strings.TrimSpace(out.Prefix), "/")
	out.Region = strings.TrimSpace(out.Region)
	out.AccessKeyID = strings.TrimSpace(out.AccessKeyID)

	for _, field := range []string{out.Endpoint, out.Bucket, out.Region} {
		lower := strings.ToLower(field)
		for _, tok := range s3PlaceholderTokens {
			if strings.Contains(lower, tok) {
				return out, ErrS3PlaceholderValue
			}
		}
	}

	// Allow s3://bucket[/prefix] pasted into Bucket.
	if strings.HasPrefix(strings.ToLower(out.Bucket), "s3://") {
		rest := strings.TrimPrefix(out.Bucket[5:], "/")
		parts := strings.SplitN(rest, "/", 2)
		out.Bucket = strings.TrimSpace(parts[0])
		if len(parts) == 2 && strings.Trim(parts[1], "/") != "" {
			sub := strings.Trim(parts[1], "/")
			if out.Prefix == "" {
				out.Prefix = sub
			} else {
				out.Prefix = sub + "/" + out.Prefix
			}
		}
	}

	if out.Bucket == "" {
		return out, ErrS3EmptyBucket
	}
	if strings.ContainsAny(out.Bucket, "/ \\?#") {
		return out, ErrS3InvalidBucket
	}

	if out.Endpoint != "" {
		parsed, err := url.Parse(out.Endpoint)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return out, ErrS3InvalidEndpoint
		}
	}

	if out.Region == "" {
		out.Region = DefaultS3Region(out.Endpoint)
	}
	if out.AccessKeyID == "" {
		return out, ErrS3MissingAccessKey
	}
	if out.SecretAccessKey == "" {
		return out, ErrS3MissingSecretKey
	}
	return out, nil
}

// CanonicalKey returns a stable identifier for first-sync tracking (equivalent
// to the normalized URL for WebDAV).
func (c S3Config) CanonicalKey() string {
	host := "aws"
	if ep := strings.TrimSpace(c.Endpoint); ep != "" {
		if u, err := url.Parse(ep); err == nil && u.Host != "" {
			host = strings.ToLower(u.Host)
		}
	}
	base := "s3://" + host + "/" + strings.TrimSpace(c.Bucket)
	if p := strings.Trim(strings.TrimSpace(c.Prefix), "/"); p != "" {
		base += "/" + p
	}
	return base + "/"
}

// S3Error represents an XML error response returned by an S3-compatible server.
type S3Error struct {
	Status  int
	Method  string
	URL     string
	Code    string
	Message string
	Body    string
}

func (e *S3Error) Error() string {
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("sync: s3 %s %s: %d %s (%s)", e.Method, e.URL, e.Status, e.Code, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("sync: s3 %s %s: %d %s", e.Method, e.URL, e.Status, e.Code)
	}
	return fmt.Sprintf("sync: s3 %s %s: %d %s", e.Method, e.URL, e.Status, strings.TrimSpace(e.Body))
}

func (e *S3Error) Unwrap() error {
	return &APIError{
		Status: e.Status,
		Method: e.Method,
		URL:    e.URL,
		Body:   e.Body,
	}
}

type s3ErrorXML struct {
	Code    string `xml:"Code"`
	Message string `xml:"Message"`
}

func parseS3Error(status int, method, reqURL string, body []byte) error {
	e := &S3Error{
		Status: status,
		Method: method,
		URL:    reqURL,
		Body:   string(body),
	}
	var parsed s3ErrorXML
	if len(body) > 0 && xml.Unmarshal(bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF}), &parsed) == nil {
		e.Code = strings.TrimSpace(parsed.Code)
		e.Message = strings.TrimSpace(parsed.Message)
	}
	return e
}

// S3Client implements RemoteStorage over any S3-compatible object store using
// pure-Go AWS Signature Version 4.
type S3Client struct {
	Endpoint        string
	Bucket          string
	Prefix          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	PathStyle       bool
	UserAgent       string
	HTTP            *http.Client
	MaxRetries      int
	RetryBase       time.Duration
	RetryMax        time.Duration
	Sleep           func(ctx context.Context, d time.Duration) error
	OnBackoff       func(d time.Duration)
	Now             func() time.Time
}

// Compile-time check that *S3Client satisfies RemoteStorage.
var _ RemoteStorage = (*S3Client)(nil)

// NewS3Client constructs an S3Client from a validated S3Config.
func NewS3Client(cfg S3Config) *S3Client {
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = DefaultS3Region(cfg.Endpoint)
	}
	return &S3Client{
		Endpoint:        strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"),
		Bucket:          strings.TrimSpace(cfg.Bucket),
		Prefix:          strings.Trim(strings.TrimSpace(cfg.Prefix), "/"),
		Region:          region,
		AccessKeyID:     strings.TrimSpace(cfg.AccessKeyID),
		SecretAccessKey: cfg.SecretAccessKey,
		PathStyle:       cfg.PathStyle,
	}
}

func (s *S3Client) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return defaultWebDAVHTTPClient
}

func (s *S3Client) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *S3Client) userAgent() string {
	if strings.TrimSpace(s.UserAgent) != "" {
		return s.UserAgent
	}
	return "Gotero/1.0 (S3)"
}

func (s *S3Client) region() string {
	if r := strings.TrimSpace(s.Region); r != "" {
		return r
	}
	return DefaultS3Region(s.Endpoint)
}

func (s *S3Client) maxRetries() int {
	if s.MaxRetries < 0 {
		return 0
	}
	if s.MaxRetries == 0 {
		return 5
	}
	return s.MaxRetries
}

func (s *S3Client) retryDelay(attempt int) time.Duration {
	base := s.RetryBase
	if base <= 0 {
		base = 200 * time.Millisecond
	}
	maxDelay := s.RetryMax
	if maxDelay <= 0 {
		maxDelay = 30 * time.Second
	}
	d := base << uint(attempt)
	if d > maxDelay || d <= 0 {
		d = maxDelay
	}
	return d
}

func (s *S3Client) sleep(ctx context.Context, d time.Duration) error {
	if s.OnBackoff != nil {
		s.OnBackoff(d)
	}
	if s.Sleep != nil {
		return s.Sleep(ctx, d)
	}
	return sleepCtx(ctx, d)
}

func (s *S3Client) objectKey(name string) string {
	cleanName := strings.TrimPrefix(strings.TrimSpace(name), "/")
	cleanPrefix := strings.Trim(strings.TrimSpace(s.Prefix), "/")
	if cleanPrefix == "" {
		return cleanName
	}
	if cleanName == "" {
		return cleanPrefix + "/"
	}
	return cleanPrefix + "/" + cleanName
}

func (s *S3Client) usePathStyle(base *url.URL) bool {
	if s.PathStyle {
		return true
	}
	host := strings.ToLower(base.Hostname())
	if net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if strings.HasSuffix(host, ".r2.cloudflarestorage.com") {
		return true
	}
	if strings.Trim(base.Path, "/") != "" {
		return true
	}
	if strings.EqualFold(base.Scheme, "https") && strings.Contains(s.Bucket, ".") {
		return true
	}
	return false
}

func (s *S3Client) buildURL(key string, query url.Values) (*url.URL, error) {
	if strings.TrimSpace(s.Bucket) == "" {
		return nil, ErrS3EmptyBucket
	}
	ep := strings.TrimRight(strings.TrimSpace(s.Endpoint), "/")
	if ep == "" {
		reg := s.region()
		if reg == "" || reg == "us-east-1" {
			ep = "https://s3.amazonaws.com"
		} else {
			ep = "https://s3." + reg + ".amazonaws.com"
		}
	}
	u, err := url.Parse(ep)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, ErrS3InvalidEndpoint
	}

	basePath := strings.TrimRight(u.Path, "/")
	key = strings.TrimPrefix(key, "/")

	var rawPath string
	if s.usePathStyle(u) {
		rawPath = basePath + "/" + awsURIEncode(s.Bucket, true)
		if key != "" {
			rawPath += "/" + awsURIEncode(key, false)
		}
	} else {
		u.Host = s.Bucket + "." + u.Host
		if key == "" {
			rawPath = "/"
		} else {
			rawPath = "/" + awsURIEncode(key, false)
		}
	}

	u.RawPath = rawPath
	if unesc, uerr := url.PathUnescape(rawPath); uerr == nil {
		u.Path = unesc
	} else {
		u.Path = rawPath
	}
	if len(query) > 0 {
		u.RawQuery = canonicalAWSQuery(query)
	} else {
		u.RawQuery = ""
	}
	return u, nil
}

// Sub returns a shallow copy of S3Client scoped to subPath under Prefix.
func (s *S3Client) Sub(subPath string) RemoteStorage {
	cp := *s
	cleanSub := strings.Trim(strings.TrimSpace(subPath), "/")
	cleanPrefix := strings.Trim(strings.TrimSpace(s.Prefix), "/")
	switch {
	case cleanSub == "":
		cp.Prefix = cleanPrefix
	case cleanPrefix == "":
		cp.Prefix = cleanSub
	default:
		cp.Prefix = cleanPrefix + "/" + cleanSub
	}
	return &cp
}

func (s *S3Client) doSigned(ctx context.Context, method, key string, query url.Values, body []byte, contentType string) (*http.Response, error) {
	u, err := s.buildURL(key, query)
	if err != nil {
		return nil, err
	}
	payloadHash := sha256HexBytes(body)
	retries := s.maxRetries()
	for attempt := 0; attempt <= retries; attempt++ {
		var bodyReader io.Reader
		if body != nil || method == http.MethodPut {
			bodyReader = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), bodyReader)
		if err != nil {
			return nil, err
		}
		if body != nil || method == http.MethodPut {
			req.ContentLength = int64(len(body))
		}
		req.Header.Set("User-Agent", s.userAgent())
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		signAWSV4(req, s.AccessKeyID, s.SecretAccessKey, s.region(), "s3", payloadHash, s.now())

		resp, err := s.client().Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt == retries {
				return nil, err
			}
			if serr := s.sleep(ctx, s.retryDelay(attempt)); serr != nil {
				return nil, serr
			}
			continue
		}
		if isRetryableWebDAVStatus(resp.StatusCode) && attempt < retries {
			delay := s.retryDelay(attempt)
			if ra, ok := parseWebDAVRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
				if s.RetryMax > 0 && ra > s.RetryMax {
					ra = s.RetryMax
				}
				delay = ra
			}
			io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if serr := s.sleep(ctx, delay); serr != nil {
				return nil, serr
			}
			continue
		}
		return resp, nil
	}
	return nil, errors.New("sync: s3 retry loop exhausted")
}

// EnsureRoot verifies bucket access and credentials via ListObjectsV2 (max-keys=1).
func (s *S3Client) EnsureRoot(ctx context.Context) error {
	q := url.Values{}
	q.Set("list-type", "2")
	q.Set("max-keys", "1")
	if p := strings.Trim(strings.TrimSpace(s.Prefix), "/"); p != "" {
		q.Set("prefix", p+"/")
	}
	resp, err := s.doSigned(ctx, http.MethodGet, "", q, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return parseS3Error(resp.StatusCode, http.MethodGet, resp.Request.URL.String(), data)
	}
	return nil
}

// EnsureDir is a no-op on S3 because object keys are flat.
func (s *S3Client) EnsureDir(ctx context.Context, relPath string) error {
	return nil
}

func (s *S3Client) Put(ctx context.Context, name string, body io.Reader, contentType string) error {
	var data []byte
	if body != nil {
		var err error
		data, err = io.ReadAll(body)
		if err != nil {
			return err
		}
	}
	return s.PutBytes(ctx, name, data, contentType)
}

func (s *S3Client) PutBytes(ctx context.Context, name string, data []byte, contentType string) error {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	key := s.objectKey(name)
	resp, err := s.doSigned(ctx, http.MethodPut, key, nil, data, contentType)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return parseS3Error(resp.StatusCode, http.MethodPut, resp.Request.URL.String(), respBody)
	}
	return nil
}

func (s *S3Client) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	key := s.objectKey(name)
	resp, err := s.doSigned(ctx, http.MethodGet, key, nil, nil, "")
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
		return nil, parseS3Error(resp.StatusCode, http.MethodGet, resp.Request.URL.String(), data)
	}
	return resp.Body, nil
}

func (s *S3Client) GetBytes(ctx context.Context, name string) ([]byte, error) {
	r, err := s.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (s *S3Client) Delete(ctx context.Context, name string) error {
	key := s.objectKey(name)
	resp, err := s.doSigned(ctx, http.MethodDelete, key, nil, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		return parseS3Error(resp.StatusCode, http.MethodDelete, resp.Request.URL.String(), data)
	}
	return nil
}

type s3ListBucketResult struct {
	IsTruncated           bool               `xml:"IsTruncated"`
	NextContinuationToken string             `xml:"NextContinuationToken"`
	Contents              []s3Object         `xml:"Contents"`
	CommonPrefixes        []s3CommonPrefix   `xml:"CommonPrefixes"`
}

type s3Object struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
}

type s3CommonPrefix struct {
	Prefix string `xml:"Prefix"`
}

// List enumerates objects under relPath via S3 ListObjectsV2 with full pagination.
func (s *S3Client) List(ctx context.Context, relPath string, recursive bool) ([]DAVResource, error) {
	cleanPrefix := strings.Trim(strings.TrimSpace(s.Prefix), "/")
	cleanRel := strings.Trim(strings.TrimSpace(relPath), "/")

	var fullPrefix string
	switch {
	case cleanPrefix == "" && cleanRel == "":
		fullPrefix = ""
	case cleanPrefix == "":
		fullPrefix = cleanRel + "/"
	case cleanRel == "":
		fullPrefix = cleanPrefix + "/"
	default:
		fullPrefix = cleanPrefix + "/" + cleanRel + "/"
	}

	stripBase := ""
	if cleanPrefix != "" {
		stripBase = cleanPrefix + "/"
	}

	var out []DAVResource
	token := ""
	for {
		q := url.Values{}
		q.Set("list-type", "2")
		if fullPrefix != "" {
			q.Set("prefix", fullPrefix)
		}
		if !recursive {
			q.Set("delimiter", "/")
		}
		if token != "" {
			q.Set("continuation-token", token)
		}
		resp, err := s.doSigned(ctx, http.MethodGet, "", q, nil, "")
		if err != nil {
			return nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if resp.StatusCode != http.StatusOK {
			return nil, parseS3Error(resp.StatusCode, http.MethodGet, resp.Request.URL.String(), data)
		}
		var res s3ListBucketResult
		if err := xml.Unmarshal(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), &res); err != nil {
			return nil, fmt.Errorf("sync: decode s3 list xml: %w", err)
		}
		for _, cp := range res.CommonPrefixes {
			rel := cp.Prefix
			if stripBase != "" && strings.HasPrefix(rel, stripBase) {
				rel = strings.TrimPrefix(rel, stripBase)
			}
			rel = strings.Trim(path.Clean("/"+rel), "/")
			if rel == "" {
				continue
			}
			out = append(out, DAVResource{
				Path:  rel,
				Href:  cp.Prefix,
				IsDir: true,
			})
		}
		for _, obj := range res.Contents {
			rel := obj.Key
			if stripBase != "" && strings.HasPrefix(rel, stripBase) {
				rel = strings.TrimPrefix(rel, stripBase)
			}
			if rel == "" || rel == "/" {
				continue
			}
			isDir := strings.HasSuffix(obj.Key, "/")
			cleanObj := strings.Trim(path.Clean("/"+rel), "/")
			if cleanObj == "" {
				continue
			}
			out = append(out, DAVResource{
				Path:         cleanObj,
				Href:         obj.Key,
				IsDir:        isDir,
				ETag:         strings.TrimSpace(obj.ETag),
				LastModified: strings.TrimSpace(obj.LastModified),
				Size:         obj.Size,
			})
		}
		if !res.IsTruncated || res.NextContinuationToken == "" {
			break
		}
		token = res.NextContinuationToken
	}
	return out, nil
}

func (s *S3Client) PutProperties(ctx context.Context, key string, mtime int64, hash string) error {
	body := "<properties version=\"1\"><mtime>" + strconv.FormatInt(mtime, 10) + "</mtime><hash>" + hash + "</hash></properties>"
	return s.PutBytes(ctx, key+".prop", []byte(body), "text/xml")
}

func (s *S3Client) Properties(ctx context.Context, key string) (int64, string, bool, error) {
	r, err := s.Get(ctx, key+".prop")
	if err != nil {
		if IsStatus(err, http.StatusNotFound) {
			return 0, "", false, nil
		}
		return 0, "", false, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 64*1024))
	if err != nil {
		return 0, "", false, err
	}
	var props webdavProperties
	if err := xml.Unmarshal(data, &props); err != nil {
		return 0, "", false, err
	}
	mtime, _ := strconv.ParseInt(strings.TrimSpace(props.MTime), 10, 64)
	return mtime, strings.TrimSpace(props.Hash), true, nil
}

// --- AWS Signature Version 4 helpers ----------------------------------------

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func awsURIEncode(s string, encodeSlash bool) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			sb.WriteByte(c)
		} else if c == '/' && !encodeSlash {
			sb.WriteByte('/')
		} else {
			fmt.Fprintf(&sb, "%%%02X", c)
		}
	}
	return sb.String()
}

func canonicalAWSQuery(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	type kv struct{ k, v string }
	var pairs []kv
	for k, vals := range q {
		ek := awsURIEncode(k, true)
		if len(vals) == 0 {
			pairs = append(pairs, kv{k: ek, v: ""})
			continue
		}
		for _, v := range vals {
			pairs = append(pairs, kv{k: ek, v: awsURIEncode(v, true)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + "=" + p.v
	}
	return strings.Join(parts, "&")
}

func awsCanonicalHost(u *url.URL) string {
	host := u.Host
	if strings.EqualFold(u.Scheme, "https") && strings.HasSuffix(host, ":443") {
		return strings.TrimSuffix(host, ":443")
	}
	if strings.EqualFold(u.Scheme, "http") && strings.HasSuffix(host, ":80") {
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

func signAWSV4(req *http.Request, accessKey, secretKey, region, service, payloadHash string, now time.Time) {
	now = now.UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	host := awsCanonicalHost(req.URL)
	req.Host = host
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalURI := req.URL.RawPath
	if canonicalURI == "" {
		canonicalURI = awsURIEncode(req.URL.Path, false)
	}
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := canonicalAWSQuery(req.URL.Query())

	headerMap := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := strings.TrimSpace(req.Header.Get("Content-Type")); ct != "" {
		headerMap["content-type"] = ct
	}
	keys := make([]string, 0, len(headerMap))
	for k := range headerMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonicalHeaders strings.Builder
	for _, k := range keys {
		canonicalHeaders.WriteString(k)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(strings.TrimSpace(headerMap[k]))
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := dateStamp + "/" + region + "/" + service + "/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256HexBytes([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature)
	req.Header.Set("Authorization", auth)
}
