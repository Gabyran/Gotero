package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/webcapture"
)

func drainAppUIQueue(a *App) {
	for {
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}

func captureTestPane(a *App) func() {
	return a.wordDlgRoot(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(12)).Children(a.captureExtPane)
	})
}

func doCaptureJSON(t *testing.T, method, url, token string, body any) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

func startPairingHTTP(t *testing.T, baseURL, clientName, browser string) (pairID, code string) {
	t.Helper()
	status, raw := doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/pair/start", "", map[string]string{
		"clientName": clientName,
		"browser":    browser,
	})
	if status != http.StatusCreated {
		t.Fatalf("pair/start status = %d, body = %s", status, raw)
	}
	var res struct {
		PairID string `json:"pairID"`
		Code   string `json:"code"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.PairID == "" || len(res.Code) != 4 || res.Status != "pending" {
		t.Fatalf("unexpected pair/start response: %+v", res)
	}
	return res.PairID, res.Code
}

func TestCaptureExtEndToEndPairingCaptureImportRevokeAndPersist(t *testing.T) {
	a := testApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	srv := a.captureServer()
	if srv == nil {
		t.Fatal("captureServer is nil after startCaptureServerWith")
	}
	baseURL := "http://" + srv.Addr()

	pairID, code := startPairingHTTP(t, baseURL, "Chrome 抓取助手", "Chrome")

	drainAppUIQueue(a)
	dlg := newV1Tester(t, a.wordDlgRoot(a.capturePairDialogView), 440, 320)
	dlg.Frame()
	if !dlg.HasText(code) {
		t.Fatalf("pairing dialog missing 4-digit code %q: %v", code, dlg.Texts())
	}
	if !dlg.HasText("Chrome 抓取助手（Chrome）") {
		t.Fatalf("pairing dialog missing client/browser name: %v", dlg.Texts())
	}
	if !dlg.HasText("剩余有效时间") {
		t.Fatalf("pairing dialog missing remaining time hint: %v", dlg.Texts())
	}
	if err := dlg.Click("允许连接"); err != nil {
		t.Fatal(err)
	}
	dlg.Frame()

	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair/status = %d, body = %s", status, raw)
	}
	var pollRes connector.PairingStatusResult
	if err := json.Unmarshal(raw, &pollRes); err != nil {
		t.Fatal(err)
	}
	if pollRes.Status != connector.PairingApproved || pollRes.Token == "" || pollRes.ClientID == "" {
		t.Fatalf("unexpected poll result: %+v", pollRes)
	}
	token1 := pollRes.Token

	storedPref := a.st.Pref(prefCapturePairedClients, "")
	if storedPref == "" || strings.Contains(storedPref, token1) {
		t.Fatalf("stored pairedClients invalid or leaks raw token: %q", storedPref)
	}
	if !strings.Contains(storedPref, `"tokenHash"`) || !strings.Contains(storedPref, pollRes.ClientID) {
		t.Fatalf("stored pairedClients missing expected fields: %q", storedPref)
	}

	status, raw = doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/ping", token1, nil)
	if status != http.StatusOK {
		t.Fatalf("ping = %d, body = %s", status, raw)
	}
	if !strings.Contains(string(raw), `"paired":true`) {
		t.Fatalf("ping response unexpected: %s", raw)
	}

	captureHTML := `<!DOCTYPE html><html><head>
		<title>Fallback Title</title>
		<meta name="citation_title" content="原生桌面网页抓取测试论文">
		<meta name="citation_author" content="Lin, Ada">
		<meta name="citation_journal_title" content="Gotero Journal">
	</head><body></body></html>`
	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/capture", token1, map[string]any{
		"url":  "https://example.edu/paper/1",
		"html": captureHTML,
	})
	if status != http.StatusCreated {
		t.Fatalf("capture = %d, body = %s", status, raw)
	}
	drainAppUIQueue(a)
	foundCapture := false
	for _, row := range a.sig().items.Peek() {
		if row.Title == "原生桌面网页抓取测试论文" {
			foundCapture = true
			break
		}
	}
	if !foundCapture {
		t.Fatalf("captured item not refreshed into App.items: %+v", a.sig().items.Peek())
	}
	if !strings.Contains(a.status, "原生桌面网页抓取测试论文") {
		t.Fatalf("status bar not updated after capture: %q", a.status)
	}

	bib := `@article{gotero2026,
  title = {Pure Go Reference Management},
  author = {Grace Hopper},
  journal = {Systems Quarterly},
  year = {2026}
}`
	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/import", token1, map[string]any{
		"data": bib,
		"url":  "https://example.edu/paper/2",
	})
	if status != http.StatusCreated {
		t.Fatalf("import = %d, body = %s", status, raw)
	}
	drainAppUIQueue(a)
	foundImport := false
	for _, row := range a.sig().items.Peek() {
		if row.Title == "Pure Go Reference Management" {
			foundImport = true
			break
		}
	}
	if !foundImport {
		t.Fatalf("imported item not refreshed into App.items: %+v", a.sig().items.Peek())
	}

	pane := newV1Tester(t, captureTestPane(a), 720, 760)
	pane.Frame()
	if !pane.HasText(srv.Addr()) {
		t.Fatalf("captureExtPane missing listen address %q: %v", srv.Addr(), pane.Texts())
	}
	if !pane.HasText("扩展在线") {
		t.Fatalf("captureExtPane missing online status: %v", pane.Texts())
	}
	if !pane.HasText("Chrome 抓取助手") || !pane.HasText("Chrome") {
		t.Fatalf("captureExtPane missing paired client: %v", pane.Texts())
	}
	if err := pane.Click("断开"); err != nil {
		t.Fatal(err)
	}
	pane.Frame()
	if !pane.HasText("还没有浏览器连上") {
		t.Fatalf("captureExtPane still lists client after revoke: %v", pane.Texts())
	}

	status, _ = doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/ping", token1, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked token ping = %d, want 401", status)
	}

	pairID2, _ := startPairingHTTP(t, baseURL, "Firefox 学术扩展", "Firefox")
	a.approveCapturePairing(pairID2)
	status, raw = doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID2, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair2 status = %d", status)
	}
	var pollRes2 connector.PairingStatusResult
	if err := json.Unmarshal(raw, &pollRes2); err != nil {
		t.Fatal(err)
	}
	token2 := pollRes2.Token
	if token2 == "" {
		t.Fatal("expected non-empty token2")
	}

	a.stopCaptureServer()

	a2 := &App{dir: a.dir, st: a.st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1}
	a2.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a2.stopCaptureServer)

	srv2 := a2.captureServer()
	if srv2 == nil {
		t.Fatal("reopened captureServer is nil")
	}
	baseURL2 := "http://" + srv2.Addr()

	status, _ = doCaptureJSON(t, http.MethodGet, baseURL2+"/gotero/v1/ping", token1, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked token1 after restart = %d, want 401", status)
	}
	status, _ = doCaptureJSON(t, http.MethodGet, baseURL2+"/gotero/v1/ping", token2, nil)
	if status != http.StatusOK {
		t.Fatalf("persisted token2 after restart = %d, want 200", status)
	}

	pane2 := newV1Tester(t, captureTestPane(a2), 720, 760)
	pane2.Frame()
	if !pane2.HasText("Firefox 学术扩展") || !pane2.HasText("Firefox") {
		t.Fatalf("reopened captureExtPane missing persisted client: %v", pane2.Texts())
	}
}

func TestCaptureExtDialogReject(t *testing.T) {
	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	baseURL := "http://" + a.captureServer().Addr()
	pairID, code := startPairingHTTP(t, baseURL, "Edge 扩展", "Edge")

	drainAppUIQueue(a)
	dlg := newV1Tester(t, a.wordDlgRoot(a.capturePairDialogView), 440, 320)
	dlg.Frame()
	if !dlg.HasText(code) {
		t.Fatalf("dialog missing code %q", code)
	}
	if err := dlg.Click("拒绝"); err != nil {
		t.Fatal(err)
	}
	dlg.Frame()

	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair/status = %d", status)
	}
	var res connector.PairingStatusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Status != connector.PairingRejected || res.Token != "" {
		t.Fatalf("expected rejected pairing without token, got %+v", res)
	}
}

func TestCaptureExtPanePendingQuickActionsAndZoteroCompat(t *testing.T) {
	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	baseURL := "http://" + a.captureServer().Addr()
	pairID, code := startPairingHTTP(t, baseURL, "Safari 扩展", "Safari")

	drainAppUIQueue(a)
	pane := newV1Tester(t, captureTestPane(a), 720, 760)
	pane.Frame()

	if !pane.HasText("Safari 扩展 想连接") {
		t.Fatalf("captureExtPane missing inline pairing request: %v", pane.Texts())
	}
	for _, r := range code {
		if !pane.HasText(string(r)) {
			t.Fatalf("captureExtPane missing pairing code digit %q: %v", string(r), pane.Texts())
		}
	}
	if err := pane.Click("允许连接"); err != nil {
		t.Fatal(err)
	}
	pane.Frame()
	if pane.HasText("Safari 扩展 想连接") {
		t.Fatalf("inline pairing request still shown after approval: %v", pane.Texts())
	}
	if !pane.HasText("扩展在线") || !pane.HasText("Safari 扩展") {
		t.Fatalf("paired list missing Safari client after approval: %v", pane.Texts())
	}

	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair/status = %d", status)
	}
	var res connector.PairingStatusResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	if res.Status != connector.PairingApproved || res.Token == "" {
		t.Fatalf("expected approved with token, got %+v", res)
	}

	if !a.st.PrefBool(connector.PrefZoteroCompat, true) {
		t.Fatal("connector.zoteroCompat should default to true")
	}
	if err := pane.Click(captureZoteroCompatLabel); err != nil {
		t.Fatal(err)
	}
	pane.Frame()
	if a.st.PrefBool(connector.PrefZoteroCompat, true) {
		t.Fatal("connector.zoteroCompat should be false after toggling switch")
	}
	if err := pane.Click(captureZoteroCompatLabel); err != nil {
		t.Fatal(err)
	}
	pane.Frame()
	if !a.st.PrefBool(connector.PrefZoteroCompat, false) {
		t.Fatal("connector.zoteroCompat should be true after toggling switch back")
	}
}

func TestCaptureExtPortConflict(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		port:     busyPort,
		capturer: webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	snap := a.captureStatus()
	if snap.running || !snap.portConflict {
		t.Fatalf("expected portConflict=true and running=false, got %+v", snap)
	}
	drainAppUIQueue(a)
	pane := newV1Tester(t, captureTestPane(a), 720, 500)
	pane.Frame()
	if !pane.HasText(fmt.Sprintf("端口 %d 冲突", connector.CaptureDefaultPort)) {
		t.Fatalf("pane missing conflict message: %v", pane.Texts())
	}
}

func TestCaptureExtSaveToNewLibraryTargets(t *testing.T) {
	a := prefsTestApp(t)
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	baseURL := "http://" + a.captureServer().Addr()
	pairID, _ := startPairingHTTP(t, baseURL, "Gotero 抓取", "edge")
	a.approveCapturePairing(pairID)

	status, raw := doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/pair/status?id="+pairID, "", nil)
	if status != http.StatusOK {
		t.Fatalf("pair/status = %d, body = %s", status, raw)
	}
	var pollRes connector.PairingStatusResult
	if err := json.Unmarshal(raw, &pollRes); err != nil {
		t.Fatal(err)
	}
	token := pollRes.Token
	if token == "" {
		t.Fatal("expected non-empty token")
	}

	status, raw = doCaptureJSON(t, http.MethodGet, baseURL+"/gotero/v1/targets", token, nil)
	if status != http.StatusOK {
		t.Fatalf("targets = %d, body = %s", status, raw)
	}
	var targetsRes struct {
		Selected struct {
			ID string `json:"id"`
		} `json:"selected"`
		Targets []struct {
			ID string `json:"id"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &targetsRes); err != nil {
		t.Fatal(err)
	}
	if targetsRes.Selected.ID != "L1" || len(targetsRes.Targets) == 0 || targetsRes.Targets[0].ID != "L1" {
		t.Fatalf("unexpected targets on fresh library: %s", raw)
	}

	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/save", token, map[string]any{
		"target": "L1",
		"items": []map[string]any{{
			"itemType": "journalArticle",
			"title":    "Shear strength evaluation of RC solid piers of high-speed railway bridges in China",
			"url":      "https://www.techno-press.org/papers/17051",
		}},
	})
	if status != http.StatusCreated {
		t.Fatalf("save to L1 on fresh library = %d, body = %s", status, raw)
	}
	drainAppUIQueue(a)
	foundSaved := false
	for _, row := range a.sig().items.Peek() {
		if row.Title == "Shear strength evaluation of RC solid piers of high-speed railway bridges in China" {
			foundSaved = true
			break
		}
	}
	if !foundSaved {
		t.Fatalf("saved item missing from App.items: %+v", a.sig().items.Peek())
	}

	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/capture", token, map[string]any{
		"target": "L1",
		"url":    "https://example.edu/paper/fresh",
		"title":  "Fresh Capture Target Paper",
	})
	if status != http.StatusCreated {
		t.Fatalf("capture to L1 on fresh library = %d, body = %s", status, raw)
	}

	bib := `@article{fresh2026,
  title = {Fresh Import Target Paper},
  author = {Ada Lovelace},
  year = {2026}
}`
	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/import", token, map[string]any{
		"target": "L1",
		"data":   bib,
	})
	if status != http.StatusCreated {
		t.Fatalf("import to L1 on fresh library = %d, body = %s", status, raw)
	}

	collID, err := a.st.CreateCollection("Bridges", 0)
	if err != nil {
		t.Fatal(err)
	}
	collTarget := fmt.Sprintf("C%d", collID)
	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/save", token, map[string]any{
		"target": collTarget,
		"items": []map[string]any{{
			"itemType": "journalArticle",
			"title":    "Collection Target On Fresh Library",
		}},
	})
	if status != http.StatusCreated {
		t.Fatalf("save to %s on fresh library = %d, body = %s", collTarget, status, raw)
	}

	status, raw = doCaptureJSON(t, http.MethodPost, baseURL+"/gotero/v1/save", token, map[string]any{
		"target": "L2",
		"items": []map[string]any{{
			"itemType": "journalArticle",
			"title":    "Nonexistent Library Target",
		}},
	})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "INVALID_TARGET") {
		t.Fatalf("save to nonexistent L2 = %d, body = %s, want 400 INVALID_TARGET", status, raw)
	}
}
