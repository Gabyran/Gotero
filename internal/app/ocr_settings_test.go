package app

import (
	"crypto/sha256"
	"encoding/hex"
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

func TestSettingsOCRRenderAndPrefs(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, mgr := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())

	tt := ui.NewTester(a.settingsView, 760, 560)
	settle(tt, 2)

	for _, want := range []string{"文字识别", "识别引擎", "识别语言", "英文快速模式", "本地模型", "扫描本机…", "中文与多语言", "拉丁语系（英 / 西 / 法 / 德）", "高级"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}

	// Switch engine to 本地模型 (onnx).
	if err := tt.Click("本地模型"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	cfg, err := mgr.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Engine != ocr.EngineONNX {
		t.Fatalf("saved engine = %q, want %q", cfg.Engine, ocr.EngineONNX)
	}

	// Expand Advanced section and verify runtime/mirror fields appear.
	if err := tt.Click("运行库 · 镜像源"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("ONNX 运行库路径") || !tt.HasText("自定义镜像源（可选）") {
		t.Fatalf("advanced section did not expand: %v", tt.Texts())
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
	tt := ui.NewTester(a.settingsView, 760, 560)
	settle(tt, 2)

	if err := tt.Click("扫描本机…"); err != nil {
		t.Fatal(err)
	}
	// Wait for background scan to finish.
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
	// Owner rule: strictly unchecked by default.
	if a.ocrSet.scan.picked[pack.ID] {
		t.Fatal("detected pack must be unchecked by default")
	}

	// Check the pack and import as external read-only reference.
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
	if !tt.HasText("已就绪") || !tt.HasText("引用本机已有文件") || !tt.HasText("解除") {
		t.Fatalf("installed external ref not rendered: %v", tt.Texts())
	}

	// Unlinking must not delete user's original files!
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

func TestSettingsOCRDownloadFlow(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	detBytes := []byte("download-det-payload")
	recBytes := []byte("download-rec-payload")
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
		ID:      modelmgr.PackPPOCRv5CJK,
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
	tt := ui.NewTester(a.settingsView, 760, 560)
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
	if !tt.HasText("已就绪") || !tt.HasText("删除") {
		t.Fatalf("downloaded pack not shown as ready: %v", tt.Texts())
	}
}

func TestSettingsOCREnglishNoSystemOCRNoHan(t *testing.T) {
	prev := i18n.Requested()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	ocrSetAvailable(t, func() bool { return false })
	a, _ := ocrSettingsTestApp(t, modelmgr.BuiltinPacks())
	a.ocrSet.advOpen = true

	tt := ui.NewTester(a.settingsView, 760, 700)
	settle(tt, 2)

	if !tt.HasText("Text Recognition (OCR)") || !tt.HasText("Local Models") || !tt.HasText("Scan Local…") {
		t.Fatalf("missing English OCR labels: %v", tt.Texts())
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("settingsOCR in en-US contains Han text: %q", s)
			}
		}
	}
}
