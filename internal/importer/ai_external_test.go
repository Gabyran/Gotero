package importer

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

func TestMain(m *testing.M) {
	externalAIHome = func() (string, error) { return "", nil }
	os.Exit(m.Run())
}

func writeCCSwitchDB(t *testing.T, dir string, rows [][4]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(dir, "cc-switch.db"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Execute(ctx, `CREATE TABLE providers (id TEXT NOT NULL, app_type TEXT NOT NULL, name TEXT NOT NULL, settings_config TEXT NOT NULL, created_at INTEGER, sort_index INTEGER, PRIMARY KEY (id, app_type))`); err != nil {
		t.Fatal(err)
	}
	for i, r := range rows {
		if _, err := db.Execute(ctx, `INSERT INTO providers (id, app_type, name, settings_config, created_at) VALUES (?, ?, ?, ?, ?)`, r[0], r[1], r[2], r[3], i); err != nil {
			t.Fatal(err)
		}
	}
}

func ccRows() [][4]string {
	return [][4]string{
		{"p1", "claude", "PackyCode", `{"env":{"ANTHROPIC_AUTH_TOKEN":"sk-cc-claude","ANTHROPIC_BASE_URL":"https://relay.example.com","ANTHROPIC_DEFAULT_OPUS_MODEL":"claude-opus-4-6[1m]","ANTHROPIC_DEFAULT_SONNET_MODEL":"claude-sonnet-4-6"},"model":"opus[1m]"}`},
		{"claude-official", "claude", "Claude Official", `{"env":{}}`},
		{"x1", "codex", "Relay", `{"auth":{"auth_mode":"chatgpt","OPENAI_API_KEY":null},"config":"model_provider = \"custom\"\nmodel = \"gpt-5.4\"\n[model_providers.custom]\nname = \"custom\"\nwire_api = \"responses\"\nbase_url = \"https://codex.example.com/v1\"\nexperimental_bearer_token = \"sk-cc-bearer\"\n","modelCatalog":{"models":[{"model":"gpt-5.4"},{"model":"gpt-5.4-mini"}]}}`},
		{"x2", "codex", "OpenAI Official", `{"auth":{"auth_mode":"chatgpt","OPENAI_API_KEY":null,"tokens":{"access_token":"tok"}},"config":"model = \"gpt-5.5\"\n"}`},
		{"x3", "codex", "Local", `{"auth":{},"config":"model_provider = \"cpa\"\nmodel = \"gpt-5.4\"\n[model_providers.cpa]\nwire_api = \"chat\"\nbase_url = \"http://127.0.0.1:8317/v1\"\n"}`},
		{"g1", "gemini", "PackyCode", `{"env":{"GEMINI_API_KEY":"g-cc","GEMINI_MODEL":"gemini-3-pro","GOOGLE_GEMINI_BASE_URL":"https://relay.example.com"}}`},
		{"g2", "gemini", "Google", `{"env":{"GEMINI_API_KEY":"g-cc2","GEMINI_MODEL":"gemini-2.5-pro"}}`},
		{"minimax", "openclaw", "MiniMax", `{"api":"openai-completions","apiKey":"sk-cc-mm","baseUrl":"https://api.minimaxi.com/v1","models":[{"id":"MiniMax-M2.5"}]}`},
		{"moonshot", "pi", "moonshot", `{"baseUrl":"https://api.moonshot.cn/v1","api":"anthropic-messages","apiKey":"sk-cc-moon","models":[{"id":"kimi-k2.5"}]}`},
		{"oc", "opencode", "OC", `{"npm":"@ai-sdk/openai-compatible","options":{"baseURL":"https://oc.example.com/v1","apiKey":"sk-cc-oc"},"models":{"m-oc":{"name":"M"}}}`},
		{"dup", "openclaw", "Same", `{"api":"openai-completions","apiKey":"sk-cc-mm","baseUrl":"https://api.minimaxi.com/v1/","models":[{"id":"MiniMax-M3"}]}`},
	}
}

func TestReadCCSwitchMapsEveryAppAndSkipsSignIns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".cc-switch")
	writeCCSwitchDB(t, dir, ccRows())
	before, _ := os.ReadFile(filepath.Join(dir, "cc-switch.db"))
	x, ok := readCCSwitch(dir)
	if !ok {
		t.Fatal("没读出来")
	}
	after, _ := os.ReadFile(filepath.Join(dir, "cc-switch.db"))
	if string(before) != string(after) {
		t.Fatal("不该改 CC Switch 的库")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("CC Switch 目录里多了文件：%v", entries)
	}
	byName := map[string]aichat.Provider{}
	for _, p := range x.Providers {
		byName[p.Name] = p
	}
	check := func(name string, proto aichat.Protocol, base string, models ...string) {
		t.Helper()
		p, ok := byName[name]
		if !ok {
			t.Fatalf("缺 %s：%v", name, byName)
		}
		if p.Protocol != proto || p.BaseURL != base || strings.Join(p.Models, ",") != strings.Join(models, ",") || !strings.HasPrefix(p.ID, "ccswitch-") {
			t.Errorf("%s = %+v", name, p)
		}
	}
	check("PackyCode · Claude", aichat.ProtocolAnthropic, "https://relay.example.com", "claude-opus-4-6", "claude-sonnet-4-6")
	check("Relay · Codex", aichat.ProtocolResponses, "https://codex.example.com/v1", "gpt-5.4", "gpt-5.4-mini")
	check("Local · Codex", aichat.ProtocolChat, "http://127.0.0.1:8317/v1", "gpt-5.4")
	check("Google · Gemini", aichat.ProtocolChat, geminiOpenAIBase, "gemini-2.5-pro")
	check("MiniMax · OpenClaw", aichat.ProtocolChat, "https://api.minimaxi.com/v1", "MiniMax-M2.5", "MiniMax-M3")
	check("moonshot · Pi", aichat.ProtocolAnthropic, "https://api.moonshot.cn/v1", "kimi-k2.5")
	check("OC · OpenCode", aichat.ProtocolChat, "https://oc.example.com/v1", "m-oc")
	if byName["Relay · Codex"].Key != "sk-cc-bearer" {
		t.Error("Codex 的 bearer token 应当当密钥用")
	}
	if len(x.Providers) != 7 {
		t.Errorf("providers = %d", len(x.Providers))
	}
	notes := strings.Join(x.Notes, "\n")
	for _, w := range []string{"Claude Official（Claude）", "OpenAI Official（Codex）", "PackyCode（Gemini） 走 Gemini 原生接口"} {
		if !strings.Contains(notes, w) {
			t.Errorf("notes 缺 %q:\n%s", w, notes)
		}
	}
}

