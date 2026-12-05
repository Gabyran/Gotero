package sync

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDetectWebDAVProvider(t *testing.T) {
	cases := []struct {
		url  string
		want WebDAVProviderID
	}{
		{"https://dav.jianguoyun.com/dav/Gotero/", WebDAVProviderJianguoyun},
		{"https://momo.teracloud.jp/dav/", WebDAVProviderInfiniCloud},
		{"https://kura.teracloud.jp/dav/Gotero/", WebDAVProviderInfiniCloud},
		{"https://my.infini-cloud.net/dav/", WebDAVProviderInfiniCloud},
		{"https://cloud.example.edu/remote.php/dav/files/alice/Gotero/", WebDAVProviderNextcloud},
		{"https://nextcloud.lab.org/dav/", WebDAVProviderNextcloud},
		{"https://files.example.org/owncloud/remote.php/dav/files/bob/", WebDAVProviderOwnCloud},
		{"https://app.koofr.net/dav/Koofr/Gotero/", WebDAVProviderKoofr},
		{"https://app.koofr.eu/dav/Koofr/", WebDAVProviderKoofr},
		{"https://mynas.synology.me:5006/Gotero/", WebDAVProviderSynology},
		{"https://192.168.1.10:5006/Gotero/", WebDAVProviderSynology},
		{"http://192.168.1.10:5005/Gotero/", WebDAVProviderSynology},
		{"https://alist.example.com/dav/Gotero/", WebDAVProviderAList},
		{"https://openlist.example.com/dav/", WebDAVProviderAList},
		{"http://192.168.1.20:5244/dav/Gotero/", WebDAVProviderAList},
		{"https://webdav.yandex.com/Gotero/", WebDAVProviderYandex},
		{"https://webdav.yandex.ru/Gotero/", WebDAVProviderYandex},
		{"https://webdav.pcloud.com/Gotero/", WebDAVProviderPCloud},
		{"https://ewebdav.pcloud.com/Gotero/", WebDAVProviderPCloud},
		{"https://dav.box.com/dav/Gotero/", WebDAVProviderBox},
		{"https://dav.custom-selfhost.org/gotero/", WebDAVProviderCustom},
		{"http://127.0.0.1:18080/dav/", WebDAVProviderCustom},
	}

	for _, tc := range cases {
		got := DetectWebDAVProvider(tc.url)
		if got.ID != tc.want {
			t.Errorf("DetectWebDAVProvider(%q) = %q, want %q", tc.url, got.ID, tc.want)
		}
	}
}

