package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/mcpserver"
)

func mcpSettingsTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := prefsTestApp(t)
	a.openPluginPage(builtinPluginKey("mcp"))
	tt := ui.NewTester(a.settingsView, 760, 1000)
	tt.Frame()
	return a, tt
}

const mcpPageSwitch = "启用 AI 工具连接"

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
	if !tt.HasText("启用 AI 工具连接") || !tt.HasText("开启") {
		t.Fatalf("关闭时缺少开关或开启按钮：%v", tt.Texts())
	}
}

func TestSettingsMCPToggleWritesPref(t *testing.T) {
	a, tt := mcpSettingsTester(t)
	if err := tt.Click(mcpPageSwitch); err != nil {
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

	if err := tt.Click(mcpPageSwitch); err != nil {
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
	return mcpPostBody(t, url, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
}

func mcpPostBody(t *testing.T, url, body string) (int, string) {
	t.Helper()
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

	if err := tt.Click(mcpPageSwitch); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	code, body := mcpPost(t, ts.URL)
	if code != http.StatusOK || !strings.Contains(body, `"jsonrpc"`) {
		t.Fatalf("打开后 /mcp 返回 %d %q", code, body)
	}

	if err := tt.Click(mcpPageSwitch); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if code, _ := mcpPost(t, ts.URL); code != http.StatusNotFound {
		t.Fatalf("再次关闭后 /mcp 返回 %d", code)
	}
}

func TestSettingsMCPWriteSwitchAndStdioGuide(t *testing.T) {
	a, tt := mcpSettingsTester(t)

	// Hidden when main MCP switch is off.
	if a.st.PrefBool(prefMCPWriteEnabled, false) {
		t.Fatal("mcp.writeEnabled 默认不该为 true")
	}
	if tt.HasText(mcpWriteSwitchText) || tt.HasText(mcpStdioCommand()) {
		t.Fatalf("主开关关闭时不应显示写权限开关或 stdio 指引：%v", tt.Texts())
	}

	// Enable main switch.
	if err := tt.Click(mcpPageSwitch); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if !tt.HasText(mcpWriteSwitchText) {
		t.Fatalf("打开主开关后未显示写权限开关：%v", tt.Texts())
	}
	if !tt.HasText(mcpStdioCommand()) {
		t.Fatalf("打开主开关后未显示 gotero mcp stdio 指引：%v", tt.Texts())
	}

	// Copy stdio command.
	if err := tt.Click("复制 stdio"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != mcpStdioCommand() {
		t.Fatalf("复制 stdio 命令得到 %q, want %q", got, mcpStdioCommand())
	}

	// Toggle write permission switch on and off.
	if err := tt.Click(mcpWriteSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPWriteEnabled, ""); got != "true" {
		t.Fatalf("打开写开关后 pref = %q, want true", got)
	}

	if err := tt.Click(mcpWriteSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPWriteEnabled, ""); got != "false" {
		t.Fatalf("关闭写开关后 pref = %q, want false", got)
	}
}

func TestSettingsMCPWriteGateAndHotReload(t *testing.T) {
	a := testApp(t)
	if err := a.st.SetPref(prefMCPEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	srv, err := connector.New(connector.Config{
		Store: a.st,
		Prefs: a.st,
		MCP:   a.newMCPHandler(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	listToolNames := func() []string {
		t.Helper()
		code, raw := mcpPostBody(t, ts.URL, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
		if code != http.StatusOK {
			t.Fatalf("tools/list status = %d, body = %s", code, raw)
		}
		var resp struct {
			Result struct {
				Tools []struct {
					Name string `json:"name"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			t.Fatalf("decode tools/list: %v (%s)", err, raw)
		}
		names := make([]string, 0, len(resp.Result.Tools))
		for _, tool := range resp.Result.Tools {
			names = append(names, tool.Name)
		}
		return names
	}

	callCreateItem := func(title string) (isErr bool, text string) {
		t.Helper()
		reqBody, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      3,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "create_item",
				"arguments": map[string]any{
					"itemType": "book",
					"title":    title,
				},
			},
		})
		code, raw := mcpPostBody(t, ts.URL, string(reqBody))
		if code != http.StatusOK {
			t.Fatalf("tools/call status = %d, body = %s", code, raw)
		}
		var resp struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			t.Fatalf("decode tools/call: %v (%s)", err, raw)
		}
		var joined strings.Builder
		for _, c := range resp.Result.Content {
			joined.WriteString(c.Text)
		}
		return resp.Result.IsError, joined.String()
	}

	// 1. Default mcp.writeEnabled == false: read-only tools exposed, create_item hidden & rejected.
	toolsRO := listToolNames()
	if !slices.Contains(toolsRO, "search_items") {
		t.Fatalf("read tool search_items missing when writeEnabled=false: %v", toolsRO)
	}
	if slices.Contains(toolsRO, "create_item") || slices.Contains(toolsRO, "erase_items") {
		t.Fatalf("write/destructive tools leaked when writeEnabled=false: %v", toolsRO)
	}

	initialCount := len(a.items)
	isErr, errText := callCreateItem("未授权不应写入")
	if !isErr || !strings.Contains(errText, "mcp.writeEnabled") {
		t.Fatalf("expected create_item rejection when writeEnabled=false, got isError=%v text=%q", isErr, errText)
	}
	a.settle()
	if len(a.items) != initialCount {
		t.Fatalf("a.items changed after rejected create_item: got %d, want %d", len(a.items), initialCount)
	}

	// 2. Enable mcp.writeEnabled via settingsMCP UI switch -> create_item dynamically exposed & triggers GUI hot-reload.
	tt := ui.NewTester(a.settingsMCP, 760, 1000)
	tt.Frame()
	if err := tt.Click(mcpWriteSwitchText); err != nil {
		t.Fatalf("click %q: %v", mcpWriteSwitchText, err)
	}
	tt.Frame()

	toolsRW := listToolNames()
	if !slices.Contains(toolsRW, "create_item") {
		t.Fatalf("create_item not exposed after enabling mcp.writeEnabled: %v", toolsRW)
	}

	isErr, okText := callCreateItem("MCP 写权限热重载新书")
	if isErr {
		t.Fatalf("create_item failed after enabling mcp.writeEnabled: %s", okText)
	}
	a.settle()

	found := false
	for _, row := range a.items {
		if row.Title == "MCP 写权限热重载新书" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("GUI a.items did not hot-reload after /mcp create_item: %+v", a.items)
	}
}

func TestSettingsMCPMountsWhenLibrariesEmpty(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.st.Exec(`DELETE FROM libraries`); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefMCPEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	srv, err := connector.New(connector.Config{
		Store: a.st,
		Prefs: a.st,
		MCP:   a.newMCPHandler(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	code, body := mcpPost(t, ts.URL)
	if code != http.StatusOK || !strings.Contains(body, `"jsonrpc"`) {
		t.Fatalf("empty libraries /mcp initialize = %d %q", code, body)
	}
}
