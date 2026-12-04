package importer

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

const (
	familyARIA      = "aria"
	familyPapersGPT = "papersgpt"
	familyAIButler  = "aibutler"
	familyAISidebar = "aisidebar"
	familyChatbot   = "zchatbot"
)

const (
	ariaPrefix      = "extensions.zotero.aria."
	papersGPTPrefix = "extensions.zotero.PapersGPT."
	aiButlerPrefix  = "extensions.zotero.aiButler."
	aiSidebarPrefix = "extensions.zotero-ai-sidebar."
	chatbotPrefix   = "extensions.zotero.addontemplate."
)

const geminiOpenAIBase = "https://generativelanguage.googleapis.com/v1beta/openai"

func aiPluginFamily(lid, lname string) string {
	switch {
	case strings.HasPrefix(lid, "aria@") || lname == "aria" || strings.HasPrefix(lname, "aria "):
		return familyARIA
	case strings.HasPrefix(lid, "papersgpt@") || strings.Contains(lname, "papersgpt"):
		return familyPapersGPT
	case strings.HasPrefix(lid, "zotero-ai-butler@") || strings.Contains(lname, "ai butler") || strings.Contains(lname, "ai-butler"):
		return familyAIButler
	case strings.HasPrefix(lid, "zotero-ai-sidebar@"):
		return familyAISidebar
	case strings.HasPrefix(lid, "zoterochatbot@"):
		return familyChatbot
	}
	return ""
}

func isAIFamily(f string) bool {
	switch f {
	case familyLLM, familyGPT, familyARIA, familyPapersGPT, familyAIButler, familyAISidebar, familyChatbot:
		return true
	}
	return false
}

