package app

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/egoist/mygo"
	"gotero/internal/extbundle"
	"gotero/internal/platform"
)

func testExtZip(t *testing.T, manifest string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCaptureExtPaneShowsInstallWizardButtonAndToolsMenuEntry(t *testing.T) {
	a := testApp(t)
	pane := newV1Tester(t, captureTestPane(a), 720, 520)
	pane.Frame()
	if !strings.Contains(strings.Join(pane.Texts(), " "), "安装到浏览器…") {
		t.Fatalf("captureExtPane missing install wizard button: %v", pane.Texts())
	}

	items := a.toolsMenuItems()
	if items == nil {
		t.Skip("WP-4b: toolsMenuItems 还是占位")
	}
	if !slices.ContainsFunc(items, func(it *mygo.MenuItem) bool { return it.Label == "安装浏览器扩展…" }) {
		t.Fatal("toolsMenuItems missing 安装浏览器扩展…")
	}
}

func TestCaptureInstallWizardChromiumRevealAndLivePairing(t *testing.T) {
	a := testApp(t)
	a.startCaptureServerWith(captureServerOptions{ephemeral: true})
	t.Cleanup(a.stopCaptureServer)

	chromeZip := testExtZip(t, `{"manifest_version":3,"name":"Gotero 抓取"}`)
	st := a.captureState()
	st.mu.Lock()
	st.extSource = &extbundle.Source{
		Assets: fstest.MapFS{
			"assets/chrome.zip": &fstest.MapFile{Data: chromeZip},
		},
	}
	st.mu.Unlock()

	var revealed []string
	a.set.revealPath = func(p string) { revealed = append(revealed, p) }

	wiz := newV1Tester(t, a.wordDlgRoot(a.captureInstallWizardView), 560, 540)
	wiz.Frame()
	joined := strings.Join(wiz.Texts(), " ")
	for _, want := range []string{
		"chrome://extensions",
		platform.RevealLabel(runtime.GOOS),
		"等待连接",
		"稍后再说",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("Chrome wizard missing %q in %v", want, wiz.Texts())
		}
	}

	// Click OS-native reveal button -> extracts chrome.zip into <a.dir>/browser-extension/chrome and reveals it.
	if err := wiz.Click(platform.RevealLabel(runtime.GOOS)); err != nil {
		t.Fatalf("failed to click %q: %v", platform.RevealLabel(runtime.GOOS), err)
	}
	wiz.Frame()
	wantDir := filepath.Join(a.dir, "browser-extension", "chrome")
	if len(revealed) != 1 || revealed[0] != wantDir {
		t.Fatalf("revealed = %v, want [%q]", revealed, wantDir)
	}

	// Switch to Edge -> edge://extensions & 开发人员模式.
	if err := wiz.Click("Edge"); err != nil {
		t.Fatal(err)
	}
	wiz.Frame()
	st.mu.Lock()
	picked := st.installBrowser
	st.mu.Unlock()
	if picked != installBrowserEdge {
		t.Fatalf("installBrowser = %d, want Edge", picked)
	}
	edgeText := strings.Join(wiz.Texts(), " ")
	if !strings.Contains(edgeText, "edge://extensions") || !strings.Contains(edgeText, "开发人员模式") {
		t.Fatalf("Edge wizard missing expected text: %v", wiz.Texts())
	}

	// Trigger live pairing request -> 4-digit code appears inside Step 3, approve transitions to 已连接 + 完成.
	baseURL := "http://" + a.captureServer().Addr()
	_, code := startPairingHTTP(t, baseURL, "Gotero 抓取", "Chrome")
	drainAppUIQueue(a)
	wiz.Frame()
	pairingText := strings.Join(wiz.Texts(), " ")
	if !strings.Contains(pairingText, code) || !strings.Contains(pairingText, "允许连接") {
		t.Fatalf("wizard missing live pairing code %q: %v", code, wiz.Texts())
	}

	if err := wiz.Click("允许连接"); err != nil {
		t.Fatalf("failed to click 允许连接 inside wizard: %v", err)
	}
	wiz.Frame()
	doneText := strings.Join(wiz.Texts(), " ")
	if !strings.Contains(doneText, "已连接") || !strings.Contains(doneText, "完成") {
		t.Fatalf("wizard did not transition to connected state: %v", wiz.Texts())
	}
}

func TestCaptureInstallWizardFirefoxUnsignedAndSignedXPI(t *testing.T) {
	a := testApp(t)
	ffZip := testExtZip(t, `{"manifest_version":3,"name":"Gotero 抓取"}`)
	st := a.captureState()
	st.mu.Lock()
	st.installBrowser = installBrowserFirefox
	st.extSource = &extbundle.Source{
		Assets: fstest.MapFS{
			"assets/firefox.zip": &fstest.MapFile{Data: ffZip},
		},
	}
	st.mu.Unlock()

	var revealed []string
	a.set.revealPath = func(p string) { revealed = append(revealed, p) }

	wiz := newV1Tester(t, a.wordDlgRoot(a.captureInstallWizardView), 560, 560)
	wiz.Frame()
	unsignedText := strings.Join(wiz.Texts(), " ")
	if !strings.Contains(unsignedText, "about:debugging#/runtime/this-firefox") || !strings.Contains(unsignedText, "firefox/manifest.json") {
		t.Fatalf("unsigned Firefox wizard missing expected text: %v", wiz.Texts())
	}
	if err := wiz.Click(platform.RevealLabel(runtime.GOOS)); err != nil {
		t.Fatalf("failed to click %q in unsigned Firefox mode: %v", platform.RevealLabel(runtime.GOOS), err)
	}
	wiz.Frame()
	wantManifest := filepath.Join(a.dir, "browser-extension", "firefox", "manifest.json")
	if len(revealed) != 1 || revealed[0] != wantManifest {
		t.Fatalf("revealed = %v, want [%q]", revealed, wantManifest)
	}

	// Now bundle a signed XPI -> switches to 2-step permanent install flow.
	st.mu.Lock()
	st.extSource = &extbundle.Source{
		Assets: fstest.MapFS{
			"assets/firefox.zip": &fstest.MapFile{Data: ffZip},
			"assets/firefox.xpi": &fstest.MapFile{Data: []byte("signed-xpi")},
		},
	}
	st.mu.Unlock()
	revealed = nil
	a.captureChanged()
	wiz.Frame()
	signedText := strings.Join(wiz.Texts(), " ")
	if !strings.Contains(signedText, "gotero-capture.xpi") || strings.Contains(signedText, "about:debugging") {
		t.Fatalf("signed Firefox wizard text unexpected: %v", wiz.Texts())
	}
	if err := wiz.Click(platform.RevealLabel(runtime.GOOS)); err != nil {
		t.Fatalf("failed to click %q in signed Firefox mode: %v", platform.RevealLabel(runtime.GOOS), err)
	}
	wiz.Frame()
	wantXPI := filepath.Join(a.dir, "browser-extension", "gotero-capture.xpi")
	if len(revealed) != 1 || revealed[0] != wantXPI {
		t.Fatalf("revealed = %v, want [%q]", revealed, wantXPI)
	}
}