func TestNormalizeWebDAVURL(t *testing.T) {
	okCases := []struct {
		raw  string
		want string
	}{
		{"https://momo.teracloud.jp", "https://momo.teracloud.jp/dav/"},
		{"https://momo.teracloud.jp/", "https://momo.teracloud.jp/dav/"},
		{"https://momo.teracloud.jp/dav", "https://momo.teracloud.jp/dav/"},
		{"https://momo.teracloud.jp/dav/Gotero", "https://momo.teracloud.jp/dav/Gotero/"},
		{"https://dav.jianguoyun.com", "https://dav.jianguoyun.com/dav/"},
		{"https://dav.jianguoyun.com/dav/Gotero", "https://dav.jianguoyun.com/dav/Gotero/"},
		{"https://app.koofr.net", "https://app.koofr.net/dav/Koofr/"},
		{"https://app.koofr.net/dav", "https://app.koofr.net/dav/Koofr/"},
		{"https://app.koofr.net/dav/Koofr/Gotero", "https://app.koofr.net/dav/Koofr/Gotero/"},
		{"https://dav.box.com", "https://dav.box.com/dav/"},
		{"https://webdav.yandex.com/Gotero", "https://webdav.yandex.com/Gotero/"},
		{"https://ewebdav.pcloud.com/Gotero", "https://ewebdav.pcloud.com/Gotero/"},
	}
	for _, tc := range okCases {
		got, err := NormalizeWebDAVURL(tc.raw)
		if err != nil {
			t.Errorf("NormalizeWebDAVURL(%q) unexpected err: %v", tc.raw, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeWebDAVURL(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	errCases := []struct {
		raw  string
		want error
	}{
		{"", ErrWebDAVEmptyURL},
		{"   ", ErrWebDAVEmptyURL},
		{"ftp://dav.example.com/dav/", ErrWebDAVInvalidURL},
		{"not-a-url", ErrWebDAVInvalidURL},
		{"https://<节点>.teracloud.jp/dav/Gotero/", ErrWebDAVPlaceholderURL},
		{"https://cloud.example.com/remote.php/dav/files/<用户名>/Gotero/", ErrWebDAVPlaceholderURL},
		{"https://infini-cloud.net/", ErrWebDAVInfiniCloudPortalURL},
		{"https://my.infini-cloud.net/modules/mypage/", ErrWebDAVInfiniCloudPortalURL},
	}
	for _, tc := range errCases {
		_, err := NormalizeWebDAVURL(tc.raw)
		if !errors.Is(err, tc.want) {
			t.Errorf("NormalizeWebDAVURL(%q) err = %v, want %v", tc.raw, err, tc.want)
		}
	}
}

func TestNormalizeDAVHrefEdgeCases(t *testing.T) {
	cases := []struct {
		href     string
		basePath string
		want     string
	}{
		{"/dav/Gotero", "/dav/Gotero/", ""},
		{"/dav/Gotero/", "/dav/Gotero/", ""},
		{"https://momo.teracloud.jp/dav", "/dav/", ""},
		{"https://momo.teracloud.jp/dav/gotero-sync/dev1/manifest.json", "/dav/", "gotero-sync/dev1/manifest.json"},
		{"/dav/%E6%96%87%E7%8C%AE%E5%BA%93/gotero-sync/dev1/", "/dav/文献库/", "gotero-sync/dev1"},
		{"/remote.php/dav/files/alice%40example.com/Gotero/gotero-sync", "/remote.php/dav/files/alice@example.com/Gotero/", "gotero-sync"},
		{"/dav/Gotero2/file.txt", "/dav/Gotero/", "dav/Gotero2/file.txt"},
		{"/", "/", ""},
		{"/gotero-sync/dev1", "/", "gotero-sync/dev1"},
		{"  \n /dav/Gotero/gotero-sync/ \n ", "/dav/Gotero/", "gotero-sync"},
	}
	for _, tc := range cases {
		if got := normalizeDAVHref(tc.href, tc.basePath); got != tc.want {
			t.Errorf("normalizeDAVHref(%q, %q) = %q, want %q", tc.href, tc.basePath, got, tc.want)
		}
	}
}

func TestWebDAVClientQuirksInfiniCloudMountRootAndFiniteDepth(t *testing.T) {
	// Simulates InfiniCLOUD / Koofr / Nextcloud mount-root behavior:
	// - MKCOL on /dav/ returns 403 Forbidden (mount root cannot be created)
	// - PROPFIND Depth: infinity returns 400 Bad Request
	// - Collection hrefs omit trailing slashes and include UTF-8 BOM
	// - PUT/GET/PROPFIND Depth: 0 and 1 work normally
	var (
		mu             gosync.Mutex
		dirs           = map[string]bool{"/dav/": true}
		files          = map[string][]byte{}
		infinityCalls  atomic.Int32
		seenUserAgent  atomic.Value
	)

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		seenUserAgent.Store(r.Header.Get("User-Agent"))
		u, p, ok := r.BasicAuth()
		if !ok || u != "infini_user" || p != "apps-pass" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			p := r.URL.Path
			if !strings.HasSuffix(p, "/") {
				p += "/"
			}
			if p == "/dav/" {
				rw.WriteHeader(http.StatusForbidden)
				return
			}
			// Require parent dir to exist (RFC 4918 409 Conflict).
			trimmed := strings.TrimSuffix(p, "/")
			idx := strings.LastIndex(trimmed, "/")
			parent := trimmed[:idx+1]
			if parent != "/" && !dirs[parent] {
				rw.WriteHeader(http.StatusConflict)
				return
			}
			if dirs[p] {
				rw.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			dirs[p] = true
			rw.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = body
			rw.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := files[r.URL.Path]
			if !ok {
				rw.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = rw.Write(data)
		case "PROPFIND":
			depth := r.Header.Get("Depth")
			if depth == "infinity" {
				infinityCalls.Add(1)
				rw.WriteHeader(http.StatusBadRequest)
				return
			}
			target := r.URL.Path
			if !strings.HasSuffix(target, "/") {
				target += "/"
			}
			if !dirs[target] {
				rw.WriteHeader(http.StatusNotFound)
				return
			}
			var sb strings.Builder
			sb.WriteString("\xef\xbb\xbf") // UTF-8 BOM
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
			// Omit trailing slash on collection href like InfiniCLOUD / Koofr / Yandex.
			sb.WriteString(`<d:response><d:href>`)
			_ = xml.EscapeText(&sb, []byte(strings.TrimSuffix(target, "/")))
			sb.WriteString(`</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
			if depth != "0" {
				for d := range dirs {
					if d == target || !strings.HasPrefix(d, target) {
						continue
					}
					rel := strings.TrimSuffix(strings.TrimPrefix(d, target), "/")
					if strings.Contains(rel, "/") {
						continue
					}
					sb.WriteString(`<d:response><d:href>`)
					_ = xml.EscapeText(&sb, []byte(strings.TrimSuffix(d, "/")))
					sb.WriteString(`</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`)
				}
				for f, data := range files {
					if !strings.HasPrefix(f, target) {
						continue
					}
					rel := strings.TrimPrefix(f, target)
					if strings.Contains(rel, "/") {
						continue
					}
					sb.WriteString(`<d:response><d:href>`)
					_ = xml.EscapeText(&sb, []byte(f))
					fmt.Fprintf(&sb, `</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>%d</d:getcontentlength></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`, len(data))
				}
			}
			sb.WriteString(`</d:multistatus>`)
			rw.WriteHeader(http.StatusMultiStatus)
			_, _ = rw.Write([]byte(sb.String()))
		default:
			rw.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	// 1. Mount root /dav/ succeeds even though MKCOL /dav/ returns 403.
	rootClient := NewWebDAVClient(srv.URL+"/dav/", "infini_user", "apps-pass")
	rootClient.HTTP = srv.Client()
	ctx := context.Background()
	if err := rootClient.EnsureRoot(ctx); err != nil {
		t.Fatalf("EnsureRoot on /dav/ (MKCOL 403, PROPFIND 207) failed: %v", err)
	}
	if ua, _ := seenUserAgent.Load().(string); !strings.Contains(ua, "Gotero") {
		t.Fatalf("User-Agent = %q, want Gotero UA", ua)
	}

	// 2. Nested non-existent RootURL /dav/Academic/Gotero/ resolves 409 Conflict by creating parents.
	nestedClient := NewWebDAVClient(srv.URL+"/dav/Academic/Gotero/", "infini_user", "apps-pass")
	nestedClient.HTTP = srv.Client()
	if err := nestedClient.EnsureRoot(ctx); err != nil {
		t.Fatalf("EnsureRoot on nested /dav/Academic/Gotero/ failed: %v", err)
	}
	if err := nestedClient.EnsureDir(ctx, "gotero-sync/dev-a/logs"); err != nil {
		t.Fatalf("EnsureDir failed: %v", err)
	}
	if err := nestedClient.PutBytes(ctx, "gotero-sync/dev-a/manifest.json", []byte(`{"version":1,"deviceId":"dev-a"}`), "application/json"); err != nil {
		t.Fatalf("PutBytes failed: %v", err)
	}

	// 3. discoverRemoteDevices falls back from Depth: infinity (400) to Depth: 1 and caches no-infinity.
	syncer := &WebDAVFullSyncer{WebDAV: nestedClient}
	devs, err := syncer.discoverRemoteDevices(ctx, "dev-b", false)
	if err != nil {
		t.Fatalf("discoverRemoteDevices failed: %v", err)
	}
	if len(devs) != 1 || devs[0].deviceID != "dev-a" {
		t.Fatalf("devices = %+v, want [dev-a]", devs)
	}
	if infinityCalls.Load() != 1 {
		t.Fatalf("infinityCalls after first probe = %d, want 1", infinityCalls.Load())
	}
	// Second probe should skip Depth: infinity thanks to cached capability.
	devs2, err := syncer.discoverRemoteDevices(ctx, "dev-b", false)
	if err != nil || len(devs2) != 1 {
		t.Fatalf("second discoverRemoteDevices = %+v, err=%v", devs2, err)
	}
	if infinityCalls.Load() != 1 {
		t.Fatalf("expected cached no-infinity to skip Depth: infinity on second probe, got %d calls", infinityCalls.Load())
	}
}

func TestWebDAVClientRetries502And504AndRedirectAuthPolicy(t *testing.T) {
	var attempts atomic.Int32
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			rw.WriteHeader(http.StatusBadRequest)
			_, _ = rw.Write([]byte("unexpected auth forwarded to CDN"))
			return
		}
		_, _ = rw.Write([]byte("cdn-payload"))
	}))
	defer cdnSrv.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dav/cdn.zip" {
			http.Redirect(rw, r, cdnSrv.URL+"/signed-object", http.StatusFound)
			return
		}
		if r.URL.Path == "/dav/old" {
			http.Redirect(rw, r, "/dav/new", http.StatusMovedPermanently)
			return
		}
		if r.URL.Path == "/dav/new" {
			u, p, ok := r.BasicAuth()
			if !ok || u != "u" || p != "p" {
				rw.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = rw.Write([]byte("redirected-ok"))
			return
		}
		n := attempts.Add(1)
		switch n {
		case 1:
			rw.WriteHeader(http.StatusBadGateway)
		case 2:
			rw.WriteHeader(http.StatusGatewayTimeout)
		default:
			_, _ = rw.Write([]byte("recovered"))
		}
	}))
	defer srv.Close()

	client := &WebDAVClient{
		RootURL:    srv.URL + "/dav/",
		Username:   "u",
		Password:   "p",
		MaxRetries: 4,
		RetryBase:  time.Millisecond,
		RetryMax:   5 * time.Millisecond,
	}

	got, err := client.GetBytes(context.Background(), "flaky.txt")
	if err != nil || string(got) != "recovered" {
		t.Fatalf("502/504 retry got %q err=%v", got, err)
	}

	// Same-host redirect preserves Basic Auth.
	got, err = client.GetBytes(context.Background(), "old")
	if err != nil || string(got) != "redirected-ok" {
		t.Fatalf("same-host redirect got %q err=%v", got, err)
	}

	// Cross-host CDN redirect strips Basic Auth (required for AList/OpenList OSS/S3 backends).
	got, err = client.GetBytes(context.Background(), "cdn.zip")
	if err != nil || string(got) != "cdn-payload" {
		t.Fatalf("cross-host CDN redirect got %q err=%v", got, err)
	}
}

func TestWebDAVClientDigestAuthMD5SHA256AndStaleNonce(t *testing.T) {
	for _, alg := range []string{"MD5", "SHA-256"} {
		t.Run(alg, func(t *testing.T) {
			const (
				realm  = "GoteroDAV"
				user   = "alice"
				pass   = "apps-secret-99"
				opaque = "op-12345"
			)
			var (
				mu         gosync.Mutex
				nonce      = "nonce-v1"
				challenges int
				rotated    bool
				stored     = map[string][]byte{}
				seenCL     int64 = -1
			)

			hashFn, _ := digestHashFunc(alg)

			srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				mu.Lock()
				curNonce := nonce
				mu.Unlock()

				auth := r.Header.Get("Authorization")
				if !strings.HasPrefix(auth, "Digest ") {
					mu.Lock()
					challenges++
					mu.Unlock()
					rw.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", nonce="%s", qop="auth", algorithm=%s, opaque="%s"`, realm, curNonce, alg, opaque))
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}

				params := parseAuthParams(strings.TrimPrefix(auth, "Digest "))
				if params["nonce"] != curNonce {
					mu.Lock()
					challenges++
					mu.Unlock()
					rw.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", nonce="%s", qop="auth", algorithm=%s, opaque="%s", stale=true`, realm, curNonce, alg, opaque))
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}

				ha1 := hashFn(user + ":" + realm + ":" + pass)
				ha2 := hashFn(r.Method + ":" + r.URL.RequestURI())
				wantResp := hashFn(ha1 + ":" + curNonce + ":" + params["nc"] + ":" + params["cnonce"] + ":auth:" + ha2)
				if params["username"] != user || params["response"] != wantResp || params["opaque"] != opaque {
					rw.WriteHeader(http.StatusUnauthorized)
					return
				}

				mu.Lock()
				defer mu.Unlock()
				switch r.Method {
				case http.MethodPut:
					seenCL = r.ContentLength
					body, _ := io.ReadAll(r.Body)
					stored[r.URL.Path] = body
					// Rotate nonce after first PUT so next GET exercises stale=true renewal.
					if !rotated {
						rotated = true
						nonce = "nonce-v2"
					}
					rw.WriteHeader(http.StatusCreated)
				case http.MethodGet:
					data, ok := stored[r.URL.Path]
					if !ok {
						rw.WriteHeader(http.StatusNotFound)
						return
					}
					_, _ = rw.Write(data)
				default:
					rw.WriteHeader(http.StatusMethodNotAllowed)
				}
			}))
			defer srv.Close()

			client := NewWebDAVClient(srv.URL+"/dav/", user, pass)
			client.HTTP = srv.Client()

			// 1. PUT triggers initial 401 Digest challenge, authenticates, and sends explicit Content-Length.
			if err := client.PutBytes(context.Background(), "hello.txt", []byte("digest-ok"), "text/plain"); err != nil {
				t.Fatalf("PUT with Digest %s failed: %v", alg, err)
			}
			if seenCL != int64(len("digest-ok")) {
				t.Fatalf("PUT ContentLength = %d, want %d", seenCL, len("digest-ok"))
			}

			// 2. GET uses cached nonce-v1 -> server replies 401 stale=true with nonce-v2 -> client renews transparently.
			got, err := client.GetBytes(context.Background(), "hello.txt")
			if err != nil || string(got) != "digest-ok" {
				t.Fatalf("GET after stale nonce got %q err=%v", got, err)
			}

			// 3. Subsequent GET uses cached nonce-v2 preemptively with zero extra 401 challenges.
			before := challenges
			got, err = client.GetBytes(context.Background(), "hello.txt")
			if err != nil || string(got) != "digest-ok" {
				t.Fatalf("preemptive Digest GET got %q err=%v", got, err)
			}
			if challenges != before {
				t.Fatalf("expected 0 extra 401 challenges on preemptive Digest, got %d", challenges-before)
			}

			// 4. Empty PUT still sends explicit Content-Length: 0 (not chunked).
			if err := client.PutBytes(context.Background(), "empty.txt", nil, "text/plain"); err != nil {
				t.Fatalf("empty PUT failed: %v", err)
			}
			if seenCL != 0 {
				t.Fatalf("empty PUT ContentLength = %d, want 0", seenCL)
			}
		})
	}
}

