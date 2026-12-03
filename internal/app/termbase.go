package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/termbase"
)

const prefTermIgnoreAccent = "termbase.ignoreAccent"

type termbaseState struct {
	loaded  bool
	dirty   bool
	list    []termbase.Term
	query   string
	msg     string
	addSrc  string
	addDst  string
	addPair string
}

type termCardMatch struct {
	Src       string
	Dst       string
	DstRanges [][2]int
}

func (a *App) termIgnoreAccent() bool {
	return prefBool(a.st.Pref(prefTermIgnoreAccent, ""), false)
}

func (a *App) termOptions() termbase.Options {
	return termbase.Options{IgnoreAccent: a.termIgnoreAccent()}
}

func (a *App) termsLoad() []termbase.Term {
	if a.terms.loaded {
		return a.terms.list
	}
	a.reloadTerms()
	return a.terms.list
}

func (a *App) reloadTerms() {
	if a.st == nil {
		return
	}
	list, err := a.st.Terms()
	if err != nil {
		a.terms.msg = err.Error()
		return
	}
	a.terms.list = list
	a.terms.loaded = true
}

func (a *App) termHits(text, from, to string) []termbase.Hit {
	list := a.termsLoad()
	if len(list) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	use := make([]termbase.Term, 0, len(list))
	for _, t := range list {
		if strings.TrimSpace(t.Src) == "" || strings.TrimSpace(t.Dst) == "" {
			continue
		}
		if termbase.PairMatches(t.Pair, from, to) {
			use = append(use, t)
		}
	}
	if len(use) == 0 {
		return nil
	}
	return termbase.Find(text, use, a.termOptions())
}

func (a *App) termHitsForTarget(text, to string) []termbase.Hit {
	list := a.termsLoad()
	if len(list) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	use := make([]termbase.Term, 0, len(list))
	for _, t := range list {
		if strings.TrimSpace(t.Src) == "" || strings.TrimSpace(t.Dst) == "" {
			continue
		}
		_, pt := termbase.SplitPair(t.Pair)
		if termbase.SideMatches(pt, to) {
			use = append(use, t)
		}
	}
	if len(use) == 0 {
		return nil
	}
	return termbase.Find(text, use, a.termOptions())
}

func (a *App) cardTerms(src, dst, from, to string) []termCardMatch {
	hits := a.termHits(src, from, to)
	if len(hits) == 0 {
		return nil
	}
	rs := []rune(src)
	var out []termCardMatch
	seen := map[string]int{}
	for _, h := range hits {
		if h.Start < 0 || h.End > len(rs) || h.Start >= h.End {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(h.Term.Dst))
		if _, ok := seen[key]; ok {
			continue
		}
		m := termCardMatch{Src: string(rs[h.Start:h.End]), Dst: h.Term.Dst}
		if strings.TrimSpace(dst) != "" {
			dh := termbase.Find(dst, []termbase.Term{{Src: h.Term.Dst, Dst: h.Term.Dst}}, a.termOptions())
			for _, d := range dh {
				m.DstRanges = append(m.DstRanges, [2]int{d.Start, d.End})
			}
		}
		seen[key] = len(out)
		out = append(out, m)
	}
	return out
}

func termHighlightSpans(text string, matches []termCardMatch, bg, fg ui.Color, size float32) []ui.Span {
	if len(matches) == 0 {
		return []ui.Span{{Text: text, Size: size}}
	}
	rs := []rune(text)
	in := func(i int) bool {
		for _, m := range matches {
			for _, r := range m.DstRanges {
				if i >= r[0] && i < r[1] {
					return true
				}
			}
		}
		return false
	}
	var spans []ui.Span
	start := 0
	cur := false
	flush := func(end int, hi bool) {
		if end <= start {
			return
		}
		sp := ui.Span{Text: string(rs[start:end]), Size: size}
		if hi {
			sp.Background = bg
			sp.Color = fg
			sp.Radius = 3
		}
		spans = append(spans, sp)
	}
	for i := 0; i < len(rs); i++ {
		hi := in(i)
		if i == 0 {
			cur = hi
			continue
		}
		if hi != cur {
			flush(i, cur)
			start, cur = i, hi
		}
	}
	flush(len(rs), cur)
	return spans
}

func (a *App) trTranslateCards(ctx context.Context, text string, next bool) (trResult, error) {
	hits := a.termHitsForTarget(text, a.trTarget())
	if len(hits) == 0 {
		return a.trTranslate(ctx, text, next)
	}
	plan := termbase.NewPlan(text, hits)
	res, err := a.trTranslate(ctx, plan.Text, next)
	if err != nil {
		return res, err
	}
	if out, ok := plan.Restore(res.Text); ok {
		res.Text = out
		return res, nil
	}
	return a.trTranslate(ctx, text, false)
}

