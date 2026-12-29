package csl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const localizedLayoutStyle = `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="zh-CN">
  <info><id>http://example.org/localized</id><title>localized</title><updated>2020-01-01T00:00:00+00:00</updated></info>
  <citation et-al-min="3" et-al-use-first="1">
    <layout prefix="(" suffix=")E" delimiter=" ; " locale="en"><names variable="author"><name form="short"/></names></layout>
    <layout prefix="（" suffix="）" delimiter="；"><names variable="author"><name form="short"/></names></layout>
  </citation>
  <bibliography et-al-min="3" et-al-use-first="1">
    <layout suffix="." locale="en de"><names variable="author"><name form="short"/></names><text variable="title" quotes="true" prefix=", "/></layout>
    <layout suffix="。" locale="fr"><names variable="author"><name form="short"/></names><text variable="title" quotes="true" prefix=", "/></layout>
    <layout suffix="。"><names variable="author"><name form="short"/></names><text variable="title" quotes="true" prefix="，"/></layout>
  </bibliography>
</style>`

func layoutItem(id, language, title string, names ...string) map[string]any {
	authors := []any{}
	for _, name := range names {
		family, given, _ := strings.Cut(name, ", ")
		authors = append(authors, map[string]any{"family": family, "given": given})
	}
	item := map[string]any{
		"id": id, "type": "article-journal", "title": title, "author": authors,
		"container-title": "Nature", "volume": "1", "page": "3",
		"issued": map[string]any{"date-parts": []any{[]any{float64(2020)}}},
	}
	if language != "" {
		item["language"] = language
	}
	return item
}

