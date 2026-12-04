package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

const (
	prefJRankKey     = "jrank.easyscholarKey"
	prefJRankFields  = "jrank.fields"
	prefJRankAuto    = "jrank.auto"
	prefJRankExtra   = "jrank.writeExtra"
	prefJRankFree    = "jrank.free"
	jrankHome        = "https://www.easyscholar.cc"
	jrankKindRank    = "jrank"
	jrankKindIF      = "jif"
	jrankKindCAS     = "jcas"
	jrankKindJCR     = "jjcr"
	jrankVerifyLimit = 20 * time.Second
	jrankIFCeiling   = 100000.0
)

type jrankMsgKind int

const (
	jrankMsgMuted jrankMsgKind = iota
	jrankMsgOK
	jrankMsgBad
	jrankMsgWarn
)

type jrankSettings struct {
	loaded     bool
	input      string
	busy       bool
	msg        string
	kind       jrankMsgKind
	extraQueue []int64
}

func (a *App) startJournalRank() {
	if a.st == nil {
		return
	}
	a.jrank = jrank.NewService(a.st, jrank.NewClient(), func(drained bool) {
		a.onUI(func() { a.jrankChanged(drained) })
	})
	if a.st.PrefBool(prefJRankFree, true) {
		a.jrank.SetFreeClient(jrank.NewFreeClient())
	}
	a.jrankSel = jrank.ParseSelection(a.st.Pref(prefJRankFields, ""))
	a.jrank.SetKey(a.st.Pref(prefJRankKey, ""))
}

func (a *App) stopJournalRank() {
	if a.jrank != nil {
		a.jrank.Close()
	}
}

func (a *App) jrankChanged(drained bool) {
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
	if a.jrank != nil {
		if p := a.jrank.Batch(); p.Running && p.Total > 0 && !drained {
			a.setStatus(trf("正在更新期刊分区 %d/%d", p.Done, p.Total))
		}
	}
	if drained {
		a.jrankFlushExtra()
	}
	if !drained || !a.jrankSortWait {
		return
	}
	a.jrankSortWait = false
	if a.query != "" || a.lib.chosen.Len() > 1 || !jrankSortKey(a.sortKeyFor(a.sort)) {
		return
	}
	keep := a.selID
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	}
	a.setStatus(tr("期刊分区查完了，已经重新排好"))
}

func isJRankKind(kind string) bool {
	return kind == jrankKindRank || kind == jrankKindIF || kind == jrankKindCAS || kind == jrankKindJCR
}

func jrankSortKey(key string) bool {
	c, ok := columnByID(key)
	return ok && isJRankKind(c.Kind)
}

func (a *App) jrankSelection() jrank.Selection {
	if a.jrankSel != nil {
		return a.jrankSel
	}
	if a.st == nil {
		return jrank.ParseSelection("")
	}
	a.jrankSel = jrank.ParseSelection(a.st.Pref(prefJRankFields, ""))
	return a.jrankSel
}

func (a *App) jrankAuto() bool {
	return a.st != nil && a.st.PrefBool(prefJRankAuto, true)
}

func (a *App) jrankExtraOn() bool {
	return a.st != nil && a.st.PrefBool(prefJRankExtra, false)
}

func (a *App) jrankFreeOn() bool {
	return a.st != nil && a.st.PrefBool(prefJRankFree, true)
}

func jrankVenueField(typ string, field func(string) string) string {
	var names []string
	switch typ {
	case "journalArticle":
		names = []string{"publicationTitle"}
	case "conferencePaper":
		names = []string{"proceedingsTitle", "publicationTitle", "conferenceName"}
	}
	for _, n := range names {
		if strings.TrimSpace(field(n)) != "" {
			return n
		}
	}
	return ""
}

func jrankVenue(typ string, field func(string) string) string {
	n := jrankVenueField(typ, field)
	if n == "" {
		return ""
	}
	return strings.TrimSpace(field(n))
}

var jrankVenueFields = []string{"publicationTitle", "proceedingsTitle", "conferenceName", "ISSN"}

func (a *App) jrankRowVenue(r store.Row) jrank.Venue {
	return a.jrankVenueOf(r.Type, a.rowExtra[r.ID].Fields)
}

func (a *App) jrankVenueOf(typ string, fields map[string]string) jrank.Venue {
	return jrank.Venue{Name: jrankVenue(typ, func(n string) string { return fields[n] }), ISSN: strings.TrimSpace(fields["ISSN"])}
}

