package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/termbase"
)

const prefTermIgnoreAccent = "termbase.ignoreAccent"

type termbaseState struct {
	loaded     bool
	list       []termbase.Term
	loadErr    string
	addPairSet bool
	focusCol   string
	pairPopID  int64

	once sync.Once
	view *termSignals
}

type termSignals struct {
	rev        *ui.Signal[int]
	query      *ui.Signal[string]
	msg        *ui.Signal[string]
	msgErr     *ui.Signal[bool]
	addSrc     *ui.Signal[string]
	addDst     *ui.Signal[string]
	addPair    *ui.Signal[string]
	creating   *ui.Signal[bool]
	editID     *ui.Signal[int64]
	pairPop    *ui.Signal[bool]
	newPairPop *ui.Signal[bool]
}

func (a *App) termSig() *termSignals {
	a.terms.once.Do(func() {
		a.terms.view = &termSignals{
			rev:        ui.NewSignal(0),
			query:      ui.NewSignal(""),
			msg:        ui.NewSignal(""),
			msgErr:     ui.NewSignal(false),
			addSrc:     ui.NewSignal(""),
			addDst:     ui.NewSignal(""),
			addPair:    ui.NewSignal(""),
			creating:   ui.NewSignal(false),
			editID:     ui.NewSignal[int64](0),
			pairPop:    ui.NewSignal(false),
			newPairPop: ui.NewSignal(false),
		}
	})
	return a.terms.view
}

func (a *App) termSetMsg(msg string, bad bool) {
	g := a.termSig()
	g.msg.Set(msg)
	g.msgErr.Set(bad)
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
	a.loadTerms()
	return a.terms.list
}

func (a *App) loadTerms() {
	if a.st == nil {
		return
	}
	list, err := a.st.Terms()
	if err != nil {
		a.terms.loadErr = err.Error()
		return
	}
	a.terms.list = list
	a.terms.loadErr = ""
	a.terms.loaded = true
}

func (a *App) reloadTerms() {
	a.loadTerms()
	a.syncUI(func() {
		bumpRev(a.termSig().rev)
		if a.terms.loadErr != "" {
			a.termSetMsg(a.terms.loadErr, true)
		}
	})
}

