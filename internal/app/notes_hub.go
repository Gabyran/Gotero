//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/reader"
	"gotero/internal/store"
)

type notesHubState struct {
	win    *mygo.Window
	rows   []store.HubRow
	chosen map[string]bool
	msg    string

	scope string
	kind  string
	color string
	tag   string
	since string
	query string

	tags []string
}

var hubScopeOptions = []string{"整个文库", "当前条目"}
var hubKindOptions = []string{"全部", "笔记", "高亮", "下划线", "文本", "图片", "墨迹"}
var hubSinceOptions = []string{"不限时间", "最近 7 天", "最近 30 天", "最近一年"}

func (a *App) openNotesHub() {
	h := &a.hub
	if h.win != nil {
		h.win.Focus()
		return
	}
	if h.scope == "" {
		h.scope = hubScopeOptions[0]
	}
	if h.kind == "" {
		h.kind = hubKindOptions[0]
	}
	if h.since == "" {
		h.since = hubSinceOptions[0]
	}
	h.chosen = map[string]bool{}
	h.msg = ""
	h.tags, _ = a.st.ListTags()
	a.hubReload()
	h.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("笔记与批注"),
		Width:     920,
		Height:    700,
		MinWidth:  700,
		MinHeight: 480,
		StateKey:  "notes-hub",
		Content:   ui.View(a.notesHubView),
	})
	h.win.OnClosed(func() { a.hub.win = nil })
	h.win.Show()
	h.win.Focus()
}

func (a *App) notesHubButton(c *ui.Context) {
	if !a.notesHubOn() {
		return
	}
	t := c.Theme()
	m := margin(t)
	label := trCtx("toolbar", "笔记与批注")
	b := ui.ButtonBase(c.Key("notes-hub")).Height(28).Padding(0, 11).Radius(6).AlignItems(ui.Center).
		Background(m.Fill).Label(label).Tooltip(tr("集中查看所有笔记和批注"))
	hovered := b.Hovered()
	hoverFade(b, hovered)
	if hovered {
		b.Background(m.FillStrong)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text).SingleLine()
	})
	if b.Clicked() {
		a.openNotesHub()
	}
}

func (a *App) hubReload() {
	h := &a.hub
	f := store.HubFilter{Library: a.hubLibrary(), Query: h.query}
	if h.scope == hubScopeOptions[1] {
		id := a.selID
		if k, ok := a.kid[id]; ok && k.Parent != 0 {
			id = k.Parent
		}
		f.Item = id
	}
	switch h.kind {
	case "笔记":
		f.Kind = "note"
	case "高亮":
		f.Kind = "highlight"
	case "下划线":
		f.Kind = "underline"
	case "文本":
		f.Kind = "text"
	case "图片":
		f.Kind = "image"
	case "墨迹":
		f.Kind = "ink"
	}
	if h.color != "" {
		for _, c := range reader.DefaultAnnotColors {
			if c.Name == h.color {
				f.Color = c.Value
			}
		}
	}
	if h.tag != "" {
		f.Tag = h.tag
	}
	switch h.since {
	case "最近 7 天":
		f.Since = time.Now().AddDate(0, 0, -7).Format("2006-01-02")
	case "最近 30 天":
		f.Since = time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	case "最近一年":
		f.Since = time.Now().AddDate(-1, 0, 0).Format("2006-01-02")
	}
	rows, err := a.st.HubRows(f)
	if err != nil {
		h.msg = tr("读取失败：") + err.Error()
		h.rows = nil
		return
	}
	h.rows = rows
	h.msg = ""
	if h.win != nil {
		h.win.Invalidate()
	}
}

func (a *App) hubLibrary() int {
	return a.userLib(context.Background())
}

func (a *App) notesHubView(c *ui.Context) {
	t := a.styledTheme(c.Theme())
	c.SetTheme(t)
	m := margin(t)
	h := &a.hub
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Row(c).Shrink(0).Padding(14, 18, 8, 18).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("notebook-pen")).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, tr("笔记与批注")).Font(settingsTitleFont).FontSize(17).FontWeight(600)
			ui.Text(c, trf("%d 条", len(h.rows))).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			q := ui.SearchField(c.Key("hub-query"), &h.query).Width(220).Placeholder(tr("搜索文字和批注")).Label(tr("搜索文字和批注"))
			if q.Changed() {
				a.hubReload()
			}
		})
		a.hubFilters(c, t, m)
		ui.Box(c).FillWidth().Height(1).Background(m.Separator)
		ui.Scroll(c).Grow(1).Padding(6, 14, 10, 14).Children(func() {
			a.hubList(c, t, m)
		})
		a.hubFooter(c, t, m)
	})
}

