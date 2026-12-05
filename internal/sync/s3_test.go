package sync_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"gotero/internal/store"
	"gotero/internal/sync"
)

type mockS3Object struct {
	data    []byte
	etag    string
	modTime time.Time
}

type mockS3Server struct {
	mu          gosync.Mutex
	bucket      string
	region      string
	accessKey   string
	secretKey   string
	objects     map[string]mockS3Object
	maxPageSize int
	reqCount    int
	srv         *httptest.Server
}

func newMockS3Server(t *testing.T, bucket, region, accessKey, secretKey string) *mockS3Server {
	t.Helper()
	m := &mockS3Server{
		bucket:    bucket,
		region:    region,
		accessKey: accessKey,
		secretKey: secretKey,
		objects:   map[string]mockS3Object{},
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockS3Server) verifySigV4(r *http.Request, body []byte) (string, bool) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 ") {
		return "InvalidAccessKeyId", false
	}
	parts := map[string]string{}
	for _, seg := range strings.Split(strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 "), ",") {
		kv := strings.SplitN(strings.TrimSpace(seg), "=", 2)
		if len(kv) == 2 {
			parts[kv[0]] = kv[1]
		}
	}
	credParts := strings.Split(parts["Credential"], "/")
	if len(credParts) != 5 || credParts[0] != m.accessKey {
		return "InvalidAccessKeyId", false
	}
	dateStamp, reg, svc, term := credParts[1], credParts[2], credParts[3], credParts[4]
	if svc != "s3" || term != "aws4_request" {
		return "SignatureDoesNotMatch", false
	}
	if m.region != "" && reg != m.region {
		return "AuthorizationHeaderMalformed", false
	}

	payloadSum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(payloadSum[:])
	if r.Header.Get("X-Amz-Content-Sha256") != payloadHash {
		return "XAmzContentSHA256Mismatch", false
	}

	amzDate := r.Header.Get("X-Amz-Date")
	signedHeaders := strings.Split(parts["SignedHeaders"], ";")
	var canonHdrs strings.Builder
	for _, h := range signedHeaders {
		var val string
		if h == "host" {
			val = r.Host
		} else {
			val = strings.TrimSpace(r.Header.Get(h))
		}
		canonHdrs.WriteString(h + ":" + val + "\n")
	}

	canonURI := r.URL.EscapedPath()
	if canonURI == "" {
		canonURI = "/"
	}
	canonQuery := canonicalQueryForTest(r.URL.Query())
	canonReq := strings.Join([]string{
		r.Method,
		canonURI,
		canonQuery,
		canonHdrs.String(),
		parts["SignedHeaders"],
		payloadHash,
	}, "\n")
	reqHash := sha256.Sum256([]byte(canonReq))
	scope := dateStamp + "/" + reg + "/s3/aws4_request"
	strToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(reqHash[:]),
	}, "\n")

	hmacFn := func(k []byte, d string) []byte {
		mac := hmac.New(sha256.New, k)
		_, _ = mac.Write([]byte(d))
		return mac.Sum(nil)
	}
	kDate := hmacFn([]byte("AWS4"+m.secretKey), dateStamp)
	kRegion := hmacFn(kDate, reg)
	kService := hmacFn(kRegion, "s3")
	kSigning := hmacFn(kService, "aws4_request")
	wantSig := hex.EncodeToString(hmacFn(kSigning, strToSign))
	if parts["Signature"] != wantSig {
		return "SignatureDoesNotMatch", false
	}
	return "", true
}

func canonicalQueryForTest(q map[string][]string) string {
	type kv struct{ k, v string }
	var pairs []kv
	for k, vals := range q {
		ek := s3TestEncode(k)
		for _, v := range vals {
			pairs = append(pairs, kv{ek, s3TestEncode(v)})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = p.k + "=" + p.v
	}
	return strings.Join(out, "&")
}

func s3TestEncode(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			sb.WriteByte(c)
		} else {
			fmt.Fprintf(&sb, "%%%02X", c)
		}
	}
	return sb.String()
}