func (a *App) termHits(text, from, to string) []termbase.Hit {
	if !a.termsOn() {
		return nil
	}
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

func termHighlightSpans(text string, matches []termCardMatch, bg, fg s.Color, size float32) []ui.Span {
	if len(matches) == 0 {
		return []ui.Span{{Text: text, Style: s.Of(s.FontSize(size))}}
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
		sp := ui.Span{Text: string(rs[start:end]), Style: s.Of(s.FontSize(size))}
		if hi {
			sp.Style = s.Of(s.FontSize(size), s.Background(bg), s.TextColor(fg), s.Radius(3))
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
	return a.trTranslateWithDoc(ctx, "", text, next)
}

func (a *App) trTranslateTermAware(ctx context.Context, text string, next bool) (trResult, error) {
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

var termCommonPairs = []string{"es→zh", "en→zh", "fr→zh", "de→zh", "ja→zh"}

func (a *App) termEffectiveNewPair(list []termbase.Term) string {
	if a.terms.addPairSet {
		return strings.TrimSpace(a.termSig().addPair.Get())
	}
	if len(list) > 0 {
		return strings.TrimSpace(list[len(list)-1].Pair)
	}
	return ""
}

func (a *App) termPairLabel(pair string) string {
	p := strings.TrimSpace(pair)
	if p == "" {
		return tr("不限")
	}
	return p
}

func (a *App) termPairPillView(label string) {
	ui.Box().Style(s.Background(s.Palette.SurfacePressed), s.Radius(5), s.Padding(spaceHair, spaceGroup)).Children(func() {
		ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

func (a *App) termPairButton(accessLabel string, pair func() string) ui.Element {
	return ui.ButtonBase().Style(s.Background(s.Palette.SurfacePressed), s.Radius(5), s.Padding(spaceHair, spaceGroup),
		hoverFade(s.Background(s.Palette.Border))).Label(accessLabel).Children(func() {
		ui.Text(func() string { return a.termPairLabel(pair()) }).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

func termPairChip(label string, on func() bool, pick func()) {
	ui.DynamicOn(on, func(active bool) {
		c := ui.Current()
		look := []s.Attr{s.Padding(spaceTight, spaceGroup), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface), hoverFade(s.Background(s.Palette.SurfaceHover))}
		fg := s.TextColor(s.Palette.Text)
		if active {
			tint := func() s.Color {
				t := c.Theme()
				return colorMix(t.Resolve(t.Surface), t.Resolve(t.Accent), 0.12)
			}
			look = []s.Attr{s.Padding(spaceTight, spaceGroup), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Background(tint)}
			fg = s.TextColor(s.Palette.Accent)
		}
		ui.ButtonBase().Style(look...).Label(label).OnClick(pick).Children(func() {
			ui.Text(label).Style(s.FontSize(12), fg)
		})
	})
}

func (a *App) termPairPopoverContent(pair *ui.Signal[string], open *ui.Signal[bool], onChanged func()) {
	ui.Column().Style(s.Width(196), s.Gap(spaceGroup), s.Padding(spacePair)).Children(func() {
		ui.Text(tr("语言对")).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(pair).Placeholder("es→zh").OnSubmit(func() { open.Set(false) }).OnChange(onChanged).
			AutoFocus(ui.FocusOptions{PreventScroll: true}).Label(tr("语言对输入")).Style(s.Width(176))
		pick := func(v string) {
			pair.Set(v)
			onChanged()
			open.Set(false)
		}
		ui.Row().Style(s.Gap(spaceGroup), s.Wrap(true)).Children(func() {
			for _, cp := range termCommonPairs {
				termPairChip(cp, func() bool { return strings.EqualFold(strings.TrimSpace(pair.Get()), cp) }, func() { pick(cp) })
			}
			termPairChip(tr("不限"), func() bool { return strings.TrimSpace(pair.Get()) == "" }, func() { pick("") })
		})
	})
}

func (a *App) settingsTermsMatchingSection() {
	a.settingsCap(tr("匹配选项"), nil)
	a.settingsCard(func() {
		ignore := ui.NewSignal(a.termIgnoreAccent())
		a.settingsSwitchRow(tr("匹配时忽略重音符号"), tr("比如 hablabamos 也算命中 hablábamos"), ignore, func(on bool) {
			a.setBoolPref(prefTermIgnoreAccent, on)
			a.reloadTerms()
		})
	})
}

func (a *App) termList() []termbase.Term {
	a.termSig().rev.Get()
	return a.termsLoad()
}

func (a *App) termMsgLine() {
	g := a.termSig()
	c := ui.Current()
	text := func() string {
		if m := g.msg.Get(); m != "" {
			return m
		}
		g.rev.Get()
		return a.terms.loadErr
	}
	ui.Show(func() bool { return text() != "" }, func() {
		color := func() s.Color {
			t := c.Theme()
			g.rev.Get()
			if g.msgErr.Get() || a.terms.loadErr != "" {
				return t.Resolve(t.Danger)
			}
			return t.Resolve(t.TextMuted)
		}
		ui.Text(text).Style(s.FontSize(12), s.TextColor(color), s.Padding(0, spaceTight))
	})
}

func (a *App) settingsTerms() {
	if !a.termsOn() {
		return
	}
	g := a.termSig()
	a.loadTerms()
	empty := ui.NewMemo(func() bool { return len(a.termList()) == 0 && !g.creating.Get() })
	ui.DynamicOn(empty.Get, func(isEmpty bool) {
		if isEmpty {
			a.termsEmpty()
		} else {
			a.termsTable()
		}
		a.settingsTermsMatchingSection()
	})
}

func (a *App) termsEmpty() {
	g := a.termSig()
	muted := s.TextColor(s.Palette.TextMuted)
	a.settingsCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(spaceZone, spaceSection, spaceSection, spaceSection)).Children(func() {
			ui.Text(tr("还没有术语")).Style(s.FontSize(15), s.FontWeight(500))
			ui.Box().Style(s.Height(spaceGroup))
			ui.Text(tr("记下一个词的固定译法，以后翻到它就不会译成别的说法。")).Style(s.FontSize(12.5), muted, s.TextAlign(s.Center), s.MaxWidth(400))
			ui.Box().Style(s.Height(spaceInset))
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.Radius(8), s.BorderWidth(1),
				s.BorderColor(s.Palette.Border), s.BorderStyle(s.Dashed)).Children(func() {
				ui.Text("realismo mágico").Style(s.FontSize(13))
				ui.Text("→").Style(s.FontSize(13), muted)
				ui.Text(tr("魔幻现实主义")).Style(s.FontSize(13))
				a.termPairPillView(tr("es→zh"))
			})
			ui.Box().Style(s.Height(spaceInset))
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton(tr("添加第一条")).OnClick(func() {
					a.terms.focusCol = "new-src"
					g.creating.Set(true)
				})
				ui.Button(tr("从 CSV 导入…")).OnClick(a.termImportCSV)
			})
		})
	})
	ui.Text(tr("CSV 两列就够：原文、译法；第三列语言、第四列备注可以不填。")).Style(s.FontSize(12), muted, s.Padding(0, spaceTight))
	a.termMsgLine()
}

type termRowKey struct {
	ID int64
	N  int
}

func (a *App) termRows() []termRowKey {
	list := a.termList()
	q := strings.ToLower(strings.TrimSpace(a.termSig().query.Get()))
	out := make([]termRowKey, 0, len(list))
	for i, term := range list {
		if q != "" {
			hay := strings.ToLower(term.Src + " " + term.Dst + " " + term.Note + " " + term.Pair)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, termRowKey{ID: term.ID, N: i + 1})
	}
	return out
}

func (a *App) termsTable() {
	g := a.termSig()
	c := ui.Current()
	muted := s.TextColor(s.Palette.TextMuted)
	count := func() int { return len(a.termList()) }

	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.SearchField(g.query).Placeholder(tr("搜原文、译法或备注")).Label(tr("搜索术语")).Style(s.Grow(1), s.MinWidth(0))
		ui.Button(tr("导入 CSV…")).OnClick(a.termImportCSV)
		ui.Button(tr("导出 CSV…")).Disabled(func() bool { return count() == 0 }).OnClick(a.termExportCSV)
	})

	a.settingsCap(tr("术语列表"), func() {
		ui.Text(func() string { return trf("共 %d 条", count()) }).Style(s.FontSize(12), muted)
	})

	rows := ui.NewMemoFunc(a.termRows, slices.Equal[[]termRowKey])
	a.settingsCard(func() {
		head := func() s.Color { return marginColor(c.Theme()) }
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(0, spaceInset), s.MinHeight(30),
			s.Background(head), s.Radius(9, 9, 0, 0)).Children(func() {
			title := func(text string, size ...s.Attr) {
				ui.Box().Style(size...).Children(func() {
					ui.Text(text).Style(s.FontSize(12), s.FontWeight(500), muted)
				})
			}
			title(tr("原文"), s.Grow(1.25), s.Basis(0), s.MinWidth(0))
			ui.Box().Style(s.Width(12), s.NoShrink(true))
			title(tr("译法"), s.Grow(1), s.Basis(0), s.MinWidth(0))
			title(tr("语言"), s.Width(64), s.NoShrink(true))
			title(tr("备注"), s.Width(100), s.NoShrink(true))
			ui.Box().Style(s.Width(36), s.NoShrink(true))
		})
		a.settingsRowSep()

		ui.For(rows, func(k termRowKey) termRowKey { return k }, a.termRow)

		ui.Show(func() bool { return count() > 0 && len(rows.Get()) == 0 }, func() {
			ui.Row().Style(s.Align(s.Center), s.Padding(spacePair, spaceInset)).Children(func() {
				ui.Text(tr("没有匹配的术语")).Style(s.FontSize(12.5), muted)
			})
			a.settingsRowSep()
		})

		a.termNewRow()
	})

	ui.Text(func() string {
		n, shown := count(), len(rows.Get())
		if n == 0 {
			return tr("填好原文和固定译法，点「添加」或按回车保存。")
		}
		if shown != n && strings.TrimSpace(g.query.Get()) != "" {
			return trf("匹配 %d / %d 条 · 点任意一格直接改，改完就存。语言跟着上一条走，可以点开换。", shown, n)
		}
		return trf("共 %d 条 · 点任意一格直接改，改完就存。语言跟着上一条走，可以点开换。", n)
	}).Style(s.FontSize(12), muted, s.Padding(0, spaceTight))
	a.termMsgLine()
}