func TestReadCCSwitchOldConfigJSON(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"version":2,"claude":{"providers":{"a":{"id":"a","name":"Kimi","settingsConfig":{"env":{"ANTHROPIC_AUTH_TOKEN":"k","ANTHROPIC_BASE_URL":"https://api.kimi.com/coding/","ANTHROPIC_MODEL":"K2"}}}},"current":"a"}}`), 0o644)
	x, ok := readCCSwitch(dir)
	if !ok || len(x.Providers) != 1 || x.Providers[0].BaseURL != "https://api.kimi.com/coding" || x.Providers[0].Models[0] != "K2" {
		t.Fatalf("%+v %v", x, ok)
	}
}

func magpieHome(t *testing.T, addr string) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "magpie")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	gw, _ := json.Marshal(map[string]any{"addr": addr, "pid": 1})
	os.WriteFile(filepath.Join(dir, "gateway.json"), gw, 0o600)
	os.WriteFile(filepath.Join(dir, "providers.json"), []byte(`{"providers":[
		{"id":"qwen-cn","name":"Qwen","key":"sk-mag-q","chat":"https://dashscope.aliyuncs.com/compatible-mode/v1","models":["qwen4-max"]},
		{"id":"axis","key":"sk-mag-a","responses":"https://axis.yoga","models":["gpt-6"],"off":true},
		{"id":"workbuddy","key":"","models":["deepseek"]},
		{"id":"floodgate","key":"sk-x","chat":"http://localhost:11211/api/openai/v1","models":["glm-53:latest"]}
	],"groups":[{"id":"auto-ds","members":["qwen-cn/qwen4-max"]},{"id":"auto-hidden","members":null,"hidden":true}],"groupOrder":["auto-ds","auto-hidden"]}`), 0o600)
	return home
}

func TestReadMagpieUsesGatewayModelsWhenRunning(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"object":"list","data":[{"id":"auto/deepseek-v4.1-flash"},{"id":"claude/claude-opus-5-5"},{"id":"qwen-cn/qwen4-max"}]}`))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	x, ok := readMagpie(magpieHome(t, "0.0.0.0:"+port))
	if !ok || len(x.Providers) != 1 {
		t.Fatalf("%+v %v", x, ok)
	}
	p := x.Providers[0]
	if p.ID != "magpie" || p.BaseURL != "http://127.0.0.1:"+port+"/v1" || p.Protocol != aichat.ProtocolChat || strings.Join(p.Models, ",") != "auto/deepseek-v4.1-flash,claude/claude-opus-5-5,qwen-cn/qwen4-max" {
		t.Fatalf("%+v", p)
	}
	if strings.Contains(p.Key, "sk-mag") || len(x.Notes) != 1 {
		t.Fatalf("key/notes = %q %v", p.Key, x.Notes)
	}
}