func (a *App) hubFilters(c *ui.Context, t *ui.Theme, m *marginTokens) {
	h := &a.hub
	changed := false
	ui.Row(c).Shrink(0).Padding(2, 18, 10, 18).Gap(8).AlignItems(ui.Center).Children(func() {
		label := func(s string) { ui.Text(c, s).FontSize(11.5).TextColor(t.TextMuted).SingleLine() }
		label(tr("范围"))
		scope := h.scope
		if marginSelect(c.Key("hub-scope"), &scope, hubScopeOptions).Width(90).Label(tr("范围")).Changed() {
			h.scope, changed = scope, true
		}
		label(tr("类型"))
		kind := h.kind
		if marginSelect(c.Key("hub-kind"), &kind, hubKindOptions).Width(78).Label(tr("类型")).Changed() {
			h.kind, changed = kind, true
		}
		label(tr("颜色"))
		a.hubColorFilter(c, t, m, &changed)
		label(tr("标签"))
		tags := append([]string{tr("全部标签")}, h.tags...)
		tag := h.tag
		if tag == "" {
			tag = tags[0]
		}
		if marginSelect(c.Key("hub-tag"), &tag, tags).Width(96).Label(tr("标签")).Changed() {
			if tag == tags[0] {
				tag = ""
			}
			h.tag, changed = tag, true
		}
		label(tr("时间"))
		since := h.since
		if marginSelect(c.Key("hub-since"), &since, hubSinceOptions).Width(92).Label(tr("时间")).Changed() {
			h.since, changed = since, true
		}
	})
	if changed {
		a.hubReload()
	}
}

func (a *App) hubColorFilter(c *ui.Context, t *ui.Theme, m *marginTokens, changed *bool) {
	h := &a.hub
	curHex := ""
	curLabel := tr("全部")
	if h.color != "" {
		curLabel = annotColorShown(h.color)
		for _, cc := range reader.DefaultAnnotColors {
			if cc.Name == h.color {
				curHex = cc.Value
				break
			}
		}
	}
	b := ui.ButtonBase(c.Key("hub-color")).Height(28).Padding(0, 8).Radius(6).Gap(6).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Label(tr("颜色"))
	hovered := b.Hovered()
	hoverFade(b, hovered)
	if hovered {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		if curHex != "" {
			ui.Box(c).Size(10, 10).Radius(999).Background(colorOf(curHex))
		} else {
			ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
				for _, cc := range reader.DefaultAnnotColors[:min(4, len(reader.DefaultAnnotColors))] {
					ui.Box(c).Size(8, 8).Radius(999).Background(colorOf(cc.Value))
				}
			})
		}
		ui.Text(c, curLabel).FontSize(12).TextColor(t.Text).SingleLine()
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(menu *ui.Menu) {
		if menu.Item(tr("全部颜色")).Checked(h.color == "").Chosen() {
			if h.color != "" {
				h.color = ""
				*changed = true
			}
		}
		menu.Separator()
		for _, cc := range reader.DefaultAnnotColors {
			cc := cc
			it := menu.Item(annotColorShown(cc.Name)).Checked(h.color == cc.Name)
			if it.Chosen() && h.color != cc.Name {
				h.color = cc.Name
				*changed = true
			}
		}
	})
}

func (a *App) hubGroupMeta(groupID int64) string {
	who := ""
	if a.who != nil {
		who = a.who[groupID]
	}
	year := ""
	for _, r := range a.all {
		if r.ID == groupID {
			year = rowYear(r.Date)
			if who == "" {
				who = r.Creators
			}
			break
		}
	}
	if who == "" && year == "" {
		return ""
	}
	if who != "" && year != "" {
		return who + " · " + year
	}
	if who != "" {
		return who
	}
	return year
}

