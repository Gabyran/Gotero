package aiicons

import "testing"

func TestEveryIconParsesAndDraws(t *testing.T) {
	names := Names()
	if len(names) < 30 {
		t.Fatalf("only %d icons embedded", len(names))
	}
	for _, n := range names {
		s := Get(n)
		if s == nil {
			t.Errorf("%s: does not parse", n)
			continue
		}
		if u := s.Unsupported(); len(u) > 0 {
			t.Errorf("%s: mygo cannot draw %v", n, u)
		}
	}
}

func TestEveryRuleNamesAnEmbeddedIcon(t *testing.T) {
	have := map[string]bool{}
	for _, n := range Names() {
		have[n] = true
	}
	for _, h := range byHost {
		if !have[h.icon] {
			t.Errorf("host %s -> missing %s", h.suffix, h.icon)
		}
	}
	for _, f := range byFamily {
		if !have[f.icon] {
			t.Errorf("family %s -> missing %s", f.prefix, f.icon)
		}
	}
	for _, ic := range byPort {
		if !have[ic] {
			t.Errorf("missing %s", ic)
		}
	}
}

func TestFor(t *testing.T) {
	cases := []struct{ id, base, model, want string }{
		{"x", "https://api.deepseek.com/v1", "deepseek-chat", "deepseek-color"},
		{"x", "https://www.packyapi.com/v1", "gpt-5.4", "openai"},
		{"x", "https://chatapi.nloli.xyz/v1", "gemini-3-flash-preview", "gemini-color"},
		{"x", "https://app.yylx.io/v1", "claude-sonnet-4.6", "yylx"},
		{"x", "https://co.agentrouter.org/v1", "anthropic/claude-opus-4", "claude-color"},
		{"x", "https://dashscope.aliyuncs.com/compatible-mode/v1", "glm-5", "qwen-color"},
		{"x", "http://127.0.0.1:11434/v1", "llama3", "ollama"},
		{"magpie", "http://127.0.0.1:3425/v1", "gpt-5.4", "magpie"},
		{"x", "https://example.com/v1", "llama-4", ""},
		{"x", "https://api.openai.com.evil.example/v1", "my-model", ""},
	}
	for _, c := range cases {
		if got := For(c.id, c.base, c.model); got != c.want {
			t.Errorf("For(%q, %q, %q) = %q, want %q", c.id, c.base, c.model, got, c.want)
		}
	}
}
