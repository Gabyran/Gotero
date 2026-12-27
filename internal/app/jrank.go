package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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
	once       sync.Once
	rev        *ui.Signal[int]
	inputSig   *ui.Signal[string]
	loaded     bool
	input      string
	busy       bool
	msg        string
	kind       jrankMsgKind
	extraQueue []int64
}

func (st *jrankSettings) sig() *ui.Signal[int] {
	st.once.Do(func() {
		st.rev = ui.NewSignal(0)
		st.inputSig = ui.NewSignal(st.input)
	})
	return st.rev
}

func (st *jrankSettings) ensureInput() *ui.Signal[string] {
	st.sig()
	return st.inputSig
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
	bumpRev(a.set.jrank.sig())
	if a.jrank != nil {
		if p := a.jrank.Batch(); p.Running && p.Total > 0 && !drained {
			a.setStatus(trf("正在更新期刊分区 %d/%d", p.Done, p.Total))
		}
	}
	if drained {
		a.jrankFlushExtra()
	}
	notifiedSelf := false
	a.eachWindow(func(w *App) {
		if w == a {
			notifiedSelf = true
		}
		bumpRev(w.set.jrank.sig())
		if !drained || !w.jrankSortWait {
			return
		}
		w.jrankSortWait = false
		if w.sig().query.Peek() != "" || len(w.chosenIDs()) > 1 || !jrankSortKey(w.sortKeyFor(w.sort)) {
			return
		}
		keep := w.sig().selID.Peek()
		w.reload()
		if i, ok := w.index[keep]; ok {
			w.selectItem(i)
		}
		w.setStatus(tr("期刊分区查完了，已经重新排好"))
	})
	if !notifiedSelf && drained && a.jrankSortWait {
		a.jrankSortWait = false
		if a.sig().query.Peek() == "" && len(a.chosenIDs()) <= 1 && jrankSortKey(a.sortKeyFor(a.sort)) {
			keep := a.sig().selID.Peek()
			a.reload()
			if i, ok := a.index[keep]; ok {
				a.selectItem(i)
			}
			a.setStatus(tr("期刊分区查完了，已经重新排好"))
		}
	}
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

func jrankLocalizeText(str string) string {
	if str == "" || i18n.Current() != i18n.EnUS {
		return str
	}
	return jrankEnReplacer.Replace(str)
}

type jrankPillTier int

const (
	jrankPillOutline jrankPillTier = iota
	jrankPillTier1
	jrankPillTier2
	jrankPillWarn
)

func classifyJRankPill(first string) jrankPillTier {
	str := strings.TrimSpace(first)
	upper := strings.ToUpper(str)
	switch {
	case str == "预警" || strings.EqualFold(str, "Warning"):
		return jrankPillWarn
	case upper == "Q1" || upper == "CCF A" || strings.Contains(str, "1区") || strings.Contains(upper, "TIER 1"):
		return jrankPillTier1
	case upper == "Q2" || upper == "CCF B" || strings.Contains(str, "2区") || strings.Contains(upper, "TIER 2"):
		return jrankPillTier2
	default:
		return jrankPillOutline
	}
}

func jrankWarnIcon() {
	c := ui.Current()
	ui.Box().Style(s.Width(11), s.Height(11), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		col := c.Theme().Resolve(c.Theme().Danger)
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

func jrankPill(text string, tier jrankPillTier) ui.Element {
	pill := ui.Row().Style(s.Height(18), s.Padding(0, spaceGroup), s.Radius(5), s.Align(s.Center), s.NoShrink(true))
	switch tier {
	case jrankPillWarn:
		pill.Style(s.Gap(spaceTight), s.BorderWidth(1), s.BorderColor(s.Palette.Danger)).Children(func() {
			jrankWarnIcon()
			ui.Text(text).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.Danger), s.SingleLine(true))
		})
	case jrankPillTier1:
		pill.Style(s.Background(s.Palette.Text)).Children(func() {
			ui.Text(text).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Background), s.SingleLine(true))
		})
	case jrankPillTier2:
		pill.Style(s.Background(s.Palette.Text.Alpha(0.14))).Children(func() {
			ui.Text(text).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
		})
	default:
		pill.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.22))).Children(func() {
			ui.Text(text).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	}
	return pill
}