func (a *App) termIndex(id int64) int {
	for i, t := range a.terms.list {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (a *App) termByID(id int64) termbase.Term {
	if i := a.termIndex(id); i >= 0 {
		return a.terms.list[i]
	}
	return termbase.Term{}
}

func (a *App) termStartEdit(id int64, col string) {
	g := a.termSig()
	a.terms.focusCol = col
	g.pairPop.Set(false)
	g.newPairPop.Set(false)
	g.editID.Set(id)
}

func (a *App) termDelete(id int64) {
	g := a.termSig()
	if err := a.st.DeleteTerm(id); err != nil {
		a.termSetMsg(err.Error(), true)
		return
	}
	a.termSetMsg(tr("已删除这条术语"), false)
	if g.editID.Peek() == id {
		g.editID.Set(0)
	}
	a.reloadTerms()
}

func (a *App) termRow(k termRowKey) {
	g := a.termSig()
	c := ui.Current()
	editing := ui.NewMemo(func() bool { return g.editID.Get() == k.ID })
	hovered := ui.NewSignal(false)
	bg := func() s.Color {
		t := c.Theme()
		if editing.Get() {
			return colorMix(t.Resolve(t.Surface), t.Resolve(t.Accent), 0.05)
		}
		return s.Transparent
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, spaceInset), s.MinHeight(38), s.Background(bg))
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		ui.Show(editing.Get, func() { a.termRowEditor(k) }, func() { a.termRowView(k) })
		ui.Row().Style(s.Width(36), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return editing.Get() || hovered.Get() }, func() {
				ui.ButtonBase().Style(s.Width(26), s.Height(26), s.Radius(6), s.Justify(s.Center), s.Align(s.Center),
					hoverFade(s.Background(s.Palette.SurfaceHover))).
					Label(trf("删掉第 %d 条术语", k.N)).Tooltip(tr("删掉这条")).
					OnClick(func() { a.termDelete(k.ID) }).
					Children(func() {
						ui.Icon(icons.Get("trash-2")).Style(s.FontSize(14), s.TextColor(s.Palette.Danger))
					})
			})
		})
	})
	a.settingsRowSep()
}

