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

type jrankPaneUIState struct {
	editingKey bool
	wasBusy    bool
}

type jrankChipSpec struct {
	key   string
	label string
}

type jrankChipGroup struct {
	title string
	items []jrankChipSpec
}

var jrankChipGroups = []jrankChipGroup{
	{
		title: "国内",
		items: []jrankChipSpec{
			{key: "sciUp", label: "中科院分区"},
			{key: "sciwarn", label: "中科院预警"},
			{key: "pku", label: "北大核心"},
			{key: "cssci", label: "CSSCI"},
			{key: "ccf", label: "CCF 推荐"},
			{key: "sciBase", label: "中科院基础版"},
			{key: "cscd", label: "CSCD"},
			{key: "zhongguokejihexin", label: "科技核心"},
			{key: "ami", label: "AMI"},
		},
	},
	{
		title: "国际",
		items: []jrankChipSpec{
			{key: "sciif", label: "影响因子"},
			{key: "sciif5", label: "5 年影响因子"},
			{key: "jci", label: "JCI"},
			{key: "sci", label: "JCR 分区"},
			{key: "ssci", label: "SSCI"},
			{key: "ahci", label: "A&HCI"},
			{key: "esci", label: "ESCI"},
			{key: "eii", label: "EI"},
		},
	},
	{
		title: "商学院",
		items: []jrankChipSpec{
			{key: "ajg", label: "ABS"},
			{key: "fms", label: "FMS"},
			{key: "utd24", label: "UTD24"},
			{key: "ft50", label: "FT50"},
		},
	},
}

func jrankGroupedSpecs() []jrankChipGroup {
	seen := make(map[string]bool)
	for _, g := range jrankChipGroups {
		for _, it := range g.items {
			seen[it.key] = true
		}
	}
	var extra []jrankChipSpec
	for _, sp := range jrank.Specs() {
		if !seen[sp.Key] {
			extra = append(extra, jrankChipSpec{key: sp.Key, label: sp.Title()})
		}
	}
	if len(extra) == 0 {
		return jrankChipGroups
	}
	out := make([]jrankChipGroup, 0, len(jrankChipGroups)+1)
	out = append(out, jrankChipGroups...)
	out = append(out, jrankChipGroup{title: "自定义", items: extra})
	return out
}

func (a *App) jrankQuietButton(c *ui.Context, key, label string, disabled bool, fontSize float32, padY, padX float32) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(padY, padX).Radius(6).Label(label)
	fg := t.TextMuted
	if disabled {
		b.Disabled(true)
	} else {
		b.Cursor(ui.CursorPointer)
		if b.Pressed() {
			b.Background(t.SurfacePressed)
			fg = t.Text
		} else if b.Hovered() {
			b.Background(t.SurfaceHover)
			fg = t.Text
		}
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(fontSize).TextColor(fg).SingleLine()
	})
	return b
}

func (a *App) jrankFieldChip(c *ui.Context, t *ui.Theme, key, label string, on bool) {
	b := ui.ButtonBase(c.Key("jrank.field."+key)).
		Padding(3, 10).Radius(6).Gap(5).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Role(ui.RoleCheckBox).Checked(on).Label(label)
	fg := t.Text
	if on {
		bg := colorMix(t.Surface, t.Accent, 0.09)
		bd := colorMix(t.Border, t.Accent, 0.35)
		if b.Hovered() {
			bg = colorMix(t.Surface, t.Accent, 0.14)
		}
		b.Background(bg).Border(1, bd)
		fg = t.Accent
	} else {
		bg := t.Surface
		if b.Hovered() {
			bg = t.SurfaceHover
		}
		b.Background(bg).Border(1, t.Border)
	}
	b.Children(func() {
		if on {
			ui.Box(c).Size(9, 9).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				chk := (&ui.Path{}).
					MoveTo(r.X+1.5, r.Y+4.7).
					LineTo(r.X+3.7, r.Y+7.0).
					LineTo(r.X+7.7, r.Y+2.2)
				p.StrokePath(chk.Cap(ui.RoundCap).Join(ui.RoundJoin), 1.5, fg)
			})
		}
		ui.Text(c, label).FontSize(12.5).LineHeight(1.44).TextColor(fg).SingleLine()
	})
	if b.Clicked() {
		a.setJRankFields(key, !on)
	}
}