type aiEndpoint struct {
	id, name, url, key, model, hint string
	temperature                     float64
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func (e aiEndpoint) provider() (aichat.Provider, bool) {
	raw := strings.TrimSpace(e.url)
	model := strings.TrimSpace(e.model)
	key := strings.TrimSpace(e.key)
	lower := strings.ToLower(raw)
	hint := strings.ToLower(e.hint)
	if !httpURL(raw) {
		return aichat.Provider{}, false
	}
	p := aichat.Provider{ID: e.id, Name: e.name, BaseURL: gptBaseURL(raw), Key: key, Protocol: aichat.ProtocolChat, Temperature: e.temperature}
	switch {
	case strings.Contains(lower, "generativelanguage.googleapis.com") || hint == "gemini" || hint == "google":
		if !strings.Contains(lower, "generativelanguage.googleapis.com") {
			return aichat.Provider{}, false
		}
		if model == "" {
			if _, after, ok := strings.Cut(raw, "/models/"); ok {
				model, _, _ = strings.Cut(after, ":")
				model, _, _ = strings.Cut(model, "?")
			}
		}
		p.BaseURL = geminiOpenAIBase
	case strings.HasSuffix(strings.TrimRight(lower, "/"), "/messages") || hint == "anthropic" || hint == "claude":
		p.Protocol = aichat.ProtocolAnthropic
		p.BaseURL = strings.TrimRight(raw, "/")
	case strings.Contains(lower, "/api/chat") || hint == "ollama":
		u, _ := url.Parse(raw)
		p.BaseURL = u.Scheme + "://" + u.Host + "/v1"
	case strings.HasSuffix(strings.TrimRight(lower, "/"), "/responses") || hint == "responses":
		p.Protocol = aichat.ProtocolResponses
		p.BaseURL = strings.TrimRight(raw, "/")
	}
	if model == "" {
		return aichat.Provider{}, false
	}
	if key == "" && !isLoopbackURL(p.BaseURL) {
		return aichat.Provider{}, false
	}
	if p.Name == "" {
		p.Name = aiProviderName(raw)
	}
	p.Models = []string{model}
	return p, true
}

func collectEndpoints(es []aiEndpoint) []aichat.Provider {
	var out []aichat.Provider
	for _, e := range es {
		if p, ok := e.provider(); ok {
			out = mergeAIProvider(out, p)
		}
	}
	return out
}

func prefOr(all map[string]any, key, def string) string {
	if v, ok := prefStringVal(all, key); ok {
		return v
	}
	return def
}

func prefFloatOr(all map[string]any, key string, def float64) float64 {
	if _, ok := all[key]; !ok {
		return def
	}
	return prefFloat(all, key)
}

func translateSecretObj(all map[string]any) map[string]string {
	out := map[string]string{}
	raw, ok := prefStringVal(all, translatePrefix+"secretObj")
	if !ok {
		return out
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil {
		return out
	}
	for k, v := range obj {
		if s := anyToTrimmedString(v); s != "" {
			out[strings.ToLower(k)] = s
		}
	}
	return out
}

func translateExtraEndpoints(all map[string]any) []aiEndpoint {
	sec := translateSecretObj(all)
	var es []aiEndpoint
	for i := 1; i <= 3; i++ {
		svc := fmt.Sprintf("customgpt%d", i)
		pre := fmt.Sprintf("%scustomGPT%d.", translatePrefix, i)
		if sec[svc] == "" {
			continue
		}
		u := prefOr(all, pre+"endPoint", "")
		es = append(es, aiEndpoint{id: "translate-" + svc, name: "Translate · " + aiProviderName(u), url: u, key: sec[svc], model: prefOr(all, pre+"model", ""), temperature: prefFloat(all, pre+"temperature")})
	}
	if k := sec["claude"]; k != "" {
		u := prefOr(all, translatePrefix+"claude.endPoint", "https://api.anthropic.com/v1/messages")
		es = append(es, aiEndpoint{id: "translate-claude", name: "Translate · " + aiProviderName(u), url: u, key: k, model: prefOr(all, translatePrefix+"claude.model", "claude-3-7-sonnet-20250219"), temperature: prefFloatOr(all, translatePrefix+"claude.temperature", 0.3), hint: "anthropic"})
	}
	if k := sec["gemini"]; k != "" {
		u := prefOr(all, translatePrefix+"gemini.endPoint", "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-lite")
		es = append(es, aiEndpoint{id: "translate-gemini", name: "Translate · Gemini", url: u, key: k, hint: "gemini"})
	}
	return es
}

func ariaProviders(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
	key := prefOr(all, ariaPrefix+"OPENAI_API_KEY", "")
	if key == "YOUR_OPENAI_API_KEY" {
		key = ""
	}
	u := prefOr(all, ariaPrefix+"OPENAI_BASE_URL", "https://api.openai.com/v1")
	return collectEndpoints([]aiEndpoint{{id: "aria", name: "ARIA · " + aiProviderName(u), url: u, key: key, model: prefOr(all, ariaPrefix+"OPENAI_MODEL", "gpt-4o")}}), ""
}

func papersGPTProviders(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
	t := prefFloat(all, papersGPTPrefix+"temperature")
	var es []aiEndpoint
	if u, ok := prefStringVal(all, papersGPTPrefix+"usingAPIURL"); ok && !strings.Contains(strings.ToLower(u), "papersgpt") {
		pub := strings.ToLower(prefOr(all, papersGPTPrefix+"usingPublisher", ""))
		hint := ""
		if strings.Contains(pub, "ollama") {
			hint = "ollama"
		}
		es = append(es, aiEndpoint{id: "papersgpt", name: "PapersGPT · " + aiProviderName(u), url: u, key: prefOr(all, papersGPTPrefix+"usingAPIKEY", ""), model: prefOr(all, papersGPTPrefix+"usingModel", ""), temperature: t, hint: hint})
	}
	if u, ok := prefStringVal(all, papersGPTPrefix+"customModelApiUrl"); ok {
		es = append(es, aiEndpoint{id: "papersgpt-custom", name: "PapersGPT · " + aiProviderName(u), url: u, key: prefOr(all, papersGPTPrefix+"customModelApiKey", ""), model: prefOr(all, papersGPTPrefix+"customModelApiModel", ""), temperature: t})
	}
	ps := collectEndpoints(es)
	sel := ""
	if len(ps) > 0 {
		sel = aichat.Selection(ps[0].ID, ps[0].Models[0])
	}
	return ps, sel
}

var aiButlerKinds = []struct{ kind, pre, url, model, hint string }{
	{"openai", "openai", "https://api.openai.com/v1/responses", "gpt-3.5-turbo", "responses"},
	{"openai-compat", "openaiCompat", "https://api.openai.com/v1/chat/completions", "gpt-3.5-turbo", ""},
	{"google", "gemini", "https://generativelanguage.googleapis.com", "gemini-2.5-pro", "gemini"},
	{"anthropic", "anthropic", "https://api.anthropic.com", "claude-3-5-sonnet-20241022", "anthropic"},
	{"openrouter", "openRouter", "https://openrouter.ai/api/v1/chat/completions", "google/gemma-3-27b-it", ""},
	{"volcanoark", "volcanoArk", "https://ark.cn-beijing.volces.com/api/v3/responses", "doubao-seed-1-8-251228", "responses"},
	{"ollama", "ollama", "http://localhost:11434", "llama3.2", "ollama"},
}

func aiButlerProviders(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
	temp := 0.0
	if on, _ := prefBoolVal(all, aiButlerPrefix+"enableTemperature"); on {
		temp = prefFloatOr(all, aiButlerPrefix+"temperature", 0.7)
	}
	hintFor := map[string]string{}
	for _, k := range aiButlerKinds {
		hintFor[k.kind] = k.hint
	}
	var es []aiEndpoint
	if raw, ok := prefStringVal(all, aiButlerPrefix+"llmEndpoints"); ok {
		var list []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			ProviderType string `json:"providerType"`
			APIURL       string `json:"apiUrl"`
			APIKey       string `json:"apiKey"`
			Model        string `json:"model"`
			Enabled      *bool  `json:"enabled"`
		}
		if json.Unmarshal([]byte(raw), &list) == nil {
			for _, e := range list {
				if e.Enabled != nil && !*e.Enabled {
					continue
				}
				es = append(es, aiEndpoint{id: "aibutler-" + e.ID, name: strings.TrimSpace(e.Name), url: e.APIURL, key: e.APIKey, model: e.Model, hint: hintFor[e.ProviderType], temperature: temp})
			}
		}
	}
	active := prefOr(all, aiButlerPrefix+"provider", "openai-compat")
	kinds := append([]struct{ kind, pre, url, model, hint string }(nil), aiButlerKinds...)
	sort.SliceStable(kinds, func(i, j int) bool { return kinds[i].kind == active && kinds[j].kind != active })
	for _, k := range kinds {
		key := prefOr(all, aiButlerPrefix+k.pre+"ApiKey", "")
		if key == "" && k.kind != "ollama" {
			continue
		}
		if k.kind == "ollama" && k.kind != active {
			continue
		}
		modelKey := aiButlerPrefix + k.pre + "Model"
		if k.kind == "openai" {
			modelKey = aiButlerPrefix + "openaiApiModel"
		}
		u := prefOr(all, aiButlerPrefix+k.pre+"ApiUrl", k.url)
		es = append(es, aiEndpoint{id: "aibutler-" + k.kind, name: "AI Butler · " + aiProviderName(u), url: u, key: key, model: prefOr(all, modelKey, k.model), hint: k.hint, temperature: temp})
	}
	ps := collectEndpoints(es)
	sel := ""
	for _, p := range ps {
		if p.ID == "aibutler-"+active {
			sel = aichat.Selection(p.ID, p.Models[0])
		}
	}
	return ps, sel
}

func aiSidebarProviders(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
	raw, ok := prefStringVal(all, aiSidebarPrefix+"presets")
	if !ok {
		return nil, ""
	}
	var list []struct {
		ID       string   `json:"id"`
		Label    string   `json:"label"`
		Provider string   `json:"provider"`
		APIKey   string   `json:"apiKey"`
		BaseURL  string   `json:"baseUrl"`
		Model    string   `json:"model"`
		Models   []string `json:"models"`
	}
	if json.Unmarshal([]byte(raw), &list) != nil {
		return nil, ""
	}
	selected := prefOr(all, aiSidebarPrefix+"selectedPresetID", "")
	var out []aichat.Provider
	sel := ""
	for _, e := range list {
		u, hint := strings.TrimSpace(e.BaseURL), "responses"
		if e.Provider == "anthropic" {
			hint = "anthropic"
			if u == "" {
				u = "https://api.anthropic.com"
			}
		} else if u == "" {
			u = "https://api.openai.com/v1"
		}
		name := strings.TrimSpace(e.Label)
		if name == "" {
			name = aiProviderName(u)
		}
		p, ok := aiEndpoint{id: "aisidebar-" + e.ID, name: name, url: u, key: e.APIKey, model: e.Model, hint: hint}.provider()
		if !ok {
			continue
		}
		for _, m := range e.Models {
			if m = strings.TrimSpace(m); m != "" && m != p.Models[0] {
				p.Models = append(p.Models, m)
			}
		}
		if e.ID != "" && e.ID == selected {
			sel = aichat.Selection(p.ID, p.Models[0])
		}
		out = mergeAIProvider(out, p)
	}
	return out, sel
}

func chatbotProviders(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
	u, ok1 := prefStringVal(all, chatbotPrefix+"base")
	k, ok2 := prefStringVal(all, chatbotPrefix+"input")
	m, ok3 := prefStringVal(all, chatbotPrefix+"model")
	if !ok1 || !ok2 || !ok3 {
		return nil, ""
	}
	return collectEndpoints([]aiEndpoint{{id: "zchatbot", name: "Zotero ChatGPT · " + aiProviderName(u), url: u, key: k, model: m}}), ""
}

func reportAIPluginLeftovers(all map[string]any, c *prefCollector) {
	if hasPrefWithPrefix(all, ariaPrefix) {
		c.drop(familyARIA, "聊天记录：ARIA 把所有对话存成一条，没分文献，没搬；原文件还在 Zotero 数据目录的 aria 文件夹里，没动")
	}
	if hasPrefWithPrefix(all, papersGPTPrefix) {
		c.drop(familyPapersGPT, "聊天记录：PapersGPT 存在你个人目录的 .papersgpt 里，也没跟文献挂钩，没搬，原文件没动")
		if u, ok := prefStringVal(all, papersGPTPrefix+"usingAPIURL"); ok && strings.Contains(strings.ToLower(u), "papersgpt") {
			c.drop(familyPapersGPT, "PapersGPT Pro 云服务：那是它自家的服务，Gotero 接不了，换成自己的模型服务密钥就能用")
		}
	}
	if sec := translateSecretObj(all); sec["azuregpt"] != "" {
		c.drop(familyTranslate, "Azure OpenAI：AI 问答还接不了 Azure 的接口，翻译那边照旧")
	}
}

type pluginChat struct {
	source, family, file string
	read                 func(path string) []llmConversation
}

func aiMsg(role, text string, ts int64) store.AIMessage {
	return store.AIMessage{Role: role, Text: text, Created: ts}
}

func parseISOms(s string) int64 {
	if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s)); err == nil {
		return t.UnixMilli()
	}
	return 0
}

