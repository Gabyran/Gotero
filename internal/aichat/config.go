package aichat

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	PrefProviders    = "ai.providers"
	PrefDefault      = "ai.model"
	PrefSystemPrompt = "ai.systemPrompt"
	PrefLanguage     = "ai.language"
	PrefTextBudget   = "ai.textBudget"
	PrefFollowUps    = "ai.followUps"
	PrefPrompts      = "ai.prompts"
)

type QuickPrompt struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
}

func DefaultQuickPrompts() []QuickPrompt {
	return []QuickPrompt{
		{ID: "problem", Name: "这篇主要解决什么问题？", Content: "这篇主要解决什么问题？"},
		{ID: "method", Name: "方法里最关键的一步是什么？", Content: "方法里最关键的一步是什么？"},
		{ID: "limits", Name: "结论有哪些局限？", Content: "结论有哪些局限？"},
	}
}

func ParseQuickPrompts(raw string) []QuickPrompt {
	var in []QuickPrompt
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &in) != nil {
		return nil
	}
	out := make([]QuickPrompt, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		name := strings.TrimSpace(p.Name)
		content := strings.TrimSpace(p.Content)
		if name == "" && content == "" {
			continue
		}
		if name == "" {
			name = content
		}
		if content == "" {
			content = name
		}
		id := strings.TrimSpace(p.ID)
		if id == "" || seen[id] {
			id = fmt.Sprintf("qp-%d", len(out)+1)
			for seen[id] {
				id += "x"
			}
		}
		seen[id] = true
		out = append(out, QuickPrompt{ID: id, Name: name, Content: content})
	}
	return out
}

func EncodeQuickPrompts(ps []QuickPrompt) string {
	cleaned := make([]QuickPrompt, 0, len(ps))
	seen := map[string]bool{}
	for _, p := range ps {
		name := strings.TrimSpace(p.Name)
		content := strings.TrimSpace(p.Content)
		if name == "" && content == "" {
			continue
		}
		if name == "" {
			name = content
		}
		if content == "" {
			content = name
		}
		id := strings.TrimSpace(p.ID)
		if id == "" || seen[id] {
			id = fmt.Sprintf("qp-%d", len(cleaned)+1)
			for seen[id] {
				id += "x"
			}
		}
		seen[id] = true
		cleaned = append(cleaned, QuickPrompt{ID: id, Name: name, Content: content})
	}
	b, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func EffectiveQuickPrompts(raw string) []QuickPrompt {
	if ps := ParseQuickPrompts(raw); len(ps) > 0 {
		return ps
	}
	return DefaultQuickPrompts()
}

func ParseTextBudget(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return DefaultTextBudget
	}
	if n < 10000 {
		return 10000
	}
	if n > 400000 {
		return 400000
	}
	return n
}

type Protocol string

const (
	ProtocolChat      Protocol = "chat"
	ProtocolResponses Protocol = "responses"
	ProtocolAnthropic Protocol = "anthropic"
)

type Provider struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	BaseURL     string   `json:"baseURL"`
	Key         string   `json:"key,omitempty"`
	Protocol    Protocol `json:"protocol,omitempty"`
	Models      []string `json:"models"`
	Temperature float64  `json:"temperature,omitempty"`
	Icon        string   `json:"icon,omitempty"`
}

func (p Provider) Usable() bool {
	return strings.TrimSpace(p.BaseURL) != "" && len(p.Models) > 0 && strings.TrimSpace(p.Models[0]) != ""
}

func ParseProviders(raw string) []Provider {
	var ps []Provider
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &ps) != nil {
		return nil
	}
	out := ps[:0]
	for _, p := range ps {
		if strings.TrimSpace(p.ID) == "" {
			continue
		}
		if p.Protocol != ProtocolResponses && p.Protocol != ProtocolAnthropic {
			p.Protocol = ProtocolChat
		}
		out = append(out, p)
	}
	return out
}

func EncodeProviders(ps []Provider) string {
	b, err := json.Marshal(ps)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func Selection(providerID, model string) string { return providerID + "/" + model }

func Resolve(ps []Provider, sel string) (Provider, string, bool) {
	id, model, _ := strings.Cut(sel, "/")
	for _, p := range ps {
		if p.ID != id || !p.Usable() {
			continue
		}
		for _, m := range p.Models {
			if m == model {
				return p, m, true
			}
		}
	}
	for _, p := range ps {
		if p.Usable() {
			return p, p.Models[0], true
		}
	}
	return Provider{}, "", false
}
