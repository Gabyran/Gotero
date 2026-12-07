package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/termbase"
)

func termTestApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t)
	if _, err := a.st.AddTerm(termbase.Term{Src: "realismo mágico", Dst: "魔幻现实主义", Pair: "es→zh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddTerm(termbase.Term{Src: "El Dorado", Dst: "黄金国"}); err != nil {
		t.Fatal(err)
	}
	a.reloadTerms()
	return a
}

func TestCardTermsCaseAndPair(t *testing.T) {
	a := termTestApp(t)
	got := a.cardTerms("Estudiamos el REALISMO MÁGICO en clase.", "我们研究魔幻现实主义。", "es", "zh-CN")
	if len(got) != 1 {
		t.Fatalf("命中 %d 条：%+v", len(got), got)
	}
	if got[0].Src != "REALISMO MÁGICO" || got[0].Dst != "魔幻现实主义" {
		t.Fatalf("命中内容 %+v", got[0])
	}
	if len(got[0].DstRanges) != 1 {
		t.Fatalf("译文里的固定译法没标出来 %+v", got[0])
	}
	rs := []rune("我们研究魔幻现实主义。")
	r := got[0].DstRanges[0]
	if string(rs[r[0]:r[1]]) != "魔幻现实主义" {
		t.Fatalf("译文高亮的位置 %q", string(rs[r[0]:r[1]]))
	}
	if got := a.cardTerms("Estudiamos el realismo mágico.", "", "fr", "zh-CN"); len(got) != 0 {
		t.Fatalf("语言对不匹配还命中了 %+v", got)
	}
	if got := a.cardTerms("El Dorado existe.", "", "es", "zh-CN"); len(got) != 1 {
		t.Fatalf("不限定语言对的术语该命中 %+v", got)
	}
}

func TestCardTermsAccentOption(t *testing.T) {
	a := termTestApp(t)
	if got := a.cardTerms("Ayer hablabamos del tema.", "", "es", "zh-CN"); len(got) != 0 {
		t.Fatalf("默认区分重音，却命中了 %+v", got)
	}
	if _, err := a.st.AddTerm(termbase.Term{Src: "hablábamos", Dst: "我们当时在说", Pair: "es→zh"}); err != nil {
		t.Fatal(err)
	}
	a.reloadTerms()
	if got := a.cardTerms("Ayer hablabamos del tema.", "", "es", "zh-CN"); len(got) != 0 {
		t.Fatalf("默认还是不该命中 %+v", got)
	}
	a.setBoolPref(prefTermIgnoreAccent, true)
	if got := a.cardTerms("Ayer hablabamos del tema.", "", "es", "zh-CN"); len(got) != 1 {
		t.Fatalf("忽略重音后该命中 %+v", got)
	}
	a.setBoolPref(prefTermIgnoreAccent, false)
}