func layoutCall(t *testing.T, rt *Runtime, request map[string]any) map[string]any {
	t.Helper()
	raw, err := rt.Call(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func layoutRuntime(t *testing.T, styleXML, locale string, items ...map[string]any) (*Runtime, []any) {
	t.Helper()
	locales := map[string]any{}
	for _, name := range []string{"en-US", "zh-CN", "fr-FR", "es-ES"} {
		locales[name] = readLocaleXML(t, name)
	}
	rt := New()
	layoutCall(t, rt, map[string]any{"op": "acquire", "handle": "h", "format": "text", "locale": locale, "styleXML": styleXML, "locales": locales})
	ids, payload := []any{}, []any{}
	for _, item := range items {
		ids = append(ids, item["id"])
		payload = append(payload, item)
	}
	layoutCall(t, rt, map[string]any{"op": "put", "handle": "h", "items": payload})
	return rt, ids
}

func layoutBibliography(t *testing.T, styleXML, locale string, items ...map[string]any) []string {
	t.Helper()
	rt, ids := layoutRuntime(t, styleXML, locale, items...)
	out := layoutCall(t, rt, map[string]any{"op": "bibliography", "handle": "h", "format": "text", "ids": ids})
	return strings.Split(strings.TrimSpace(out["out"].(string)), "\n")
}

func layoutCitation(t *testing.T, styleXML, locale string, items ...map[string]any) string {
	t.Helper()
	rt, ids := layoutRuntime(t, styleXML, locale, items...)
	cites := []any{}
	for _, id := range ids {
		cites = append(cites, map[string]any{"id": id})
	}
	out := layoutCall(t, rt, map[string]any{"op": "citation", "handle": "h", "format": "text", "citationItems": cites})
	return out["out"].(string)
}

func layoutStyleFile(t *testing.T, parts ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func assertLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLocalizedLayoutBibliographyMatchesZotero(t *testing.T) {
	got := layoutBibliography(t, localizedLayoutStyle, "en-US",
		layoutItem("en", "en", "Attention is all you need", "Vaswani", "Shazeer", "Parmar"),
		layoutItem("gb", "en-GB", "Deep residual learning", "He", "Zhang", "Ren"),
		layoutItem("zh", "zh-CN", "数字人文视野下的古籍整理", "刘", "李", "王"),
		layoutItem("de", "de", "Über Netze", "Müller", "Schmidt", "Weber"),
		layoutItem("fr", "fr", "Les réseaux profonds", "Dupont", "Martin", "Petit"),
	)
	assertLines(t, got,
		"Vaswani et al., “Attention is all you need”.",
		"He et al., “Deep residual learning”.",
		"刘等，《数字人文视野下的古籍整理》。",
		"Müller et al., “Über Netze”.",
		"Dupont et al., «\u00a0Les réseaux profonds\u00a0»。",
	)
}

func TestLocalizedLayoutCitationMatchesZotero(t *testing.T) {
	en := layoutItem("en", "en", "Attention is all you need", "Vaswani", "Shazeer", "Parmar")
	zh := layoutItem("zh", "zh-CN", "数字人文视野下的古籍整理", "刘", "李", "王")
	fr := layoutItem("fr", "fr", "Les réseaux profonds", "Dupont", "Martin", "Petit")
	for _, tc := range []struct {
		items []map[string]any
		want  string
	}{
		{[]map[string]any{en}, "（Vaswani et al.)E"},
		{[]map[string]any{zh}, "（刘等）"},
		{[]map[string]any{en, zh}, "（Vaswani et al. ; 刘等）"},
		{[]map[string]any{zh, en}, "（刘等；Vaswani et al.)E"},
		{[]map[string]any{zh, en, fr}, "（刘等；Vaswani et al. ; Dupont等）"},
	} {
		if got := layoutCitation(t, localizedLayoutStyle, "en-US", tc.items...); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}

func TestChineseStyleWithoutLocalizedLayoutKeepsEnglishTermsForEnglishItems(t *testing.T) {
	en := layoutItem("en", "en", "Attention is all you need", "Vaswani, Ashish", "Shazeer, Noam", "Parmar, Niki", "Jones, Llion")
	zh := layoutItem("zh", "zh-CN", "数字人文视野下的古籍整理", "刘, 炜", "李, 明", "王, 芳", "赵, 强")
	assertLines(t,
		layoutBibliography(t, layoutStyleFile(t, "styles", "china-national-standard-gb-t-7714-2015-numeric.csl"), "zh-CN", en, zh),
		"[1] VASWANI A, SHAZEER N, PARMAR N, et al. Attention is all you need[J]. Nature, 2020, 1: 3.",
		"[2] 刘炜, 李明, 王芳, 等. 数字人文视野下的古籍整理[J]. Nature, 2020, 1: 3.",
	)
	authorDate := layoutStyleFile(t, "styles_extra", "gb-t-7714-2015-author-date.csl")
	if got, want := layoutCitation(t, authorDate, "zh-CN", en), "(Vaswani et al., 2020)"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got, want := layoutCitation(t, authorDate, "zh-CN", zh), "(刘等, 2020)"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestLayoutLanguageFallsBackToTitle(t *testing.T) {
	style := layoutStyleFile(t, "styles", "china-national-standard-gb-t-7714-2015-numeric.csl")
	for _, tc := range []struct {
		name, language, title, want string
	}{
		{"empty language, latin title", "", "Attention is all you need", "et al."},
		{"free text language, latin title", "English", "Attention is all you need", "et al."},
		{"three letter code", "eng", "Attention is all you need", "et al."},
		{"underscore tag", "en_US", "Attention is all you need", "et al."},
		{"empty language, chinese title", "", "基于 Transformer 的古籍整理", "等."},
		{"free text language, chinese title", "中文", "古籍整理", "等."},
		{"empty language, japanese title", "", "ニューラルネットワーク", "等."},
		{"empty language, title without letters", "", "1984", "等."},
		{"stated chinese wins over latin title", "zh-CN", "Attention is all you need", "等."},
		{"stated english wins over chinese title", "en", "古籍整理", "et al."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := layoutBibliography(t, style, "zh-CN", layoutItem("a", tc.language, tc.title, "Smith, Ann", "Brown, Bob", "Clark, Cat", "Davis, Dan"))
			if want := "CLARK C, " + tc.want; !strings.Contains(got[0], want) {
				t.Fatalf("got %q want %q", got[0], want)
			}
		})
	}
}

func TestLayoutLanguageGuessStaysOutOfOtherStyles(t *testing.T) {
	untagged := layoutItem("a", "", "Redes neuronales profundas", "Smith", "Brown", "Clark")
	spanish := strings.Replace(localizedLayoutStyle, `default-locale="zh-CN"`, `default-locale="es-ES"`, 1)
	assertLines(t, layoutBibliography(t, spanish, "es-ES", untagged), "Smith et\u00a0al.，«Redes neuronales profundas»。")

	noDefault := strings.NewReplacer(` default-locale="zh-CN"`, "", `locale="en de"`, `locale="ru"`, `locale="en"`, `locale="ru"`).Replace(localizedLayoutStyle)
	assertLines(t, layoutBibliography(t, noDefault, "en-US", layoutItem("a", "", "古籍整理", "Smith", "Brown", "Clark")), "Smith et al.，“古籍整理”。")

	plain := `<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0"><info><id>p</id><title>p</title><updated>2020-01-01T00:00:00+00:00</updated></info><citation><layout><text variable="title"/></layout></citation><bibliography et-al-min="3" et-al-use-first="1"><layout><names variable="author"><name form="short"/></names></layout></bibliography></style>`
	assertLines(t, layoutBibliography(t, plain, "zh-CN", layoutItem("a", "en", "Networks", "Smith", "Brown", "Clark")), "Smith等")
}

func TestLocalizedLayoutInLongBibliography(t *testing.T) {
	var items []map[string]any
	for i := range 40 {
		if i%2 == 0 {
			items = append(items, layoutItem("e"+strconv.Itoa(i), "en", "Networks", "Smith, Ann", "Brown, Bob", "Clark, Cat", "Davis, Dan"))
		} else {
			items = append(items, layoutItem("z"+strconv.Itoa(i), "zh-CN", "网络", "刘, 炜", "李, 明", "王, 芳", "赵, 强"))
		}
	}
	rt, ids := layoutRuntime(t, layoutStyleFile(t, "styles", "china-national-standard-gb-t-7714-2015-numeric.csl"), "zh-CN", items...)
	out := layoutCall(t, rt, map[string]any{"op": "bibliography_both", "handle": "h", "ids": ids})
	lines := strings.Split(strings.TrimSpace(out["text"].(string)), "\n")
	if len(lines) != 40 {
		t.Fatalf("got %d lines", len(lines))
	}
	for i, line := range lines {
		want := "CLARK C, et al. Networks"
		if i%2 == 1 {
			want = "王芳, 等. 网络"
		}
		if !strings.Contains(line, want) {
			t.Fatalf("line %d = %q want %q", i, line, want)
		}
	}
}
