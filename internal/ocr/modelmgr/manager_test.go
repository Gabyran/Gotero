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

func TestBuiltinManifestHasExactBytes(t *testing.T) {
	for _, p := range BuiltinPacks() {
		for _, f := range p.Files {
			if f.Bytes <= 0 {
				t.Fatalf("pack %s file %s has Bytes=%d, must declare exact non-zero size", p.ID, f.Path, f.Bytes)
			}
			if len(f.SHA256) != 64 {
				t.Fatalf("pack %s file %s has invalid sha256 %q", p.ID, f.Path, f.SHA256)
			}
		}
	}
}

func TestResolveRuntimeRequiresPinnedSHA256(t *testing.T) {
	rtFile := filepath.Join(t.TempDir(), "libonnxruntime.so")
	if err := os.WriteFile(rtFile, []byte("runtime-so-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	det := []byte("det-bytes")
	rec := []byte("rec-bytes")
	pack := testPack(det, rec, nil, nil)
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})

	// Saving runtime path WITHOUT SHA-256 must be rejected by ResolveActive!
	if err := mgr.SaveConfig(Config{Engine: "onnx", RuntimePath: rtFile}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ResolveActive(nil); err == nil || !strings.Contains(err.Error(), "pinned sha256") {
		t.Fatalf("expected pinned sha256 error, got %v", err)
	}

	// PinRuntime computes & pins SHA-256; ResolveActive enforces it.
	pinned, err := PinRuntime(rtFile, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.SaveConfig(Config{Engine: "onnx", RuntimePath: rtFile, RuntimeSHA256: pinned}); err != nil {
		t.Fatal(err)
	}
	// Tamper runtime -> ResolveActive must reject!
	if err := os.WriteFile(rtFile, []byte("runtime-evil!"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.ResolveActive(nil); err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("expected sha256 failure after tamper, got %v", err)
	}
}

func TestDownloadCorruptMirrorFailsOverAndUsesPackScopedPaths(t *testing.T) {
	det := []byte("good-det-payload-123")
	rec := []byte("good-rec-payload-456")

	corruptMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Same length as det/rec, wrong bytes -> must trigger failover to next mirror!
		if strings.HasSuffix(r.URL.Path, "det.onnx") {
			_, _ = w.Write([]byte("evil-det-payload-999"))
		} else {
			_, _ = w.Write([]byte("evil-rec-payload-999"))
		}
	}))
	defer corruptMirror.Close()

	var sawPackScopedPath atomic.Bool
	goodMirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/test-pack/1.0.0/") {
			sawPackScopedPath.Store(true)
		}
		if strings.HasSuffix(r.URL.Path, "det.onnx") {
			_, _ = w.Write(det)
		} else {
			_, _ = w.Write(rec)
		}
	}))
	defer goodMirror.Close()

	pack := testPack(det, rec,
		[]string{corruptMirror.URL + "/det.onnx", goodMirror.URL + "/det.onnx"},
		[]string{corruptMirror.URL + "/rec.onnx", goodMirror.URL + "/rec.onnx"},
	)
	mgr := NewWithPacks(t.TempDir(), []Pack{pack})
	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{Mirror: goodMirror.URL})
	if err != nil || st.Status != StatusInstalled {
		t.Fatalf("download with mirror failed: st=%+v err=%v", st, err)
	}
	if !sawPackScopedPath.Load() {
		t.Fatal("mirror URL did not include packID/version scope")
	}

	// Verify corrupt primary mirror fails over to good secondary URL.
	mgr2 := NewWithPacks(t.TempDir(), []Pack{pack})
	st2, err := mgr2.Download(context.Background(), pack.ID, DownloadOptions{})
	if err != nil || st2.Status != StatusInstalled {
		t.Fatalf("corrupt primary did not fail over to good secondary: st=%+v err=%v", st2, err)
	}
}

func TestRedownloadClearsStaleExternalRef(t *testing.T) {
	det := []byte("det-for-stale-ref")
	rec := []byte("rec-for-stale-ref")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "det.onnx") {
			_, _ = w.Write(det)
		} else {
			_, _ = w.Write(rec)
		}
	}))
	defer srv.Close()

	pack := testPack(det, rec, []string{srv.URL + "/det.onnx"}, []string{srv.URL + "/rec.onnx"})
	extDir := t.TempDir()
	extDet := filepath.Join(extDir, "d.onnx")
	extRec := filepath.Join(extDir, "r.onnx")
	_ = os.WriteFile(extDet, det, 0o644)
	_ = os.WriteFile(extRec, rec, 0o644)

	mgr := NewWithPacks(t.TempDir(), []Pack{pack})
	matches, _ := mgr.ScanDirectory(context.Background(), extDir)
	if err := mgr.RegisterExternal(matches[0]); err != nil {
		t.Fatal(err)
	}
	// User moves/deletes external file -> Inspect shows corrupted.
	_ = os.Remove(extRec)
	if st, _ := mgr.Inspect(pack.ID); st.Status != StatusCorrupted {
		t.Fatalf("expected corrupted after deleting external file, got %+v", st)
	}
	// Re-download must succeed AND become installed (not shadowed by stale external ref!).
	st, err := mgr.Download(context.Background(), pack.ID, DownloadOptions{})
	if err != nil || st.Status != StatusInstalled || st.External {
		t.Fatalf("after redownload st=%+v err=%v", st, err)
	}
}