func (a *App) jrankReady() bool {
	return a.jrank != nil && (a.jrank.HasKey() || a.jrank.FreeOn())
}

func (a *App) jrankGet(v jrank.Venue, front bool) jrank.Entry {
	return a.jrank.GetISSN(v.Name, v.ISSN, front)
}

var jrankEnReplacer = strings.NewReplacer(
	"中科院预警", "CAS Warning",
	"中科院 ", "CAS ",
	"1区", "Tier 1",
	"2区", "Tier 2",
	"3区", "Tier 3",
	"4区", "Tier 4",
	"5年 IF", "5-Yr IF",
	"CSSCI 扩展版", "CSSCI Ext.",
	"CSCD 核心库", "CSCD Core",
	"CSCD 扩展库", "CSCD Ext.",
	"北大核心", "PKU Core",
	"科技核心", "CSTPCD",
	"自定义数据集", "Custom Dataset",
	"近两年篇均被引 ", "2-Yr Mean Citations ",
	"被引 ", "Citations ",
	"h 指数 ", "h-index ",
	"预警", "Warning",
)

func jrankLocalizeText(s string) string {
	if s == "" || i18n.Current() != i18n.EnUS {
		return s
	}
	return jrankEnReplacer.Replace(s)
}

type jrankPillTier int

const (
	jrankPillOutline jrankPillTier = iota
	jrankPillTier1
	jrankPillTier2
	jrankPillWarn
)

func classifyJRankPill(first string) jrankPillTier {
	s := strings.TrimSpace(first)
	upper := strings.ToUpper(s)
	switch {
	case s == "预警" || strings.EqualFold(s, "Warning"):
		return jrankPillWarn
	case upper == "Q1" || upper == "CCF A" || strings.Contains(s, "1区") || strings.Contains(upper, "TIER 1"):
		return jrankPillTier1
	case upper == "Q2" || upper == "CCF B" || strings.Contains(s, "2区") || strings.Contains(upper, "TIER 2"):
		return jrankPillTier2
	default:
		return jrankPillOutline
	}
}

func jrankWarnIcon(c *ui.Context, col ui.Color) {
	ui.Box(c).Size(11, 11).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
		tri := (&ui.Path{}).
			MoveTo(r.X+r.W*0.5, r.Y+1.2).
			LineTo(r.X+r.W-1.0, r.Y+r.H-1.2).
			LineTo(r.X+1.0, r.Y+r.H-1.2).
			Close()
		p.StrokePath(tri.Join(ui.RoundJoin), 1.2, col)
		bang := (&ui.Path{}).MoveTo(r.X+r.W*0.5, r.Y+4.2).LineTo(r.X+r.W*0.5, r.Y+6.6)
		p.StrokePath(bang.Cap(ui.RoundCap), 1.2, col)
		p.Fill(ui.Rect{X: r.X + r.W*0.5 - 0.65, Y: r.Y + 7.7, W: 1.3, H: 1.3}, col, 0.65)
	})
}

func jrankPill(c *ui.Context, t *ui.Theme, text string, tier jrankPillTier) {
	pill := ui.Row(c).Height(18).Padding(0, 6).Radius(5).AlignItems(ui.Center).Shrink(0)
	switch tier {
	case jrankPillWarn:
		pill.Gap(3).Border(1, t.Danger).Children(func() {
			jrankWarnIcon(c, t.Danger)
			ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(t.Danger).SingleLine()
		})
	case jrankPillTier1:
		pill.Background(t.Text).Children(func() {
			ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(t.Background).SingleLine()
		})
	case jrankPillTier2:
		pill.Background(t.Text.Alpha(0.14)).Children(func() {
			ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(t.Text).SingleLine()
		})
	default:
		pill.Border(1, t.Text.Alpha(0.22)).Children(func() {
			ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(t.TextMuted).SingleLine()
		})
	}
}

