package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/mcpclients"
	"gotero/internal/mcpserver"
)

func sandboxMCPEnv(t *testing.T) mcpclients.Env {
	t.Helper()
	return mcpclients.Env{
		Home:         t.TempDir(),
		OS:           "darwin",
		Endpoint:     mcpEndpoint(),
		StdioCommand: "/Applications/Gotero.app/Contents/MacOS/gotero",
		StdioArgs:    []string{"mcp"},
	}
}

func mcpSettingsTester(t *testing.T) (*App, *ui.Tester, mcpclients.Env) {
	t.Helper()
	a := prefsTestApp(t)
	env := sandboxMCPEnv(t)
	a.set.mcpEnv = func() mcpclients.Env { return env }
	a.set.pane = paneAdvanced
	tt := ui.NewTester(a.settingsView, 760, 720)
	tt.Frame()
	return a, tt, env
}

func TestSettingsMCPHiddenByDefault(t *testing.T) {
	a, tt, _ := mcpSettingsTester(t)
	if a.st.PrefBool(prefMCPEnabled, false) || a.st.Pref(prefMCPEnabled, "") != "" {
		t.Fatal("mcp.enabled 默认是开的")
	}
	if tt.HasText(mcpEndpoint()) || tt.HasText("HTTP 地址") {
		t.Fatalf("关闭时显示了地址：%v", tt.Texts())
	}
	if tt.HasText(mcpStdioCommand()) || tt.HasText("stdio 命令") {
		t.Fatalf("关闭时显示了 stdio 命令：%v", tt.Texts())
	}
	if tt.HasText("连接 Agent") {
		t.Fatalf("关闭时显示了连接 Agent 入口：%v", tt.Texts())
	}
	if !tt.HasText(mcpSwitchText) {
		t.Fatalf("开关文案缺失：%v", tt.Texts())
	}
}

func TestSettingsMCPToggleAndAgentAgnosticCard(t *testing.T) {
	a, tt, _ := mcpSettingsTester(t)
	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPEnabled, ""); got != "true" {
		t.Fatalf("打开后 pref = %q", got)
	}
	endpoint := mcpEndpoint()
	if !tt.HasText(endpoint) || !tt.HasText("HTTP 地址") {
		t.Fatalf("打开后缺少 HTTP 地址：%v", tt.Texts())
	}
	if !tt.HasText(mcpStdioCommand()) || !tt.HasText("stdio 命令") {
		t.Fatalf("打开后缺少 stdio 命令：%v", tt.Texts())
	}
	if !tt.HasText("连接 Agent") {
		t.Fatalf("打开后缺少连接 Agent 入口：%v", tt.Texts())
	}
	// Agent-specific commands/JSON blocks must no longer be hardcoded inline on the card.
	for _, legacy := range []string{"claude mcp add", "Cursor（放进 mcp.json）", "复制命令"} {
		if tt.HasText(legacy) {
			t.Fatalf("主卡片仍残留硬编码 Agent 文案 %q：%v", legacy, tt.Texts())
		}
	}

	if err := tt.Click(mcpSwitchText); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefMCPEnabled, ""); got != "false" {
		t.Fatalf("关闭后 pref = %q", got)
	}
	if tt.HasText(endpoint) || tt.HasText(mcpStdioCommand()) || tt.HasText("连接 Agent") {
		t.Fatalf("关闭后仍然显示连接信息：%v", tt.Texts())
	}
}

