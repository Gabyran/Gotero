package modelmgr

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func testPack(det, rec []byte, detURLs, recURLs []string) Pack {
	return Pack{
		ID:      "test-pack",
		Version: "1.0.0",
		Kind:    KindModel,
		Script:  "cjk",
		License: "Apache-2.0",
		Files: []FileSpec{
			{Path: "det.onnx", Bytes: int64(len(det)), SHA256: sha256Hex(det), URLs: detURLs},
			{Path: "rec.onnx", Bytes: int64(len(rec)), SHA256: sha256Hex(rec), URLs: recURLs},
		},
	}
}

func TestDownloadAtomicVerifyAndFastStatCache(t *testing.T) {
	det := bytes.Repeat([]byte("DETMODEL"), 1024)
	rec := bytes.Repeat([]byte("RECMODEL"), 2048)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/det.onnx":
			w.Header().Set("ETag", `"det-v1"`)
			_, _ = w.Write(det)
		case "/rec.onnx":
			w.Header().Set("ETag", `"rec-v1"`)
			_, _ = w.Write(rec)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	pack := testPack(det, rec, []string{srv.URL + "/det.onnx"}, []string{srv.URL + "/rec.onnx"})
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})

	st0, err := mgr.Inspect(pack.ID)
	if err != nil || st0.Status != StatusNotInstalled {
		t.Fatalf("initial status = %+v, err = %v", st0, err)
	}

	var progressCalls int
	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{
		Progress: func(Progress) { progressCalls++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusInstalled {
		t.Fatalf("status = %s, want installed", st.Status)
	}
	if progressCalls == 0 {
		t.Fatal("expected progress callbacks")
	}

	// Verify Hex-style .verified.json sidecar exists for weights.
	for _, f := range pack.Files {
		fp := st.Files[f.Path]
		if _, err := os.Stat(fp + verifiedSuffix); err != nil {
			t.Fatalf("missing sidecar for %s: %v", f.Path, err)
		}
	}

	// Tamper with det.onnx -> Inspect must detect corruption!
	if err := os.WriteFile(st.Files["det.onnx"], []byte("corrupted"), 0o644); err != nil {
		t.Fatal(err)
	}
	stBad, err := mgr.Inspect(pack.ID)
	if err != nil || stBad.Status != StatusCorrupted {
		t.Fatalf("after tamper status = %+v, err = %v", stBad, err)
	}
}

func TestDownloadResumeWithRangeAndIfRange(t *testing.T) {
	det := bytes.Repeat([]byte("A"), 4096)
	rec := bytes.Repeat([]byte("B"), 8192)

	var sawRange, sawIfRange atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []byte
		var etag string
		switch r.URL.Path {
		case "/det.onnx":
			payload, etag = det, `"etag-det-1"`
		case "/rec.onnx":
			payload, etag = rec, `"etag-rec-1"`
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", etag)
		rng := r.Header.Get("Range")
		if strings.HasPrefix(rng, "bytes=") {
			sawRange.Store(true)
			if r.Header.Get("If-Range") == etag {
				sawIfRange.Store(true)
			}
			var off int
			_, _ = fmt.Sscanf(rng, "bytes=%d-", &off)
			if off > 0 && off < len(payload) && r.Header.Get("If-Range") == etag {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, len(payload)-1, len(payload)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[off:])
				return
			}
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	pack := testPack(det, rec, []string{srv.URL + "/det.onnx"}, []string{srv.URL + "/rec.onnx"})
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})

	// Seed a half-downloaded .partial + matching validator in .staging.
	sdir := mgr.stagingDir(pack)
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	partial := filepath.Join(sdir, "det.onnx"+partialSuffix)
	if err := os.WriteFile(partial, det[:1500], 0o644); err != nil {
		t.Fatal(err)
	}
	writePartialValidator(partial+metaSuffix, `"etag-det-1"`)

	stInc, err := mgr.Inspect(pack.ID)
	if err != nil || stInc.Status != StatusIncomplete || stInc.PartialSize != 1500 {
		t.Fatalf("incomplete status = %+v, err = %v", stInc, err)
	}

	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusInstalled {
		t.Fatalf("status = %s", st.Status)
	}
	if !sawRange.Load() || !sawIfRange.Load() {
		t.Fatalf("expected Range (%v) and If-Range (%v) headers", sawRange.Load(), sawIfRange.Load())
	}
}

func TestDownloadIfRangeMismatchRestartsCleanly(t *testing.T) {
	det := bytes.Repeat([]byte("NEWDATA!"), 512)
	rec := bytes.Repeat([]byte("RECDATA!"), 512)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload []byte
		var etag string
		if r.URL.Path == "/det.onnx" {
			payload, etag = det, `"v2"`
		} else {
			payload, etag = rec, `"v2"`
		}
		w.Header().Set("ETag", etag)
		// If-Range does not match "v2" -> RFC 9110 returns 200 OK full body.
		if r.Header.Get("If-Range") != "" && r.Header.Get("If-Range") != etag {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	pack := testPack(det, rec, []string{srv.URL + "/det.onnx"}, []string{srv.URL + "/rec.onnx"})
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})

	sdir := mgr.stagingDir(pack)
	_ = os.MkdirAll(sdir, 0o755)
	partial := filepath.Join(sdir, "det.onnx"+partialSuffix)
	// Write stale old bytes with old ETag "v1".
	_ = os.WriteFile(partial, bytes.Repeat([]byte("OLDDATA!"), 100), 0o644)
	writePartialValidator(partial+metaSuffix, `"v1"`)

	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusInstalled {
		t.Fatalf("status = %s", st.Status)
	}
}

