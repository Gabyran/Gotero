package i18n

import (
	"regexp"
	"sync"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"  ", ""},
		{"auto", Auto},
		{"AUTO", Auto},
		{"system", Auto},
		{"zh-CN", ZhCN},
		{"zh_CN.UTF-8", ZhCN},
		{"zh-Hans-CN", ZhCN},
		{"zh-TW", ZhCN},
		{"zh", ZhCN},
		{"en-US", EnUS},
		{"en_US.UTF-8", EnUS},
		{"en-GB", EnUS},
		{"en", EnUS},
		{"C", ""},
		{"C.UTF-8", ""},
		{"POSIX", ""},
		{"fr-FR", ""},
	}
	for _, tc := range cases {
		if got := Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestResolve(t *testing.T) {
	cases := []struct {
		req  string
		sys  string
		want string
	}{
		{"", "en-US", ZhCN},
		{"zh-CN", "en-US", ZhCN},
		{"en-US", "zh-CN", EnUS},
		{"en_GB.UTF-8", "zh-CN", EnUS},
		{"auto", "en_US.UTF-8", EnUS},
		{"auto", "zh_CN.UTF-8", ZhCN},
		{"auto", "zh-Hans-CN", ZhCN},
		{"auto", "ja-JP", EnUS},
		{"auto", "de-DE", EnUS},
		{"auto", "C.UTF-8", ZhCN},
		{"auto", "POSIX", ZhCN},
		{"auto", "", ZhCN},
		{"unknown", "en-US", ZhCN},
	}
	for _, tc := range cases {
		if got := Resolve(tc.req, tc.sys); got != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", tc.req, tc.sys, got, tc.want)
		}
	}
}

func TestSetLocaleAndTranslate(t *testing.T) {
	defer SetLocale(DefaultLocale)

	SetLocale(ZhCN)
	if Current() != ZhCN {
		t.Fatalf("Current() = %q, want %q", Current(), ZhCN)
	}
	if got := T("外观和语言"); got != "外观和语言" {
		t.Fatalf("zh-CN T = %q", got)
	}

	eff := SetLocale(EnUS)
	if eff != EnUS || Current() != EnUS || Requested() != EnUS {
		t.Fatalf("en-US state = eff:%q cur:%q req:%q", eff, Current(), Requested())
	}
	if got := T("外观和语言"); got != "Appearance and Language" {
		t.Fatalf("en-US T = %q", got)
	}
	if got := T("untranslated-key"); got != "untranslated-key" {
		t.Fatalf("untranslated fallback = %q", got)
	}

	eff = SetLocaleWithSystem(Auto, "en_US.UTF-8")
	if eff != EnUS || Current() != EnUS || Requested() != Auto {
		t.Fatalf("auto(en) state = eff:%q cur:%q req:%q", eff, Current(), Requested())
	}
	eff = SetLocaleWithSystem(Auto, "zh-Hans-CN")
	if eff != ZhCN || Current() != ZhCN || Requested() != Auto {
		t.Fatalf("auto(zh) state = eff:%q cur:%q req:%q", eff, Current(), Requested())
	}
}

func TestParseAppleLanguages(t *testing.T) {
	raw := "(\n    \"en-US\",\n    \"zh-Hans-CN\"\n)\n"
	if got := parseAppleLanguages(raw); got != "en-US" {
		t.Fatalf("parseAppleLanguages = %q, want en-US", got)
	}
	rawZh := "(\n    \"zh-Hans-CN\",\n    \"en-US\"\n)\n"
	if got := parseAppleLanguages(rawZh); got != "zh-Hans-CN" {
		t.Fatalf("parseAppleLanguages = %q, want zh-Hans-CN", got)
	}
}

func TestConcurrentAccess(t *testing.T) {
	defer SetLocale(DefaultLocale)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if (id+j)%2 == 0 {
					SetLocale(EnUS)
				} else {
					SetLocale(ZhCN)
				}
				_ = T("外观和语言")
				_ = Current()
			}
		}(i)
	}
	wg.Wait()
}

var fmtVerbRe = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*(?:\*|\d+)?(?:\.(?:\*|\d+))?[vTtbcdoOqxXUeEfFgGsp%]`)

func extractFmtVerbs(s string) []string {
	raw := fmtVerbRe.FindAllString(s, -1)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if v == "%%" {
			continue
		}
		// Keep the final verb letter (e.g. 'd', 's', 'f', 'v')
		out = append(out, v[len(v)-1:])
	}
	return out
}

func TestEnUSCatalogIntegrity(t *testing.T) {
	cat := CatalogFor(EnUS)
	msgs := cat.Messages()
	if len(msgs) == 0 {
		t.Fatal("en-US catalog is empty")
	}
	cjkRe := regexp.MustCompile(`[\p{Han}]`)
	for k, v := range msgs {
		if v == "" {
			t.Errorf("empty translation for key %q", k)
			continue
		}
		// Allow intentional endonyms if ever placed as values, otherwise flag stray Han chars.
		if cjkRe.MatchString(v) {
			t.Errorf("unexpected Han character in en-US translation %q => %q", k, v)
		}
		kv := extractFmtVerbs(k)
		vv := extractFmtVerbs(v)
		if len(kv) != len(vv) {
			t.Errorf("format verb count mismatch for %q => %q: %v vs %v", k, v, kv, vv)
			continue
		}
		for i := range kv {
			if kv[i] != vv[i] {
				t.Errorf("format verb mismatch at %d for %q => %q: %v vs %v", i, k, v, kv, vv)
				break
			}
		}
	}
}
