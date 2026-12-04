package importer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/egoist/mygo/plugins/sqlite"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

var externalAIHome = os.UserHomeDir

var magpieHTTP = &http.Client{Timeout: 2 * time.Second}

type ExternalAISource struct {
	ID        string
	Name      string
	Providers []aichat.Provider
	Notes     []string
	Skipped   []ExternalAISkip
	Offline   bool
}

type ExternalAISkip struct {
	Names  []string
	Reason string
}

func (x ExternalAISource) SkippedCount() int {
	n := 0
	for _, s := range x.Skipped {
		n += len(s.Names)
	}
	return n
}

func DetectExternalAI() []ExternalAISource {
	home, err := externalAIHome()
	if err != nil || home == "" {
		return nil
	}
	var out []ExternalAISource
	if x, ok := readMagpie(home); ok {
		out = append(out, x)
	}
	if x, ok := readCCSwitch(filepath.Join(home, ".cc-switch")); ok {
		out = append(out, x)
	}
	return out
}

func ApplyExternalAI(db *store.Store, picked []ExternalAISource) (int, error) {
	ps := aichat.ParseProviders(db.Pref(aichat.PrefProviders, ""))
	n := len(ps)
	for _, src := range picked {
		for _, p := range src.Providers {
			if !p.Usable() {
				continue
			}
			ps = mergeAIProvider(ps, p)
		}
	}
	added := len(ps) - n
	if added == 0 {
		return 0, nil
	}
	if err := db.SetPref(aichat.PrefProviders, aichat.EncodeProviders(ps)); err != nil {
		return 0, err
	}
	if _, _, ok := aichat.Resolve(ps, db.Pref(aichat.PrefDefault, "")); ok && strings.TrimSpace(db.Pref(aichat.PrefDefault, "")) != "" {
		return added, nil
	}
	p, m, _ := aichat.Resolve(ps, "")
	return added, db.SetPref(aichat.PrefDefault, aichat.Selection(p.ID, m))
}

func ExternalAIReceipts(picked []ExternalAISource) []PluginReceipt {
	var out []PluginReceipt
	for _, src := range picked {
		if len(src.Providers) == 0 {
			continue
		}
		r := PluginReceipt{ID: src.ID, Name: src.Name, Family: src.ID, Route: RouteBuiltin, Reason: "不是 Zotero 插件，是你勾选的本机模型配置"}
		if src.ID == "magpie" {
			r.Carried = append(r.Carried, fmt.Sprintf("经 magpie 网关用它的 %d 个模型", len(src.Providers[0].Models)))
		} else {
			r.Carried = append(r.Carried, fmt.Sprintf("模型配置 %d 组并进 AI 问答", len(src.Providers)))
		}
		r.Notes = append(r.Notes, src.Notes...)
		out = append(out, r)
	}
	return out
}

var ccAppLabel = map[string]string{
	"claude": "Claude", "codex": "Codex", "gemini": "Gemini", "openclaw": "OpenClaw", "opencode": "OpenCode", "pi": "Pi", "hermes": "Hermes", "grokbuild": "Grok",
}

type ccProvider struct {
	id, app, name string
	cfg           map[string]any
}

func readCCSwitch(dir string) (ExternalAISource, bool) {
	rows, ok := ccSwitchFromDB(filepath.Join(dir, "cc-switch.db"))
	if !ok {
		rows, ok = ccSwitchFromJSON(filepath.Join(dir, "config.json"))
	}
	if !ok {
		return ExternalAISource{}, false
	}
	x := ExternalAISource{ID: "cc-switch", Name: "CC Switch"}
	var signIn, native, noModel []string
	for _, r := range rows {
		label := ccAppLabel[r.app]
		if label == "" {
			label = r.app
		}
		display := strings.TrimSpace(r.name)
		if display == "" {
			display = r.id
		}
		p, why := ccSwitchProvider(r)
		switch why {
		case "":
			p.ID = "ccswitch-" + r.app + "-" + shortID(r.id)
			p.Name = display + " · " + label
			x.Providers = mergeAIProvider(x.Providers, p)
		case "signin":
			signIn = append(signIn, display+"（"+label+"）")
		case "native":
			native = append(native, display+"（"+label+"）")
		case "model":
			noModel = append(noModel, display+"（"+label+"）")
		}
	}
	if len(x.Providers) == 0 && len(signIn)+len(native)+len(noModel) == 0 {
		return ExternalAISource{}, false
	}
	if len(signIn) > 0 {
		x.Notes = append(x.Notes, strings.Join(signIn, "、")+" 是账号登录，没有密钥可搬")
		x.Skipped = append(x.Skipped, ExternalAISkip{signIn, "账号登录，没有密钥"})
	}
	if len(native) > 0 {
		x.Notes = append(x.Notes, strings.Join(native, "、")+" 走 Gemini 原生接口，AI 问答还接不了")
		x.Skipped = append(x.Skipped, ExternalAISkip{native, "走 Gemini 原生接口，还接不了"})
	}
	if len(noModel) > 0 {
		x.Notes = append(x.Notes, strings.Join(noModel, "、")+" 没写模型名，没搬")
		x.Skipped = append(x.Skipped, ExternalAISkip{noModel, "没写模型名"})
	}
	return x, true
}