func (a *App) termArrow() {
	ui.Text("→").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(12), s.NoShrink(true))
}

func (a *App) termRowView(k termRowKey) {
	g := a.termSig()
	term := a.termByID(k.ID)
	cell := func(label, col, text string, look []s.Attr, textLook ...s.Attr) {
		attrs := append([]s.Attr{s.Padding(spaceTight, 0), s.Justify(s.Start), s.MinHeight(24)}, look...)
		ui.ButtonBase().Style(attrs...).Label(label).OnClick(func() { a.termStartEdit(k.ID, col) }).Children(func() {
			if text != "" {
				ui.Text(text).Style(append(textLook, s.SingleLine(true))...)
			}
		})
	}
	cell(trf("第 %d 条术语的原文", k.N), "src", term.Src, []s.Attr{s.Grow(1.25), s.Basis(0), s.MinWidth(0)}, s.FontSize(13))
	a.termArrow()
	cell(trf("第 %d 条术语的译文", k.N), "dst", term.Dst, []s.Attr{s.Grow(1), s.Basis(0), s.MinWidth(0)}, s.FontSize(13))
	ui.Box().Style(s.Width(64), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		a.termPairButton(trf("第 %d 条术语的语言对", k.N), func() string { return term.Pair }).OnClick(func() {
			a.termStartEdit(k.ID, "")
			a.terms.pairPopID = k.ID
			g.pairPop.Set(true)
		})
	})
	cell(trf("第 %d 条术语的备注", k.N), "note", term.Note, []s.Attr{s.Width(100), s.NoShrink(true)}, s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

func (a *App) termRowEditor(k termRowKey) {
	g := a.termSig()
	term := a.termByID(k.ID)
	src, dst := ui.NewSignal(term.Src), ui.NewSignal(term.Dst)
	pair, note := ui.NewSignal(term.Pair), ui.NewSignal(term.Note)
	save := func() {
		i := a.termIndex(k.ID)
		if i < 0 {
			return
		}
		t := &a.terms.list[i]
		t.Src, t.Dst, t.Pair, t.Note = src.Peek(), dst.Peek(), pair.Peek(), note.Peek()
		a.termSaveRow(i)
	}
	done := func() { g.editID.Set(0) }
	focus := a.terms.focusCol
	a.terms.focusCol = ""
	field := func(v *ui.Signal[string], col, label, hint string, look ...s.Attr) {
		in := ui.TextInput(v).Placeholder(hint).OnSubmit(done).OnChange(save)
		if focus == col {
			in.AutoFocus(ui.FocusOptions{PreventScroll: true})
		}
		in.Label(label).Style(look...)
	}
	field(src, "src", trf("第 %d 条术语的原文", k.N), "", s.Grow(1.25), s.Basis(0), s.MinWidth(0))
	a.termArrow()
	field(dst, "dst", trf("第 %d 条术语的译文", k.N), "", s.Grow(1), s.Basis(0), s.MinWidth(0))
	ui.Box().Style(s.Width(64), s.NoShrink(true), s.Align(s.Start)).Children(func() {
		pb := a.termPairButton(trf("第 %d 条术语的语言对", k.N), pair.Get)
		pb.OnClick(func() {
			a.terms.pairPopID = k.ID
			g.pairPop.Set(!g.pairPop.Peek())
		})
		marginPopover(pb, g.pairPop, func() { a.termPairPopoverContent(pair, g.pairPop, save) })
	})
	field(note, "note", trf("第 %d 条术语的备注", k.N), tr("备注"), s.Width(100), s.NoShrink(true))
}

func (a *App) termNewRow() {
	g := a.termSig()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, spaceInset), s.MinHeight(38)).Children(func() {
		in := ui.TextInput(g.addSrc).Placeholder(tr("新原文")).OnSubmit(a.termAdd)
		if a.terms.focusCol == "new-src" {
			a.terms.focusCol = ""
			in.AutoFocus(ui.FocusOptions{PreventScroll: true})
		}
		in.Label(tr("新术语原文")).Style(s.Grow(1.25), s.Basis(0), s.MinWidth(0))
		a.termArrow()
		ui.TextInput(g.addDst).Placeholder(tr("固定译法")).OnSubmit(a.termAdd).Label(tr("新术语译文")).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))

		newPair := func() string { return a.termEffectiveNewPair(a.termList()) }
		ui.Box().Style(s.Width(64), s.NoShrink(true), s.Align(s.Start)).Children(func() {
			pb := a.termPairButton(tr("新术语语言对"), newPair)
			pb.OnClick(func() {
				if !a.terms.addPairSet {
					g.addPair.Set(strings.TrimSpace(newPair()))
				}
				g.newPairPop.Set(!g.newPairPop.Peek())
			})
			marginPopover(pb, g.newPairPop, func() {
				a.termPairPopoverContent(g.addPair, g.newPairPop, func() {
					a.terms.addPairSet = true
					bumpRev(g.rev)
				})
			})
		})

		ui.Box().Style(s.Width(100), s.NoShrink(true))

		ui.Row().Style(s.Width(36), s.NoShrink(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.Button(tr("添加")).Disabled(func() bool {
				return strings.TrimSpace(g.addSrc.Get()) == "" || strings.TrimSpace(g.addDst.Get()) == ""
			}).OnClick(a.termAdd)
		})
	})
}

