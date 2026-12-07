package aiicons

import (
	"embed"
	"net/url"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed svg/*.svg
var files embed.FS

var (
	mu    sync.Mutex
	cache = map[string]*ui.SVG{}
	menus = map[string]*mygo.MenuIcon{}
)

func Get(name string) *ui.SVG {
	if name == "" {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if s, ok := cache[name]; ok {
		return s
	}
	b, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		cache[name] = nil
		return nil
	}
	s, err := ui.ParseSVG(b)
	if err != nil {
		s = nil
	}
	cache[name] = s
	return s
}

func Names() []string {
	es, _ := files.ReadDir("svg")
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, strings.TrimSuffix(e.Name(), ".svg"))
	}
	return out
}

var byHost = []struct{ suffix, icon string }{
	{"anthropic.com", "claude-color"},
	{"openai.com", "openai"},
	{"openai.azure.com", "azure-color"},
	{"generativelanguage.googleapis.com", "gemini-color"},
	{"deepseek.com", "deepseek-color"},
	{"x.ai", "xai"},
	{"moonshot.ai", "kimi"}, {"moonshot.cn", "kimi"}, {"kimi.ai", "kimi"}, {"kimi.com", "kimi"},
	{"bigmodel.cn", "zhipu-color"},
	{"z.ai", "zai"},
	{"minimax.io", "minimax-color"}, {"minimaxi.com", "minimax-color"},
	{"stepfun.ai", "stepfun-color"}, {"stepfun.com", "stepfun-color"},
	{"xiaomimimo.com", "mimocode"},
	{"baidubce.com", "baiducloud-color"},
	{"cloud.tencent.com", "tencentcloud-color"},
	{"modelarts-maas.com", "huaweicloud-color"},
	{"volces.com", "volcengine-color"},
	{"aliyuncs.com", "qwen-color"},
	{"mistral.ai", "mistral-color"},
	{"groq.com", "groq"},
	{"amazonaws.com", "bedrock-color"},
	{"ollama.com", "ollama"},
	{"openrouter.ai", "openrouter"},
	{"opencode.ai", "opencode"},
	{"cline.bot", "cline"},
	{"commandcode.ai", "commandcode"},
	{"together.xyz", "together-color"}, {"together.ai", "together-color"},
	{"fireworks.ai", "fireworks-color"},
	{"siliconflow.cn", "siliconcloud-color"},
	{"nvidia.com", "nvidia-color"},
	{"modelscope.cn", "modelscope-color"},
	{"aihubmix.com", "aihubmix-color"},
	{"302.ai", "ai302-color"},
	{"cherryin.ai", "cherryin-color"},
	{"yylx.io", "yylx"},
	{"vercel.sh", "vercel"},
	{"api.cloudflare.com", "cloudflare-color"},
}

var byPort = map[string]string{"11434": "ollama", "1234": "lmstudio"}

var byFamily = []struct{ prefix, icon string }{
	{"claude", "claude-color"},
	{"gpt", "openai"}, {"o1", "openai"}, {"o3", "openai"}, {"o4", "openai"}, {"codex", "openai"},
	{"gemini", "gemini-color"}, {"gemma", "gemini-color"},
	{"deepseek", "deepseek-color"},
	{"grok", "xai"},
	{"kimi", "kimi"}, {"moonshot", "kimi"},
	{"glm", "zhipu-color"},
	{"qwen", "qwen-color"}, {"qwq", "qwen-color"},
	{"mistral", "mistral-color"}, {"codestral", "mistral-color"}, {"devstral", "mistral-color"}, {"magistral", "mistral-color"},
	{"minimax", "minimax-color"},
	{"mimo", "mimocode"}, {"xiaomi", "mimocode"},
	{"step", "stepfun-color"},
}

func ForHost(providerID, baseURL string) string {
	if providerID == "magpie" {
		return "magpie"
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range byHost {
		if host == h.suffix || strings.HasSuffix(host, "."+h.suffix) {
			return h.icon
		}
	}
	if host == "127.0.0.1" || host == "localhost" || host == "::1" {
		return byPort[u.Port()]
	}
	return ""
}

func ForModel(model string) string {
	id := strings.ToLower(strings.TrimSpace(model))
	if _, rest, ok := strings.Cut(id, "/"); ok {
		id = rest
	}
	for _, f := range byFamily {
		if strings.HasPrefix(id, f.prefix) {
			return f.icon
		}
	}
	return ""
}

func For(providerID, baseURL, model string) string {
	if ic := ForHost(providerID, baseURL); ic != "" {
		return ic
	}
	return ForModel(model)
}

func Show(name string, size float32) bool {
	src := Source(name)
	if src == nil {
		return false
	}
	ui.Image(func() ui.ImageSource { return src }).Style(s.Width(size), s.Height(size), s.NoShrink(true))
	return true
}

func Menu(name string) ui.MenuIcon {
	s := Get(name)
	if s == nil {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if m, ok := menus[name]; ok {
		return m
	}
	m, err := mygo.NewMenuIconSVG(s, !strings.HasSuffix(name, "-color"))
	if err != nil {
		m = nil
	}
	menus[name] = m
	if m == nil {
		return nil
	}
	return m
}