func (a *App) settingsTerms(c *ui.Context) {
	t := c.Theme()
	if a.terms.dirty {
		a.terms.dirty = false
		a.terms.loaded = false
		a.reloadTerms()
	}
	a.settingsSection(c, "术语库")
	a.settingsHint(c, "这里维护「原文 → 固定译法」。翻译时命中术语会在译文卡片里标出来；支持的翻译服务还会先把术语换成占位符，译完再换回固定译法。")
	ignore := a.termIgnoreAccent()
	if ui.Checkbox(c, &ignore, "匹配时忽略重音符号（比如 hablabamos 也算命中 hablábamos）").FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefTermIgnoreAccent, ignore)
		a.reloadTerms()
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		if ui.TextInput(c, &a.terms.query).Width(200).Label("搜索术语").Placeholder("搜原文、译文或备注").Changed() {
			a.reloadTerms()
		}
		if ui.Button(c, "导入 CSV").Clicked() {
			a.termImportCSV()
		}
		if ui.Button(c, "导出 CSV").Disabled(len(a.termsLoad()) == 0).Clicked() {
			a.termExportCSV()
		}
	})
	ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
		ui.TextInput(c, &a.terms.addSrc).Width(180).Label("新术语原文").Placeholder("原文，比如 realismo mágico")
		ui.TextInput(c, &a.terms.addDst).Width(180).Label("新术语译文").Placeholder("固定译法，比如 魔幻现实主义")
		ui.TextInput(c, &a.terms.addPair).Width(90).Label("新术语语言对").Placeholder("es→zh")
		if ui.PrimaryButton(c, "添加术语").Disabled(strings.TrimSpace(a.terms.addSrc) == "" || strings.TrimSpace(a.terms.addDst) == "").Clicked() {
			a.termAdd()
		}
	})
	list := a.termsLoad()
	q := strings.ToLower(strings.TrimSpace(a.terms.query))
	shown := 0
	for i := range list {
		term := list[i]
		if q != "" {
			hay := strings.ToLower(term.Src + " " + term.Dst + " " + term.Note + " " + term.Pair)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		shown++
		idx := i
		row := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(3, 0)
		row.Children(func() {
			term := a.termAt(idx)
			if term == nil {
				return
			}
			if ui.TextInput(c, &term.Src).Grow(1).Label(fmt.Sprintf("第 %d 条术语的原文", idx+1)).Changed() {
				a.termSaveRow(idx)
			}
			ui.Text(c, "→").FontSize(11).TextColor(t.TextMuted)
			if ui.TextInput(c, &term.Dst).Grow(1).Label(fmt.Sprintf("第 %d 条术语的译文", idx+1)).Changed() {
				a.termSaveRow(idx)
			}
			if ui.TextInput(c, &term.Pair).Width(70).Label(fmt.Sprintf("第 %d 条术语的语言对", idx+1)).Placeholder("es→zh").Changed() {
				a.termSaveRow(idx)
			}
			if ui.TextInput(c, &term.Note).Width(90).Label(fmt.Sprintf("第 %d 条术语的备注", idx+1)).Placeholder("备注").Changed() {
				a.termSaveRow(idx)
			}
			del := ui.Button(c.Key(fmt.Sprintf("term-del:%d", term.ID)), "").Label(fmt.Sprintf("删掉第 %d 条术语", idx+1))
			del.Children(func() { ui.Text(c, "删除").FontSize(11) })
			if del.Clicked() {
				if err := a.st.DeleteTerm(term.ID); err != nil {
					a.terms.msg = err.Error()
				} else {
					a.terms.msg = "已删除这条术语"
					a.terms.dirty = true
				}
				a.termInvalidateSettings()
			}
		})
	}
	if shown == 0 {
		a.settingsHint(c, "还没有术语。上面填好原文和固定译法，点「添加术语」。")
	}
	if a.terms.msg != "" {
		ui.Text(c, a.terms.msg).FontSize(11).TextColor(t.TextMuted)
	}
}

func (a *App) termAdd() {
	src := strings.TrimSpace(a.terms.addSrc)
	dst := strings.TrimSpace(a.terms.addDst)
	if src == "" || dst == "" {
		return
	}
	if _, err := a.st.AddTerm(termbase.Term{Src: src, Dst: dst, Pair: strings.TrimSpace(a.terms.addPair)}); err != nil {
		a.terms.msg = err.Error()
		return
	}
	a.terms.addSrc, a.terms.addDst, a.terms.addPair = "", "", ""
	a.terms.msg = "已添加「" + src + "」"
	a.reloadTerms()
	a.termInvalidateSettings()
}

func (a *App) termAt(i int) *termbase.Term {
	if i < 0 || i >= len(a.terms.list) {
		return nil
	}
	return &a.terms.list[i]
}

func (a *App) termSaveRow(i int) {
	list := a.terms.list
	if i < 0 || i >= len(list) {
		return
	}
	if strings.TrimSpace(list[i].Src) == "" || strings.TrimSpace(list[i].Dst) == "" {
		a.terms.msg = "原文和译文都不能空着，这条先不保存"
		return
	}
	if err := a.st.UpdateTerm(list[i]); err != nil {
		a.terms.msg = err.Error()
		return
	}
	a.terms.msg = ""
}

func (a *App) termInvalidateSettings() {
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
}

func (a *App) termImportCSV() {
	a.bg(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title:   "导入术语库",
			Filters: []mygo.FileFilter{{Name: "CSV 文件", Extensions: []string{"csv"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error() })
			return
		}
		list, err := termbase.ParseCSV(data)
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error() })
			return
		}
		n, err := a.st.ImportTerms(list)
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error() })
			return
		}
		a.onUI(func() {
			a.terms.msg = fmt.Sprintf("已导入 %d 条术语", n)
			a.reloadTerms()
			a.termInvalidateSettings()
		})
	})
}

func (a *App) termExportCSV() {
	list := append([]termbase.Term(nil), a.termsLoad()...)
	if len(list) == 0 {
		return
	}
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "导出术语库",
			DefaultPath: "术语库.csv",
			Filters:     []mygo.FileFilter{{Name: "CSV 文件", Extensions: []string{"csv"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, termbase.CSV(list), 0o644); err != nil {
			a.onUI(func() { a.terms.msg = err.Error() })
			return
		}
		a.onUI(func() { a.terms.msg = "已导出到 " + filepath.Base(path) })
	})
}