func readAIButlerChats(path string) []llmConversation {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var data struct {
		Items map[string]struct {
			Threads []struct {
				ID        string `json:"id"`
				Title     string `json:"title"`
				CreatedAt int64  `json:"createdAt"`
				UpdatedAt int64  `json:"updatedAt"`
				Messages  []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			} `json:"threads"`
		} `json:"items"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil
	}
	keys := make([]string, 0, len(data.Items))
	for k := range data.Items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []llmConversation
	for _, k := range keys {
		item, err := strconv.ParseInt(k, 10, 64)
		if err != nil {
			continue
		}
		for _, th := range data.Items[k].Threads {
			c := llmConversation{Key: "thread:" + k + ":" + th.ID, Item: item, Title: th.Title, Created: th.CreatedAt, Updated: th.UpdatedAt}
			for _, m := range th.Messages {
				if m.Role == "user" || m.Role == "assistant" {
					c.Msgs = append(c.Msgs, aiMsg(m.Role, m.Content, th.UpdatedAt))
				}
			}
			if len(c.Msgs) > 0 {
				out = append(out, c)
			}
		}
	}
	return out
}

func readAISidebarChats(path string) []llmConversation {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	type msg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	var data map[string]struct {
		ItemID        *int64 `json:"itemID"`
		UpdatedAt     string `json:"updatedAt"`
		Messages      []msg  `json:"messages"`
		Conversations []struct {
			ID        string `json:"id"`
			Title     string `json:"title"`
			CreatedAt string `json:"createdAt"`
			UpdatedAt string `json:"updatedAt"`
			Messages  []msg  `json:"messages"`
		} `json:"conversations"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []llmConversation
	add := func(key string, item int64, title string, created, updated int64, msgs []msg) {
		c := llmConversation{Key: key, Item: item, Title: title, Created: created, Updated: updated}
		for _, m := range msgs {
			if m.Role == "user" || m.Role == "assistant" {
				c.Msgs = append(c.Msgs, aiMsg(m.Role, m.Content, updated))
			}
		}
		if len(c.Msgs) > 0 {
			out = append(out, c)
		}
	}
	for _, k := range keys {
		th := data[k]
		var item int64
		if th.ItemID != nil {
			item = *th.ItemID
		}
		if len(th.Conversations) == 0 {
			u := parseISOms(th.UpdatedAt)
			add(k+":legacy", item, "", u, u, th.Messages)
			continue
		}
		for _, cv := range th.Conversations {
			add(k+":"+cv.ID, item, cv.Title, parseISOms(cv.CreatedAt), parseISOms(cv.UpdatedAt), cv.Messages)
		}
	}
	return out
}

func pluginChatFiles(zoteroDir, profileDir string) []pluginChat {
	var out []pluginChat
	first := func(paths ...string) string {
		for _, p := range paths {
			if p == "" {
				continue
			}
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		return ""
	}
	join := func(dir string, parts ...string) string {
		if strings.TrimSpace(dir) == "" {
			return ""
		}
		return filepath.Join(append([]string{dir}, parts...)...)
	}
	if p := first(join(profileDir, "ai-butler-chat", "threads.json"), join(zoteroDir, "ai-butler-chat", "threads.json")); p != "" {
		out = append(out, pluginChat{source: "ai-butler", family: familyAIButler, file: p, read: readAIButlerChats})
	}
	if p := first(join(zoteroDir, "zotero-ai-sidebar-chat-history.json"), join(profileDir, "zotero-ai-sidebar-chat-history.json")); p != "" {
		out = append(out, pluginChat{source: "zotero-ai-sidebar", family: familyAISidebar, file: p, read: readAISidebarChats})
	}
	return out
}