func TestWebDAVStallTransportAllowsSteadyStreamAndAbortsHang(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		flusher, _ := rw.(http.Flusher)
		switch r.URL.Path {
		case "/dav/steady.bin":
			rw.WriteHeader(http.StatusOK)
			// Total duration (~150ms) exceeds stallTimeout (70ms), but each chunk arrives every 25ms.
			for i := 0; i < 6; i++ {
				_, _ = rw.Write([]byte("chunk"))
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(25 * time.Millisecond)
			}
		case "/dav/hung.bin":
			rw.WriteHeader(http.StatusOK)
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}
	}))
	defer srv.Close()

	httpClient := &http.Client{
		Transport: &webdavStallTransport{
			base:         srv.Client().Transport,
			stallTimeout: 70 * time.Millisecond,
		},
	}
	client := &WebDAVClient{
		RootURL:    srv.URL + "/dav/",
		HTTP:       httpClient,
		MaxRetries: -1, // no retry so we observe ErrWebDAVStalled directly
	}

	// Steady streaming response longer than stallTimeout succeeds.
	got, err := client.GetBytes(context.Background(), "steady.bin")
	if err != nil {
		t.Fatalf("steady stream unexpectedly failed: %v", err)
	}
	if string(got) != strings.Repeat("chunk", 6) {
		t.Fatalf("steady stream got %q", got)
	}

	// Hung response body aborts promptly with ErrWebDAVStalled.
	_, err = client.GetBytes(context.Background(), "hung.bin")
	if !errors.Is(err, ErrWebDAVStalled) {
		t.Fatalf("hung stream err = %v, want ErrWebDAVStalled", err)
	}
}

func TestBareETagMatchesWeakAndQuotedVariants(t *testing.T) {
	m := manifestMeta{ETag: `W/"abc123"`}
	for _, etag := range []string{`W/"abc123"`, `w/"abc123"`, `"abc123"`, `abc123`} {
		if !m.matches(DAVResource{Path: "gotero-sync/dev/manifest.json", ETag: etag}) {
			t.Errorf("manifestMeta(%q) should match ETag %q", m.ETag, etag)
		}
	}
	if m.matches(DAVResource{Path: "gotero-sync/dev/manifest.json", ETag: `"different"`}) {
		t.Error("manifestMeta should not match different ETag")
	}
}