func (a *App) jrankCell(c *ui.Context, t *ui.Theme, r store.Row, kind string, muted ui.Color, _ bool) {
	if a.jrank == nil {
		return
	}
	v := a.jrankRowVenue(r)
	if v.Name == "" {
		return
	}
	e := a.jrankGet(v, false)
	switch kind {
	case jrankKindIF:
		if e.Status == jrank.Found {
			ui.Text(c, e.Rank.Official["sciif"]).TextColor(muted).FontFeatures("tnum").SingleLine()
		}
		return
	case jrankKindCAS:
		a.jrankQuartileCell(c, e, muted, true)
		return
	case jrankKindJCR:
		a.jrankQuartileCell(c, e, muted, false)
		return
	}
	if e.Status == jrank.Pending && e.FreeStatus == jrank.Pending {
		ui.Box(c).Size(44, 6).Radius(3).Background(t.SurfacePressed)
		return
	}
	text := jrankLocalizeText(jrank.ShortSel(e.Rank, a.jrankSelection()))
	if free := jrankLocalizeText(jrank.FreeListShort(e.Free)); free != "" {
		if text == "" {
			text = free
		} else {
			text += " · " + free
		}
	}
	if text == "" {
		if e.Rank.Warned() {
			jrankPill(c, t, tr("预警"), jrankPillWarn)
			return
		}
		if (e.Status == jrank.Missing || e.Status == jrank.Failed) &&
			(e.FreeStatus == jrank.Missing || e.FreeStatus == jrank.None || e.FreeStatus == jrank.Failed) ||
			(e.FreeStatus == jrank.Missing || e.FreeStatus == jrank.Failed) &&
				(e.Status == jrank.Missing || e.Status == jrank.None || e.Status == jrank.Failed) {
			ui.Text(c, "—").TextColor(t.TextMuted).SingleLine()
		}
		return
	}
	first, rest, _ := strings.Cut(text, " · ")
	tier := classifyJRankPill(first)
	if e.Rank.Warned() && tier != jrankPillWarn {
		first, rest, tier = tr("预警"), text, jrankPillWarn
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Grow(1).Shrink(1).MinWidth(0).Children(func() {
		jrankPill(c, t, first, tier)
		if rest != "" {
			ui.Text(c, rest).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
		}
	})
}

func (a *App) jrankQuartileCell(c *ui.Context, e jrank.Entry, muted ui.Color, cas bool) {
	if e.Status != jrank.Found {
		return
	}
	if cas {
		n, ok := jrank.CASQuartile(e.Rank)
		if !ok {
			return
		}
		text := trf("%d区", n)
		if jrank.IsTopCAS(e.Rank) {
			text += " Top"
		}
		ui.Text(c, text).TextColor(muted).SingleLine()
		return
	}
	n, ok := jrank.JCRQuartile(e.Rank)
	if !ok {
		return
	}
	ui.Text(c, "Q"+strconv.Itoa(n)).TextColor(muted).SingleLine()
}

func (a *App) jrankSortValue(r store.Row, kind string) string {
	if a.jrank == nil {
		return ""
	}
	v := a.jrankRowVenue(r)
	if v.Name == "" {
		return ""
	}
	e := a.jrankGet(v, false)
	if kind == jrankKindRank {
		if e.Status != jrank.Found && e.FreeStatus != jrank.Found {
			return ""
		}
		s := jrank.Score(e.Rank)
		if s == 0 && e.FreeStatus != jrank.Found {
			return ""
		}
		if s == 0 {
			s = 9
		}
		return fmt.Sprintf("%02d", s)
	}
	if e.Status != jrank.Found {
		return ""
	}
	switch kind {
	case jrankKindIF:
		n, ok := jrank.ImpactFactor(e.Rank)
		if !ok {
			return ""
		}
		return fmt.Sprintf("%012.3f", jrankIFCeiling-n)
	case jrankKindCAS:
		n, ok := jrank.CASQuartile(e.Rank)
		if !ok {
			return ""
		}
		return fmt.Sprintf("%02d", n)
	case jrankKindJCR:
		n, ok := jrank.JCRQuartile(e.Rank)
		if !ok {
			return ""
		}
		return fmt.Sprintf("%02d", n)
	}
	return ""
}

func (a *App) jrankRowVenues(rows []store.Row) []jrank.Venue {
	out := make([]jrank.Venue, 0, len(rows))
	for _, r := range rows {
		if v := a.jrankRowVenue(r); v.Name != "" {
			out = append(out, v)
		}
	}
	return out
}

func (a *App) jrankPrepareSort(rows []store.Row, key string) {
	if !a.jrankReady() || !jrankSortKey(key) {
		return
	}
	n := a.jrank.RequestVenues(a.jrankRowVenues(rows))
	if n == 0 {
		return
	}
	a.jrankSortWait = true
	a.setStatus(trf("还有 %d 本期刊在查分区，查完自动重排", n))
}

func (a *App) journalRankRow(c *ui.Context, t *ui.Theme, field string, edit bool) {
	if a.jrank == nil || a.detail == nil || a.detail.ID == 0 {
		return
	}
	d := a.detail
	get := func(n string) string { return fieldValue(d.Fields, n) }
	if jrankVenueField(d.Type, get) != field || field == "" {
		return
	}
	e := a.jrankGet(jrank.Venue{Name: strings.TrimSpace(get(field)), ISSN: strings.TrimSpace(get("ISSN"))}, true)
	msg := ""
	switch e.Status {
	case jrank.None:
		if e.FreeStatus == jrank.None {
			return
		}
	case jrank.Pending:
		msg = tr("查询中…")
	case jrank.Missing:
		if e.FreeStatus == jrank.Missing {
			msg = tr("easyScholar 没收录这本刊")
		}
	case jrank.Failed:
		msg = tr("暂时连不上 easyScholar")
	case jrank.BadKey:
		msg = tr("密钥失效了，去设置里换一个")
	}
	if e.Status == jrank.Found && e.FreeStatus == jrank.Pending {
		msg = ""
	}
	label := ui.Text(c, tr("期刊分区")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
	var padY, padX float32
	if edit {
		label.Margin(4, 0, 0, 0)
		padY, padX = 3, 6
	}
	badges := jrank.BadgesSel(e.Rank, a.jrankSelection())
	if len(badges) == 0 && e.FreeStatus != jrank.Found {
		ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Padding(padY, padX)
		return
	}
	ui.Row(c).MinWidth(0).Wrap().Gap(4).AlignItems(ui.Center).Padding(padY, padX).Children(func() {
		for _, b := range badges {
			b.Text = jrankLocalizeText(b.Text)
			jrankChip(c, t, b)
		}
		if e.FreeStatus == jrank.Found {
			ui.Text(c, jrank.FreeSourceName).FontSize(10.5).TextColor(t.TextMuted).Margin(0, 2, 0, 0)
			for _, b := range jrank.FreeBadges(e.Free) {
				b.Text = jrankLocalizeText(b.Text)
				jrankChip(c, t, b)
			}
		}
	})
}

func jrankChip(c *ui.Context, t *ui.Theme, b jrank.Badge) {
	bg, fg := t.Surface, t.Text
	switch b.Tone {
	case jrank.ToneTop:
		bg, fg = t.Selection, t.Accent
	case jrank.ToneWarn:
		bg, fg = t.Danger.Alpha(0.12), t.Danger
	}
	ui.Row(c).Padding(2, 7).Radius(4).Background(bg).AlignItems(ui.Center).Children(func() {
		ui.Text(c, b.Text).FontSize(11).TextColor(fg).SingleLine()
	})
}

func (a *App) openJournalRankSettings() {
	a.set.pane = paneRank
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
	a.openSettings()
}

func (a *App) setJRankFields(key string, on bool) {
	sel := a.jrankSelection()
	if on {
		sel[key] = true
	} else {
		delete(sel, key)
	}
	if sel[key] != on {
		a.setStatus(tr("勾选没生效，这个榜单名不认识"))
	}
	if err := a.st.SetPref(prefJRankFields, sel.String()); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshCells()
}

func (a *App) refreshCells() {
	if a.win != nil {
		a.win.Update(func() {})
	}
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}

func (a *App) settingsJournalRank(c *ui.Context) {
	t := c.Theme()
	s := &a.set.jrank
	if !s.loaded {
		s.loaded = true
		s.input = a.st.Pref(prefJRankKey, "")
	}
	a.settingsSection(c, tr("免密钥的期刊数据"))
	a.settingsHint(c, tr("不填密钥也能用：从 OpenAlex 的公开数据取近两年篇均被引、h 指数，以及 DOAJ、SciELO 收录情况。这些不是影响因子，列表里叫「被引」。"))
	free := a.jrankFreeOn()
	if ui.Checkbox(c, &free, tr("用 OpenAlex 的数据（不需要密钥）")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefJRankFree, free)
		if a.jrank != nil {
			if free {
				a.jrank.SetFreeClient(jrank.NewFreeClient())
			} else {
				a.jrank.SetFreeClient(nil)
			}
		}
		a.refreshCells()
	}

	a.settingsSection(c, tr("easyScholar 密钥"))
	a.settingsHint(c, tr("填上 easyScholar 的密钥，才有中科院分区、JCR、CSSCI、北大核心、AMI 这些中文榜单。密钥只存在这台电脑上。"))
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("密钥"))
		in := ui.TextInput(c, &s.input).Grow(1).Password().Placeholder(tr("粘贴 SecretKey")).Label(tr("easyScholar 密钥"))
		if in.Submitted() {
			a.jrankSaveKey()
		} else if in.Changed() {
			s.msg = ""
		}
		if ui.Button(c, tr("保存")).Disabled(s.busy).Clicked() {
			a.jrankSaveKey()
		}
		if ui.Button(c, tr("去拿密钥")).Clicked() {
			a.openInBrowser(jrankHome)
		}
	})
	a.settingsHint(c, tr("登录 easyScholar，在个人中心的开放接口里复制 SecretKey。"))
	a.jrankKeyMessage(c, t)

	a.settingsSection(c, tr("列表和右栏显示哪些榜单"))
	a.settingsHint(c, tr("勾上的才会出现在「期刊分区」列和右侧信息栏里。"))
	sel := a.jrankSelection()
	ui.Row(c).Wrap().GapX(18).GapY(6).Children(func() {
		for _, sp := range jrank.Specs() {
			on := sel[sp.Key]
			if ui.Checkbox(c, &on, tr(sp.Title())).FontSize(settingsTextSize).Changed() {
				a.setJRankFields(sp.Key, on)
			}
		}
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.Button(c, tr("全选")).Clicked() {
			all := jrank.Selection{}
			for _, sp := range jrank.Specs() {
				all[sp.Key] = true
			}
			_ = a.st.SetPref(prefJRankFields, all.String())
			a.jrankSel = all
			a.refreshCells()
		}
		if ui.Button(c, tr("恢复默认")).Clicked() {
			_ = a.st.SetPref(prefJRankFields, jrank.DefaultFields())
			a.jrankSel = jrank.ParseSelection("")
			a.refreshCells()
		}
	})

	a.settingsSection(c, tr("自动查询和写入"))
	auto := a.jrankAuto()
	if ui.Checkbox(c, &auto, tr("新条目进库时自动查一次期刊分区")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefJRankAuto, auto)
		if auto {
			a.jrankAutoLookup(a.all)
		}
	}
	extra := a.jrankExtraOn()
	if ui.Checkbox(c, &extra, tr("把结果写进条目的「其他」字段（和绿青蛙插件同一格式）")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefJRankExtra, extra)
	}
	a.settingsHint(c, tr("打开后写进「其他」的格式和绿青蛙一致：JCR分区、中科院分区升级版、影响因子……同步回 Zotero 后那边的插件也认。默认关。"))
	a.settingsHint(c, tr("查过的期刊会记住 180 天，查不到的记 30 天，同一本刊不会反复请求。"))

	a.settingsSection(c, tr("批量更新"))
	a.settingsBatch(c, t)
}