func TestReadMagpieFallsBackToConfigWhenGatewayDown(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	x, ok := readMagpie(magpieHome(t, addr))
	if !ok {
		t.Fatal("没读出来")
	}
	if got := strings.Join(x.Providers[0].Models, ","); got != "group/auto-ds,qwen-cn/qwen4-max,floodgate/glm-53:latest" {
		t.Fatalf("models = %s", got)
	}
	if !strings.Contains(strings.Join(x.Notes, ""), "magpie 没开") {
		t.Fatalf("notes = %v", x.Notes)
	}
	if _, ok := readMagpie(t.TempDir()); ok {
		t.Fatal("没装 magpie 不该有结果")
	}
}

func TestExternalSourcesAreOnlyListedNotMerged(t *testing.T) {
	home := magpieHome(t, "127.0.0.1:1")
	writeCCSwitchDB(t, filepath.Join(home, ".cc-switch"), ccRows())
	externalAIHome = func() (string, error) { return home, nil }
	defer func() { externalAIHome = func() (string, error) { return "", nil } }()

	c := collectMappedPrefs(aiTestPrefs())
	for _, p := range aichat.ParseProviders(c.byTarget[aichat.PrefProviders].Value) {
		if p.ID == "magpie" || strings.HasPrefix(p.ID, "ccswitch-") {
			t.Fatalf("没勾选就并进来了：%s", p.ID)
		}
	}
	srcs := DetectExternalAI()
	if len(srcs) != 2 || srcs[0].ID != "magpie" || srcs[1].ID != "cc-switch" {
		t.Fatalf("detect = %+v", srcs)
	}
}

func TestMigrateMergesOnlyPickedExternalProviders(t *testing.T) {
	zoteroDir := fakeZotero(t)
	before := snapshotDir(t, zoteroDir)
	ccDir := filepath.Join(t.TempDir(), ".cc-switch")
	writeCCSwitchDB(t, ccDir, ccRows())
	cc, ok := readCCSwitch(ccDir)
	if !ok {
		t.Fatal("没读出来")
	}
	var picked []aichat.Provider
	for _, p := range cc.Providers {
		if p.Name == "PackyCode · Claude" || p.Name == "MiniMax · OpenClaw" {
			picked = append(picked, p)
		}
	}
	cc.Providers = picked

	dst := filepath.Join(t.TempDir(), "gotero")
	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: zoteroDir, DataDir: dst, Replace: true, ExternalAI: []ExternalAISource{cc}})
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshotUnchanged(t, "zoteroDir", before, snapshotDir(t, zoteroDir))
	if res.ImportedExternalAI != 2 {
		t.Fatalf("ImportedExternalAI = %d", res.ImportedExternalAI)
	}
	db, err := store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	ps := aichat.ParseProviders(db.Pref(aichat.PrefProviders, ""))
	if len(ps) != 2 || ps[0].Name != "PackyCode · Claude" || ps[0].Key != "sk-cc-claude" {
		t.Fatalf("providers = %+v", ps)
	}
	if db.Pref(aichat.PrefDefault, "") != aichat.Selection(ps[0].ID, "claude-opus-4-6") {
		t.Fatalf("default = %q", db.Pref(aichat.PrefDefault, ""))
	}
	if n, err := ApplyExternalAI(db, []ExternalAISource{cc}); err != nil || n != 0 {
		t.Fatalf("再并一次不该重复：%d %v", n, err)
	}
	db.Close()

	var r *PluginReceipt
	for i := range res.Receipts {
		if res.Receipts[i].ID == "cc-switch" {
			r = &res.Receipts[i]
		}
	}
	if r == nil || r.Route != RouteBuiltin || !strings.Contains(strings.Join(r.Carried, ""), "模型配置 2 组") {
		t.Fatalf("receipts = %+v", res.Receipts)
	}
	for _, secret := range []string{"sk-cc", "g-cc"} {
		if strings.Contains(r.Reason+strings.Join(r.Carried, "")+strings.Join(r.Notes, ""), secret) {
			t.Fatalf("回执漏了密钥 %q", secret)
		}
	}

	plain, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: zoteroDir, DataDir: filepath.Join(t.TempDir(), "g2"), Replace: true})
	if err != nil || plain.ImportedExternalAI != 0 {
		t.Fatalf("没勾选也并了：%d %v", plain.ImportedExternalAI, err)
	}
}