func (a *App) jrankFullTooltip(venue string, e jrank.Entry) string {
	var parts []string
	for _, b := range jrank.BadgesSel(e.Rank, a.jrankSelection()) {
		if t := jrankLocalizeText(b.Text); t != "" {
			parts = append(parts, t)
		}
	}
	if e.FreeStatus == jrank.Found {
		for _, b := range jrank.FreeBadges(e.Free) {
			if t := jrankLocalizeText(b.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	joined := strings.Join(parts, " · ")
	if venue != "" && joined != "" {
		return venue + " · " + joined
	}
	if joined != "" {
		return joined
	}
	return venue
}

func (a *App) jrankWarnTooltip(venue string, e jrank.Entry) string {
	w := strings.TrimSpace(e.Rank.Official["sciwarn"])
	msg := tr("该期刊列入预警名单，点击右栏详情查看级别与年份")
	if w != "" && w != "是" {
		msg = trf("该期刊列入预警名单（%s），点击右栏详情查看级别与年份", w)
	}
	if venue != "" {
		return venue + " · " + msg
	}
	return msg
}

func (a *App) jrankMissingTooltip(venue string, e jrank.Entry) string {
	msg := tr("未查到该期刊分区记录")
	if e.Status == jrank.Failed || e.FreeStatus == jrank.Failed {
		msg = tr("分区查询失败，右键可重新更新")
	}
	if venue != "" {
		return venue + " · " + msg
	}
	return msg
}

func (a *App) jrankCell(t *ui.Theme, r store.Row, kind string, muted s.Color, _ bool) {
	if a.jrank == nil {
		return
	}
	v := a.jrankRowVenue(r)
	if v.Name == "" {
		return
	}
	rev := a.set.jrank.sig()
	ui.Dynamic(func() {
		rev.Get()
		e := a.jrankGet(v, false)
		switch kind {
		case jrankKindIF:
			if e.Status == jrank.Found {
				if val := e.Rank.Official["sciif"]; val != "" {
					ui.Text(val).Style(s.TextColor(muted), s.FontFeatures("tnum"), s.SingleLine(true)).Tooltip(a.jrankFullTooltip(v.Name, e))
				}
			}
			return
		case jrankKindCAS:
			a.jrankQuartileCell(v.Name, e, muted, true)
			return
		case jrankKindJCR:
			a.jrankQuartileCell(v.Name, e, muted, false)
			return
		}
		if e.Status == jrank.Pending && e.FreeStatus == jrank.Pending {
			ui.Box().Style(s.Width(44), s.Height(6), s.Radius(3), s.Background(s.Palette.SurfacePressed)).Tooltip(tr("正在查询期刊分区…"))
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
				jrankPill(tr("预警"), jrankPillWarn).Tooltip(a.jrankWarnTooltip(v.Name, e))
				return
			}
			if (e.Status == jrank.Missing || e.Status == jrank.Failed) &&
				(e.FreeStatus == jrank.Missing || e.FreeStatus == jrank.None || e.FreeStatus == jrank.Failed) ||
				(e.FreeStatus == jrank.Missing || e.FreeStatus == jrank.Failed) &&
					(e.Status == jrank.Missing || e.Status == jrank.None || e.Status == jrank.Failed) {
				ui.Text("—").Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(a.jrankMissingTooltip(v.Name, e))
			}
			return
		}
		first, rest, _ := strings.Cut(text, " · ")
		tier := classifyJRankPill(first)
		if e.Rank.Warned() && tier != jrankPillWarn {
			first, rest, tier = tr("预警"), text, jrankPillWarn
		}
		row := ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Tooltip(a.jrankFullTooltip(v.Name, e))
		row.Children(func() {
			p := jrankPill(first, tier)
			if tier == jrankPillWarn {
				p.Tooltip(a.jrankWarnTooltip(v.Name, e))
			}
			if rest != "" {
				ui.Text(rest).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			}
		})
	})
}

func (a *App) jrankQuartileCell(venue string, e jrank.Entry, muted s.Color, cas bool) {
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
		ui.Text(text).Style(s.TextColor(muted), s.SingleLine(true)).Tooltip(a.jrankFullTooltip(venue, e))
		return
	}
	n, ok := jrank.JCRQuartile(e.Rank)
	if !ok {
		return
	}
	ui.Text("Q"+strconv.Itoa(n)).Style(s.TextColor(muted), s.SingleLine(true)).Tooltip(a.jrankFullTooltip(venue, e))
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
		sc := jrank.Score(e.Rank)
		if sc == 0 && e.FreeStatus != jrank.Found {
			return ""
		}
		if sc == 0 {
			sc = 9
		}
		return fmt.Sprintf("%02d", sc)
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

func (a *App) journalRankRow(t *ui.Theme, field string, edit bool) {
	rev := a.set.jrank.sig()
	sg := a.sig()
	ui.Dynamic(func() {
		rev.Get()
		sg.prefsRev.Get()
		d := sg.detail.Get()
		if a.jrank == nil || (a.st != nil && !a.st.PrefBool("jrank.on", true)) || d == nil || d.ID == 0 {
			return
		}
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
		label := ui.Text(tr("期刊分区")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.JustifySelf(s.End))
		var padY, padX float32
		if edit {
			label.Style(s.Margin(spaceTight, 0, 0, 0))
			padY, padX = spaceTight, spaceTight
		}
		badges := jrank.BadgesSel(e.Rank, a.jrankSelection())
		if len(badges) == 0 && e.FreeStatus != jrank.Found {
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(padY, padX))
			return
		}
		ui.Row().Style(s.MinWidth(0), s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center), s.Padding(padY, padX)).Children(func() {
			for _, b := range badges {
				b.Text = jrankLocalizeText(b.Text)
				jrankChip(b)
			}
			if e.FreeStatus == jrank.Found {
				ui.Text(jrank.FreeSourceName).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.Margin(0, spaceHair, 0, 0))
				for _, b := range jrank.FreeBadges(e.Free) {
					b.Text = jrankLocalizeText(b.Text)
					jrankChip(b)
				}
			}
		})
	})
}