func shortID(id string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(id) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
		if b.Len() >= 8 {
			break
		}
	}
	if b.Len() == 0 {
		return fmt.Sprintf("%x", len(id))
	}
	return b.String()
}

func ccSwitchFromDB(path string) ([]ccProvider, bool) {
	if _, err := os.Stat(path); err != nil {
		return nil, false
	}
	tmp, err := os.MkdirTemp("", "gotero-ccswitch-")
	if err != nil {
		return nil, false
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "cc-switch.db")
	if copyFile(path, copyPath) != nil {
		return nil, false
	}
	for _, suf := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suf); err == nil {
			_ = copyFile(path+suf, copyPath+suf)
		}
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, copyPath, sqlite.OpenOptions{BusyTimeout: 5 * time.Second})
	if err != nil {
		return nil, false
	}
	defer db.Close()
	res, err := db.Query(ctx, `SELECT id, app_type, name, settings_config FROM providers ORDER BY app_type, COALESCE(sort_index, 999999), created_at`)
	if err != nil {
		return nil, false
	}
	var out []ccProvider
	for _, v := range res.Values {
		if len(v) < 4 {
			continue
		}
		var cfg map[string]any
		if json.Unmarshal([]byte(sqlText(v[3])), &cfg) != nil {
			continue
		}
		out = append(out, ccProvider{id: sqlText(v[0]), app: sqlText(v[1]), name: sqlText(v[2]), cfg: cfg})
	}
	return out, true
}

func sqlText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

func ccSwitchFromJSON(path string) ([]ccProvider, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var top map[string]any
	if json.Unmarshal(raw, &top) != nil {
		return nil, false
	}
	var out []ccProvider
	add := func(app string, providers any) {
		m, _ := providers.(map[string]any)
		for id, v := range m {
			pm, _ := v.(map[string]any)
			cfg, _ := pm["settingsConfig"].(map[string]any)
			if cfg == nil {
				continue
			}
			name, _ := pm["name"].(string)
			out = append(out, ccProvider{id: id, app: app, name: name, cfg: cfg})
		}
	}
	if ps, ok := top["providers"]; ok {
		add("claude", ps)
	}
	for app, v := range top {
		if m, ok := v.(map[string]any); ok {
			if ps, ok := m["providers"]; ok {
				add(app, ps)
			}
		}
	}
	return out, len(out) > 0
}

func mstr(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}

func mmap(m map[string]any, k string) map[string]any {
	v, _ := m[k].(map[string]any)
	return v
}

var modelSuffix = regexp.MustCompile(`\[[^\]]*\]$`)

func addModel(ms []string, m string) []string {
	m = strings.TrimSpace(modelSuffix.ReplaceAllString(strings.TrimSpace(m), ""))
	if m == "" {
		return ms
	}
	for _, have := range ms {
		if have == m {
			return ms
		}
	}
	return append(ms, m)
}

func keyedOrLocal(p aichat.Provider) bool {
	return strings.TrimSpace(p.Key) != "" || isLoopbackURL(p.BaseURL)
}

func ccSwitchProvider(r ccProvider) (aichat.Provider, string) {
	switch r.app {
	case "claude":
		return ccClaude(r.cfg)
	case "codex":
		return ccCodex(r.cfg)
	case "gemini":
		return ccGemini(r.cfg)
	}
	return ccGeneric(r.cfg)
}