func writeS3Err(rw http.ResponseWriter, status int, code, msg string) {
	rw.Header().Set("Content-Type", "application/xml")
	rw.WriteHeader(status)
	fmt.Fprintf(rw, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>%s</Message></Error>`, code, msg)
}

func (m *mockS3Server) handle(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	m.mu.Lock()
	m.reqCount++
	m.mu.Unlock()

	if code, ok := m.verifySigV4(r, body); !ok {
		status := http.StatusForbidden
		if code == "AuthorizationHeaderMalformed" {
			status = http.StatusBadRequest
		}
		writeS3Err(rw, status, code, "auth verification failed")
		return
	}

	// Path-style URL: /<bucket> or /<bucket>/<key>
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.SplitN(trimmed, "/", 2)
	bucket := parts[0]
	key := ""
	if len(parts) == 2 {
		key = parts[1]
	}
	if bucket != m.bucket {
		writeS3Err(rw, http.StatusNotFound, "NoSuchBucket", "bucket does not exist")
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	switch r.Method {
	case http.MethodGet:
		if key == "" && r.URL.Query().Get("list-type") == "2" {
			m.handleListV2Locked(rw, r)
			return
		}
		obj, ok := m.objects[key]
		if !ok {
			writeS3Err(rw, http.StatusNotFound, "NoSuchKey", "not found")
			return
		}
		rw.Header().Set("ETag", obj.etag)
		_, _ = rw.Write(obj.data)
	case http.MethodPut:
		sum := md5.Sum(body)
		m.objects[key] = mockS3Object{
			data:    append([]byte(nil), body...),
			etag:    `"` + hex.EncodeToString(sum[:]) + `"`,
			modTime: time.Now().UTC(),
		}
		rw.Header().Set("ETag", m.objects[key].etag)
		rw.WriteHeader(http.StatusOK)
	case http.MethodDelete:
		delete(m.objects, key)
		rw.WriteHeader(http.StatusNoContent)
	default:
		rw.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *mockS3Server) handleListV2Locked(rw http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	delimiter := r.URL.Query().Get("delimiter")
	token := r.URL.Query().Get("continuation-token")
	maxKeys := 1000
	if mk := r.URL.Query().Get("max-keys"); mk != "" {
		if n, err := strconv.Atoi(mk); err == nil && n > 0 {
			maxKeys = n
		}
	}
	if m.maxPageSize > 0 && m.maxPageSize < maxKeys {
		maxKeys = m.maxPageSize
	}

	var keys []string
	for k := range m.objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var (
		contents       []string
		commonPrefixes []string
		seenPrefix     = map[string]bool{}
	)
	for _, k := range keys {
		if delimiter != "" {
			rest := strings.TrimPrefix(k, prefix)
			if idx := strings.Index(rest, delimiter); idx >= 0 {
				cp := prefix + rest[:idx+len(delimiter)]
				if !seenPrefix[cp] {
					seenPrefix[cp] = true
					commonPrefixes = append(commonPrefixes, cp)
				}
				continue
			}
		}
		contents = append(contents, k)
	}

	start := 0
	if token != "" {
		if n, err := strconv.Atoi(token); err == nil && n >= 0 {
			start = n
		}
	}
	isTruncated := false
	nextToken := ""
	end := len(contents)
	if start+maxKeys < end {
		end = start + maxKeys
		isTruncated = true
		nextToken = strconv.Itoa(end)
	}
	page := contents[start:end]

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	fmt.Fprintf(&buf, `<IsTruncated>%v</IsTruncated>`, isTruncated)
	if nextToken != "" {
		fmt.Fprintf(&buf, `<NextContinuationToken>%s</NextContinuationToken>`, nextToken)
	}
	for _, k := range page {
		obj := m.objects[k]
		buf.WriteString(`<Contents><Key>`)
		_ = xml.EscapeText(&buf, []byte(k))
		buf.WriteString(`</Key><LastModified>` + obj.modTime.Format(time.RFC3339) + `</LastModified><ETag>`)
		_ = xml.EscapeText(&buf, []byte(obj.etag))
		fmt.Fprintf(&buf, `</ETag><Size>%d</Size></Contents>`, len(obj.data))
	}
	for _, cp := range commonPrefixes {
		buf.WriteString(`<CommonPrefixes><Prefix>`)
		_ = xml.EscapeText(&buf, []byte(cp))
		buf.WriteString(`</Prefix></CommonPrefixes>`)
	}
	buf.WriteString(`</ListBucketResult>`)
	rw.Header().Set("Content-Type", "application/xml")
	rw.WriteHeader(http.StatusOK)
	_, _ = rw.Write(buf.Bytes())
}

func TestS3ProviderDetectionAndNormalization(t *testing.T) {
	detectCases := []struct {
		endpoint string
		wantID   sync.S3ProviderID
		wantReg  string
	}{
		{"https://abc123.r2.cloudflarestorage.com", sync.S3ProviderR2, "auto"},
		{"", sync.S3ProviderAWS, "us-east-1"},
		{"https://s3.ap-northeast-1.amazonaws.com", sync.S3ProviderAWS, "ap-northeast-1"},
		{"https://s3.us-west-004.backblazeb2.com", sync.S3ProviderB2, "us-west-004"},
		{"https://cos.ap-guangzhou.myqcloud.com", sync.S3ProviderCOS, "ap-guangzhou"},
		{"http://nas.local:9000", sync.S3ProviderMinIO, "us-east-1"},
		{"https://s3.wasabisys.com", sync.S3ProviderCustom, "us-east-1"},
	}
	for _, tc := range detectCases {
		if got := sync.DetectS3Provider(tc.endpoint).ID; got != tc.wantID {
			t.Errorf("DetectS3Provider(%q) = %q, want %q", tc.endpoint, got, tc.wantID)
		}
		if got := sync.DefaultS3Region(tc.endpoint); got != tc.wantReg {
			t.Errorf("DefaultS3Region(%q) = %q, want %q", tc.endpoint, got, tc.wantReg)
		}
	}

	// s3:// URI parsing in Bucket field.
	cfg, err := sync.NormalizeS3Config(sync.S3Config{
		Endpoint:        "https://abc.r2.cloudflarestorage.com/",
		Bucket:          "s3://my-bucket/academic/gotero/",
		AccessKeyID:     "AKIA123",
		SecretAccessKey: "secret",
	})
	if err != nil {
		t.Fatalf("NormalizeS3Config failed: %v", err)
	}
	if cfg.Bucket != "my-bucket" || cfg.Prefix != "academic/gotero" || cfg.Region != "auto" {
		t.Fatalf("unexpected normalized cfg: %+v", cfg)
	}
	if got := cfg.CanonicalKey(); got != "s3://abc.r2.cloudflarestorage.com/my-bucket/academic/gotero/" {
		t.Fatalf("CanonicalKey = %q", got)
	}

	// Validation errors.
	if _, err := sync.NormalizeS3Config(sync.S3Config{}); !errors.Is(err, sync.ErrS3EmptyBucket) {
		t.Fatalf("empty bucket err = %v", err)
	}
	if _, err := sync.NormalizeS3Config(sync.S3Config{Endpoint: "https://<account-id>.r2.cloudflarestorage.com", Bucket: "b", AccessKeyID: "a", SecretAccessKey: "s"}); !errors.Is(err, sync.ErrS3PlaceholderValue) {
		t.Fatalf("placeholder err = %v", err)
	}
	if _, err := sync.NormalizeS3Config(sync.S3Config{Bucket: "b", AccessKeyID: "a"}); !errors.Is(err, sync.ErrS3MissingSecretKey) {
		t.Fatalf("missing secret err = %v", err)
	}
}

func TestS3ClientSigV4PaginationAndErrors(t *testing.T) {
	srv := newMockS3Server(t, "gotero-bucket", "auto", "AK_TEST", "SK_SECRET")
	srv.maxPageSize = 2 // force ListObjectsV2 pagination

	c := sync.NewS3Client(sync.S3Config{
		Endpoint:        srv.srv.URL,
		Bucket:          "gotero-bucket",
		Prefix:          "my-lib",
		Region:          "auto",
		AccessKeyID:     "AK_TEST",
		SecretAccessKey: "SK_SECRET",
		PathStyle:       true,
	})
	c.HTTP = srv.srv.Client()
	ctx := context.Background()

	if err := c.EnsureRoot(ctx); err != nil {
		t.Fatalf("EnsureRoot failed: %v", err)
	}

	// Put 5 files to exercise paginated ListObjectsV2.
	for i := 1; i <= 5; i++ {
		name := fmt.Sprintf("gotero-sync/dev-%d/manifest.json", i)
		if err := c.PutBytes(ctx, name, []byte(fmt.Sprintf(`{"n":%d}`, i)), "application/json"); err != nil {
			t.Fatalf("PutBytes %s: %v", name, err)
		}
	}

	res, err := c.List(ctx, "gotero-sync/", true)
	if err != nil {
		t.Fatalf("recursive List failed: %v", err)
	}
	if len(res) != 5 {
		t.Fatalf("recursive List len = %d, want 5 (%+v)", len(res), res)
	}

	// Non-recursive List uses delimiter=/ and returns CommonPrefixes.
	dirs, err := c.List(ctx, "gotero-sync/", false)
	if err != nil {
		t.Fatalf("non-recursive List failed: %v", err)
	}
	if len(dirs) != 5 || !dirs[0].IsDir {
		t.Fatalf("non-recursive List = %+v, want 5 dir entries", dirs)
	}

	// 404 NoSuchKey satisfies IsStatus(err, 404).
	if _, err := c.GetBytes(ctx, "does-not-exist"); !sync.IsStatus(err, 404) {
		t.Fatalf("missing key err = %v, want IsStatus 404", err)
	}

	// Wrong bucket returns *S3Error with Code == NoSuchBucket.
	badBucket := sync.NewS3Client(sync.S3Config{
		Endpoint:        srv.srv.URL,
		Bucket:          "other-bucket",
		Region:          "auto",
		AccessKeyID:     "AK_TEST",
		SecretAccessKey: "SK_SECRET",
		PathStyle:       true,
	})
	badBucket.HTTP = srv.srv.Client()
	err = badBucket.EnsureRoot(ctx)
	var s3Err *sync.S3Error
	if !errors.As(err, &s3Err) || s3Err.Code != "NoSuchBucket" {
		t.Fatalf("wrong bucket err = %v, want *S3Error NoSuchBucket", err)
	}

	// Wrong secret returns SignatureDoesNotMatch.
	badSecret := sync.NewS3Client(sync.S3Config{
		Endpoint:        srv.srv.URL,
		Bucket:          "gotero-bucket",
		Region:          "auto",
		AccessKeyID:     "AK_TEST",
		SecretAccessKey: "WRONG",
		PathStyle:       true,
	})
	badSecret.HTTP = srv.srv.Client()
	err = badSecret.EnsureRoot(ctx)
	if !errors.As(err, &s3Err) || s3Err.Code != "SignatureDoesNotMatch" {
		t.Fatalf("wrong secret err = %v, want *S3Error SignatureDoesNotMatch", err)
	}
}

func TestS3TwoDeviceFullSyncConvergenceAndIdleOneRequest(t *testing.T) {
	srv := newMockS3Server(t, "scholar-sync", "auto", "AK_R2", "SK_R2")
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	newDev := func(name string) (*store.Store, string, *sync.WebDAVFullSyncer) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "gotero.db")
		st, err := store.Open(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
			t.Fatal(err)
		}
		client := sync.NewS3Client(sync.S3Config{
			Endpoint:        srv.srv.URL,
			Bucket:          "scholar-sync",
			Prefix:          "gotero",
			Region:          "auto",
			AccessKeyID:     "AK_R2",
			SecretAccessKey: "SK_R2",
			PathStyle:       true,
		})
		client.HTTP = srv.srv.Client()
		syncer := &sync.WebDAVFullSyncer{
			Store:  st,
			Remote: client,
			Files:  st,
			DBPath: dbPath,
		}
		return st, dir, syncer
	}

	stA, dirA, syncA := newDev("A")
	stB, _, syncB := newDev("B")

	// Device A creates an item and an imported PDF attachment.
	if err := stA.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key: "S3BOOK01",
		Data: map[string]any{
			"key":          "S3BOOK01",
			"itemType":     "book",
			"title":        "S3 Object Sync Architecture",
			"dateAdded":    "2026-01-01 00:00:00",
			"dateModified": "2026-01-01 00:00:00",
		},
	}); err != nil {
		t.Fatal(err)
	}
	attDir := filepath.Join(dirA, "storage", "S3ATT001")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	attPath := filepath.Join(attDir, "paper.pdf")
	attData := []byte("%PDF-1.4\nS3 attachment test payload\n%%EOF\n")
	if err := os.WriteFile(attPath, attData, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(attPath)
	attSum := md5.Sum(attData)
	if err := stA.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key: "S3ATT001",
		Data: map[string]any{
			"key":          "S3ATT001",
			"itemType":     "attachment",
			"parentItem":   "S3BOOK01",
			"linkMode":     "imported_file",
			"title":        "paper.pdf",
			"contentType":  "application/pdf",
			"filename":     "paper.pdf",
			"md5":          hex.EncodeToString(attSum[:]),
			"mtime":        fi.ModTime().UnixMilli(),
			"dateAdded":    "2026-01-01 00:00:00",
			"dateModified": "2026-01-01 00:00:00",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// A pushes to S3.
	if _, err := syncA.Sync(ctx, lib); err != nil {
		t.Fatalf("syncA push: %v", err)
	}

	// B pulls from S3 and gets both metadata and attachment zip.
	if _, err := syncB.Sync(ctx, lib); err != nil {
		t.Fatalf("syncB pull: %v", err)
	}
	obj, ok, err := stB.GetObject(ctx, lib, sync.TypeItem, "S3BOOK01")
	if err != nil || !ok || obj.Data["title"] != "S3 Object Sync Architecture" {
		t.Fatalf("B did not receive S3BOOK01: ok=%v obj=%+v err=%v", ok, obj, err)
	}
	stat, err := stB.Stat(ctx, "S3ATT001")
	if err != nil || !stat.Exists {
		t.Fatalf("B did not download S3ATT001 attachment: stat=%+v err=%v", stat, err)
	}

	// Idle sync on B sends EXACTLY 1 S3 HTTP request (ListObjectsV2).
	srv.mu.Lock()
	before := srv.reqCount
	srv.mu.Unlock()

	rep, err := syncB.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("idle syncB: %v", err)
	}
	srv.mu.Lock()
	sent := srv.reqCount - before
	srv.mu.Unlock()
	if sent != 1 {
		t.Fatalf("idle S3 sync sent %d HTTP requests, want exactly 1 ListObjectsV2", sent)
	}
	if rep.PushedOps != 0 || rep.PulledOps != 0 {
		t.Fatalf("idle S3 sync had ops: %+v", rep)
	}
}
