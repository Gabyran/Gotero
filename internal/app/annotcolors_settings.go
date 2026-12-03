package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/reader"
)

type annotColorEdit struct {
	loaded  bool
	names   []string
	hexes   []string
	err     string
	msg     string
	pick    bool
	from    string
	ask     bool
	to      string
	undo    []annotColorChange
	usage   []annotColorUsage
	usageOn bool
}

func (st *annotColorEdit) load(list []reader.AnnotColor) {
	st.loaded = true
	st.names = make([]string, len(list))
	st.hexes = make([]string, len(list))
	for i, c := range list {
		st.names[i] = c.Name
		st.hexes[i] = c.Value
	}
}

func (st *annotColorEdit) fill(list []reader.AnnotColor) {
	if st.loaded && len(st.names) == len(list) {
		return
	}
	st.load(list)
}

func (st *annotColorEdit) build() []reader.AnnotColor {
	out := make([]reader.AnnotColor, 0, len(st.names))
	for i := range st.names {
		out = append(out, reader.AnnotColor{Value: st.hexes[i], Name: st.names[i]})
	}
	return out
}

func (st *annotColorEdit) save(a *App) {
	list, err := reader.ValidateAnnotColors(st.build())
	if err != nil {
		st.err = err.Error()
		return
	}
	if err := a.saveAnnotColors(list); err != nil {
		st.err = err.Error()
		return
	}
	st.err = ""
	for i := range list {
		if i < len(st.hexes) {
			st.hexes[i] = list[i].Value
		}
		if i < len(st.names) && strings.TrimSpace(st.names[i]) == "" {
			st.names[i] = list[i].Name
		}
	}
	st.usageOn = false
}

func (st *annotColorEdit) add(a *App) {
	if len(st.names) >= reader.AnnotColorMax {
		return
	}
	value := annotColorNextFree(st.hexes)
	st.names = append(st.names, "新颜色")
	st.hexes = append(st.hexes, value)
	st.save(a)
}

func (st *annotColorEdit) remove(a *App, i int) {
	if len(st.names) <= reader.AnnotColorMin || i < 0 || i >= len(st.names) {
		return
	}
	st.names = append(st.names[:i:i], st.names[i+1:]...)
	st.hexes = append(st.hexes[:i:i], st.hexes[i+1:]...)
	st.save(a)
}

func (st *annotColorEdit) move(a *App, i, d int) {
	j := i + d
	if i < 0 || j < 0 || i >= len(st.names) || j >= len(st.names) {
		return
	}
	st.names[i], st.names[j] = st.names[j], st.names[i]
	st.hexes[i], st.hexes[j] = st.hexes[j], st.hexes[i]
	st.save(a)
}

func annotColorNextFree(used []string) string {
	taken := make(map[string]bool, len(used))
	for _, u := range used {
		taken[annotColorNormalized(u)] = true
	}
	for _, c := range []string{"#000000", "#ffffff", "#ff5fa2", "#00a6a6", "#7a5cff", "#b06b00", "#4b8b3b", "#8a8a8a"} {
		if !taken[c] {
			return c
		}
	}
	for i := 0; i < 256; i++ {
		c := fmt.Sprintf("#%02x%02x%02x", i, 128, 255-i)
		if !taken[c] {
			return c
		}
	}
	return "#000000"
}

func (a *App) settingsAnnotColors(c *ui.Context) {
	t := c.Theme()
	st := &a.set.colors
	list := a.annotColors()
	st.fill(list)
	a.settingsSection(c, tr("批注颜色"))
	a.settingsHint(c, tr("批注的颜色值会跟文档一起同步；名字只存在这台电脑上，用来标出含义。最多 12 种颜色。"))
	ui.Column(c).Gap(4).Children(func() {
		for i := range st.names {
			a.settingsAnnotColorRow(c, st, i)
		}
	})
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		add := ui.Button(c.Key("annot-color-add"), "").Label(tr("添加颜色")).Disabled(len(st.names) >= reader.AnnotColorMax)
		add.Children(func() {
			ui.Icon(c, icons.Get("plus")).FontSize(13)
			ui.Text(c, tr("添加颜色")).FontSize(settingsTextSize)
		})
		if add.Clicked() {
			st.add(a)
		}
		reset := ui.Button(c.Key("annot-color-reset"), "").Label(tr("恢复默认颜色"))
		reset.Children(func() {
			ui.Icon(c, icons.Get("rotate-cw")).FontSize(13)
			ui.Text(c, tr("恢复默认颜色")).FontSize(settingsTextSize)
		})
		if reset.Clicked() {
			if err := a.resetAnnotColors(); err != nil {
				st.err = err.Error()
			} else {
				st.load(a.annotColors())
				st.err = ""
				st.msg = tr("已恢复默认的八种颜色")
				st.usageOn = false
			}
		}
		ui.Spacer(c)
		if st.msg != "" {
			ui.Text(c, st.msg).FontSize(11).TextColor(t.TextMuted)
		}
	})
	if st.err != "" {
		ui.Text(c, st.err).FontSize(11).TextColor(t.Danger)
	}
	a.settingsAnnotColorLibrary(c, st)
}

