package importer

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/aichat"
	"gotero/internal/store"
)

const llmConversationSource = "llm-for-zotero"

type llmConversation struct {
	Source  string
	Family  string
	Key     string
	Item    int64
	Title   string
	Created int64
	Updated int64
	Msgs    []store.AIMessage
}

func hasTable(db *store.Store, name string) bool {
	r, err := db.Query(`SELECT 1 AS ok FROM sqlite_master WHERE type='table' AND name=?`, name)
	return err == nil && r.Next()
}

func readLLMConversations(db *store.Store) []llmConversation {
	if !hasTable(db, "llm_for_zotero_chat_messages") {
		return nil
	}
	convs := map[int64]*llmConversation{}
	var order []int64
	add := func(table, kind string, withItem bool) {
		if !hasTable(db, table) {
			return
		}
		cols := "conversation_key, created_at, title, first_user_title, last_activity_at"
		if withItem {
			cols += ", paper_item_id"
		}
		r, err := db.Query(`SELECT ` + cols + ` FROM ` + table + ` ORDER BY conversation_key`)
		if err != nil {
			r, err = db.Query(`SELECT conversation_key, created_at, title` + map[bool]string{true: ", paper_item_id", false: ""}[withItem] + ` FROM ` + table + ` ORDER BY conversation_key`)
			if err != nil {
				return
			}
		}
		for r.Next() {
			k := r.Int("conversation_key")
			if _, dup := convs[k]; dup {
				continue
			}
			c := &llmConversation{Source: llmConversationSource, Family: familyLLM, Key: fmt.Sprintf("%s:%d", kind, k), Title: r.Str("title"), Created: r.Int("created_at"), Updated: r.Int("last_activity_at")}
			if strings.TrimSpace(c.Title) == "" {
				c.Title = r.Str("first_user_title")
			}
			if withItem {
				c.Item = r.Int("paper_item_id")
			}
			convs[k] = c
			order = append(order, k)
		}
	}
	add("llm_for_zotero_paper_conversations", "paper", true)
	add("llm_for_zotero_global_conversations", "global", false)

	r, err := db.Query(`SELECT conversation_key, role, text, timestamp, selected_text, model_name FROM llm_for_zotero_chat_messages ORDER BY conversation_key, timestamp, id`)
	if err != nil {
		return nil
	}
	for r.Next() {
		c := convs[r.Int("conversation_key")]
		if c == nil {
			continue
		}
		m := store.AIMessage{Role: r.Str("role"), Text: r.Str("text"), Quote: strings.TrimSpace(r.Str("selected_text")), Model: r.Str("model_name"), Created: r.Int("timestamp")}
		c.Msgs = append(c.Msgs, m)
		if m.Created > c.Updated {
			c.Updated = m.Created
		}
	}
	var out []llmConversation
	for _, k := range order {
		if c := convs[k]; len(c.Msgs) > 0 {
			if c.Created == 0 {
				c.Created = c.Msgs[0].Created
			}
			out = append(out, *c)
		}
	}
	return out
}

func importLLMConversations(db *store.Store, convs []llmConversation) map[string]int {
	n := map[string]int{}
	for _, c := range convs {
		src, fam := c.Source, c.Family
		if src == "" {
			src, fam = llmConversationSource, familyLLM
		}
		ok, err := db.ImportAIConversation(src, c.Key, store.AIConversation{Item: c.Item, Title: c.Title, Created: c.Created, Updated: c.Updated}, c.Msgs)
		if err == nil && ok {
			n[fam]++
		}
	}
	return n
}

func importAIConversations(db *store.Store, llm []llmConversation, zoteroDir, profileDir string) (int, map[string]int) {
	all := append([]llmConversation(nil), llm...)
	for _, f := range pluginChatFiles(zoteroDir, profileDir) {
		for _, c := range f.read(f.file) {
			c.Source, c.Family = f.source, f.family
			all = append(all, c)
		}
	}
	by := importLLMConversations(db, all)
	total := 0
	for _, n := range by {
		total += n
	}
	return total, by
}

func preserveAIConversations(oldDB, newDB string) (int, error) {
	if _, err := os.Stat(oldDB); err != nil {
		return 0, nil
	}
	tmp, err := os.MkdirTemp("", "gotero-ai-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	cp := filepath.Join(tmp, "gotero.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, err := os.Stat(oldDB + suffix); err != nil {
			continue
		}
		if err := copyFile(oldDB+suffix, cp+suffix); err != nil {
			return 0, err
		}
	}
	old, err := store.OpenRO(cp)
	if err != nil {
		return 0, nil
	}
	defer old.Close()
	if !hasTable(old, "ai_conversations") {
		return 0, nil
	}
	convs, err := old.AllAIConversations()
	if err != nil || len(convs) == 0 {
		return 0, nil
	}
	dst, err := store.Open(newDB)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range convs {
		msgs, err := old.AIMessages(c.ID)
		if err != nil {
			dst.Close()
			return n, err
		}
		if err := dst.RestoreAIConversation(c, msgs); err != nil {
			dst.Close()
			return n, err
		}
		n++
	}
	return n, dst.Close()
}

