package importer

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

const translatePrefix = "extensions.zotero.ZoteroPDFTranslate."

const translateDefaultModel = "gpt-4o-mini"

var translateServiceNames = map[string]string{
	"aliyun":          "阿里翻译",
	"huoshan":         "火山翻译",
	"xftrans":         "讯飞翻译",
	"openl":           "OpenL",
	"cnki":            "CNKI 翻译助手",
	"haici":           "海词",
	"azuregpt":        "Azure GPT",
	"gemini":          "Gemini",
	"youdaozhiyunllm": "有道智云大模型",
}

type translatePrefs struct {
	all  map[string]any
	keys map[string]string
}

func newTranslatePrefs(all map[string]any) translatePrefs {
	tp := translatePrefs{all: all, keys: map[string]string{}}
	for k := range all {
		if strings.HasPrefix(k, translatePrefix) {
			tp.keys[strings.ToLower(k[len(translatePrefix):])] = k
		}
	}
	return tp
}

func (tp translatePrefs) get(suffix string) (string, string, bool) {
	k, ok := tp.keys[strings.ToLower(suffix)]
	if !ok {
		return "", "", false
	}
	v, ok := prefStringVal(tp.all, k)
	v = strings.TrimSpace(v)
	return k, v, ok && v != ""
}

func translateProvider(svc string) (provider, label string) {
	switch strings.ToLower(strings.TrimSpace(svc)) {
	case "google", "googleapi":
		return "google", "谷歌翻译"
	case "edge", "bing", "microsoft", "msedge":
		return "edge", "微软翻译"
	case "deepl", "deeplfree", "deeplpro":
		return "deepl", "DeepL"
	case "deeplx", "deeplcustom":
		return "deeplx", "DeepLX"
	case "baidu", "baidufield":
		return "baidu", "百度翻译"
	case "tencent":
		return "tencent", "腾讯翻译君"
	case "youdao", "youdaozhiyun":
		return "youdao", "有道智云"
	case "caiyun":
		return "caiyun", "彩云小译"
	case "niutrans", "niutranspro":
		return "niutrans", "小牛翻译"
	case "openai", "gpt", "chatgpt", "deepseek":
		return "openai", "OpenAI 兼容接口"
	}
	return "", ""
}

func translateServiceName(svc string) string {
	if _, label := translateProvider(svc); label != "" {
		return label
	}
	if n, ok := translateServiceNames[strings.ToLower(svc)]; ok {
		return n
	}
	return svc
}

func secretParts(raw string) []string {
	parts := strings.Split(raw, "#")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func httpURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func applyTranslateSecret(sourceKey, svc, raw string, put func(RelayedPref)) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	p := secretParts(raw)
	pair := func(a, b, la, lb string) bool {
		if len(p) < 2 || p[0] == "" || p[1] == "" {
			return false
		}
		put(RelayedPref{SourceKey: sourceKey, TargetKey: a, Value: p[0], Label: la, Secret: true})
		put(RelayedPref{SourceKey: sourceKey, TargetKey: b, Value: p[1], Label: lb, Secret: true})
		return true
	}
	one := func(target, label string) bool {
		if p[0] == "" {
			return false
		}
		put(RelayedPref{SourceKey: sourceKey, TargetKey: target, Value: p[0], Label: label, Secret: true})
		return true
	}
	switch strings.ToLower(strings.TrimSpace(svc)) {
	case "deepl", "deeplfree", "deeplpro":
		return one("langtr.key.deepl.key", "DeepL 翻译密钥")
	case "deeplx", "deeplcustom":
		if !httpURL(raw) {
			return false
		}
		put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.deeplx.baseurl", Value: raw, Label: "DeepLX 服务地址"})
		return true
	case "baidu", "baidufield":
		return pair("langtr.key.baidu.appid", "langtr.key.baidu.key", "百度翻译 AppID", "百度翻译密钥")
	case "tencent":
		return pair("langtr.key.tencent.secretid", "langtr.key.tencent.secretkey", "腾讯翻译君 SecretId", "腾讯翻译君 SecretKey")
	case "youdao", "youdaozhiyun":
		return pair("langtr.key.youdao.appid", "langtr.key.youdao.key", "有道智云应用 ID", "有道智云密钥")
	case "caiyun":
		return one("langtr.key.caiyun.token", "彩云小译令牌")
	case "niutrans", "niutranspro":
		return one("langtr.key.niutrans.key", "小牛翻译密钥")
	case "openai", "gpt", "chatgpt", "deepseek":
		put(RelayedPref{SourceKey: sourceKey, TargetKey: "langtr.key.openai.key", Value: raw, Label: "OpenAI 兼容翻译密钥", Secret: true})
		return true
	}
	return false
}