func ccClaude(cfg map[string]any) (aichat.Provider, string) {
	env := mmap(cfg, "env")
	key := mstr(env, "ANTHROPIC_AUTH_TOKEN")
	if key == "" {
		key = mstr(env, "ANTHROPIC_API_KEY")
	}
	base := mstr(env, "ANTHROPIC_BASE_URL")
	if key == "" {
		return aichat.Provider{}, "signin"
	}
	if base == "" {
		base = "https://api.anthropic.com"
	}
	var ms []string
	for _, k := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "ANTHROPIC_SMALL_FAST_MODEL"} {
		ms = addModel(ms, mstr(env, k))
	}
	if len(ms) == 0 || !httpURL(base) {
		return aichat.Provider{}, "model"
	}
	return aichat.Provider{BaseURL: strings.TrimRight(base, "/"), Key: key, Protocol: aichat.ProtocolAnthropic, Models: ms}, ""
}

type codexConfig struct {
	Model          string `toml:"model"`
	ModelProvider  string `toml:"model_provider"`
	ModelProviders map[string]struct {
		BaseURL     string `toml:"base_url"`
		WireAPI     string `toml:"wire_api"`
		BearerToken string `toml:"experimental_bearer_token"`
		EnvKey      string `toml:"env_key"`
	} `toml:"model_providers"`
}

func ccCodex(cfg map[string]any) (aichat.Provider, string) {
	auth := mmap(cfg, "auth")
	var cc codexConfig
	if s := mstr(cfg, "config"); s != "" {
		_, _ = toml.Decode(s, &cc)
	}
	base, wire, key := "https://api.openai.com/v1", "responses", mstr(auth, "OPENAI_API_KEY")
	if mp, ok := cc.ModelProviders[cc.ModelProvider]; ok && cc.ModelProvider != "" && cc.ModelProvider != "openai" {
		if strings.TrimSpace(mp.BaseURL) != "" {
			base = strings.TrimSpace(mp.BaseURL)
		}
		if mp.WireAPI != "" {
			wire = mp.WireAPI
		}
		if t := strings.TrimSpace(mp.BearerToken); t != "" {
			key = t
		}
	}
	p := aichat.Provider{BaseURL: strings.TrimRight(base, "/"), Key: key, Protocol: aichat.ProtocolResponses}
	if wire == "chat" {
		p.Protocol = aichat.ProtocolChat
	}
	if !httpURL(p.BaseURL) || !keyedOrLocal(p) {
		return aichat.Provider{}, "signin"
	}
	p.Models = addModel(nil, cc.Model)
	if cat := mmap(cfg, "modelCatalog"); cat != nil {
		list, _ := cat["models"].([]any)
		for _, v := range list {
			if m, ok := v.(map[string]any); ok {
				p.Models = addModel(p.Models, mstr(m, "model"))
			}
		}
	}
	if len(p.Models) == 0 {
		return aichat.Provider{}, "model"
	}
	return p, ""
}

func ccGemini(cfg map[string]any) (aichat.Provider, string) {
	env := mmap(cfg, "env")
	key := mstr(env, "GEMINI_API_KEY")
	if key == "" {
		key = mstr(env, "GOOGLE_API_KEY")
	}
	if key == "" {
		return aichat.Provider{}, "signin"
	}
	base := mstr(env, "GOOGLE_GEMINI_BASE_URL")
	if base != "" && !strings.Contains(strings.ToLower(base), "generativelanguage.googleapis.com") {
		return aichat.Provider{}, "native"
	}
	ms := addModel(nil, mstr(env, "GEMINI_MODEL"))
	if len(ms) == 0 {
		return aichat.Provider{}, "model"
	}
	return aichat.Provider{BaseURL: geminiOpenAIBase, Key: key, Protocol: aichat.ProtocolChat, Models: ms}, ""
}

func ccGeneric(cfg map[string]any) (aichat.Provider, string) {
	base, key, api := mstr(cfg, "baseUrl"), mstr(cfg, "apiKey"), mstr(cfg, "api")
	var ms []string
	switch list := cfg["models"].(type) {
	case []any:
		for _, v := range list {
			if m, ok := v.(map[string]any); ok {
				ms = addModel(ms, mstr(m, "id"))
			}
		}
	case map[string]any:
		for id := range list {
			ms = addModel(ms, id)
		}
	}
	if opts := mmap(cfg, "options"); opts != nil {
		if base == "" {
			base = mstr(opts, "baseURL")
		}
		if key == "" {
			key = mstr(opts, "apiKey")
		}
		npm := mstr(cfg, "npm")
		switch {
		case strings.Contains(npm, "anthropic"):
			api = "anthropic-messages"
		case npm == "@ai-sdk/openai":
			api = "openai-responses"
		default:
			api = "openai-completions"
		}
	}
	p := aichat.Provider{BaseURL: strings.TrimRight(base, "/"), Key: key, Protocol: aichat.ProtocolChat, Models: ms}
	switch {
	case strings.Contains(api, "anthropic"):
		p.Protocol = aichat.ProtocolAnthropic
	case strings.Contains(api, "responses"):
		p.Protocol = aichat.ProtocolResponses
	case strings.Contains(api, "google") || strings.Contains(api, "gemini"):
		if !strings.Contains(strings.ToLower(base), "generativelanguage.googleapis.com") {
			return aichat.Provider{}, "native"
		}
		p.BaseURL = geminiOpenAIBase
	}
	if !httpURL(p.BaseURL) || !keyedOrLocal(p) {
		return aichat.Provider{}, "signin"
	}
	if len(ms) == 0 {
		return aichat.Provider{}, "model"
	}
	return p, ""
}