const (
	llmPrefPrefix = "extensions.zotero.llmforzotero."
	gptPrefPrefix = "extensions.zotero.zoterogpt."
)

func aiProviderName(base string) string {
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return u.Host
	}
	return base
}

func llmForZoteroProviders(all map[string]any) ([]aichat.Provider, string) {
	raw, ok := prefStringVal(all, llmPrefPrefix+"modelProviderGroups")
	if !ok {
		return nil, ""
	}
	var groups []struct {
		ID       string `json:"id"`
		APIBase  string `json:"apiBase"`
		APIKey   string `json:"apiKey"`
		Protocol string `json:"providerProtocol"`
		Models   []struct {
			ID          string  `json:"id"`
			Model       string  `json:"model"`
			Temperature float64 `json:"temperature"`
		} `json:"models"`
	}
	if json.Unmarshal([]byte(raw), &groups) != nil {
		return nil, ""
	}
	lastUsed, _ := prefStringVal(all, llmPrefPrefix+"lastUsedModelEntryId")
	var out []aichat.Provider
	sel := ""
	for _, g := range groups {
		base := strings.TrimSpace(g.APIBase)
		if !httpURL(base) {
			continue
		}
		p := aichat.Provider{ID: "llm-" + g.ID, Name: aiProviderName(base), BaseURL: gptBaseURL(base), Key: strings.TrimSpace(g.APIKey), Protocol: aichat.ProtocolChat}
		if g.Protocol == "responses_api" {
			p.Protocol = aichat.ProtocolResponses
		}
		for _, m := range g.Models {
			name := strings.TrimSpace(m.Model)
			if name == "" {
				continue
			}
			if p.Temperature == 0 {
				p.Temperature = m.Temperature
			}
			p.Models = append(p.Models, name)
			if m.ID != "" && m.ID == lastUsed {
				sel = aichat.Selection(p.ID, name)
			}
		}
		if len(p.Models) > 0 {
			out = append(out, p)
		}
	}
	return out, sel
}

func zoteroGPTProvider(all map[string]any) (aichat.Provider, bool) {
	base, _ := prefStringVal(all, gptPrefPrefix+"api")
	key, _ := prefStringVal(all, gptPrefPrefix+"secretKey")
	model, _ := prefStringVal(all, gptPrefPrefix+"model")
	base, key, model = strings.TrimSpace(base), strings.TrimSpace(key), strings.TrimSpace(model)
	if !httpURL(base) || model == "" || key == "" {
		return aichat.Provider{}, false
	}
	p := aichat.Provider{ID: "zoterogpt", Name: "Awesome GPT · " + aiProviderName(base), BaseURL: gptBaseURL(base), Key: key, Protocol: aichat.ProtocolChat, Models: []string{model}}
	if t, ok := all[gptPrefPrefix+"temperature"]; ok {
		switch v := t.(type) {
		case float64:
			p.Temperature = v
		case string:
			fmt.Sscan(v, &p.Temperature)
		}
	}
	return p, true
}