func (a *App) settingsJournalRank(c *ui.Context) {
	t := c.Theme()
	s := &a.set.jrank
	if !s.loaded {
		s.loaded = true
		if a.st != nil {
			s.input = a.st.Pref(prefJRankKey, "")
		}
	}

	root := ui.Column(c.Key("jrank-pane-root")).FillWidth().Gap(6)
	uiState := ui.Local(root, "jrank-pane-ui", func() jrankPaneUIState {
		return jrankPaneUIState{}
	})
	if uiState.wasBusy && !s.busy && s.kind == jrankMsgOK {
		uiState.editingKey = false
	}
	uiState.wasBusy = s.busy

	savedKey := ""
	if a.st != nil {
		savedKey = strings.TrimSpace(a.st.Pref(prefJRankKey, ""))
	}
	hasKey := savedKey != "" || (a.jrank != nil && a.jrank.HasKey())
	rejected := a.jrank != nil && a.jrank.KeyRejected()
	showKeyEditor := uiState.editingKey || !hasKey || rejected || s.busy || s.kind == jrankMsgBad

	root.Children(func() {
		a.settingsHead(c, tr("期刊分区"), tr("在条目列表里加一列「分区」，右栏也会显示。"))

		a.settingsCap(c, tr("数据从哪来"), nil)
		a.settingsCard(c, func() {
			free := a.jrankFreeOn()
			if a.settingsSwitchRow(c, "jrank.free", tr("OpenAlex"), tr("免费，不用密钥。给近两年篇均被引和 h 指数，不是影响因子"), &free) {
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
			a.settingsRowSep(c)

			if !showKeyEditor {
				dotColor := t.Success
				statusText := tr("已连上")
				statusColor := t.Success
				if s.kind == jrankMsgWarn && s.msg != "" {
					dotColor = t.Warning
					statusText = tr("已保存（离线）")
					statusColor = t.Warning
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
					ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, tr("easyScholar")).FontSize(settingsRowLabel).LineHeight(1.23)
						ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(7, 7).Radius(4).Background(dotColor).Shrink(0)
							ui.Text(c, statusText).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(statusColor).Shrink(0)
							ui.Text(c, "· "+tr("有了它才有中科院分区、JCR、CSSCI、北大核心")).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
						})
					})
					if a.jrankQuietButton(c, "jrank.editkey", tr("换密钥…"), false, settingsRowLabel, 5, 9).Clicked() {
						uiState.editingKey = true
					}
				})
			} else {
				a.settingsStackRow(c, tr("easyScholar 密钥"), tr("登录 easyScholar，在个人中心的开放接口里复制 SecretKey。密钥只存在这台电脑上。"), func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						in := ui.TextInput(c.Key("jrank.key"), &s.input).Grow(1).Password().Placeholder(tr("粘贴 SecretKey")).Label(tr("easyScholar 密钥"))
						if in.Submitted() {
							a.jrankSaveKey()
						} else if in.Changed() {
							s.msg = ""
						}
						if ui.Button(c.Key("jrank.save"), tr("保存")).Disabled(s.busy).Clicked() {
							a.jrankSaveKey()
						}
						if a.jrankQuietButton(c, "jrank.getkey", tr("去拿密钥"), false, settingsRowLabel, 5, 9).Clicked() {
							a.openInBrowser(jrankHome)
						}
						if uiState.editingKey && hasKey && !s.busy {
							if a.jrankQuietButton(c, "jrank.cancelkey", tr("取消"), false, settingsRowLabel, 5, 9).Clicked() {
								uiState.editingKey = false
								if a.st != nil {
									s.input = a.st.Pref(prefJRankKey, "")
								}
								s.msg = ""
							}
						}
					})
					a.jrankKeyMessage(c, t)
				})
			}
		})

		sel := a.jrankSelection()
		selectedCount := 0
		for _, sp := range jrank.Specs() {
			if sel[sp.Key] {
				selectedCount++
			}
		}

		a.settingsCap(c, tr("列表里显示哪些"), func() {
			if a.jrankQuietButton(c, "jrank.selectall", tr("全选"), false, 12, 3, 7).Clicked() {
				all := jrank.Selection{}
				for _, sp := range jrank.Specs() {
					all[sp.Key] = true
				}
				if a.st != nil {
					_ = a.st.SetPref(prefJRankFields, all.String())
				}
				a.jrankSel = all
				a.refreshCells()
			}
			if a.jrankQuietButton(c, "jrank.resetfields", tr("恢复默认"), false, 12, 3, 7).Clicked() {
				if a.st != nil {
					_ = a.st.SetPref(prefJRankFields, jrank.DefaultFields())
				}
				a.jrankSel = jrank.ParseSelection("")
				a.refreshCells()
			}
			ui.Text(c, trf("已选 %d 个", selectedCount)).FontSize(12).TextColor(t.TextMuted).SingleLine()
		})
		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Padding(12, 14, 14, 14).Gap(12).Children(func() {
				for _, grp := range jrankGroupedSpecs() {
					grp := grp
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, tr(grp.title)).FontSize(12).TextColor(t.TextMuted)
						ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
							for _, item := range grp.items {
								a.jrankFieldChip(c, t, item.key, tr(item.label), sel[item.key])
							}
						})
					})
				}
			})
		})

		a.settingsCap(c, tr("自动"), nil)
		a.settingsCard(c, func() {
			auto := a.jrankAuto()
			if a.settingsSwitchRow(c, "jrank.auto", tr("新条目进库时自动查一次"), "", &auto) {
				a.setBoolPref(prefJRankAuto, auto)
				if auto {
					a.jrankAutoLookup(a.all)
				}
			}
			a.settingsRowSep(c)
			extra := a.jrankExtraOn()
			if a.settingsSwitchRow(c, "jrank.extra", tr("把结果写进「其他」字段"), tr("格式和绿青蛙插件一样，同步回 Zotero 后那边也能看到"), &extra) {
				a.setBoolPref(prefJRankExtra, extra)
			}
		})

		a.settingsCap(c, tr("批量更新"), nil)
		a.settingsRankBatchCard(c, t)
	})
}

