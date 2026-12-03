package wordint

import (
	"strings"
	"testing"
)

func TestWinFieldCodeRoundTrip(t *testing.T) {
	code := `CSL_CITATION {"citationID":"abc"}`
	raw := winFormatFieldCode(code)
	if !strings.HasPrefix(raw, winFieldPrefix) {
		t.Fatalf("加前缀后是 %q", raw)
	}
	got, ok := winStripFieldCode(raw)
	if !ok || got != code {
		t.Fatalf("解析结果是 %q/%v，应为 %q", got, ok, code)
	}
}

func TestWinFieldCodeTrailingSpace(t *testing.T) {
	raw := winFieldPrefix + `CSL_BIBLIOGRAPHY {}` + "  "
	got, ok := winStripFieldCode(raw)
	if !ok || got != `CSL_BIBLIOGRAPHY {} ` {
		t.Fatalf("只该去掉一个尾空格，得到 %q/%v", got, ok)
	}
}

func TestWinFieldCodeLegacyPrefix(t *testing.T) {
	got, ok := winStripFieldCode(" ADDIN CSL_CITATION {}")
	if !ok || got != "CITATION {}" {
		t.Fatalf("旧前缀解析失败：%q/%v", got, ok)
	}
	legacy, ok := winStripFieldCode(` ADDIN CSL_CITATION {"citationItems":[]}`)
	if !ok {
		t.Fatal("旧的 ADDIN CSL_ 域没有解析出来")
	}
	if fc, err := DecodeFieldCode(legacy); err != nil || fc.Kind != FieldCitation {
		t.Fatalf("去掉旧前缀后的代码应当还能解码：%v %v", fc.Kind, err)
	}
}

func TestWinFieldCodeNoPrefix(t *testing.T) {
	for _, raw := range []string{"", "TEMP", " PAGE ", " ADDIN ZOTERO"} {
		if code, ok := winStripFieldCode(raw); ok {
			t.Fatalf("%q 不该被当成 Gotero 域，解析出 %q", raw, code)
		}
	}
}

func TestWinFieldCodePrefixInMiddle(t *testing.T) {
	got, ok := winStripFieldCode(" SOMETHING ADDIN ZOTERO_CSL_CITATION {}")
	if !ok || got != "CSL_CITATION {}" {
		t.Fatalf("前缀在中间时解析结果 %q/%v", got, ok)
	}
}

func TestWinBookmarkCode(t *testing.T) {
	raw := winFormatBookmarkCode("CSL_CITATION {}")
	if raw != "ZOTERO_CSL_CITATION {}" {
		t.Fatalf("书签代码格式是 %q", raw)
	}
	got, ok := winStripBookmarkCode(raw)
	if !ok || got != "CSL_CITATION {}" {
		t.Fatalf("书签解析结果 %q/%v", got, ok)
	}
	legacy, ok := winStripBookmarkCode("CSL_BIBLIOGRAPHY {}")
	if !ok || legacy != "BIBLIOGRAPHY {}" {
		t.Fatalf("旧书签解析结果 %q/%v", legacy, ok)
	}
	if _, ok := winStripBookmarkCode("GoteroBookmark"); ok {
		t.Fatal("普通书签不该被当成 Gotero 书签")
	}
}

func TestWinIsBookmarkName(t *testing.T) {
	cases := map[string]bool{
		"ZOTERO_CSL_CITATION_abc": true,
		"CSL_CITATION_abc":        true,
		"ZOTERO_BREF_abc":         true,
		"Gotero":                  false,
		"":                        false,
	}
	for name, want := range cases {
		if got := winIsBookmarkName(name); got != want {
			t.Fatalf("winIsBookmarkName(%q) = %v，应为 %v", name, got, want)
		}
	}
}

func TestWinCompareFieldPos(t *testing.T) {
	if winCompareFieldPos(1, 2, 3, 4) != -1 {
		t.Fatal("正文位置靠前的应当排前面")
	}
	if winCompareFieldPos(3, 2, 1, 4) != 1 {
		t.Fatal("正文位置靠后的应当排后面")
	}
	if winCompareFieldPos(5, 1, 5, 2) != -1 {
		t.Fatal("正文位置相同时应当比脚注里的位置")
	}
	if winCompareFieldPos(5, 2, 5, 1) != 1 {
		t.Fatal("正文位置相同时应当比脚注里的位置")
	}
	if winCompareFieldPos(5, 2, 5, 2) != 0 {
		t.Fatal("完全相同的两个位置应当算相等")
	}
}

func TestWinFieldsAdjacent(t *testing.T) {
	if !winFieldsAdjacent(10, 10) {
		t.Fatal("首尾相接应当是相邻")
	}
	if winFieldsAdjacent(10, 11) {
		t.Fatal("中间有字符不该算相邻")
	}
}

func TestWinFieldConstants(t *testing.T) {
	if winFieldQuoteType != 35 {
		t.Fatalf("域类型应为 wdFieldQuote(35)，实际 %d", winFieldQuoteType)
	}
	if winFieldPlaceholder != "{Citation}" {
		t.Fatalf("占位文字应为 {Citation}，实际 %q", winFieldPlaceholder)
	}
	if winCollapseStart != 1 || winCollapseEnd != 0 {
		t.Fatal("折叠位置常量不对")
	}
	if winGoToField != 7 {
		t.Fatal("wdGoToField 应为 7")
	}
}
