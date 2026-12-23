package app

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/reader"
	"gotero/internal/store"
)

type notesHubSignals struct {
	rev         *ui.Signal[int]
	query       *ui.Signal[string]
	scope       *ui.Signal[string]
	kind        *ui.Signal[string]
	color       *ui.Signal[string]
	tag         *ui.Signal[string]
	since       *ui.Signal[string]
	chosenCount *ui.Signal[int]
	msg         *ui.Signal[string]
}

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
	sigs *notesHubSignals
}

func (h *notesHubState) sig() *notesHubSignals {
	if h.sigs == nil {
		scope := h.scope
		if scope == "" {
			scope = hubScopeOptions[0]
		}
		kind := h.kind
		if kind == "" {
			kind = hubKindOptions[0]
		}
		since := h.since
		if since == "" {
			since = hubSinceOptions[0]
		}
		tag := h.tag
		if tag == "" {
			tag = tr("全部标签")
		}
		h.sigs = &notesHubSignals{
			rev:         ui.NewSignal(0),
			query:       ui.NewSignal(h.query),
			scope:       ui.NewSignal(scope),
			kind:        ui.NewSignal(kind),
			color:       ui.NewSignal(h.color),
			tag:         ui.NewSignal(tag),
			since:       ui.NewSignal(since),
			chosenCount: ui.NewSignal(h.countChosen()),
			msg:         ui.NewSignal(h.msg),
		}
	}
	return h.sigs
}

func (h *notesHubState) countChosen() int {
	n := 0
	for _, r := range h.rows {
		if h.chosen[hubRowKey(r)] {
			n++
		}
	}
	return n
}

func (h *notesHubState) syncSignals() {
	if h.sigs == nil {
		return
	}
	h.sigs.query.Set(h.query)
	if h.scope != "" {
		h.sigs.scope.Set(h.scope)
	}
	if h.kind != "" {
		h.sigs.kind.Set(h.kind)
	}
	h.sigs.color.Set(h.color)
	tag := h.tag
	if tag == "" {
		tag = tr("全部标签")
	}
	h.sigs.tag.Set(tag)
	if h.since != "" {
		h.sigs.since.Set(h.since)
	}
	h.sigs.chosenCount.Set(h.countChosen())
	h.sigs.msg.Set(h.msg)
	bumpRev(h.sigs.rev)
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

func (a *App) notesHubButton() {
	ui.Show(func() bool {
		a.sig().prefsRev.Get()
		return a.notesHubOn()
	}, func() {
		label := trCtx("toolbar", "笔记与批注")
		ui.ButtonBase().Key("notes-hub").
			Style(
				s.Height(28), s.Padding(0, spacePair), s.Radius(6), s.Align(s.Center),
				s.Background(marginStyle.Fill),
				hoverFade(s.Background(marginStyle.FillStrong)),
			).
			Label(label).Tooltip(tr("集中查看所有笔记和批注")).
			OnClick(a.openNotesHub).
			Children(func() {
				ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
			})
	})
}

func (a *App) hubReload() {
	h := &a.hub
	f := store.HubFilter{Library: a.hubLibrary(), Query: h.query}
	if h.scope == hubScopeOptions[1] {
		id := a.sig().selID.Peek()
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
		h.syncSignals()
		return
	}
	h.rows = rows
	h.msg = ""
	h.syncSignals()
}

func (a *App) hubLibrary() int {
	return a.userLib(context.Background())
}

func (a *App) notesHubView() {
	a.useTheme()
	a.langScope(func() {
		h := &a.hub
		hs := h.sig()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			ui.Row().Style(s.NoShrink(true), s.Padding(spaceInset, spaceInset, spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
				ui.Text(tr("笔记与批注")).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600))
				ui.Text(func() string {
					hs.rev.Get()
					return trf("%d 条", len(h.rows))
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Spacer()
				ui.SearchField(hs.query).Placeholder(tr("搜索文字和批注")).
					Style(s.Width(220)).Label(tr("搜索文字和批注")).
					OnChange(func() {
						h.query = hs.query.Peek()
						a.hubReload()
					})
			})
			a.hubFilters()
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(marginStyle.Separator))
			ui.ScrollView().Style(s.Grow(1), s.Padding(spaceGroup, spaceInset, spacePair, spaceInset)).Children(func() {
				a.hubList()
			})
			a.hubFooter()
		})
	})
}

