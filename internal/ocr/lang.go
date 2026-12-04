package ocr

import (
	"strings"

	"gotero/internal/i18n"
)

var langNames = map[string]string{
	"zh-hans": "中文（简体）",
	"zh-hant": "中文（繁体）",
	"zh":      "中文",
	"en":      "英语",
	"es":      "西班牙语",
	"ja":      "日语",
	"ko":      "韩语",
	"fr":      "法语",
	"de":      "德语",
	"ru":      "俄语",
	"pt":      "葡萄牙语",
	"it":      "意大利语",
	"ar":      "阿拉伯语",
	"nl":      "荷兰语",
	"pl":      "波兰语",
	"tr":      "土耳其语",
	"sv":      "瑞典语",
	"da":      "丹麦语",
	"nb":      "挪威语",
	"fi":      "芬兰语",
	"cs":      "捷克语",
	"el":      "希腊语",
	"he":      "希伯来语",
	"hi":      "印地语",
	"th":      "泰语",
	"vi":      "越南语",
	"uk":      "乌克兰语",
	"ro":      "罗马尼亚语",
	"hu":      "匈牙利语",
}

type LanguageError struct {
	Requested []string
	Available []string
}

func (e *LanguageError) Error() string {
	sep := i18n.T("、")
	var b strings.Builder
	if len(e.Requested) > 0 {
		names := make([]string, 0, len(e.Requested))
		for _, tag := range e.Requested {
			names = append(names, LangDisplayName(tag))
		}
		b.WriteString(i18n.Tf("这台电脑没有装需要的文字识别语言：%s。", strings.Join(names, sep)))
	} else {
		b.WriteString(i18n.T("这台电脑没有装需要的文字识别语言。"))
	}
	b.WriteString(i18n.T("请打开「设置 → 时间和语言 → 语言 → 添加语言」，装上这些语言，再在它的「可选功能」里勾上「光学字符识别」。"))
	if len(e.Available) > 0 {
		names := make([]string, 0, len(e.Available))
		for _, tag := range e.Available {
			names = append(names, LangDisplayName(tag))
		}
		b.WriteString(i18n.Tf("现在能识别的是：%s。", strings.Join(names, sep)))
	} else {
		b.WriteString(i18n.T("这台电脑现在一个文字识别语言都没有装。"))
	}
	return b.String()
}

// LangDisplayName returns a localized human-readable label for a BCP-47 language tag.
func LangDisplayName(tag string) string {
	return langDisplayName(tag)
}

func langDisplayName(tag string) string {
	if name, ok := langNames[strings.ToLower(tag)]; ok {
		return i18n.Tf("%s（%s）", i18n.T(name), tag)
	}
	if parts := splitLang(tag); len(parts) > 0 {
		key := parts[0]
		if len(parts) > 1 && len(parts[1]) == 4 && isAlpha(parts[1]) {
			if name, ok := langNames[key+"-"+parts[1]]; ok {
				return i18n.Tf("%s（%s）", i18n.T(name), tag)
			}
		}
		if name, ok := langNames[key]; ok {
			return i18n.Tf("%s（%s）", i18n.T(name), tag)
		}
	}
	return tag
}

// ParseLanguages parses a comma-separated BCP-47 language list (e.g.
// "zh-Hans,en-US" or "es-ES"). Empty input or "auto" returns nil (auto-detect).
func ParseLanguages(spec string) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.EqualFold(spec, "auto") {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(spec, ",") {
		tag := strings.ReplaceAll(strings.TrimSpace(raw), "_", "-")
		if tag == "" || strings.EqualFold(tag, "auto") {
			continue
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func langMatches(want, have string) bool {
	w := splitLang(want)
	h := splitLang(have)
	if len(w) == 0 || len(h) == 0 {
		return false
	}
	if w[0] != h[0] {
		return false
	}
	ws, hs := scriptOf(w), scriptOf(h)
	if ws != "" && hs != "" && ws != hs {
		return false
	}
	return true
}

func splitLang(tag string) []string {
	tag = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	if tag == "" {
		return nil
	}
	parts := strings.Split(tag, "-")
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func scriptOf(parts []string) string {
	for _, p := range parts[1:] {
		if len(p) == 4 && isAlpha(p) {
			return p
		}
	}
	return ""
}

func isAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}
	return len(s) > 0
}