type magpieProviders struct {
	Providers []struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Key    string   `json:"key"`
		Chat   string   `json:"chat"`
		Resp   string   `json:"responses"`
		Anth   string   `json:"anthropic"`
		Models []string `json:"models"`
		Off    bool     `json:"off"`
	} `json:"providers"`
	Groups []struct {
		ID      string   `json:"id"`
		Members []string `json:"members"`
		Hidden  bool     `json:"hidden"`
	} `json:"groups"`
	GroupOrder []string `json:"groupOrder"`
}

func magpieDir(home string) string {
	cands := []string{filepath.Join(home, ".config", "magpie")}
	if d, err := os.UserConfigDir(); err == nil {
		cands = append(cands, filepath.Join(d, "magpie"))
	}
	for _, d := range cands {
		if _, err := os.Stat(filepath.Join(d, "providers.json")); err == nil {
			return d
		}
		if _, err := os.Stat(filepath.Join(d, "gateway.json")); err == nil {
			return d
		}
	}
	return ""
}

func readMagpie(home string) (ExternalAISource, bool) {
	dir := magpieDir(home)
	if dir == "" {
		return ExternalAISource{}, false
	}
	addr := "127.0.0.1:3425"
	if raw, err := os.ReadFile(filepath.Join(dir, "gateway.json")); err == nil {
		var g struct {
			Addr string `json:"addr"`
		}
		if json.Unmarshal(raw, &g) == nil && g.Addr != "" {
			if _, port, err := net.SplitHostPort(g.Addr); err == nil {
				addr = "127.0.0.1:" + port
			}
		}
	}
	base := "http://" + addr + "/v1"
	x := ExternalAISource{ID: "magpie", Name: "magpie"}
	models, live := magpieLiveModels(base)
	if !live {
		models = magpieConfiguredModels(dir)
	}
	if len(models) == 0 {
		return ExternalAISource{}, false
	}
	x.Providers = []aichat.Provider{{ID: "magpie", Name: "magpie", BaseURL: base, Key: "magpie", Protocol: aichat.ProtocolChat, Models: models}}
	x.Notes = append(x.Notes, "问答通过本机的 magpie 网关走，magpie 要开着；加服务、换密钥都在 magpie 里做")
	if !live {
		x.Offline = true
		x.Notes = append(x.Notes, "迁移时 magpie 没开，模型列表按它的配置抄的，账号登录的那些（Claude 订阅等）没列进来")
	}
	return x, true
}

func magpieLiveModels(base string) ([]string, bool) {
	if !isLoopbackURL(base) {
		return nil, false
	}
	req, err := http.NewRequest(http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Authorization", "Bearer magpie")
	resp, err := magpieHTTP.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&v) != nil {
		return nil, false
	}
	var ms []string
	for _, d := range v.Data {
		ms = addModel(ms, d.ID)
	}
	return ms, len(ms) > 0
}

func magpieConfiguredModels(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, "providers.json"))
	if err != nil {
		return nil
	}
	var mp magpieProviders
	if json.Unmarshal(raw, &mp) != nil {
		return nil
	}
	var ms []string
	visible := map[string]bool{}
	for _, g := range mp.Groups {
		if !g.Hidden && len(g.Members) > 0 {
			visible[g.ID] = true
		}
	}
	for _, id := range mp.GroupOrder {
		if visible[id] {
			ms = addModel(ms, "group/"+id)
		}
	}
	for _, p := range mp.Providers {
		if p.Off || len(p.Models) == 0 {
			continue
		}
		local := isLoopbackURL(p.Chat) || isLoopbackURL(p.Resp) || isLoopbackURL(p.Anth)
		if strings.TrimSpace(p.Key) == "" && !local {
			continue
		}
		for _, m := range p.Models {
			ms = addModel(ms, p.ID+"/"+m)
		}
	}
	return ms
}
