//go:build mygo_v0_pending

package app

import (
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/store"
)

func ocrTestSHA(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func ocrSettingsTestApp(t *testing.T, packs []modelmgr.Pack) (*App, *modelmgr.Manager) {
	t.Helper()
	a := prefsTestApp(t)
	root := filepath.Join(t.TempDir(), "ocr-models")
	mgr := modelmgr.NewWithPacks(root, packs)
	a.ocrSet.mgrFn = func() *modelmgr.Manager { return mgr }
	a.set.pane = paneOCR
	return a, mgr
}

func TestSettingsOCRRenderSwitchAndAdvanced(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, mgr := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())

	tt := ui.NewTester(a.settingsView, 760, 760)
	settle(tt, 2)

	for _, want := range []string{
		"文字识别", "识别语言", "英文快速模式", "识别模型", "导入本机…",
		"推荐", "最准确", "使用中", "免下载",
		"高精度版（PP-OCRv5）", "165 MB",
		"轻量版（PP-OCRv5）", "20.5 MB",
		"西欧语专版（PP-OCRv5）", "12.1 MB",
		"速度", "精度", "高级",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}

	// Expand Advanced section and verify simplified runtime + mirror fields appear
	// without exposing raw SHA-256 input in the default form.
	if err := tt.Click("高级设置"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("推理运行库路径") || !tt.HasText("自定义镜像源（可选）") {
		t.Fatalf("advanced section did not expand: %v", tt.Texts())
	}
	if tt.HasText("运行库 SHA-256（可选）") {
		t.Fatalf("manual SHA-256 input should not clutter simplified advanced form: %v", tt.Texts())
	}

	// Saving a runtime path automatically computes and pins its SHA-256.
	rtFile := filepath.Join(t.TempDir(), modelmgr.CurrentRuntimeLibraryName())
	if err := os.WriteFile(rtFile, []byte("fake-ort-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	a.ocrSet.rtPath = rtFile
	a.ocrSaveAdvanced()
	settle(tt, 2)

	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RuntimePath != rtFile || cfg.RuntimeSHA256 == "" {
		t.Fatalf("runtime should be pinned on save: %+v", cfg)
	}
}

func TestSettingsOCRScanModalDefaultUncheckedAndReadOnlyRef(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	detBytes := []byte("det-model-bytes-for-ui-test")
	recBytes := []byte("rec-model-bytes-for-ui-test")
	pack := modelmgr.Pack{
		ID:      modelmgr.PackPPOCRv5CJK,
		Version: "3.10.0",
		Kind:    modelmgr.KindModel,
		Script:  "cjk",
		License: "Apache-2.0",
		Files: []modelmgr.FileSpec{
			{Path: "det.onnx", Bytes: int64(len(detBytes)), SHA256: ocrTestSHA(detBytes)},
			{Path: "rec.onnx", Bytes: int64(len(recBytes)), SHA256: ocrTestSHA(recBytes)},
		},
	}
	a, mgr := ocrSettingsTestApp(t, []modelmgr.Pack{pack})

	extDir := t.TempDir()
	extDet := filepath.Join(extDir, "existing_det.bin")
	extRec := filepath.Join(extDir, "existing_rec.bin")
	if err := os.WriteFile(extDet, detBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extRec, recBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	a.ocrSet.scan.dir = extDir
	tt := ui.NewTester(a.settingsView, 760, 760)
	settle(tt, 2)

	if err := tt.Click("导入本机…"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.settle()
		settle(tt, 2)
		if a.ocrSet.scan.scanned && !a.ocrSet.scan.scanning {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.settle()
	settle(tt, 2)

	if !tt.HasText("导入本机已有模型") || !tt.HasText("导入（0）") {
		t.Fatalf("scan modal missing expected unchecked state: %v", tt.Texts())
	}
	if len(a.ocrSet.scan.matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(a.ocrSet.scan.matches))
	}
	if a.ocrSet.scan.picked[pack.ID] {
		t.Fatal("detected pack must be unchecked by default")
	}

	a.ocrSet.scan.picked[pack.ID] = true
	settle(tt, 2)
	if !tt.HasText("导入（1）") {
		t.Fatalf("expected enabled import button: %v", tt.Texts())
	}
	if err := tt.Click("导入（1）"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)

	if a.ocrSet.scan.open {
		t.Fatal("scan modal did not close after import")
	}
	if !tt.HasText("使用") || !tt.HasText("解除") {
		t.Fatalf("installed external ref should offer Use and Unlink: %v", tt.Texts())
	}

	// Switch to the imported local model.
	if err := tt.Click("使用"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Engine != ocr.EngineONNX || cfg.Model != pack.ID {
		t.Fatalf("after clicking Use: cfg = %+v, want onnx/%s", cfg, pack.ID)
	}

	// Unlinking must not delete user's original files and falls back to system.
	if err := tt.Click("解除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if _, err := os.Stat(extDet); err != nil {
		t.Fatalf("unlink deleted original user file: %v", err)
	}
	if st, err := mgr.Inspect(pack.ID); err != nil || st.Status != modelmgr.StatusNotInstalled {
		t.Fatalf("status after unlink = %+v, err = %v", st, err)
	}
}

func TestSettingsOCRDownloadAutoActivatesAndShowsRuntimeHint(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	detBytes := []byte("download-server-det-payload")
	recBytes := []byte("download-server-rec-payload")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/det.onnx":
			_, _ = w.Write(detBytes)
		case "/rec.onnx":
			_, _ = w.Write(recBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	pack := modelmgr.Pack{
		ID:      modelmgr.PackPPOCRv5ServerCJK,
		Version: "3.10.0",
		Kind:    modelmgr.KindModel,
		Script:  "cjk",
		License: "Apache-2.0",
		Files: []modelmgr.FileSpec{
			{Path: "det.onnx", Bytes: int64(len(detBytes)), SHA256: ocrTestSHA(detBytes), URLs: []string{srv.URL + "/det.onnx"}},
			{Path: "rec.onnx", Bytes: int64(len(recBytes)), SHA256: ocrTestSHA(recBytes), URLs: []string{srv.URL + "/rec.onnx"}},
		},
	}
	a, mgr := ocrSettingsTestApp(t, []modelmgr.Pack{pack})
	tt := ui.NewTester(a.settingsView, 760, 760)
	settle(tt, 2)

	if err := tt.Click("下载"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.settle()
		settle(tt, 2)
		if st, err := mgr.Inspect(pack.ID); err == nil && st.Status == modelmgr.StatusInstalled && a.ocrSet.dl[pack.ID] == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	a.settle()
	settle(tt, 2)

	// Downloaded Server model should auto-activate.
	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Engine != ocr.EngineONNX || cfg.Model != modelmgr.PackPPOCRv5ServerCJK {
		t.Fatalf("downloaded model should auto-activate: cfg=%+v", cfg)
	}
	// Runtime not yet configured: gentle inline hint with Configure button appears.
	if !tt.HasText("本地模型需配合离线推理运行库使用") || !tt.HasText("去配置") {
		t.Fatalf("missing runtime hint after downloading local model: %v", tt.Texts())
	}
	if err := tt.Click("去配置"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !a.ocrSet.advOpen {
		t.Fatal("clicking Configure should open Advanced section")
	}

	// Switching back to System built-in should update config cleanly.
	if err := tt.Click("使用"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	cfg, err = mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Engine != ocr.EngineSystem || cfg.Model != "" {
		t.Fatalf("expected switch back to system OCR, got %+v", cfg)
	}
}

func TestSettingsOCREnglishNoSystemOCRNoHan(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	ocrSetAvailable(t, func() bool { return false })
	a, _ := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())
	a.ocrSet.advOpen = true

	tt := ui.NewTester(a.settingsView, 760, 860)
	settle(tt, 2)

	for _, want := range []string{
		"Text Recognition (OCR)",
		"Recognition Models",
		"Import Local…",
		"High Accuracy (PP-OCRv5)",
		"Most accurate",
		"Compact (PP-OCRv5)",
		"Recommended",
		"Speed",
		"Accuracy",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing English OCR label %q in %v", want, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("settingsOCR in en-US contains Han text: %q", s)
			}
		}
	}
}

func TestSettingsOCRScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_OCR_SHOTS") == "" {
		t.Skip("set GOTERO_OCR_SHOTS=1 to write OCR settings verification screenshots")
	}
	ocrSetAvailable(t, func() bool { return true })
	a, _ := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())
	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, dark bool) {
		tt := ui.NewTester(a.settingsView, 760, 760)
		tt.SetDark(dark)
		settle(tt, 3)
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("ocr_settings_dark.png", true)
	save("ocr_settings_light.png", false)

	// Also render library-driven recommendation state (heavy scanned library -> High Accuracy 165 MB).
	a.ocrSet.libLoaded = true
	a.ocrSet.libGen = a.st.ChangeGen()
	a.ocrSet.libProfile = store.LibraryOCRProfile{
		TotalItems:      48,
		CJKItems:        30,
		EnglishItems:    18,
		PDFCount:        20,
		ScannedPDFCount: 8,
	}
	save("ocr_settings_lib_rec_dark.png", true)
}

func TestOCRRecommendForLibrary(t *testing.T) {
	cases := []struct {
		name      string
		prof      store.LibraryOCRProfile
		hasSystem bool
		wantID    string
		wantHint  bool
	}{
		{
			name:      "empty with system",
			prof:      store.LibraryOCRProfile{},
			hasSystem: true,
			wantID:    ocrModelSystem,
			wantHint:  false,
		},
		{
			name:      "empty without system",
			prof:      store.LibraryOCRProfile{},
			hasSystem: false,
			wantID:    modelmgr.PackPPOCRv5CJK,
			wantHint:  false,
		},
		{
			name:      "macos mixed cjk+en normal",
			prof:      store.LibraryOCRProfile{TotalItems: 40, CJKItems: 20, EnglishItems: 20, ScannedPDFCount: 1},
			hasSystem: true,
			wantID:    ocrModelSystem,
			wantHint:  true,
		},
		{
			name:      "macos heavy scanned cjk recommends 165MB server",
			prof:      store.LibraryOCRProfile{TotalItems: 30, CJKItems: 18, EnglishItems: 12, PDFCount: 12, ScannedPDFCount: 6},
			hasSystem: true,
			wantID:    modelmgr.PackPPOCRv5ServerCJK,
			wantHint:  true,
		},
		{
			name:      "western european library recommends latin pack",
			prof:      store.LibraryOCRProfile{TotalItems: 20, AccentedLatin: 14, EnglishItems: 6},
			hasSystem: true,
			wantID:    modelmgr.PackPPOCRv5Latin,
			wantHint:  true,
		},
		{
			name:      "linux pure english library recommends latin pack",
			prof:      store.LibraryOCRProfile{TotalItems: 25, EnglishItems: 25},
			hasSystem: false,
			wantID:    modelmgr.PackPPOCRv5Latin,
			wantHint:  true,
		},
		{
			name:      "linux cjk library recommends compact mobile pack",
			prof:      store.LibraryOCRProfile{TotalItems: 25, CJKItems: 15, EnglishItems: 10},
			hasSystem: false,
			wantID:    modelmgr.PackPPOCRv5CJK,
			wantHint:  true,
		},
		{
			name:      "linux heavy scanned library recommends 165MB server pack",
			prof:      store.LibraryOCRProfile{TotalItems: 25, CJKItems: 15, EnglishItems: 10, ScannedPDFCount: 7},
			hasSystem: false,
			wantID:    modelmgr.PackPPOCRv5ServerCJK,
			wantHint:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := ocrRecommendForLibrary(tc.prof, tc.hasSystem)
			if rec.modelID != tc.wantID {
				t.Fatalf("modelID = %q, want %q (reason=%q)", rec.modelID, tc.wantID, rec.reason)
			}
			if (rec.reason != "") != tc.wantHint {
				t.Fatalf("reason = %q, wantHint=%v", rec.reason, tc.wantHint)
			}
		})
	}
}

func TestSettingsOCRLibraryRecommendationUI(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, _ := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())

	// Seed Chinese & English items into the local store.
	if err := a.st.Exec(`INSERT INTO items(id, key, library, type, title, added, modified, listable, deleted) VALUES
		(101, 'LIB00001', 1, 'journalArticle', '中文扫描文献测试', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 1, 0),
		(102, 'LIB00002', 1, 'journalArticle', 'Attention Is All You Need', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 1, 0)`); err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.settingsView, 760, 760)
	settle(tt, 2)

	if !tt.HasText("按文库推荐 · 2 篇文献（中英为主）") {
		t.Fatalf("missing library recommendation caption in zh-CN: %v", tt.Texts())
	}

	// Verify English localization of library recommendation caption has zero Han chars.
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	settle(tt, 2)
	if !tt.HasText("Recommended for your library · 2 items (ZH/EN)") {
		t.Fatalf("missing library recommendation caption in en-US: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("settingsOCR with library recommendation in en-US contains Han text: %q", s)
			}
		}
	}
}
