package langtr

import "strings"

func normalizeLang(lang string) string {
	s := strings.ToLower(strings.TrimSpace(lang))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "", "auto", "automatic", "detect", "auto-detect":
		return "auto"
	case "zh", "zh-cn", "zh-hans", "zh-sg", "cn", "chs", "zh-chs":
		return "zh-CN"
	case "zh-tw", "zh-hk", "zh-mo", "zh-hant", "cht", "zh-cht":
		return "zh-TW"
	case "es", "es-es", "es-419", "spa":
		return "es"
	case "en", "en-us", "en-gb", "eng":
		return "en"
	case "ja", "jp", "ja-jp", "jpn":
		return "ja"
	case "ko", "ko-kr", "kor":
		return "ko"
	case "fr", "fr-fr", "fra":
		return "fr"
	case "de", "de-de", "ger", "deu":
		return "de"
	case "ru", "ru-ru", "rus":
		return "ru"
	case "pt", "pt-br", "pt-pt", "por":
		return "pt"
	case "it", "it-it", "ita":
		return "it"
	case "ar", "ar-sa", "ara":
		return "ar"
	}
	return s
}

func baseLang(lang string) string {
	l := normalizeLang(lang)
	if l == "auto" {
		return l
	}
	if i := strings.IndexByte(l, '-'); i > 0 {
		return l[:i]
	}
	return l
}

func isCJKTarget(lang string) bool {
	return strings.HasPrefix(normalizeLang(lang), "zh") || strings.HasPrefix(normalizeLang(lang), "ja") || strings.HasPrefix(normalizeLang(lang), "ko")
}

func TargetName(lang string) string {
	switch normalizeLang(lang) {
	case "zh-CN":
		return "简体中文"
	case "zh-TW":
		return "繁体中文"
	case "en":
		return "英语"
	case "es":
		return "西班牙语"
	case "ja":
		return "日语"
	case "ko":
		return "韩语"
	case "fr":
		return "法语"
	case "de":
		return "德语"
	case "ru":
		return "俄语"
	case "pt":
		return "葡萄牙语"
	case "it":
		return "意大利语"
	case "ar":
		return "阿拉伯语"
	}
	return lang
}

func LangName(code string) string {
	code = normalizeLang(code)
	if code == "auto" || code == "" {
		return "自动检测"
	}
	switch code {
	case "zh-CN":
		return "中文"
	case "zh-TW":
		return "繁体中文"
	case "en":
		return "英语"
	case "es":
		return "西语"
	case "ja":
		return "日语"
	case "ko":
		return "韩语"
	case "fr":
		return "法语"
	case "de":
		return "德语"
	case "ru":
		return "俄语"
	case "pt":
		return "葡语"
	case "it":
		return "意语"
	case "ar":
		return "阿语"
	}
	return code
}

var targets = []struct {
	Code string
	Name string
}{
	{"zh-CN", "简体中文"},
	{"zh-TW", "繁体中文"},
	{"en", "英语"},
	{"es", "西班牙语"},
	{"ja", "日语"},
	{"ko", "韩语"},
	{"fr", "法语"},
	{"de", "德语"},
	{"ru", "俄语"},
	{"pt", "葡萄牙语"},
	{"it", "意大利语"},
}

func Targets() []struct {
	Code string
	Name string
} {
	return targets
}
