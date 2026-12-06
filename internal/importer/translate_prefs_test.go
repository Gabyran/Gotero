package importer

import (
	"encoding/json"
	"strings"
	"testing"
)

func translateFixture(t *testing.T, extra map[string]any, secrets map[string]string) *prefCollector {
	t.Helper()
	all := map[string]any{}
	for k, v := range extra {
		all[translatePrefix+k] = v
	}
	if secrets != nil {
		raw, err := json.Marshal(secrets)
		if err != nil {
			t.Fatal(err)
		}
		all[translatePrefix+"secretObj"] = string(raw)
	}
	return collectMappedPrefs(all)
}

func prefMap(c *prefCollector) map[string]string {
	out := map[string]string{}
	for _, p := range c.prefs() {
		out[p.TargetKey] = p.Value
	}
	return out
}

func TestTranslateSecretObjCurrentFormat(t *testing.T) {
	c := translateFixture(t, map[string]any{
		"translateSource":  "chatgpt",
		"targetLanguage":   "zh-CN",
		"chatGPT.endPoint": "https://api.example.org",
	}, map[string]string{
		"google":       "",
		"baidufield":   "bd-app#bd-key#medicine",
		"tencent":      "tx-id#tx-key#ap-shanghai#0",
		"youdaozhiyun": "yd-app#yd-key#vocab",
		"caiyun":       "cy-tok",
		"deeplpro":     "dl-key#glossary",
		"chatgpt":      "sk-1",
		"aliyun":       "ak#sk",
		"huoshan":      "hs-id#hs-key",
	})
	got := prefMap(c)
	want := map[string]string{
		"langtr.service":               "openai",
		"langtr.to":                    "zh-CN",
		"langtr.key.baidu.appid":       "bd-app",
		"langtr.key.baidu.key":         "bd-key",
		"langtr.key.tencent.secretid":  "tx-id",
		"langtr.key.tencent.secretkey": "tx-key",
		"langtr.key.youdao.appid":      "yd-app",
		"langtr.key.youdao.key":        "yd-key",
		"langtr.key.caiyun.token":      "cy-tok",
		"langtr.key.deepl.key":         "dl-key",
		"langtr.key.openai.key":        "sk-1",
		"langtr.key.openai.baseurl":    "https://api.example.org/v1",
		"langtr.key.openai.model":      translateDefaultModel,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	b := c.bits[familyTranslate]
	if b == nil || len(b.dropped) != 2 {
		t.Fatalf("dropped = %+v", b)
	}
	for _, name := range []string{"阿里翻译", "火山翻译"} {
		if !strings.Contains(strings.Join(b.dropped, "\n"), name) {
			t.Errorf("没写 %s 没搬：%v", name, b.dropped)
		}
	}
	for _, p := range c.prefs() {
		if p.Secret && strings.Contains(strings.Join(b.dropped, ""), p.Value) {
			t.Fatalf("回执里漏出了密钥 %s", p.TargetKey)
		}
	}
}

func TestTranslateDeepLXWithoutEndpointFallsBackToEdge(t *testing.T) {
	c := translateFixture(t, map[string]any{"translateSource": "deeplx"}, map[string]string{"deeplx": ""})
	got := prefMap(c)
	if got["langtr.service"] != "edge" {
		t.Fatalf("service = %q", got["langtr.service"])
	}
	if _, ok := got["langtr.key.deeplx.baseurl"]; ok {
		t.Fatal("不该凭空写 DeepLX 地址")
	}
	if b := c.bits[familyTranslate]; b == nil || len(b.notes) != 1 || !strings.Contains(b.notes[0], "DeepLX") {
		t.Fatalf("notes = %+v", b)
	}
}

func TestTranslateDeepLXOfficialEndpointIsNotCarried(t *testing.T) {
	c := translateFixture(t, map[string]any{"translateSource": "deeplx", "deeplx.endpoint": "https://www2.deepl.com/jsonrpc"}, nil)
	if got := prefMap(c); got["langtr.service"] != "edge" || got["langtr.key.deeplx.baseurl"] != "" {
		t.Fatalf("prefs = %v", got)
	}
}

func TestTranslateDeepLCustomEndpointMapsToDeepLX(t *testing.T) {
	for _, tc := range []struct {
		name   string
		extra  map[string]any
		secret map[string]string
	}{
		{"endpoint pref", map[string]any{"translateSource": "deeplcustom", "deeplcustom.endpoint": "http://127.0.0.1:1188/translate"}, nil},
		{"legacy secret", map[string]any{"translateSource": "deeplcustom"}, map[string]string{"deeplcustom": "http://127.0.0.1:1188/translate"}},
		{"deeplx endpoint", map[string]any{"translateSource": "deeplx", "deeplx.endpoint": "http://127.0.0.1:1188/translate"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := prefMap(translateFixture(t, tc.extra, tc.secret))
			if got["langtr.service"] != "deeplx" || got["langtr.key.deeplx.baseurl"] != "http://127.0.0.1:1188/translate" {
				t.Fatalf("prefs = %v", got)
			}
		})
	}
}

func TestTranslateUnsupportedSourceIsReported(t *testing.T) {
	c := translateFixture(t, map[string]any{"translateSource": "xftrans"}, map[string]string{"xftrans": "a#b#c"})
	if _, ok := prefMap(c)["langtr.service"]; ok {
		t.Fatal("不支持的服务不该写默认服务")
	}
	if b := c.bits[familyTranslate]; b == nil || len(b.dropped) != 2 {
		t.Fatalf("dropped = %+v", b)
	}
}

func TestTranslatePrefKeysAreCaseInsensitive(t *testing.T) {
	c := translateFixture(t, map[string]any{
		"translateSource":   "tencent",
		"Tencent.SecretId":  "id-1",
		"tencent.secretKey": "key-1",
		"CHATGPT.MODEL":     "deepseek-chat",
	}, nil)
	got := prefMap(c)
	if got["langtr.key.tencent.secretid"] != "id-1" || got["langtr.key.tencent.secretkey"] != "key-1" || got["langtr.key.openai.model"] != "deepseek-chat" {
		t.Fatalf("prefs = %v", got)
	}
}

func TestGPTBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.example.org":                      "https://api.example.org/v1",
		"https://api.example.org/":                     "https://api.example.org/v1",
		"https://api.openai.com/v1/chat/completions":   "https://api.openai.com/v1/chat/completions",
		"https://dashscope.aliyuncs.com/compatible/v1": "https://dashscope.aliyuncs.com/compatible/v1",
		"https://x.example/api?key=1":                  "https://x.example/api?key=1",
	} {
		if got := gptBaseURL(in); got != want {
			t.Errorf("gptBaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReceiptsRouteAndAddonMarketSkip(t *testing.T) {
	exts := []ProfileExtension{
		{ID: "zoteropdftranslate@euclpts.com", Name: "Translate for Zotero", Builtin: true, BuiltinReason: "内置"},
		{ID: "zoteroAddons@ytshen.com", Name: "Zotero 插件市场"},
		{ID: "zotero-reading-list@test.example", Name: "Reading List", PrefCount: 3},
	}
	for i := range exts {
		if !exts[i].Builtin {
			exts[i].Skip, exts[i].SkipReason = classifySkipPlugin(exts[i].ID, exts[i].Name)
		}
	}
	c := translateFixture(t, map[string]any{"translateSource": "deeplx"}, map[string]string{"caiyun": "tok"})
	rs := buildReceipts(exts, c.prefs(), nil, c)
	if rs[0].Route != RouteBuiltin || len(rs[0].Carried) == 0 || len(rs[0].Notes) != 1 {
		t.Fatalf("translate receipt = %+v", rs[0])
	}
	if rs[1].Route != RouteSkip || rs[1].Reason == "" {
		t.Fatalf("addon market receipt = %+v", rs[1])
	}
	if rs[2].Route != RouteXPI || len(rs[2].Carried) != 1 {
		t.Fatalf("reading list receipt = %+v", rs[2])
	}
	for _, s := range rs[0].Carried {
		if strings.Contains(s, "tok") {
			t.Fatalf("回执带出了密钥：%q", s)
		}
	}
}

func TestMCPPluginTurnsOnGoteroMCP(t *testing.T) {
	exts := []ProfileExtension{{ID: "zotero-mcp-plugin@autoagent.my", Name: "Zotero MCP Plugin", Builtin: true}}
	c := newPrefCollector()
	applyPluginPresence(exts, map[string]any{}, c)
	if got := prefMap(c)["mcp.enabled"]; got != "true" {
		t.Fatalf("mcp.enabled = %q", got)
	}
	rs := buildReceipts(exts, c.prefs(), nil, c)
	if len(rs[0].Carried) != 1 || len(rs[0].Notes) != 1 {
		t.Fatalf("receipt = %+v", rs[0])
	}

	off := newPrefCollector()
	applyPluginPresence(exts, map[string]any{mcpServerEnabledPref: false}, off)
	if _, ok := prefMap(off)["mcp.enabled"]; ok {
		t.Fatal("插件关着时不该打开 Gotero MCP")
	}
	if b := off.bits[familyMCP]; b == nil || len(b.notes) != 1 {
		t.Fatalf("notes = %+v", b)
	}

	none := newPrefCollector()
	applyPluginPresence(nil, map[string]any{}, none)
	if len(none.prefs()) != 0 {
		t.Fatal("没装插件不该动 MCP")
	}
}

func TestEtherealLeftoversAreReported(t *testing.T) {
	c := collectMappedPrefs(map[string]any{
		"extensions.zotero.zoterostyle.readTime.opacity":         "0.47",
		"extensions.zotero.zoterostyle.PDFStyles":                "[]",
		"extensions.zotero.zoterostyle.pro.bootstrap.lastError":  "{}",
		"extensions.zotero.zoterostyle.annotationColumn.opacity": "0.35",
	})
	b := c.bits[familyEthereal]
	if b == nil || len(b.dropped) != 3 {
		t.Fatalf("dropped = %+v", b)
	}
	for _, p := range c.prefs() {
		if p.TargetKey == "reader.readTimeHeatOpacity" || p.TargetKey == "reader.readTimeHeatStrength" {
			t.Fatalf("阅读时长列的透明度不该当成热力图浓淡：%+v", p)
		}
	}
}

func TestBetterNotesIsBuiltinAndReportsLeftovers(t *testing.T) {
	if ok, reason := classifyBuiltinPlugin("Knowledge4Zotero@windingwind.com", "Better Notes for Zotero"); !ok || reason == "" {
		t.Fatal("Better Notes 应当走内置")
	}
	c := collectMappedPrefs(map[string]any{
		betterNotesPrefix + "template.[QuickNoteV5]": "x",
		betterNotesPrefix + "template.[Item] 读书卡片":   "<h1>${topItem.getField('title')}</h1>",
		betterNotesPrefix + "syncNoteIds":            `["ABCD1234",""]`,
	})
	b := c.bits[familyNotes]
	if b == nil || len(b.dropped) != 1 {
		t.Fatalf("expected 1 dropped (syncNoteIds), got %+v", b)
	}
	relayed, ok := c.byTarget["note.templates"]
	if !ok || relayed.Plugin != familyNotes || !strings.Contains(relayed.Value, "读书卡片") {
		t.Fatalf("relayed note.templates = (%+v, %v)", relayed, ok)
	}
	quiet := collectMappedPrefs(map[string]any{
		betterNotesPrefix + "template.[QuickNoteV5]": "x",
		betterNotesPrefix + "syncNoteIds":            `[""]`,
	})
	if quiet.bits[familyNotes] != nil || len(quiet.byTarget) != 0 {
		t.Fatalf("只有默认模板、没开同步时不该报：bits=%+v relayed=%+v", quiet.bits[familyNotes], quiet.byTarget)
	}
}