func (a *App) hubList(c *ui.Context, t *ui.Theme, m *marginTokens) {
	h := &a.hub
	if len(h.rows) == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, tr("这里还没有符合条件的笔记或批注")).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	groupCounts := make(map[int64]int)
	for _, r := range h.rows {
		groupCounts[r.GroupID]++
	}
	last := int64(-1)
	shown := 0
	for _, r := range h.rows {
		if shown >= 500 {
			ui.Text(c, tr("只显示前 500 条，请用上面的筛选缩小范围")).FontSize(11.5).TextColor(t.TextMuted).Padding(6, 4)
			break
		}
		shown++
		if r.GroupID != last {
			last = r.GroupID
			title := strings.TrimSpace(r.GroupTitle)
			if title == "" {
				title = tr("(无标题条目)")
			}
			meta := a.hubGroupMeta(r.GroupID)
			ui.Row(c).Padding(12, 6, 4, 6).Gap(8).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine().Shrink(1)
				if meta != "" {
					ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(1)
				}
				ui.Spacer(c)
				ui.Text(c, trf("%d 条", groupCounts[r.GroupID])).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Shrink(0)
			})
		}
		key := hubRowKey(r)
		v := h.chosen[key]
		ui.Row(c).Gap(6).AlignItems(ui.Start).Padding(1, 4).Children(func() {
			ui.Checkbox(c.Key("hub-check-"+key), &v, "").Margin(6, 0, 0, 0).Label(tr("选择"))
			if v != h.chosen[key] {
				if v {
					h.chosen[key] = true
				} else {
					delete(h.chosen, key)
				}
			}
			row := ui.ButtonBase(c.Key("hub-row-"+key)).Padding(6, 8).Radius(6).Gap(10).Grow(1).MinWidth(0).
				AlignItems(ui.Start).Label(hubRowLabel(r))
			if v {
				row.Background(m.Fill)
			} else if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				if r.Kind == "annotation" {
					ui.Box(c).Size(10, 10).Radius(999).Shrink(0).Background(colorOf(r.Color)).Margin(4, 0, 0, 0)
				} else {
					ui.Icon(c, icons.Get("notebook-pen")).FontSize(13).TextColor(t.TextMuted).Margin(2, 0, 0, 0).Shrink(0)
				}
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
					text, comment := strings.TrimSpace(r.Text), strings.TrimSpace(r.Comment)
					if r.Kind == "note" {
						text = strings.TrimSpace(r.Title)
						if text == "" {
							text = tr("笔记")
						}
					} else if text == "" {
						text = annPlaceholder(r.Type)
					}
					ui.Text(c, text).FontSize(12.5).MaxLines(3)
					if comment != "" && comment != text {
						ui.Text(c, comment).FontSize(12).TextColor(m.Mark).MaxLines(2)
					}
					if len(r.Tags) > 0 {
						ui.Text(c, strings.Join(r.Tags, " · ")).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
				})
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(8).Margin(1, 0, 0, 0).Children(func() {
					if row.Hovered() && r.Kind == "annotation" && r.Attachment != 0 {
						ui.Text(c, tr("跳到原文 ↗")).FontSize(11.5).TextColor(t.Accent).SingleLine()
					}
					metaParts := []string{hubKindLabel(r)}
					if r.Kind == "annotation" && r.Page != "" {
						metaParts = append(metaParts, trf("第 %s 页", r.Page))
					}
					if date := displayDate(r.Date); date != "" {
						metaParts = append(metaParts, date)
					}
					ui.Text(c, strings.Join(metaParts, " · ")).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			})
			if row.Clicked() {
				a.hubOpen(r)
			}
		})
	}
}

func hubRowKey(r store.HubRow) string {
	if r.Kind == "note" {
		return fmt.Sprintf("n%d", r.ID)
	}
	return fmt.Sprintf("a%d", r.ID)
}

func hubRowLabel(r store.HubRow) string {
	if r.Kind == "note" {
		if t := strings.TrimSpace(r.Title); t != "" {
			return t
		}
		return "笔记"
	}
	if t := strings.TrimSpace(r.Text); t != "" {
		return t
	}
	if t := strings.TrimSpace(r.Comment); t != "" {
		return t
	}
	return annPlaceholder(r.Type)
}

func hubKindLabel(r store.HubRow) string {
	if r.Kind == "note" {
		return tr("笔记")
	}
	return annKind(r.Type)
}

func (a *App) hubOpen(r store.HubRow) {
	if r.Kind == "note" {
		a.openBacklink(r.ID)
		a.setStatus("已打开笔记")
		return
	}
	if r.Attachment == 0 {
		return
	}
	a.openTab(r.Attachment)
	if rd := a.activeReader(); rd != nil && r.Page != "" {
		if p := rd.pageOfLabel(r.Page); p >= 0 {
			rd.jumpToRecorded(p)
		}
	}
	a.setStatus("已跳到原文位置")
}

func (a *App) hubChosenRows() []store.HubRow {
	var out []store.HubRow
	for _, r := range a.hub.rows {
		if a.hub.chosen[hubRowKey(r)] {
			out = append(out, r)
		}
	}
	return out
}

func (a *App) hubFooter(c *ui.Context, t *ui.Theme, m *marginTokens) {
	h := &a.hub
	n := 0
	for _, r := range h.rows {
		if h.chosen[hubRowKey(r)] {
			n++
		}
	}
	ui.Row(c).Shrink(0).Padding(9, 18).Gap(8).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
		ui.Text(c, trf("已选 %d 条", n)).FontSize(12).TextColor(t.TextMuted)
		if ui.Button(c.Key("hub-clear"), tr("清空选择")).Disabled(n == 0).Clicked() {
			h.chosen = map[string]bool{}
		}
		ui.Spacer(c)
		if h.msg != "" {
			ui.Text(c, h.msg).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		if ui.Button(c.Key("hub-copy"), tr("复制所选")).Disabled(n == 0).Clicked() {
			a.hubCopy()
		}
		if ui.PrimaryButton(c.Key("hub-export"), tr("导出 Markdown…")).Disabled(n == 0).Clicked() {
			a.hubExportMarkdown()
		}
	})
}