func jrankChip(b jrank.Badge) {
	bg, fg := s.Palette.Surface, s.Palette.Text
	switch b.Tone {
	case jrank.ToneTop:
		bg, fg = s.Palette.Selection, s.Palette.Accent
	case jrank.ToneWarn:
		bg, fg = s.Palette.Danger.Alpha(0.12), s.Palette.Danger
	}
	ui.Row().Style(s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Background(bg), s.Align(s.Center)).Children(func() {
		ui.Text(b.Text).Style(s.FontSize(11), s.TextColor(fg), s.SingleLine(true))
	})
}

func (a *App) openJournalRankSettings() {
	a.set.pane = paneRank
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
	bumpRev(a.set.jrank.sig())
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

func (a *App) jrankFieldChip(key, label string) {
	c := ui.Current()
	rev := a.set.jrank.sig()
	isOn := func() bool {
		rev.Get()
		return a.jrankSelection()[key]
	}
	ui.ButtonBase().Style(
		s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			t := c.Theme()
			surf := t.Resolve(t.Surface)
			acc := t.Resolve(t.Accent)
			bd := t.Resolve(t.Border)
			if isOn() {
				return s.Of(
					s.Background(colorMix(surf, acc, 0.09)),
					s.BorderWidth(1), s.BorderColor(colorMix(bd, acc, 0.35)),
					s.Hover(s.Background(colorMix(surf, acc, 0.14))),
				)
			}
			return s.Of(
				s.Background(s.Palette.Surface),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			)
		}),
	).Role(ui.RoleCheckBox).Checked(isOn).Label(label).OnClick(func() {
		a.setJRankFields(key, !a.jrankSelection()[key])
	}).Children(func() {
		ui.Show(isOn, func() {
			ui.Box().Style(s.Width(9), s.Height(9), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
				fg := c.Theme().Resolve(c.Theme().Accent)
				chk := (&ui.Path{}).
					MoveTo(r.X+1.5, r.Y+4.7).
					LineTo(r.X+3.7, r.Y+7.0).
					LineTo(r.X+7.7, r.Y+2.2)
				p.StrokePath(chk.Cap(ui.RoundCap).Join(ui.RoundJoin), 1.5, fg)
			})
		})
		ui.Text(label).Style(s.FontSize(12.5), s.LineHeight(1.44), s.SingleLine(true), s.TextColor(func() s.Color {
			if isOn() {
				return s.Palette.Accent
			}
			return s.Palette.Text
		}))
	})
}