func TestResolveActiveStrictLanguageFamilyRouting(t *testing.T) {
	rtFile := filepath.Join(t.TempDir(), "libonnxruntime.so")
	_ = os.WriteFile(rtFile, []byte("ort-lib"), 0o755)
	rtSHA, _ := PinRuntime(rtFile, "")

	det := []byte("det-shared")
	recLatin := []byte("rec-latin-only")
	recCJK := []byte("rec-cjk-only")

	latinPack := Pack{
		ID:      PackPPOCRv5Latin,
		Version: "1.0.0",
		Kind:    KindModel,
		Script:  "latin",
		Files: []FileSpec{
			{Path: "det.onnx", Bytes: int64(len(det)), SHA256: sha256Hex(det)},
			{Path: "rec.onnx", Bytes: int64(len(recLatin)), SHA256: sha256Hex(recLatin)},
		},
	}
	cjkPack := Pack{
		ID:      PackPPOCRv5CJK,
		Version: "1.0.0",
		Kind:    KindModel,
		Script:  "cjk",
		Files: []FileSpec{
			{Path: "det.onnx", Bytes: int64(len(det)), SHA256: sha256Hex(det)},
			{Path: "rec.onnx", Bytes: int64(len(recCJK)), SHA256: sha256Hex(recCJK)},
		},
	}

	// Only Latin installed:
	// - HasReadyModel() MUST be true so Linux/Windows without system OCR enable the OCR UI.
	// - ResolveActive(nil) ("auto") MUST resolve to the installed Latin pack (and respect cfg.Model).
	// - Explicit zh-Hans MUST still error (never silently run Latin on Chinese!).
	root1 := t.TempDir()
	mgr1 := NewWithPacks(root1, []Pack{cjkPack, latinPack})
	_ = mgr1.SaveConfig(Config{Engine: "onnx", RuntimePath: rtFile, RuntimeSHA256: rtSHA})
	dirL := mgr1.managedDir(latinPack)
	_ = os.MkdirAll(dirL, 0o755)
	_ = os.WriteFile(filepath.Join(dirL, "det.onnx"), det, 0o644)
	_ = os.WriteFile(filepath.Join(dirL, "rec.onnx"), recLatin, 0o644)

	if !mgr1.HasReadyModel() {
		t.Fatal("HasReadyModel must be true when Latin pack + verified runtime are installed")
	}
	if active, err := mgr1.ResolveActive(nil); err != nil || active.PackID != PackPPOCRv5Latin {
		t.Fatalf("ResolveActive(nil) with Latin-only = %+v, err=%v; want %s", active, err, PackPPOCRv5Latin)
	}
	if _, err := mgr1.ResolveActive([]string{"es-ES"}); err != nil {
		t.Fatalf("es-ES with Latin installed failed: %v", err)
	}
	if _, err := mgr1.ResolveActive([]string{"zh-Hans"}); err == nil {
		t.Fatal("zh-Hans must NOT silently fall back to Latin-only pack")
	}

	// When both packs are installed and user explicitly picks Latin as cfg.Model,
	// ResolveActive(nil) honors cfg.Model.
	dirC1 := mgr1.managedDir(cjkPack)
	_ = os.MkdirAll(dirC1, 0o755)
	_ = os.WriteFile(filepath.Join(dirC1, "det.onnx"), det, 0o644)
	_ = os.WriteFile(filepath.Join(dirC1, "rec.onnx"), recCJK, 0o644)
	_ = mgr1.SaveConfig(Config{Engine: "onnx", Model: PackPPOCRv5Latin, RuntimePath: rtFile, RuntimeSHA256: rtSHA})
	if active, err := mgr1.ResolveActive(nil); err != nil || active.PackID != PackPPOCRv5Latin {
		t.Fatalf("ResolveActive(nil) should honor explicit cfg.Model=%s, got %+v err=%v", PackPPOCRv5Latin, active, err)
	}

	// Only CJK installed: requesting es-ES must error (Chinese model drops Spanish accents!).
	root2 := t.TempDir()
	mgr2 := NewWithPacks(root2, []Pack{cjkPack, latinPack})
	_ = mgr2.SaveConfig(Config{Engine: "onnx", RuntimePath: rtFile, RuntimeSHA256: rtSHA})
	dirC := mgr2.managedDir(cjkPack)
	_ = os.MkdirAll(dirC, 0o755)
	_ = os.WriteFile(filepath.Join(dirC, "det.onnx"), det, 0o644)
	_ = os.WriteFile(filepath.Join(dirC, "rec.onnx"), recCJK, 0o644)

	if _, err := mgr2.ResolveActive([]string{"zh-Hans"}); err != nil {
		t.Fatalf("zh-Hans with CJK installed failed: %v", err)
	}
	if _, err := mgr2.ResolveActive([]string{"en-US"}); err != nil {
		t.Fatalf("en-US with CJK installed should succeed: %v", err)
	}
	if _, err := mgr2.ResolveActive([]string{"es-ES"}); err == nil {
		t.Fatal("es-ES must NOT silently fall back to CJK-only pack")
	}
}