func (a *App) hubFilters() {
	h := &a.hub
	hs := h.sig()
	ui.Row().Style(s.NoShrink(true), s.Padding(spaceHair, spaceInset, spacePair, spaceInset), s.Gap(spaceInset), s.Align(s.Center)).Children(func() {
		pair := func(lbl string, control func()) {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(lbl).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				control()
			})
		}
		pair(tr("范围"), func() {
			marginSelect(hs.scope, hubScopeOptions).Key("hub-scope").Style(s.Width(90)).Label(tr("范围")).
				OnChange(func() {
					h.scope = hs.scope.Peek()
					a.hubReload()
				})
		})
		pair(tr("类型"), func() {
			marginSelect(hs.kind, hubKindOptions).Key("hub-kind").Style(s.Width(78)).Label(tr("类型")).
				OnChange(func() {
					h.kind = hs.kind.Peek()
					a.hubReload()
				})
		})
		pair(tr("颜色"), func() {
			a.hubColorFilter()
		})
		pair(tr("标签"), func() {
			tags := append([]string{tr("全部标签")}, h.tags...)
			marginSelect(hs.tag, tags).Key("hub-tag").Style(s.Width(96)).Label(tr("标签")).
				OnChange(func() {
					v := hs.tag.Peek()
					if v == tr("全部标签") {
						v = ""
					}
					h.tag = v
					a.hubReload()
				})
		})
		pair(tr("时间"), func() {
			marginSelect(hs.since, hubSinceOptions).Key("hub-since").Style(s.Width(92)).Label(tr("时间")).
				OnChange(func() {
					h.since = hs.since.Peek()
					a.hubReload()
				})
		})
	})
}

func (a *App) hubColorFilter() {
	h := &a.hub
	hs := h.sig()
	colorHex := func(name string) string {
		for _, cc := range reader.DefaultAnnotColors {
			if cc.Name == name {
				return cc.Value
			}
		}
		return ""
	}
	ui.ButtonBase().Key("hub-color").
		Style(
			s.Height(28), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceGroup), s.Align(s.Center),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).
		Label(tr("颜色")).
		PopoverMenuButton(func(menu *ui.Menu) {
			menu.Item(tr("全部颜色")).Checked(h.color == "").OnClick(func() {
				if h.color != "" {
					h.color = ""
					a.hubReload()
				}
			})
			menu.Separator()
			for _, cc := range reader.DefaultAnnotColors {
				cc := cc
				menu.Item(annotColorShown(cc.Name)).Checked(h.color == cc.Name).OnClick(func() {
					if h.color != cc.Name {
						h.color = cc.Name
						a.hubReload()
					}
				})
			}
		}).
		Children(func() {
			ui.Show(func() bool { return colorHex(hs.color.Get()) != "" }, func() {
				ui.Box().Style(s.Width(10), s.Height(10), s.Radius(999), s.Background(func() s.Color {
					return colorOf(colorHex(hs.color.Get()))
				}))
			}, func() {
				ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					for _, cc := range reader.DefaultAnnotColors[:min(4, len(reader.DefaultAnnotColors))] {
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.Background(colorOf(cc.Value)))
					}
				})
			})
			ui.Text(func() string {
				if name := hs.color.Get(); name != "" {
					return annotColorShown(name)
				}
				return tr("全部")
			}).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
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