func (a *App) hubCopy() {
	rows := a.hubChosenRows()
	if len(rows) == 0 {
		return
	}
	text := a.hubCopyText(rows)
	mygo.Clipboard.WriteText(text)
	a.hub.msg = "已复制 " + fmt.Sprint(len(rows)) + " 条（带引用格式）"
	a.setStatus(a.hub.msg)
	if a.hub.win != nil {
		a.hub.win.Invalidate()
	}
}

func (a *App) hubCopyText(rows []store.HubRow) string {
	return hubText(rows, a.hubDetails(rows))
}

func (a *App) hubDetails(rows []store.HubRow) map[int64]*store.Detail {
	out := map[int64]*store.Detail{}
	for _, r := range rows {
		if _, ok := out[r.GroupID]; ok {
			continue
		}
		if d, err := a.st.Detail(r.GroupID); err == nil {
			out[r.GroupID] = d
		}
	}
	return out
}

func hubText(rows []store.HubRow, details map[int64]*store.Detail) string {
	var b strings.Builder
	var last int64 = -1
	for _, r := range rows {
		if r.GroupID != last {
			last = r.GroupID
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(hubCiteLine(r.GroupTitle, details[r.GroupID]))
			b.WriteString("\n")
		}
		b.WriteString("  ")
		b.WriteString(hubKindLabel(r))
		if r.Kind == "annotation" && r.Page != "" {
			b.WriteString("（第 ")
			b.WriteString(r.Page)
			b.WriteString(" 页）")
		}
		text := strings.TrimSpace(r.Text)
		if text == "" && r.Kind == "note" {
			text = strings.TrimSpace(r.Title)
		}
		if text != "" {
			b.WriteString("：")
			b.WriteString(text)
		}
		if c := strings.TrimSpace(r.Comment); c != "" && c != text {
			b.WriteString("（评论：")
			b.WriteString(c)
			b.WriteString("）")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func hubCiteLine(title string, d *store.Detail) string {
	if title == "" && d != nil {
		title = d.Title
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "(无标题)"
	}
	if d == nil {
		return "《" + title + "》"
	}
	if d.Type == "attachment" {
		return "《" + title + "》"
	}
	var parts []string
	if who := creatorSummary(d.Creators); who != "" {
		parts = append(parts, who)
	}
	if year := rowYear(d.Date); year != "" {
		parts = append(parts, year)
	}
	head := "《" + title + "》"
	if len(parts) > 0 {
		return head + " " + strings.Join(parts, " · ")
	}
	return head
}

func hubMarkdown(rows []store.HubRow, details map[int64]*store.Detail) string {
	var b strings.Builder
	b.WriteString("# 笔记与批注\n\n")
	last := int64(-1)
	for _, r := range rows {
		if r.GroupID != last {
			last = r.GroupID
			b.WriteString("## ")
			b.WriteString(hubCiteLine(r.GroupTitle, details[r.GroupID]))
			b.WriteString("\n\n")
		}
		b.WriteString("- **")
		b.WriteString(hubKindLabel(r))
		b.WriteString("**")
		if r.Kind == "annotation" && r.Page != "" {
			b.WriteString("（第 ")
			b.WriteString(r.Page)
			b.WriteString(" 页）")
		}
		text := strings.TrimSpace(r.Text)
		if text == "" && r.Kind == "note" {
			text = strings.TrimSpace(r.Title)
		}
		if text != "" {
			b.WriteString("：")
			b.WriteString(text)
		}
		if len(r.Tags) > 0 {
			b.WriteString(" `")
			b.WriteString(strings.Join(r.Tags, "` `"))
			b.WriteString("`")
		}
		b.WriteString("\n")
		if c := strings.TrimSpace(r.Comment); c != "" && c != text {
			b.WriteString("  - 评论：")
			b.WriteString(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

func (a *App) hubExportMarkdown() {
	rows := a.hubChosenRows()
	if len(rows) == 0 {
		return
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].GroupID != rows[j].GroupID {
			return rows[i].GroupID < rows[j].GroupID
		}
		return rows[i].ID < rows[j].ID
	})
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       "导出笔记与批注",
		DefaultPath: "笔记与批注.md",
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	md := hubMarkdown(rows, a.hubDetails(rows))
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		a.hub.msg = "导出失败：" + err.Error()
		a.setStatus(a.hub.msg)
		return
	}
	a.hub.msg = "已导出到 " + path
	a.setStatus(a.hub.msg)
	if a.hub.win != nil {
		a.hub.win.Invalidate()
	}
}