func extractTranslatePrefs(all map[string]any, c *prefCollector) {
	put := c.putFor(familyTranslate)
	tp := newTranslatePrefs(all)

	srcKey, srcSvc, _ := tp.get("translateSource")
	srcSvc = strings.ToLower(srcSvc)

	if k, lang, ok := tp.get("targetLanguage"); ok {
		if norm := normalizeTargetLang(lang); norm != "" {
			put(RelayedPref{SourceKey: k, TargetKey: "langtr.to", Value: norm, Label: "翻译目标语言：" + norm})
		}
	}
	if k, ok := tp.keys["enableauto"]; ok {
		if auto, ok := prefBoolVal(all, k); ok {
			val := "false"
			if auto {
				val = "true"
			}
			put(RelayedPref{SourceKey: k, TargetKey: "langtr.autoSelect", Value: val, Label: "划词自动翻译设置"})
		}
	}

	secrets := map[string]string{}
	secretSrc := map[string]string{}
	plain, plainKey := "", ""
	for _, suffix := range []string{"secretObj", "secret", "secrets", "apiKey", "api_key"} {
		k, raw, ok := tp.get(suffix)
		if !ok {
			continue
		}
		var obj map[string]any
		if strings.HasPrefix(raw, "{") && json.Unmarshal([]byte(raw), &obj) == nil {
			for svc, v := range obj {
				svc = strings.ToLower(strings.TrimSpace(svc))
				if s := anyToTrimmedString(v); s != "" {
					if _, seen := secrets[svc]; !seen {
						secrets[svc], secretSrc[svc] = s, k
					}
				}
			}
		} else if plain == "" {
			plain, plainKey = raw, k
		}
	}
	if plain != "" && srcSvc != "" {
		if _, seen := secrets[srcSvc]; !seen {
			secrets[srcSvc], secretSrc[srcSvc] = plain, plainKey
		}
	}

	svcs := make([]string, 0, len(secrets))
	for svc := range secrets {
		svcs = append(svcs, svc)
	}
	sort.Slice(svcs, func(i, j int) bool {
		if (svcs[i] == srcSvc) != (svcs[j] == srcSvc) {
			return svcs[i] == srcSvc
		}
		return svcs[i] < svcs[j]
	})
	for _, svc := range svcs {
		if applyTranslateSecret(secretSrc[svc], svc, secrets[svc], put) {
			continue
		}
		if p, _ := translateProvider(svc); p == "" {
			c.drop(familyTranslate, translateServiceName(svc)+" 的密钥：Gotero 还没有这个翻译服务")
		}
	}

	for _, svc := range []string{"deepl", "deeplfree", "deeplpro", "baidu", "tencent", "youdao", "youdaozhiyun", "caiyun", "niutrans", "niutranspro", "openai", "gpt", "chatgpt", "deepseek"} {
		for _, field := range []string{"secret", "apiKey", "api_key", "token", "key"} {
			if k, v, ok := tp.get(svc + "." + field); ok {
				applyTranslateSecret(k, svc, v, put)
			}
		}
	}
	if k1, id, ok := tp.get("tencent.secretId"); ok {
		if _, key, ok := tp.get("tencent.secretKey"); ok {
			applyTranslateSecret(k1, "tencent", id+"#"+key, put)
		}
	}
	if k, v, ok := tp.get("niutransApikey"); ok {
		applyTranslateSecret(k, "niutrans", v, put)
	}

	for _, suffix := range []string{"deeplcustom.endpoint", "deeplx.endpoint"} {
		if k, v, ok := tp.get(suffix); ok && httpURL(v) && !strings.Contains(strings.ToLower(v), "deepl.com") {
			applyTranslateSecret(k, "deeplx", v, put)
		}
	}

	for _, svc := range []string{"openai", "gpt", "chatgpt", "deepseek"} {
		for _, field := range []string{"endpoint", "baseURL", "api"} {
			if k, v, ok := tp.get(svc + "." + field); ok {
				put(RelayedPref{SourceKey: k, TargetKey: "langtr.key.openai.baseurl", Value: gptBaseURL(v), Label: "OpenAI 兼容翻译接口地址"})
			}
		}
		if k, v, ok := tp.get(svc + ".model"); ok {
			put(RelayedPref{SourceKey: k, TargetKey: "langtr.key.openai.model", Value: v, Label: "OpenAI 兼容翻译模型"})
		}
	}
	if c.has("langtr.key.openai.key") && !c.has("langtr.key.openai.model") {
		put(RelayedPref{SourceKey: translatePrefix + "chatGPT.model", TargetKey: "langtr.key.openai.model", Value: translateDefaultModel, Label: "OpenAI 兼容翻译模型（沿用插件默认值）"})
	}

	if srcSvc == "" {
		return
	}
	provider, label := translateProvider(srcSvc)
	switch {
	case provider == "deeplx" && !c.has("langtr.key.deeplx.baseurl"):
		provider, label = "edge", "微软翻译"
		c.note(familyTranslate, "原来用的 DeepLX 没填自建服务地址，靠的是模拟 DeepL 网页的内部接口，Gotero 不这么做，默认服务先换成微软翻译；有自建 DeepLX 的话在翻译设置里填上地址就能切回去")
	case provider == "":
		c.drop(familyTranslate, "默认翻译服务「"+translateServiceName(srcSvc)+"」：Gotero 还没有这个服务，先用微软翻译")
		return
	}
	put(RelayedPref{SourceKey: srcKey, TargetKey: "langtr.service", Value: provider, Label: "默认翻译服务：" + label})
}

func anyToTrimmedString(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func gptBaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.Contains(raw, "?") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	base := strings.TrimRight(raw, "/")
	if strings.Trim(u.Path, "/") == "" {
		return base + "/v1"
	}
	return base
}