func (a *App) hubList() {
	h := &a.hub
	hs := h.sig()
	ui.DynamicOn(hs.rev.Get, func(int) {
		if len(h.rows) == 0 {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(tr("这里还没有符合条件的笔记或批注")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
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
				ui.Text(tr("只显示前 500 条，请用上面的筛选缩小范围")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, spaceTight))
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
				ui.Row().Style(s.Padding(spaceInset, spaceTight, spaceTight, spaceTight), s.Gap(spaceGroup), s.Align(s.Baseline)).Children(func() {
					ui.Text(title).Style(s.FontSize(13), s.FontWeight(600), s.SingleLine(true), s.Shrink(1))
					if meta != "" {
						ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
					}
					ui.Spacer()
					ui.Text(trf("%d 条", groupCounts[r.GroupID])).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
				})
			}
			r := r
			key := hubRowKey(r)
			checked := ui.NewSignal(h.chosen[key])
			hovered := ui.NewSignal(false)
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Start), s.Padding(spaceHair, spaceTight)).Children(func() {
				ui.Checkbox(checked, "").Key("hub-check-" + key).Style(s.Margin(spaceTight, 0, 0, 0)).Label(tr("选择")).
					OnChange(func() {
						if h.chosen == nil {
							h.chosen = map[string]bool{}
						}
						if checked.Peek() {
							h.chosen[key] = true
						} else {
							delete(h.chosen, key)
						}
						hs.chosenCount.Set(h.countChosen())
					})
				ui.ButtonBase().Key("hub-row-"+key).
					Style(
						s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Gap(spaceGroup), s.Grow(1), s.MinWidth(0), s.Align(s.Start),
						s.Dynamic(func() s.Attr {
							if checked.Get() {
								return s.Background(marginStyle.Fill)
							}
							if hovered.Get() {
								return s.Background(s.Palette.SurfaceHover)
							}
							return s.Attr{}
						}),
					).
					Label(hubRowLabel(r)).
					OnHover(func(in bool) { hovered.Set(in) }).
					OnClick(func() { a.hubOpen(r) }).
					Children(func() {
						if r.Kind == "annotation" {
							ui.Box().Style(s.Width(10), s.Height(10), s.Radius(999), s.NoShrink(true), s.Background(colorOf(r.Color)), s.Margin(spaceTight, 0, 0, 0))
						} else {
							ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
						}
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
							text, comment := strings.TrimSpace(r.Text), strings.TrimSpace(r.Comment)
							if r.Kind == "note" {
								text = strings.TrimSpace(r.Title)
								if text == "" {
									text = tr("笔记")
								}
							} else if text == "" {
								text = annPlaceholder(r.Type)
							}
							ui.Text(text).Style(s.FontSize(12.5), s.MaxLines(3))
							if comment != "" && comment != text {
								ui.Text(comment).Style(s.FontSize(12), s.TextColor(marginStyle.Mark), s.MaxLines(2))
							}
							if len(r.Tags) > 0 {
								ui.Text(strings.Join(r.Tags, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							}
						})
						ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(spaceGroup), s.Margin(0, 0, 0, 0)).Children(func() {
							ui.Show(func() bool {
								return hovered.Get() && r.Kind == "annotation" && r.Attachment != 0
							}, func() {
								ui.Text(tr("跳到原文 ↗")).Style(s.FontSize(11.5), s.TextColor(s.Palette.Accent), s.SingleLine(true))
							})
							metaParts := []string{hubKindLabel(r)}
							if r.Kind == "annotation" && r.Page != "" {
								metaParts = append(metaParts, trf("第 %s 页", r.Page))
							}
							if date := displayDate(r.Date); date != "" {
								metaParts = append(metaParts, date)
							}
							ui.Text(strings.Join(metaParts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						})
					})
			})
		}
	})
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

func (a *App) hubFooter() {
	h := &a.hub
	hs := h.sig()
	zeroChosen := func() bool { return hs.chosenCount.Get() == 0 }
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Text(func() string {
			return trf("已选 %d 条", hs.chosenCount.Get())
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Button(tr("清空选择")).Key("hub-clear").Disabled(zeroChosen).OnClick(func() {
			h.chosen = map[string]bool{}
			h.syncSignals()
		})
		ui.Spacer()
		ui.Show(func() bool { return hs.msg.Get() != "" }, func() {
			ui.Text(hs.msg).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Button(tr("复制所选")).Key("hub-copy").Disabled(zeroChosen).OnClick(a.hubCopy)
		ui.PrimaryButton(tr("导出 Markdown…")).Key("hub-export").Disabled(zeroChosen).OnClick(a.hubExportMarkdown)
	})
}

func (a *App) hubCopy() {
	rows := a.hubChosenRows()
	if len(rows) == 0 {
		return
	}
	text := a.hubCopyText(rows)
	if c := ui.Current(); c != nil {
		c.Clipboard().SetText(text)
	} else {
		mygo.Clipboard.WriteText(text)
	}
	a.hub.msg = "已复制 " + fmt.Sprint(len(rows)) + " 条（带引用格式）"
	a.setStatus(a.hub.msg)
	a.hub.syncSignals()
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
		a.hub.syncSignals()
		return
	}
	a.hub.msg = "已导出到 " + path
	a.setStatus(a.hub.msg)
	a.hub.syncSignals()
}