func hasPrefWithPrefix(all map[string]any, prefix string) bool {
	for k := range all {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

type aiSource struct {
	family string
	name   string
	note   string
	read   func(all map[string]any, c *prefCollector) ([]aichat.Provider, string)
}

func prefFloat(all map[string]any, key string) float64 {
	var f float64
	switch v := all[key].(type) {
	case float64:
		f = v
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case string:
		fmt.Sscan(strings.TrimSpace(v), &f)
	}
	return f
}

func translateAIProvider(all map[string]any, c *prefCollector) ([]aichat.Provider, string) {
	key := strings.TrimSpace(c.byTarget["langtr.key.openai.key"].Value)
	if key == "" {
		return collectEndpoints(translateExtraEndpoints(all)), ""
	}
	base := strings.TrimSpace(c.byTarget["langtr.key.openai.baseurl"].Value)
	if !httpURL(base) {
		base = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(c.byTarget["langtr.key.openai.model"].Value)
	if model == "" {
		model = translateDefaultModel
	}
	p := aichat.Provider{ID: "translate-openai", Name: "Translate · " + aiProviderName(base), BaseURL: base, Key: key, Protocol: aichat.ProtocolChat, Models: []string{model}, Temperature: prefFloat(all, translatePrefix+"chatGPT.temperature")}
	return mergeExtra([]aichat.Provider{p}, translateExtraEndpoints(all)), ""
}

var aiSources = []aiSource{
	{family: familyLLM, name: "LLM for Zotero", read: func(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
		return llmForZoteroProviders(all)
	}},
	{family: familyGPT, name: "Awesome GPT", read: func(all map[string]any, _ *prefCollector) ([]aichat.Provider, string) {
		if p, ok := zoteroGPTProvider(all); ok {
			return []aichat.Provider{p}, ""
		}
		return nil, ""
	}},
	{family: familyAISidebar, name: "zotero-ai-sidebar", read: aiSidebarProviders},
	{family: familyAIButler, name: "AI Butler", read: aiButlerProviders},
	{family: familyPapersGPT, name: "PapersGPT", read: papersGPTProviders},
	{family: familyARIA, name: "ARIA", read: ariaProviders},
	{family: familyChatbot, name: "Zotero ChatGPT", read: chatbotProviders},
	{family: familyTranslate, name: "Translate for Zotero", note: "翻译用的 ChatGPT 接口也加进了 AI 问答的服务列表，问答可以直接用", read: translateAIProvider},
}

func mergeExtra(ps []aichat.Provider, es []aiEndpoint) []aichat.Provider {
	for _, p := range collectEndpoints(es) {
		ps = mergeAIProvider(ps, p)
	}
	return ps
}

func aiEndpointKey(p aichat.Provider) string {
	b := strings.TrimRight(strings.ToLower(strings.TrimSpace(p.BaseURL)), "/")
	b = strings.TrimSuffix(strings.TrimSuffix(b, "/chat/completions"), "/responses")
	return b + "|" + p.Key + "|" + string(p.Protocol)
}

func mergeAIProvider(ps []aichat.Provider, p aichat.Provider) []aichat.Provider {
	k := aiEndpointKey(p)
	for i := range ps {
		if aiEndpointKey(ps[i]) != k {
			continue
		}
		for _, m := range p.Models {
			dup := false
			for _, have := range ps[i].Models {
				dup = dup || have == m
			}
			if !dup {
				ps[i].Models = append(ps[i].Models, m)
			}
		}
		return ps
	}
	return append(ps, p)
}

func extractAIPrefs(all map[string]any, c *prefCollector) {
	var providers []aichat.Provider
	sel, owner, ownerName := "", "", ""
	take := func(family, name, note string, ps []aichat.Provider, s string) {
		if len(ps) == 0 {
			return
		}
		for _, p := range ps {
			providers = mergeAIProvider(providers, p)
		}
		if sel == "" {
			sel = s
		}
		switch {
		case note != "":
			c.note(family, note)
			if owner == "" {
				owner, ownerName = family, name
			}
		case owner == "":
			owner, ownerName = family, name
		default:
			c.note(family, "它的模型配置并进了 AI 问答，跟 "+ownerName+" 的放在一起")
		}
	}
	for _, src := range aiSources {
		ps, s := src.read(all, c)
		take(src.family, src.name, src.note, ps, s)
	}
	for _, x := range readExternalAI() {
		take(x.family, x.name, "", x.providers, "")
		r := PluginReceipt{ID: x.id, Name: x.name, Family: x.family, Route: RouteBuiltin, Reason: "不是 Zotero 插件，是本机的模型配置，并进 AI 问答"}
		if x.carried != "" {
			r.Carried = append(r.Carried, x.carried)
		}
		r.Notes = append(r.Notes, x.notes...)
		c.extra = append(c.extra, r)
	}
	if len(providers) > 0 {
		put := c.putFor(owner)
		if _, _, ok := aichat.Resolve(providers, sel); !ok || sel == "" {
			sel = aichat.Selection(providers[0].ID, providers[0].Models[0])
		}
		put(RelayedPref{SourceKey: llmPrefPrefix + "modelProviderGroups", TargetKey: aichat.PrefProviders, Value: aichat.EncodeProviders(providers), Label: fmt.Sprintf("AI 问答模型配置 %d 组", len(providers)), Secret: true})
		model := sel
		if i := strings.Index(sel, "/"); i >= 0 {
			model = sel[i+1:]
		}
		put(RelayedPref{SourceKey: llmPrefPrefix + "lastUsedModelEntryId", TargetKey: aichat.PrefDefault, Value: sel, Label: "AI 问答默认模型：" + model})
	}
	if !hasPrefWithPrefix(all, llmPrefPrefix) {
		return
	}
	c.drop(familyLLM, "智能体模式、研究计划、自定义技能和 Claude Code / Codex 接入：Gotero 的 AI 问答目前只做单篇问答")
	if on, ok := prefBoolVal(all, llmPrefPrefix+"mineruEnabled"); ok && on {
		c.drop(familyLLM, "MinerU 解析 PDF：Gotero 直接用自己的全文")
	}
	if v, ok := prefStringVal(all, llmPrefPrefix+"embeddingModel"); ok && strings.TrimSpace(v) != "" {
		c.drop(familyLLM, "全文库向量检索：Gotero 的 AI 问答目前只看当前这篇")
	}
}

func withAIReceipt(rs []PluginReceipt, convs map[string]int) []PluginReceipt {
	if len(convs) == 0 {
		return rs
	}
	out := make([]PluginReceipt, len(rs))
	copy(out, rs)
	for i := range out {
		n := convs[out[i].Family]
		if n == 0 {
			continue
		}
		if out[i].Family == familyLLM && !strings.Contains(strings.ToLower(out[i].ID), "zotero-llm") {
			continue
		}
		out[i].Carried = append(append([]string(nil), out[i].Carried...), fmt.Sprintf("AI 对话 %d 段（按文献挂好）", n))
	}
	return out
}