func (a *App) termAdd() {
	g := a.termSig()
	src := strings.TrimSpace(g.addSrc.Peek())
	dst := strings.TrimSpace(g.addDst.Peek())
	if src == "" || dst == "" {
		return
	}
	pair := strings.TrimSpace(a.termEffectiveNewPair(a.terms.list))
	if _, err := a.st.AddTerm(termbase.Term{Src: src, Dst: dst, Pair: pair}); err != nil {
		a.termSetMsg(err.Error(), true)
		return
	}
	g.addSrc.Set("")
	g.addDst.Set("")
	g.addPair.Set("")
	a.terms.addPairSet = false
	a.termSetMsg(trf("已添加「%s」", src), false)
	a.reloadTerms()
	g.creating.Set(false)
}

func (a *App) termSaveRow(i int) {
	list := a.terms.list
	if i < 0 || i >= len(list) {
		return
	}
	if strings.TrimSpace(list[i].Src) == "" || strings.TrimSpace(list[i].Dst) == "" {
		a.termSetMsg(tr("原文和译文都不能空着，这条先不保存"), true)
		return
	}
	if err := a.st.UpdateTerm(list[i]); err != nil {
		a.termSetMsg(err.Error(), true)
		return
	}
	a.termSetMsg("", false)
}

func (a *App) termImportCSV() {
	a.bg(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title:   tr("导入术语库"),
			Filters: []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		fail := func(err error) { a.onUI(func() { a.termSetMsg(err.Error(), true) }) }
		data, err := os.ReadFile(paths[0])
		if err != nil {
			fail(err)
			return
		}
		list, err := termbase.ParseCSV(data)
		if err != nil {
			fail(err)
			return
		}
		n, err := a.st.ImportTerms(list)
		if err != nil {
			fail(err)
			return
		}
		a.onUI(func() {
			a.termSetMsg(trf("已导入 %d 条术语", n), false)
			a.reloadTerms()
			a.termSig().creating.Set(false)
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
			Title:       tr("导出术语库"),
			DefaultPath: tr("术语库.csv"),
			Filters:     []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, termbase.CSV(list), 0o644); err != nil {
			a.onUI(func() { a.termSetMsg(err.Error(), true) })
			return
		}
		a.onUI(func() { a.termSetMsg(trf("已导出到 %s", filepath.Base(path)), false) })
	})
}