func (a *App) jrankKeyMessage(c *ui.Context, t *ui.Theme) {
	s := &a.set.jrank
	msg, kind := s.msg, s.kind
	if msg == "" && a.jrank != nil && a.jrank.KeyRejected() {
		msg, kind = tr("密钥失效了，去 easyScholar 重新复制一下"), jrankMsgBad
	}
	if msg == "" {
		return
	}
	color := t.TextMuted
	switch kind {
	case jrankMsgOK:
		color = t.Success
	case jrankMsgBad:
		color = t.Danger
	case jrankMsgWarn:
		color = t.Warning
	}
	ui.Text(c, tr(msg)).FontSize(11).TextColor(color)
}

func (a *App) jrankPersistKey(key string) {
	if err := a.st.SetPref(prefJRankKey, key); err != nil {
		a.setStatus(tr("密钥没存上"))
		return
	}
	a.jrank.SetKey(key)
}

func (a *App) jrankSaveKey() {
	s := &a.set.jrank
	if s.busy || a.jrank == nil {
		return
	}
	key := strings.TrimSpace(s.input)
	if key == "" {
		a.jrankPersistKey("")
		s.msg = ""
		return
	}
	s.busy, s.msg, s.kind = true, tr("正在验证…"), jrankMsgMuted
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), jrankVerifyLimit)
		defer cancel()
		err := a.jrank.Verify(ctx, key)
		a.onUI(func() {
			a.jrankKeyVerified(key, err)
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
		})
	})
}

func (a *App) jrankKeyVerified(key string, err error) {
	s := &a.set.jrank
	s.busy = false
	switch {
	case errors.Is(err, jrank.ErrBadKey):
		s.msg, s.kind = tr("密钥不对，去 easyScholar 重新复制一下"), jrankMsgBad
	case err != nil:
		a.jrankPersistKey(key)
		s.msg, s.kind = tr("连不上 easyScholar，密钥先存下了，联网后会自动查"), jrankMsgWarn
	default:
		a.jrankPersistKey(key)
		s.msg, s.kind = tr("能用，试着查了 Nature，没问题"), jrankMsgOK
	}
}