func (a *App) settingsJournalRank() {
	st := &a.set.jrank
	rev := st.sig()
	inputSig := st.ensureInput()
	if !st.loaded {
		st.loaded = true
		if a.st != nil {
			st.input = a.st.Pref(prefJRankKey, "")
			st.inputSig = ui.NewSignal(st.input)
			inputSig = st.inputSig
		}
	}

	editingKey := ui.NewSignal(false)
	free := ui.NewSignal(a.jrankFreeOn())
	auto := ui.NewSignal(a.jrankAuto())
	extra := ui.NewSignal(a.jrankExtraOn())
	wasBusy := false

	ui.Watch(func() int { return rev.Get() + a.sig().prefsRev.Get() }, func(int, int) {
		free.Set(a.jrankFreeOn())
		auto.Set(a.jrankAuto())
		extra.Set(a.jrankExtraOn())
		if wasBusy && !st.busy && st.kind == jrankMsgOK {
			editingKey.Set(false)
		}
		wasBusy = st.busy
	})

	ui.Show(func() bool {
		a.sig().prefsRev.Get()
		return a.st == nil || a.st.PrefBool("jrank.on", true)
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
			a.settingsCap(tr("数据从哪来"), nil)
			a.settingsCard(func() {
				a.settingsSwitchRow(tr("OpenAlex"), tr("免费，不用密钥。给近两年篇均被引和 h 指数，不是影响因子"), free, func(on bool) {
					if a.st != nil {
						_ = a.st.SetPref(prefJRankFree, strconv.FormatBool(on))
					}
					if a.jrank != nil {
						if on {
							a.jrank.SetFreeClient(jrank.NewFreeClient())
						} else {
							a.jrank.SetFreeClient(nil)
						}
					}
					a.refreshCells()
				})
				a.settingsRowSep()

				showKeyEditor := func() bool {
					rev.Get()
					savedKey := ""
					if a.st != nil {
						savedKey = strings.TrimSpace(a.st.Pref(prefJRankKey, ""))
					}
					hasKey := savedKey != "" || (a.jrank != nil && a.jrank.HasKey())
					rejected := a.jrank != nil && a.jrank.KeyRejected()
					return editingKey.Get() || !hasKey || rejected || st.busy || st.kind == jrankMsgBad
				}

				ui.Show(showKeyEditor, func() {
					a.settingsStackRow(tr("easyScholar 密钥"), tr("登录 easyScholar，在个人中心的开放接口里复制 SecretKey。密钥只存在这台电脑上。"), func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
							ui.TextInput(inputSig).Password(true).Placeholder(tr("粘贴 SecretKey")).
								OnSubmit(a.jrankSaveKey).
								OnChange(func() {
									st.input = inputSig.Peek()
									st.msg = ""
									bumpRev(rev)
								}).Style(s.Grow(1)).Label(tr("easyScholar 密钥"))
							ui.Button(tr("保存")).Disabled(func() bool { rev.Get(); return st.busy }).OnClick(a.jrankSaveKey)
							ui.Button(tr("去拿密钥")).OnClick(func() { a.openInBrowser(jrankHome) })
							ui.Show(func() bool {
								rev.Get()
								savedKey := ""
								if a.st != nil {
									savedKey = strings.TrimSpace(a.st.Pref(prefJRankKey, ""))
								}
								hasKey := savedKey != "" || (a.jrank != nil && a.jrank.HasKey())
								return editingKey.Get() && hasKey && !st.busy
							}, func() {
								ui.Button(tr("取消")).OnClick(func() {
									editingKey.Set(false)
									if a.st != nil {
										st.input = a.st.Pref(prefJRankKey, "")
										inputSig.Set(st.input)
									}
									st.msg = ""
									bumpRev(rev)
								})
							})
						})
						a.jrankKeyMessage()
					})
				}, func() {
					ui.Dynamic(func() {
						rev.Get()
						dotColor := s.Palette.Success
						statusText := tr("已连上")
						statusColor := s.Palette.Success
						if st.kind == jrankMsgWarn && st.msg != "" {
							dotColor = s.Palette.Warning
							statusText = tr("已保存（离线）")
							statusColor = s.Palette.Warning
						}
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
							ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
								ui.Text(tr("easyScholar")).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
								ui.Row().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
									ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(dotColor), s.NoShrink(true))
									ui.Text(statusText).Style(s.FontSize(settingsRowDesc), s.LineHeight(1.42), s.TextColor(statusColor), s.NoShrink(true))
									ui.Text("· "+tr("有了它才有中科院分区、JCR、CSSCI、北大核心")).
										Style(s.FontSize(settingsRowDesc), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))
								})
							})
							ui.Button(tr("换密钥…")).OnClick(func() {
								editingKey.Set(true)
							})
						})
					})
				})
			})

			a.settingsCap(tr("列表里显示哪些"), func() {
				ui.Button(tr("全选")).OnClick(func() {
					all := jrank.Selection{}
					for _, sp := range jrank.Specs() {
						all[sp.Key] = true
					}
					if a.st != nil {
						_ = a.st.SetPref(prefJRankFields, all.String())
					}
					a.jrankSel = all
					a.refreshCells()
				})
				ui.Button(tr("恢复默认")).OnClick(func() {
					if a.st != nil {
						_ = a.st.SetPref(prefJRankFields, jrank.DefaultFields())
					}
					a.jrankSel = jrank.ParseSelection("")
					a.refreshCells()
				})
				ui.Text(func() string {
					rev.Get()
					sel := a.jrankSelection()
					selectedCount := 0
					for _, sp := range jrank.Specs() {
						if sel[sp.Key] {
							selectedCount++
						}
					}
					return trf("已选 %d 个", selectedCount)
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			a.settingsCard(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset, spaceInset, spaceInset), s.Gap(spacePair)).Children(func() {
					for _, grp := range jrankGroupedSpecs() {
						grp := grp
						ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
							ui.Text(tr(grp.title)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(spaceGroup)).Children(func() {
								for _, item := range grp.items {
									a.jrankFieldChip(item.key, tr(item.label))
								}
							})
						})
					}
				})
			})

			a.settingsCap(tr("自动"), nil)
			a.settingsCard(func() {
				a.settingsSwitchRow(tr("新条目进库时自动查一次"), "", auto, func(on bool) {
					if a.st != nil {
						_ = a.st.SetPref(prefJRankAuto, strconv.FormatBool(on))
					}
					if on {
						a.jrankAutoLookup(a.all)
					}
				})
				a.settingsRowSep()
				a.settingsSwitchRow(tr("把结果写进「其他」字段"), tr("格式和绿青蛙插件一样，同步回 Zotero 后那边也能看到"), extra, func(on bool) {
					if a.st != nil {
						_ = a.st.SetPref(prefJRankExtra, strconv.FormatBool(on))
					}
				})
			})

			a.settingsCap(tr("批量更新"), nil)
			a.settingsRankBatchCard()
		})
	})
}

