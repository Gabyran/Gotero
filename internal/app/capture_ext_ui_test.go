//go:build mygo_v0_pending

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/webcapture"
)

func TestCaptureExtUIPaneCardRowsAndSwitch(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	a.set.pane = paneCapture
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()

	for _, want := range []string{
		"浏览器扩展",
		"装上「Gotero 抓取」扩展，在论文页面点一下就能存进文库。",
		"还没有浏览器连上",
		"安装到浏览器…",
		"在 Chrome、Edge 或 Firefox 里装好扩展",
		"在扩展里点「连接 Gotero」",
		"这里会出现一个确认码，和扩展里显示的一样就点「允许连接」",
		"旧版兼容",
		"兼容旧版 Zotero Connector",
	} {
		if !tt.HasText(want) {
			t.Fatalf("setup pane missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Switch row: clicking label toggles pref and writes back to store.
	if !a.st.PrefBool(connector.PrefZoteroCompat, true) {
		t.Fatal("connector.zoteroCompat should default to true")
	}
	if err := tt.Click("兼容旧版 Zotero Connector"); err != nil {
		t.Fatalf("click compat switch label: %v", err)
	}
	tt.Frame()
	if a.st.PrefBool(connector.PrefZoteroCompat, true) {
		t.Fatal("connector.zoteroCompat should be false after label click")
	}
	if err := tt.Click("兼容旧版 Zotero Connector"); err != nil {
		t.Fatalf("click compat switch label back: %v", err)
	}
	tt.Frame()
	if !a.st.PrefBool(connector.PrefZoteroCompat, false) {
		t.Fatal("connector.zoteroCompat should be true after second label click")
	}

	// Trigger live pairing request -> inline 4-digit code box inside Step 3, approve transitions to connected state.
	baseURL := "http://" + a.captureServer().Addr()
	pairID, code := startPairingHTTP(t, baseURL, "Chrome 抓取助手", "Chrome")
	tt.Frame()

	if !tt.HasText("Chrome 抓取助手 想连接") {
		t.Fatalf("missing inline pairing title; texts=%v", tt.Texts())
	}
	for _, r := range code {
		if !tt.HasText(string(r)) {
			t.Fatalf("missing pairing code digit %q; texts=%v", string(r), tt.Texts())
		}
	}

	if err := tt.Click("允许连接"); err != nil {
		t.Fatalf("approve pairing: %v", err)
	}
	tt.Frame()

	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair/status = %d, body = %s", status, raw)
	}
	var res connector.PairingStatusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Status != connector.PairingApproved || res.Token == "" {
		t.Fatalf("expected approved pairing with token, got %+v", res)
	}

	for _, want := range []string{
		"浏览器扩展",
		"扩展在线",
		"已连上的浏览器",
		"Chrome 抓取助手",
		"连接另一个浏览器…",
		"旧版兼容",
		"断开",
	} {
		if !tt.HasText(want) {
			t.Fatalf("connected pane missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Disconnect client via quiet button -> returns to setup state.
	if err := tt.Click("断开"); err != nil {
		t.Fatalf("click disconnect: %v", err)
	}
	tt.Frame()
	if !tt.HasText("还没有浏览器连上") {
		t.Fatalf("expected setup state after disconnect; texts=%v", tt.Texts())
	}
}

func TestCaptureExtUIPortConflictAndEnUS(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	i18n.SetLocale(i18n.ZhCN)
	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		port:     busyPort,
		capturer: webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	a.set.pane = paneCapture
	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.Frame()
	if !tt.HasText(fmt.Sprintf("端口 %d 冲突", connector.CaptureDefaultPort)) {
		t.Fatalf("missing port conflict text: %v", tt.Texts())
	}

	// Verify en-US rendering has no Han residue in both setup and connected states.
	i18n.SetLocale(i18n.EnUS)
	aEn := prefsTestApp(t)
	aEn.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(aEn.stopCaptureServer)
	aEn.set.pane = paneCapture
	ttEn := ui.NewTester(aEn.settingsView, 760, 560)
	ttEn.Frame()
	for _, s := range ttEn.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US setup capture pane contains Han text %q", s)
			}
		}
	}

	pairedRaw, err := json.Marshal([]persistedCaptureClient{{
		TokenHash:  "hash-en-test",
		ClientID:   "ext-chrome-en",
		ClientName: "Chrome",
		Browser:    "Chrome",
		CreatedAt:  time.Now().Add(-24 * time.Hour),
		LastUsedAt: time.Now().Add(-15 * time.Minute),
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = aEn.st.SetPref(prefCapturePairedClients, string(pairedRaw))
	ttEn.Frame()
	for _, s := range ttEn.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US connected capture pane contains Han text %q", s)
			}
		}
	}
	if !ttEn.HasText("Connected Browsers") || !ttEn.HasText("Legacy Compatibility") {
		t.Fatalf("en-US connected capture pane missing expected headers: %v", ttEn.Texts())
	}
}

func TestCaptureExtUIScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP7_SHOTS") == "" {
		t.Skip("set GOTERO_WP7_SHOTS=1 to render WP-7 verification screenshots")
	}
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writePNG := func(tt *ui.Tester, dark bool, name string) {
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		img := tt.Image()
		if img == nil {
			t.Fatalf("nil image for %s", name)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Connected state screenshots (light & dark).
	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	pairedRaw, err := json.Marshal([]persistedCaptureClient{
		{
			TokenHash:  "hash-chrome-shot",
			ClientID:   "ext-chrome-shot",
			ClientName: "Chrome",
			Browser:    "Chrome",
			CreatedAt:  time.Now().Add(-72 * time.Hour),
			LastUsedAt: time.Now().Add(-12 * time.Minute),
		},
		{
			TokenHash:  "hash-firefox-shot",
			ClientID:   "ext-firefox-shot",
			ClientName: "Firefox",
			Browser:    "Firefox",
			CreatedAt:  time.Now().Add(-14 * 24 * time.Hour),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref(prefCapturePairedClients, string(pairedRaw))
	a.set.pane = paneCapture

	tt := ui.NewTester(a.settingsView, 760, 560)
	tt.SetScale(2)
	writePNG(tt, false, "wp7-capture-light.png")
	writePNG(tt, true, "wp7-capture-dark.png")

	// Setup state with pending code screenshots (light & dark).
	aSetup := prefsTestApp(t)
	aSetup.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(aSetup.stopCaptureServer)
	capSt := aSetup.captureState()
	capSt.mu.Lock()
	capSt.activePair = &connector.PairingChallenge{
		PairID:    "pair-shot",
		Code:      "K7Q2",
		Name:      "Chrome",
		Browser:   "Chrome",
		ExpiresAt: time.Now().Add(2 * time.Minute),
	}
	capSt.mu.Unlock()
	// Also inject pending challenge into server via HTTP so pendingCapturePairings returns it.
	_, _ = startPairingHTTP(t, "http://"+aSetup.captureServer().Addr(), "Chrome", "Chrome")
	aSetup.set.pane = paneCapture

	ttSetup := ui.NewTester(aSetup.settingsView, 760, 560)
	ttSetup.SetScale(2)
	writePNG(ttSetup, false, "wp7-capture-setup-light.png")
	writePNG(ttSetup, true, "wp7-capture-setup-dark.png")
}

// Unused helper check to ensure strings import stays valid across builds.
var _ = strings.TrimSpace
