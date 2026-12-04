package aichat

import (
	"encoding/json"
	"strings"
)

const (
	PrefProviders = "ai.providers"
	PrefDefault   = "ai.model"
)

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