func (a *App) settingsRankBatchCard() {
	rev := a.set.jrank.sig()
	a.settingsCard(func() {
		ui.Dynamic(func() {
			rev.Get()
			var p jrank.BatchProgress
			if a.jrank != nil {
				p = a.jrank.Batch()
			}
			if p.Total == 0 {
				a.settingsRow(trf("更新「%s」全部条目", a.jrankScopeLabel()), tr("选中条目右键可以更新一本或几本，这里可以整批更新当前分类或整个文库。"), func() {
					ui.Button(tr("立即更新")).Disabled(a.jrank == nil).OnClick(a.jrankUpdateScope)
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
				ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spacePair, spaceInset, spaceInset, spaceInset)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair)).Children(func() {
						ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Text(title).Style(s.FontSize(14), s.FontWeight(500))
							ui.Text(detail).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
						if p.Running {
							ui.Button(tr("停下来")).OnClick(func() {
								a.jrank.CancelBatch()
								a.setStatus(tr("已暂停，可以随时继续"))
								bumpRev(rev)
							})
						} else if p.Remaining > 0 {
							ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
								ui.Button(tr("不要了")).OnClick(func() {
									a.jrank.DiscardBatch()
									a.setStatus(tr("这批不查了"))
									bumpRev(rev)
								})
								ui.PrimaryButton(tr("继续")).OnClick(func() {
									a.jrank.ResumeBatch()
									bumpRev(rev)
								})
							})
						} else {
							ui.Button(tr("再查一遍")).OnClick(a.jrankUpdateScope)
						}
					})
					ui.ProgressBar(float64(p.Done)/float64(max(1, p.Total))).
						Style(s.Width(s.Fill), s.Height(4), s.Background(s.Palette.SurfacePressed))
				})
			}
		})
		a.settingsRowSep()
		ui.Row().Style(s.Align(s.Center), s.Padding(spacePair, spaceInset), s.MinHeight(40)).Children(func() {
			ui.Text(tr("查过的期刊会记住 180 天，查不到的记 30 天，同一本刊不会反复请求。")).
				Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
		})
	})
}