func TestResolveActivePrefersSelectedServerPackAndHasRuntime(t *testing.T) {
	rtFile := filepath.Join(t.TempDir(), "libonnxruntime.dylib")
	_ = os.WriteFile(rtFile, []byte("ort-lib-server"), 0o755)
	rtSHA, err := PinRuntime(rtFile, "")
	if err != nil {
		t.Fatalf("PinRuntime: %v", err)
	}

	detM := []byte("det-mobile")
	recM := []byte("rec-mobile")
	detS := []byte("det-server-bigger")
	recS := []byte("rec-server-bigger")

	serverPack := Pack{
		ID:      PackPPOCRv5ServerCJK,
		Version: "3.10.0",
		Kind:    KindModel,
		Script:  "cjk",
		Files: []FileSpec{
			{Path: "det.onnx", Bytes: int64(len(detS)), SHA256: sha256Hex(detS)},
			{Path: "rec.onnx", Bytes: int64(len(recS)), SHA256: sha256Hex(recS)},
		},
	}
	mobilePack := Pack{
		ID:      PackPPOCRv5CJK,
		Version: "3.10.0",
		Kind:    KindModel,
		Script:  "cjk",
		Files: []FileSpec{
			{Path: "det.onnx", Bytes: int64(len(detM)), SHA256: sha256Hex(detM)},
			{Path: "rec.onnx", Bytes: int64(len(recM)), SHA256: sha256Hex(recM)},
		},
	}

	root := t.TempDir()
	mgr := NewWithPacks(root, []Pack{serverPack, mobilePack})
	if mgr.HasRuntime() {
		t.Fatal("HasRuntime should be false before runtime is configured")
	}

	// Install both Mobile and Server CJK packs.
	for _, item := range []struct {
		p   Pack
		det []byte
		rec []byte
	}{
		{mobilePack, detM, recM},
		{serverPack, detS, recS},
	} {
		dir := mgr.managedDir(item.p)
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "det.onnx"), item.det, 0o644)
		_ = os.WriteFile(filepath.Join(dir, "rec.onnx"), item.rec, 0o644)
	}

	_ = mgr.SaveConfig(Config{
		Engine:        "onnx",
		Model:         PackPPOCRv5ServerCJK,
		RuntimePath:   rtFile,
		RuntimeSHA256: rtSHA,
	})
	if !mgr.HasRuntime() {
		t.Fatal("HasRuntime should be true after pinned runtime is saved")
	}

	// Explicit selection of Server pack must win over Mobile for both auto and
	// explicit Chinese / Chinese+English language requests.
	for _, langs := range [][]string{nil, {"zh-Hans"}, {"zh-Hans", "en-US"}, {"en-US"}} {
		active, err := mgr.ResolveActive(langs)
		if err != nil {
			t.Fatalf("ResolveActive(%v): %v", langs, err)
		}
		if active.PackID != PackPPOCRv5ServerCJK {
			t.Fatalf("ResolveActive(%v) = %q, want %q", langs, active.PackID, PackPPOCRv5ServerCJK)
		}
	}
	// Script safety still holds: Spanish must not run on CJK Server model.
	if _, err := mgr.ResolveActive([]string{"es-ES"}); err == nil {
		t.Fatal("es-ES must not silently fall back to CJK Server pack")
	}

	// Removing the currently selected managed pack must clear cfg.Model.
	if err := mgr.Remove(PackPPOCRv5ServerCJK); err != nil {
		t.Fatalf("Remove(server): %v", err)
	}
	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Model != "" {
		t.Fatalf("cfg.Model after removing active managed pack = %q, want empty", cfg.Model)
	}
}