func (a *App) settingsAnnotColorRow(c *ui.Context, st *annotColorEdit, i int) {
	t := c.Theme()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(14, 14).Radius(7).Background(ui.Hex(annotColorSwatchHex(st.hexes[i]))).Border(1, t.Border)
		if ui.TextInput(c, &st.names[i]).Width(120).FontSize(settingsTextSize).Label(fmt.Sprintf("第 %d 个颜色的名字", i+1)).Changed() {
			st.save(a)
		}
		if ui.TextInput(c, &st.hexes[i]).Width(96).FontSize(settingsTextSize).Label(fmt.Sprintf("第 %d 个颜色的值", i+1)).Changed() {
			st.save(a)
		}
		up := ui.ButtonBase(c).Size(20, 20).Radius(5).Label(fmt.Sprintf("第 %d 个颜色上移", i+1)).Tooltip("上移").Disabled(i == 0)
		if up.Hovered() {
			up.Background(t.SurfaceHover)
		}
		up.Children(func() { ui.Icon(c, icons.Get("chevron-up")).FontSize(12).TextColor(t.TextMuted) })
		if up.Clicked() {
			st.move(a, i, -1)
		}
		down := ui.ButtonBase(c).Size(20, 20).Radius(5).Label(fmt.Sprintf("第 %d 个颜色下移", i+1)).Tooltip("下移").Disabled(i == len(st.names)-1)
		if down.Hovered() {
			down.Background(t.SurfaceHover)
		}
		down.Children(func() { ui.Icon(c, icons.Get("chevron-down")).FontSize(12).TextColor(t.TextMuted) })
		if down.Clicked() {
			st.move(a, i, 1)
		}
		del := ui.ButtonBase(c).Size(20, 20).Radius(5).Label(fmt.Sprintf("删掉第 %d 个颜色", i+1)).Tooltip("删掉这个颜色").Disabled(len(st.names) <= reader.AnnotColorMin)
		if del.Hovered() {
			del.Background(t.SurfaceHover)
		}
		del.Children(func() { ui.Icon(c, icons.Get("x")).FontSize(12).TextColor(t.TextMuted) })
		if del.Clicked() {
			st.remove(a, i)
		}
	})
}

func annotColorSwatchHex(value string) string {
	if hex, ok := reader.ParseAnnotColorHex(value); ok {
		return hex
	}
	return reader.DefaultAnnotColors[0].Value
}

func (a *App) settingsAnnotColorLibrary(c *ui.Context, st *annotColorEdit) {
	t := c.Theme()
	a.settingsSection(c, tr("文库里的批注"))
	a.settingsHint(c, tr("把一个颜色的批注整体换成另一个颜色。只读的批注会跳过：群组里别人加的，以及 PDF 自带的外部批注。"))
	if !st.usageOn {
		st.usage = nil
		usage, err := a.annotColorUsage()
		if err != nil {
			ui.Text(c, err.Error()).FontSize(11).TextColor(t.Danger)
			return
		}
		st.usage = usage
		st.usageOn = true
	}
	list := a.annotColors()
	order := annotColorUsageOrder(list, st.usage)
	if len(order) == 0 {
		a.settingsHint(c, tr("文库里还没有批注。"))
		return
	}
	ui.Column(c).Gap(3).Children(func() {
		for _, color := range order {
			u := annotColorUsageFor(st.usage, color)
			name := annotColorUsageLabel(list, color)
			row := ui.Row(c).Gap(8).AlignItems(ui.Center)
			row.Children(func() {
				ui.Box(c).Size(14, 14).Radius(7).Background(ui.Hex(annotColorSwatchHex(color))).Border(1, t.Border)
				ui.Text(c, name).FontSize(settingsTextSize).Width(120)
				ui.Text(c, fmt.Sprintf("%d 条", u.Total)).FontSize(11).TextColor(t.TextMuted)
				if u.Total > u.Writable {
					ui.Text(c, fmt.Sprintf("（其中 %d 条只读）", u.Total-u.Writable)).FontSize(11).TextColor(t.TextMuted)
				}
				ui.Spacer(c)
				btn := ui.Button(c.Key("annot-recolor:"+color), "").Label("把「" + name + "」的批注都改成…").Disabled(u.Writable == 0)
				btn.Children(func() {
					ui.Text(c, "改成…").FontSize(settingsTextSize)
				})
				if btn.Clicked() {
					st.from, st.pick = color, true
				}
			})
		}
	})
	if len(st.undo) > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("上一次改了 %d 条批注。", len(st.undo))).FontSize(11).TextColor(t.TextMuted)
			if ui.Button(c.Key("annot-recolor-undo"), "").Label("撤销").Children(func() {
				ui.Text(c, "撤销").FontSize(settingsTextSize)
			}).Clicked() {
				if n := a.undoLibraryRecolor(st.undo); n > 0 {
					st.msg = fmt.Sprintf("已撤销 %d 条批注的颜色", n)
				}
				st.undo = nil
				st.usageOn = false
			}
		})
	}
	a.settingsAnnotRecolorDialogs(c, st)
}