func (a *App) jrankKeyMessage() {
	st := &a.set.jrank
	rev := st.sig()
	msgInfo := func() (string, s.Color) {
		rev.Get()
		msg, kind := st.msg, st.kind
		if msg == "" && a.jrank != nil && a.jrank.KeyRejected() {
			msg, kind = tr("密钥失效了，去 easyScholar 重新复制一下"), jrankMsgBad
		}
		if msg == "" {
			return "", s.Palette.TextMuted
		}
		col := s.Palette.TextMuted
		switch kind {
		case jrankMsgOK:
			col = s.Palette.Success
		case jrankMsgBad:
			col = s.Palette.Danger
		case jrankMsgWarn:
			col = s.Palette.Warning
		}
		return tr(msg), col
	}
	ui.Show(func() bool { msg, _ := msgInfo(); return msg != "" }, func() {
		ui.Text(func() string { msg, _ := msgInfo(); return msg }).
			Style(s.FontSize(settingsRowDesc), s.TextColor(func() s.Color { _, col := msgInfo(); return col }))
	})
}

func (a *App) jrankPersistKey(key string) {
	if err := a.st.SetPref(prefJRankKey, key); err != nil {
		a.setStatus(tr("密钥没存上"))
		return
	}
	a.jrank.SetKey(key)
}

func (a *App) jrankSaveKey() {
	st := &a.set.jrank
	if st.busy || a.jrank == nil {
		return
	}
	key := strings.TrimSpace(st.input)
	if key == "" {
		a.jrankPersistKey("")
		st.msg = ""
		bumpRev(st.sig())
		return
	}
	st.busy, st.msg, st.kind = true, tr("正在验证…"), jrankMsgMuted
	bumpRev(st.sig())
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), jrankVerifyLimit)
		defer cancel()
		err := a.jrank.Verify(ctx, key)
		a.onUI(func() {
			a.jrankKeyVerified(key, err)
			bumpRev(st.sig())
		})
	})
}

func (a *App) jrankKeyVerified(key string, err error) {
	st := &a.set.jrank
	st.busy = false
	switch {
	case errors.Is(err, jrank.ErrBadKey):
		st.msg, st.kind = tr("密钥不对，去 easyScholar 重新复制一下"), jrankMsgBad
	case err != nil:
		a.jrankPersistKey(key)
		st.msg, st.kind = tr("连不上 easyScholar，密钥先存下了，联网后会自动查"), jrankMsgWarn
	default:
		a.jrankPersistKey(key)
		st.msg, st.kind = tr("能用，试着查了 Nature，没问题"), jrankMsgOK
	}
}
