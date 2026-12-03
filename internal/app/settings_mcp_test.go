package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/mcpserver"
)

func mcpSettingsTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := prefsTestApp(t)
	a.set.pane = paneAdvanced
	tt := ui.NewTester(a.settingsView, 760, 1000)
	tt.Frame()
	return a, tt
}

func TestSettingsMCPHiddenByDefault(t *testing.T) {
	a, tt := mcpSettingsTester(t)
	if a.st.PrefBool(prefMCPEnabled, false) || a.st.Pref(prefMCPEnabled, "") != "" {
		t.Fatal("mcp.enabled 默认是开的")
	}
	if tt.HasText(mcpEndpoint()) || tt.HasText("地址：") {
		t.Fatalf("关闭时显示了地址：%v", tt.Texts())
	}
	if tt.HasText(mcpCommand(mcpEndpoint())) || tt.HasText("复制命令") {
		t.Fatalf("关闭时显示了 Claude Code 命令：%v", tt.Texts())
	}
	if tt.HasText("复制配置") {
		t.Fatalf("关闭时显示了 Cursor 配置：%v", tt.Texts())
	}
	if !tt.HasText("允许本机的 AI 工具读取文库") {
		t.Fatalf("开关文案缺失：%v", tt.Texts())
	}
}

func TestSettingsMCPToggleWritesPref(t *testing.T) {
	a, tt := mcpSettingsTester(t)
	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPEnabled, ""); got != "true" {
		t.Fatalf("打开后 pref = %q", got)
	}
	endpoint := mcpEndpoint()
	if !tt.HasText(endpoint) {
		t.Fatalf("打开后没有地址：%v", tt.Texts())
	}
	if !tt.HasText(mcpCommand(endpoint)) {
		t.Fatalf("打开后没有 Claude Code 命令：%v", tt.Texts())
	}
	if !tt.HasText(mcpCursorConfig(endpoint)) {
		t.Fatalf("打开后没有 Cursor 配置：%v", tt.Texts())
	}

	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPEnabled, ""); got != "false" {
		t.Fatalf("关闭后 pref = %q", got)
	}
	if tt.HasText(endpoint) || tt.HasText("复制命令") || tt.HasText("复制配置") {
		t.Fatalf("关闭后仍然显示连接信息：%v", tt.Texts())
	}
}

func TestSettingsMCPCopy(t *testing.T) {
	a, tt := mcpSettingsTester(t)
	if err := a.st.SetPref(prefMCPEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	endpoint := mcpEndpoint()

	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != endpoint {
		t.Fatalf("复制地址得到 %q", got)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("复制后没有提示：%v", tt.Texts())
	}
	if a.status != "" {
		t.Fatalf("复制提示写到了主窗口状态：%q", a.status)
	}

	if err := tt.Click("复制命令"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != mcpCommand(endpoint) {
		t.Fatalf("复制命令得到 %q", got)
	}

	if err := tt.Click("复制配置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	config := tt.Clipboard()
	if config != mcpCursorConfig(endpoint) {
		t.Fatalf("复制配置得到 %q", config)
	}
	if !strings.Contains(config, "\n  \"mcpServers\": {\n") {
		t.Fatalf("配置没有按原型换行缩进：%q", config)
	}
}

func mcpPost(t *testing.T, url string) (int, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	req, err := http.NewRequest(http.MethodPost, url+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(data)
}

func TestSettingsMCPSwitchGatesConnector(t *testing.T) {
	a, tt := mcpSettingsTester(t)
	libs, err := a.st.Libraries(context.Background())
	if err != nil || len(libs) == 0 {
		t.Fatalf("libraries: %v %d", err, len(libs))
	}
	srv, err := connector.New(connector.Config{
		Store: a.st,
		Prefs: a.st,
		MCP:   mcpserver.NewHandler(mcpserver.NewStoreBackend(a.st, libs[0].ID)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	if code, _ := mcpPost(t, ts.URL); code != http.StatusNotFound {
		t.Fatalf("关闭时 /mcp 返回 %d", code)
	}

	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	code, body := mcpPost(t, ts.URL)
	if code != http.StatusOK || !strings.Contains(body, `"jsonrpc"`) {
		t.Fatalf("打开后 /mcp 返回 %d %q", code, body)
	}

	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if code, _ := mcpPost(t, ts.URL); code != http.StatusNotFound {
		t.Fatalf("再次关闭后 /mcp 返回 %d", code)
	}
}