func annotColorUsageLabel(list []reader.AnnotColor, color string) string {
	if strings.TrimSpace(color) == "" {
		return "没有颜色"
	}
	if name := reader.AnnotColorNameIn(list, color); name != "" {
		return name
	}
	if name := reader.DefaultAnnotColorName(color); name != "" {
		return name + "（调色板外）"
	}
	if hex, ok := reader.ParseAnnotColorHex(color); ok {
		return "调色板外 " + hex
	}
	return color
}

func (a *App) settingsAnnotRecolorDialogs(c *ui.Context, st *annotColorEdit) {
	t := c.Theme()
	list := a.annotColors()
	from := st.from
	if st.pick {
		u := annotColorUsageFor(st.usage, from)
		ui.DialogBase(c, &st.pick, func(backdrop, panel ui.Element) {
			backdrop.Background(ui.RGBA(0, 0, 0, 0.28))
			panel.Width(320).Padding(14).Radius(10).Background(t.Background).Border(1, t.Border).
				Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.18))
			panel.Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, "把「"+annotColorUsageLabel(list, from)+"」的批注改成").FontSize(13).Bold()
					ui.Text(c, fmt.Sprintf("可改 %d 条，只读的 %d 条会跳过。", u.Writable, u.Total-u.Writable)).FontSize(11).TextColor(t.TextMuted)
					ui.Column(c).Gap(1).Children(func() {
						for _, col := range list {
							if col.Value == annotColorNormalized(from) {
								continue
							}
							row := ui.ButtonBase(c).Key("annot-recolor-to:"+col.Value).Padding(4, 6).Radius(6).Label("改成 " + col.Name)
							if row.Hovered() {
								row.Background(t.SurfaceHover)
							}
							row.Children(func() {
								ui.Box(c).Size(12, 12).Radius(6).Background(ui.Hex(col.Value)).Border(1, t.Border)
								ui.Text(c, col.Name).FontSize(12)
								ui.Spacer(c)
								ui.Text(c, col.Value).FontSize(10).TextColor(t.TextMuted)
							})
							if row.Clicked() {
								st.to, st.pick, st.ask = col.Value, false, true
							}
						}
					})
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						ui.Spacer(c)
						if ui.Button(c, "取消").Clicked() {
							st.pick = false
						}
					})
				})
			})
		})
	}
	if !st.ask {
		return
	}
	u := annotColorUsageFor(st.usage, from)
	msg := fmt.Sprintf("「%s」的批注共 %d 条，其中 %d 条只读会跳过。全都改成「%s」吗？",
		annotColorUsageLabel(list, from), u.Total, u.Total-u.Writable, annotColorLabel(list, st.to))
	switch ui.AlertDialog(c, &st.ask, "改批注颜色", msg, "取消", "改成") {
	case 1:
		changed, skipped, undo, err := a.recolorLibraryAnnots(from, st.to)
		if err != nil {
			st.msg = "改色失败：" + err.Error()
			return
		}
		st.undo = undo
		st.msg = fmt.Sprintf("已把 %d 条批注改成「%s」", changed, annotColorLabel(list, st.to))
		if skipped > 0 {
			st.msg += fmt.Sprintf("，跳过 %d 条只读批注", skipped)
		}
		st.usageOn = false
	}
}