func TestTranslateCardsReplacesPlaceholders(t *testing.T) {
	a := termTestApp(t)
	var seen []string
	a.langtr.fn = func(ctx context.Context, text string, next bool) (trResult, error) {
		seen = append(seen, text)
		return trResult{Text: "我们在读 ⟦1⟧。", Detected: "es", Service: "假服务"}, nil
	}
	res, err := a.trTranslateCards(context.Background(), "Leemos el realismo mágico.", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "Leemos el ⟦1⟧." {
		t.Fatalf("发给翻译服务的是 %q", seen)
	}
	if res.Text != "我们在读 魔幻现实主义。" {
		t.Fatalf("译文 %q", res.Text)
	}
}

func TestTranslateCardsFallsBackWhenPlaceholderLost(t *testing.T) {
	a := termTestApp(t)
	var seen []string
	a.langtr.fn = func(ctx context.Context, text string, next bool) (trResult, error) {
		seen = append(seen, text)
		if strings.Contains(text, "⟦") {
			return trResult{Text: "标记被吞掉了", Detected: "es"}, nil
		}
		return trResult{Text: "正常译文", Detected: "es"}, nil
	}
	res, err := a.trTranslateCards(context.Background(), "Leemos el realismo mágico.", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[1] != "Leemos el realismo mágico." {
		t.Fatalf("回退时发给服务的是 %q", seen)
	}
	if res.Text != "正常译文" {
		t.Fatalf("回退后的译文 %q", res.Text)
	}
}

func TestTranslateCardsWithoutTerms(t *testing.T) {
	a := testApp(t)
	var seen string
	a.langtr.fn = func(ctx context.Context, text string, next bool) (trResult, error) {
		seen = text
		return trResult{Text: "ok"}, nil
	}
	a.reloadTerms()
	if _, err := a.trTranslateCards(context.Background(), "hola", false); err != nil {
		t.Fatal(err)
	}
	if seen != "hola" {
		t.Fatalf("没术语也改了原文 %q", seen)
	}
}

func TestSettingsTermsPane(t *testing.T) {
	a := testApp(t)
	a.set.pane = paneTerms
	tt := newV1Tester(t, a.settingsView, 900, 900)
	tt.Frame()
	if !tt.HasText("术语库") || !tt.HasText("还没有术语") || !tt.HasText("从 CSV 导入…") {
		t.Fatalf("术语库页面不对：%v", tt.Texts())
	}
	if err := tt.Click("添加第一条"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("新术语原文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("realismo mágico")
	if err := tt.Click("新术语译文"); err != nil {
		t.Fatal(err)
	}
	tt.Type("魔幻现实主义")
	if err := tt.Click("新术语语言对"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("es→zh"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	terms, err := a.st.Terms()
	if err != nil || len(terms) != 1 {
		t.Fatalf("添加后 %+v %v", terms, err)
	}
	if terms[0].Src != "realismo mágico" || terms[0].Dst != "魔幻现实主义" || terms[0].Pair != "es→zh" {
		t.Fatalf("存进去的 %+v", terms[0])
	}
	if !tt.HasText("第 1 条术语的原文") || !tt.HasText("第 1 条术语的译文") {
		t.Fatalf("列表没显示：%v", tt.Texts())
	}
	if got := a.terms.list; len(got) != 1 || got[0].Src != "realismo mágico" {
		t.Fatalf("列表缓存没刷新：%+v", got)
	}
	if err := tt.Click("第 1 条术语的译文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("魔幻现实主义文学")
	tt.Frame()
	terms, _ = a.st.Terms()
	if len(terms) != 1 || terms[0].Dst != "魔幻现实主义文学" {
		t.Fatalf("改译文后 %+v", terms)
	}
}

func TestSettingsTermsIgnoreAccentAndDelete(t *testing.T) {
	a := termTestApp(t)
	a.set.pane = paneTerms
	tt := newV1Tester(t, a.settingsView, 900, 900)
	tt.Frame()
	if err := tt.Click("匹配时忽略重音符号"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.termIgnoreAccent() {
		t.Fatal("忽略重音的选项没存上")
	}
	if err := tt.Click("匹配时忽略重音符号"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.termIgnoreAccent() {
		t.Fatal("取消忽略重音没生效")
	}
	if err := tt.Click("第 1 条术语的原文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删掉第 1 条术语"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	terms, _ := a.st.Terms()
	if len(terms) != 1 {
		t.Fatalf("删除后 %+v", terms)
	}
}

func TestSettingsTermsMarginaliaLayout(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	// Empty state at 760x560.
	{
		a := testApp(t)
		a.set.pane = paneTerms
		tt := newV1Tester(t, a.settingsView, 760, 560)
		tt.Frame()
		for _, want := range []string{"术语库", "还没有术语", "添加第一条", "从 CSV 导入…", "匹配选项", "匹配时忽略重音符号"} {
			if !tt.HasText(want) {
				t.Fatalf("empty state missing %q; texts=%v", want, tt.Texts())
			}
		}
	}

	// Populated state at 760x560 + Switch toggle via label click.
	{
		a := termTestApp(t)
		a.set.pane = paneTerms
		tt := newV1Tester(t, a.settingsView, 760, 900)
		tt.Frame()
		for _, want := range []string{"术语库", "术语列表", "原文", "译法", "语言", "备注", "匹配选项", "匹配时忽略重音符号"} {
			if !tt.HasText(want) {
				t.Fatalf("populated state missing %q; texts=%v", want, tt.Texts())
			}
		}
		if err := tt.Click("匹配时忽略重音符号"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !a.termIgnoreAccent() || !prefBool(a.st.Pref(prefTermIgnoreAccent, ""), false) {
			t.Fatal("clicking switch label did not toggle and persist prefTermIgnoreAccent")
		}
	}

	// English localization at 760x560.
	{
		i18n.SetLocale(i18n.EnUS)
		a := termTestApp(t)
		a.set.pane = paneTerms
		tt := newV1Tester(t, a.settingsView, 760, 560)
		tt.Frame()
		for _, want := range []string{"Glossary", "Terms", "Original", "Translation", "Language", "Note", "Matching", "Ignore diacritics when matching"} {
			if !tt.HasText(want) {
				t.Fatalf("en-US state missing %q; texts=%v", want, tt.Texts())
			}
		}
	}
}

func TestTermsWP9Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP9_SHOTS") == "" {
		t.Skip("set GOTERO_WP9_SHOTS=1 to write screenshots")
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Empty state (light).
	{
		a := testApp(t)
		a.set.pane = paneTerms
		tt := newV1Tester(t, a.settingsView, 760, 560)
		tt.Frame()
		wp2bWriteShot(t, tt, filepath.Join(dir, "wp9-terms-empty-light.png"))
	}

	// Populated state (light + dark), matching board examples.
	seed := func(t *testing.T) *App {
		t.Helper()
		a := testApp(t)
		rows := []termbase.Term{
			{Src: "realismo mágico", Dst: "魔幻现实主义", Pair: "es→zh", Note: "也译「神奇现实」"},
			{Src: "Boom latinoamericano", Dst: "拉美文学爆炸", Pair: "es→zh"},
			{Src: "esperpento", Dst: "荒诞剧", Pair: "es→zh", Note: "巴列-因克兰"},
			{Src: "novela de la tierra", Dst: "大地小说", Pair: "es→zh"},
			{Src: "criollismo", Dst: "克里奥约主义", Pair: "es→zh"},
			{Src: "attention", Dst: "注意力", Pair: "en→zh"},
		}
		var thirdID int64
		for i, r := range rows {
			id, err := a.st.AddTerm(r)
			if err != nil {
				t.Fatal(err)
			}
			if i == 2 {
				thirdID = id
			}
		}
		a.reloadTerms()
		a.termSig().editID.Set(thirdID)
		a.set.pane = paneTerms
		return a
	}

	aLight := seed(t)
	ttLight := newV1Tester(t, aLight.settingsView, 760, 560)
	ttLight.Frame()
	wp2bWriteShot(t, ttLight, filepath.Join(dir, "wp9-terms-light.png"))

	aDark := seed(t)
	ttDark := newV1Tester(t, aDark.settingsView, 760, 560)
	ttDark.SetDark(true)
	ttDark.Frame()
	wp2bWriteShot(t, ttDark, filepath.Join(dir, "wp9-terms-dark.png"))
}

func TestTermsImportExport(t *testing.T) {
	a := testApp(t)
	src := filepath.Join(t.TempDir(), "terms.csv")
	if err := os.WriteFile(src, termbase.CSV([]termbase.Term{{Src: "coronel", Dst: "上校", Pair: "es→zh"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) { return []string{src}, nil }
	a.termImportCSV()
	a.imp.wg.Wait()
	drainV1UI(a)
	if a.termSig().msg.Peek() != "已导入 1 条术语" {
		t.Fatalf("导入提示 %q", a.termSig().msg.Peek())
	}
	terms, _ := a.st.Terms()
	if len(terms) != 1 || terms[0].Src != "coronel" {
		t.Fatalf("导入后 %+v", terms)
	}

	out := filepath.Join(t.TempDir(), "out.csv")
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) { return out, nil }
	a.termExportCSV()
	a.imp.wg.Wait()
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "coronel") || !strings.Contains(string(data), "上校") {
		t.Fatalf("导出的 CSV %q", data)
	}
}

func TestVocabExportWritesFiles(t *testing.T) {
	a, _ := vocabTestApp(t)
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "vocab.csv")
	tsvPath := filepath.Join(dir, "anki.tsv")
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) {
		if strings.HasSuffix(o.DefaultPath, ".tsv") {
			return tsvPath, nil
		}
		return csvPath, nil
	}
	a.vocabExport(true)
	a.imp.wg.Wait()
	a.vocabExport(false)
	a.imp.wg.Wait()

	csvData, err := os.ReadFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(csvData), "词,原形,上下文") || !strings.Contains(string(csvData), "魔幻现实主义") {
		t.Fatalf("CSV %q", csvData)
	}
	tsvData, err := os.ReadFile(tsvPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(tsvData), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("TSV 行数 %d：%q", len(lines), tsvData)
	}
	for _, line := range lines {
		if strings.Count(line, "\t") != 1 {
			t.Fatalf("TSV 每行两列：%q", line)
		}
	}
}