func TestDownloadMirrorFailoverAndBadHashRejected(t *testing.T) {
	det := []byte("good-det-model-bytes")
	rec := []byte("good-rec-model-bytes")

	badMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer badMirror.Close()

	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "det.onnx") {
			_, _ = w.Write(det)
		} else {
			_, _ = w.Write(rec)
		}
	}))
	defer goodMirror.Close()

	pack := testPack(det, rec,
		[]string{badMirror.URL + "/det.onnx", goodMirror.URL + "/det.onnx"},
		[]string{badMirror.URL + "/rec.onnx", goodMirror.URL + "/rec.onnx"},
	)
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})
	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{})
	if err != nil || st.Status != StatusInstalled {
		t.Fatalf("failover failed: st=%+v err=%v", st, err)
	}

	// Now test bad hash rejection: half-pack must never become visible.
	tampered := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "det.onnx") {
			_, _ = w.Write(det)
		} else {
			_, _ = w.Write([]byte("evil-rec-model-bytes"))
		}
	}))
	defer tampered.Close()

	pack2 := testPack(det, rec, []string{tampered.URL + "/det.onnx"}, []string{tampered.URL + "/rec.onnx"})
	mgr2 := NewWithPacks(t.TempDir(), []Pack{pack2})
	if _, err := mgr2.Download(context.Background(), pack2.ID, DownloadOptions{}); err == nil {
		t.Fatal("expected sha256 mismatch error")
	}
	st2, err := mgr2.Inspect(pack2.ID)
	if err != nil || st2.Status == StatusInstalled {
		t.Fatalf("corrupted download must never be installed: %+v", st2)
	}
}

func TestScanDirectoryByHashExternalRefAndSafeRemove(t *testing.T) {
	det := []byte("real-det-content-for-scan")
	rec := []byte("real-rec-content-for-scan")
	pack := testPack(det, rec, nil, nil)

	extDir := t.TempDir()
	// Deliberately use completely different filenames — scan must match strictly by SHA-256!
	extDet := filepath.Join(extDir, "arbitrary_name_a.bin")
	extRec := filepath.Join(extDir, "sub", "arbitrary_name_b.bin")
	if err := os.MkdirAll(filepath.Dir(extRec), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extDet, det, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extRec, rec, 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewWithPacks(t.TempDir(), []Pack{pack})
	matches, err := mgr.ScanDirectory(context.Background(), extDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 || matches[0].Pack.ID != pack.ID {
		t.Fatalf("matches = %+v", matches)
	}

	if err := mgr.RegisterExternal(matches[0]); err != nil {
		t.Fatal(err)
	}
	st, err := mgr.Inspect(pack.ID)
	if err != nil || st.Status != StatusInstalled || !st.External {
		t.Fatalf("external inspect = %+v, err = %v", st, err)
	}

	// Remove must unlink external ref WITHOUT deleting user's files on disk!
	if err := mgr.Remove(pack.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(extDet); err != nil {
		t.Fatalf("Remove deleted external user file %s: %v", extDet, err)
	}
	if _, err := os.Stat(extRec); err != nil {
		t.Fatalf("Remove deleted external user file %s: %v", extRec, err)
	}
	stAfter, _ := mgr.Inspect(pack.ID)
	if stAfter.Status != StatusNotInstalled {
		t.Fatalf("after remove status = %s, want not_installed", stAfter.Status)
	}
}

func TestVerifyExecutableIgnoresMtimeCache(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "libonnxruntime.so")
	orig := []byte("original-runtime-binary-bytes")
	if err := os.WriteFile(p, orig, 0o755); err != nil {
		t.Fatal(err)
	}
	wantHash := sha256Hex(orig)
	ok, err := VerifyExecutable(p, wantHash)
	if err != nil || !ok {
		t.Fatalf("VerifyExecutable valid = %v, %v", ok, err)
	}

	// Preserve original mtime while tampering with bytes of the same length!
	fi, _ := os.Stat(p)
	tampered := []byte("tampered-runtime-binary-bytes")
	if err := os.WriteFile(p, tampered, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(p, fi.ModTime(), fi.ModTime())

	ok, err = VerifyExecutable(p, wantHash)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("VerifyExecutable must detect tampered executable even with identical mtime and size")
	}
}

func TestRouteModelPack(t *testing.T) {
	cases := []struct {
		langs []string
		want  string
	}{
		{nil, PackPPOCRv5CJK},
		{[]string{"auto"}, PackPPOCRv5CJK},
		{[]string{"zh-Hans"}, PackPPOCRv5CJK},
		{[]string{"zh-Hans", "en-US"}, PackPPOCRv5CJK},
		{[]string{"ja-JP"}, PackPPOCRv5CJK},
		{[]string{"en-US"}, PackPPOCRv5Latin},
		{[]string{"es-ES"}, PackPPOCRv5Latin},
		{[]string{"en-US", "es-ES", "fr-FR", "de-DE"}, PackPPOCRv5Latin},
	}
	for _, tc := range cases {
		if got := RouteModelPack(tc.langs); got != tc.want {
			t.Fatalf("RouteModelPack(%v) = %q, want %q", tc.langs, got, tc.want)
		}
	}
}