func (a *App) settingsRankBatchCard(c *ui.Context, t *ui.Theme) {
	var p jrank.BatchProgress
	if a.jrank != nil {
		p = a.jrank.Batch()
	}
	a.settingsCard(c, func() {
		if p.Total == 0 {
			a.settingsRow(c, trf("更新「%s」全部条目", a.jrankScopeLabel()), tr("选中条目右键可以更新一本或几本，这里可以整批更新当前分类或整个文库。"), func() {
				if ui.Button(c.Key("jrank.batch.start"), tr("立即更新")).Disabled(a.jrank == nil).Clicked() {
					a.jrankUpdateScope()
				}
			})
		} else {
			title := trf("正在更新：%d/%d", p.Done, p.Total)
			switch {
			case !p.Running && p.Remaining > 0:
				title = trf("暂停了：%d/%d，还剩 %d 本", p.Done, p.Total, p.Remaining)
			case !p.Running:
				title = trf("上次更新完了：%d 本", p.Total)
			}
			detail := trf("查到 %d 本 · 没收录 %d 本 · 出错 %d 本", p.Found, p.Missing, p.Failed)
			if p.Current != "" && p.Running {
				detail += trf(" · 正在查 %s", p.Current)
			}
			ui.Column(c).FillWidth().Gap(8).Padding(12, 14, 14, 14).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
					ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, title).FontSize(14).FontWeight(500)
						ui.Text(c, detail).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
					})
					if p.Running {
						if ui.Button(c.Key("jrank.batch.stop"), tr("停下来")).Clicked() {
							a.jrank.CancelBatch()
							a.setStatus(tr("已暂停，可以随时继续"))
						}
					} else if p.Remaining > 0 {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							if a.jrankQuietButton(c, "jrank.batch.discard", tr("不要了"), false, settingsRowLabel, 5, 9).Clicked() {
								a.jrank.DiscardBatch()
								a.setStatus(tr("这批不查了"))
							}
							if ui.PrimaryButton(c.Key("jrank.batch.resume"), tr("继续")).Clicked() {
								a.jrank.ResumeBatch()
							}
						})
					} else {
						if ui.Button(c.Key("jrank.batch.again"), tr("再查一遍")).Clicked() {
							a.jrankUpdateScope()
						}
					}
				})
				ui.Progress(c.Key("jrank.batch.prog"), float64(p.Done)/float64(max(1, p.Total))).
					FillWidth().Height(4).Background(t.SurfacePressed)
			})
		}
		a.settingsRowSep(c)
		ui.Row(c).AlignItems(ui.Center).Padding(10, 14).MinHeight(40).Children(func() {
			ui.Text(c, tr("查过的期刊会记住 180 天，查不到的记 30 天，同一本刊不会反复请求。")).
				FontSize(settingsRowDesc).TextColor(t.TextMuted).Grow(1).MinWidth(0)
		})
	})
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
	ui.Text(c, tr(msg)).FontSize(settingsRowDesc).TextColor(color)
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
