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
	t := c.Theme()
	m := margin(t)
	label := trCtx("toolbar", "笔记与批注")
	b := ui.ButtonBase(c.Key("notes-hub")).Height(28).Padding(0, 11).Radius(6).AlignItems(ui.Center).
		Background(m.Fill).Label(label).Tooltip(tr("集中查看所有笔记和批注"))
	if b.Hovered() {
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
		h.msg = "读取失败：" + err.Error()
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
	t := c.Theme()
	h := &a.hub
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Row(c).Shrink(0).Padding(12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("notebook-pen")).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, "笔记与批注").FontSize(15).Bold()
			ui.Text(c, fmt.Sprintf("%d 条", len(h.rows))).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, "点一条就跳到原文或打开笔记").FontSize(11.5).TextColor(t.TextMuted)
		})
		a.hubFilters(c, t)
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(4, 12, 8, 12).Children(func() {
			a.hubList(c, t)
		})
		a.hubFooter(c, t)
	})
}

func (a *App) hubFilters(c *ui.Context, t *ui.Theme) {
	h := &a.hub
	changed := false
	ui.Row(c).Shrink(0).Padding(4, 16, 10, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		label := func(s string) { ui.Text(c, s).FontSize(11.5).TextColor(t.TextMuted) }
		label("范围")
		scope := h.scope
		if ui.Select(c.Key("hub-scope"), &scope, hubScopeOptions).Width(110).Label("范围").Changed() {
			h.scope, changed = scope, true
		}
		label("类型")
		kind := h.kind
		if ui.Select(c.Key("hub-kind"), &kind, hubKindOptions).Width(100).Label("类型").Changed() {
			h.kind, changed = kind, true
		}
		label("颜色")
		colors := []string{"全部颜色"}
		for _, cc := range reader.DefaultAnnotColors {
			colors = append(colors, cc.Name)
		}
		color := h.color
		if color == "" {
			color = colors[0]
		}
		if ui.Select(c.Key("hub-color"), &color, colors).Width(96).Label("颜色").Changed() {
			if color == colors[0] {
				color = ""
			}
			h.color, changed = color, true
		}
		label("标签")
		tags := append([]string{"全部标签"}, h.tags...)
		tag := h.tag
		if tag == "" {
			tag = tags[0]
		}
		if ui.Select(c.Key("hub-tag"), &tag, tags).Width(120).Label("标签").Changed() {
			if tag == tags[0] {
				tag = ""
			}
			h.tag, changed = tag, true
		}
		label("时间")
		since := h.since
		if ui.Select(c.Key("hub-since"), &since, hubSinceOptions).Width(110).Label("时间").Changed() {
			h.since, changed = since, true
		}
		q := ui.SearchField(c.Key("hub-query"), &h.query).Grow(1).Placeholder("关键词").Label("关键词")
		if q.Changed() {
			changed = true
		}
	})
	if changed {
		a.hubReload()
	}
}

func (a *App) hubList(c *ui.Context, t *ui.Theme) {
	h := &a.hub
	if len(h.rows) == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "这里还没有符合条件的笔记或批注").FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	last := int64(-1)
	shown := 0
	for _, r := range h.rows {
		if shown >= 500 {
			ui.Text(c, "只显示前 500 条，请用上面的筛选缩小范围").FontSize(11.5).TextColor(t.TextMuted).Padding(6, 4)
			break
		}
		shown++
		if r.GroupID != last {
			last = r.GroupID
			title := strings.TrimSpace(r.GroupTitle)
			if title == "" {
				title = "(无标题条目)"
			}
			ui.Row(c).Padding(10, 4, 2, 4).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.ItemType("book")).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, title).FontSize(12.5).Bold().SingleLine().Grow(1)
			})
		}
		key := hubRowKey(r)
		v := h.chosen[key]
		ui.Row(c).Gap(6).AlignItems(ui.Start).Padding(2, 4).Children(func() {
			ui.Checkbox(c.Key("hub-check-"+key), &v, "").Label("选择")
			if v != h.chosen[key] {
				if v {
					h.chosen[key] = true
				} else {
					delete(h.chosen, key)
				}
			}
			row := ui.ButtonBase(c.Key("hub-row-"+key)).Padding(4, 6).Gap(8).Grow(1).AlignItems(ui.Start).Label(hubRowLabel(r))
			if row.Hovered() {
				row.Background(t.SurfaceHover)
			}
			row.Children(func() {
				if r.Kind == "annotation" {
					ui.Box(c).Width(3).Shrink(0).Radius(2).Background(colorOf(r.Color))
					ui.Icon(c, icons.Get("highlighter")).FontSize(12).TextColor(t.TextMuted).Margin(2, 0, 0, 0)
				} else {
					ui.Icon(c, icons.Get("notebook-pen")).FontSize(12).TextColor(t.TextMuted).Margin(2, 0, 0, 0)
				}
				ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
					text, comment := strings.TrimSpace(r.Text), strings.TrimSpace(r.Comment)
					if r.Kind == "note" {
						text = strings.TrimSpace(r.Title)
						if text == "" {
							text = "笔记"
						}
					} else if text == "" {
						text = annPlaceholder(r.Type)
					}
					ui.Text(c, text).FontSize(12.5).MaxLines(3)
					if comment != "" && comment != text {
						ui.Text(c, comment).FontSize(12).TextColor(t.TextMuted).MaxLines(2)
					}
					if len(r.Tags) > 0 {
						ui.Text(c, strings.Join(r.Tags, " · ")).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
				})
				ui.Column(c).Shrink(0).AlignItems(ui.End).Gap(1).Children(func() {
					ui.Text(c, hubKindLabel(r)).FontSize(11).TextColor(t.TextMuted).SingleLine()
					if r.Kind == "annotation" && r.Page != "" {
						ui.Text(c, "第 "+r.Page+" 页").FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
					if date := displayDate(r.Date); date != "" {
						ui.Text(c, date).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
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
		return "笔记"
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

func (a *App) hubFooter(c *ui.Context, t *ui.Theme) {
	h := &a.hub
	n := 0
	for _, r := range h.rows {
		if h.chosen[hubRowKey(r)] {
			n++
		}
	}
	ui.Row(c).Shrink(0).Padding(8, 16).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, fmt.Sprintf("已选 %d 条", n)).FontSize(12).TextColor(t.TextMuted)
		if ui.Button(c.Key("hub-clear"), "清空选择").Disabled(n == 0).Clicked() {
			h.chosen = map[string]bool{}
		}
		ui.Spacer(c)
		if h.msg != "" {
			ui.Text(c, h.msg).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		if ui.Button(c.Key("hub-copy"), "复制所选").Disabled(n == 0).Clicked() {
			a.hubCopy()
		}
		if ui.PrimaryButton(c.Key("hub-export"), "导出 Markdown…").Disabled(n == 0).Clicked() {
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