func TestSettingsMCPCopyHTTPAndStdio(t *testing.T) {
	a, tt, _ := mcpSettingsTester(t)
	if err := a.st.SetPref(prefMCPEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	endpoint := mcpEndpoint()

	if err := tt.Click("复制 HTTP 地址"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != endpoint {
		t.Fatalf("复制 HTTP 地址得到 %q, want %q", got, endpoint)
	}
	if !tt.HasText("已复制") {
		t.Fatalf("复制后没有提示：%v", tt.Texts())
	}
	if a.status != "" {
		t.Fatalf("复制提示写到了主窗口状态：%q", a.status)
	}

	if err := tt.Click("复制 stdio 命令"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != mcpStdioCommand() {
		t.Fatalf("复制 stdio 命令得到 %q, want %q", got, mcpStdioCommand())
	}
}

func TestSettingsMCPModalConnectReenterAndOtherApps(t *testing.T) {
	a, tt, env := mcpSettingsTester(t)
	// Seed installed local agents in sandbox home: Claude Code, Codex, Claude Desktop.
	if err := os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.Home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.Home, "Library", "Application Support", "Claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefMCPEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Open modal.
	if err := tt.Click("连接 Agent"); err != nil {
		t.Fatalf("click 连接 Agent: %v", err)
	}
	tt.Frame()
	if !a.set.mcpModalOpen {
		t.Fatal("弹窗未打开")
	}
	for _, want := range []string{"连接 AI 工具", "Claude Code", "Codex", "Claude Desktop", "全部连接"} {
		if !tt.HasText(want) {
			t.Fatalf("弹窗缺少 %q：%v", want, tt.Texts())
		}
	}

	// Toggle Claude Code on.
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("toggle Claude Code: %v", err)
	}
	tt.Frame()
	raw, err := os.ReadFile(filepath.Join(env.Home, ".claude.json"))
	if err != nil {
		t.Fatalf("expected ~/.claude.json written: %v", err)
	}
	if !strings.Contains(string(raw), mcpEndpoint()) {
		t.Fatalf("~/.claude.json missing endpoint: %s", raw)
	}

	// Connect remaining via 全部连接.
	if err := tt.Click("全部连接"); err != nil {
		t.Fatalf("click 全部连接: %v", err)
	}
	tt.Frame()
	codexRaw, err := os.ReadFile(filepath.Join(env.Home, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("expected ~/.codex/config.toml written: %v", err)
	}
	if !strings.Contains(string(codexRaw), "[mcp_servers.gotero]") {
		t.Fatalf("codex config missing gotero: %s", codexRaw)
	}
	cdRaw, err := os.ReadFile(filepath.Join(env.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json"))
	if err != nil {
		t.Fatalf("expected claude_desktop_config.json written: %v", err)
	}
	if !strings.Contains(string(cdRaw), env.StdioCommand) {
		t.Fatalf("claude desktop config missing stdio command: %s", cdRaw)
	}

	// Switch to 其他应用 tab and copy TOML snippet.
	if err := tt.Click("其他应用"); err != nil {
		t.Fatalf("switch to 其他应用: %v", err)
	}
	tt.Frame()
	if err := tt.Click("复制 TOML 配置"); err != nil {
		t.Fatalf("click 复制 TOML 配置: %v", err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "[mcp_servers.gotero]") {
		t.Fatalf("TOML snippet clipboard = %q", got)
	}

	// Close modal.
	if err := tt.Click("完成"); err != nil {
		t.Fatalf("click 完成: %v", err)
	}
	tt.Frame()
	if a.set.mcpModalOpen {
		t.Fatal("点击完成后弹窗未关闭")
	}
	// Badge on main card shows live connected count "3".
	if !tt.HasText("3") {
		t.Fatalf("主卡片未显示已连接数量 3：%v", tt.Texts())
	}

	// Re-enter modal repeatedly and disconnect Claude Code.
	if err := tt.Click("连接 Agent"); err != nil {
		t.Fatalf("re-enter 连接 Agent: %v", err)
	}
	tt.Frame()
	if !a.set.mcpModalOpen || a.set.mcpModalTab != 0 {
		t.Fatalf("二次进入状态异常: open=%v tab=%d", a.set.mcpModalOpen, a.set.mcpModalTab)
	}
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("disconnect Claude Code: %v", err)
	}
	tt.Frame()
	rawAfter, _ := os.ReadFile(filepath.Join(env.Home, ".claude.json"))
	if strings.Contains(string(rawAfter), `"gotero"`) {
		t.Fatalf("关闭开关后 ~/.claude.json 仍残留 gotero: %s", rawAfter)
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
	a, tt, _ := mcpSettingsTester(t)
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

func TestSettingsMCPWriteSwitchAndStdioGuide(t *testing.T) {
	a := prefsTestApp(t)
	env := sandboxMCPEnv(t)
	a.set.mcpEnv = func() mcpclients.Env { return env }
	tt := ui.NewTester(a.settingsMCP, 760, 1000)
	tt.Frame()

	// Hidden when main MCP switch is off.
	if a.st.PrefBool(prefMCPWriteEnabled, false) {
		t.Fatal("mcp.writeEnabled 默认不该为 true")
	}
	if tt.HasText(mcpWriteSwitchText) || tt.HasText(mcpStdioCommand()) {
		t.Fatalf("主开关关闭时不应显示写权限开关或 stdio 指引：%v", tt.Texts())
	}

	// Enable main switch.
	if err := tt.Click(mcpSwitchText); err != nil {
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
	if err := tt.Click("复制 stdio 命令"); err != nil {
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
	env := sandboxMCPEnv(t)
	a.set.mcpEnv = func() mcpclients.Env { return env }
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

func TestSettingsMCPVisualShots(t *testing.T) {
	outDir := os.Getenv("GOTERO_MCP_SHOTS")
	if outDir == "" {
		t.Skip("set GOTERO_MCP_SHOTS=<dir> to write MCP settings verification screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := prefsTestApp(t)
	env := sandboxMCPEnv(t)
	_ = os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(env.Home, ".codex"), 0o755)
	_ = os.MkdirAll(filepath.Join(env.Home, ".cursor"), 0o755)
	_ = os.MkdirAll(filepath.Join(env.Home, "Library", "Application Support", "Claude"), 0o755)
	_ = mcpclients.Connect(env, "claude")
	_ = mcpclients.Connect(env, "codex")
	a.set.mcpEnv = func() mcpclients.Env { return env }
	a.set.pane = paneAdvanced
	_ = a.st.SetPref(prefMCPEnabled, "true")
	_ = a.st.SetPref(prefMCPWriteEnabled, "true")

	tt := uxNewTester(a.settingsView, 760, 680)
	tt.Frame()
	tt.Frame()
	uxWriteShot(t, tt, outDir, "mcp-01-card.png")

	if err := tt.Click("连接 Agent"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	uxWriteShot(t, tt, outDir, "mcp-02-modal-agents.png")

	if err := tt.Click("其他应用"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	uxWriteShot(t, tt, outDir, "mcp-03-modal-other.png")
}
