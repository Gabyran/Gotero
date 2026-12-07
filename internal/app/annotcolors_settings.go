//go:build mygo_v0_pending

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
		st.names[i] = annotColorShown(c.Name)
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
		out = append(out, reader.AnnotColor{Value: st.hexes[i], Name: annotColorStored(st.names[i])})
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
			st.names[i] = annotColorShown(list[i].Name)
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

type annotColorUIState struct {
	sel int
}

func (a *App) settingsAnnotColors(c *ui.Context) {
	t := c.Theme()
	st := &a.set.colors
	list := a.annotColors()
	st.fill(list)

	sec := ui.Column(c.Key("annotcolors.section")).FillWidth().Gap(6)
	uiState := ui.Local(sec, "annotcolors.ui", func() annotColorUIState {
		return annotColorUIState{}
	})
	sec.Children(func() {
		if uiState.sel < 0 || uiState.sel >= len(st.names) {
			uiState.sel = 0
		}
		a.settingsCap(c, tr("批注颜色"), func() {
			ui.Text(c, fmt.Sprintf("%d / %d", len(st.names), reader.AnnotColorMax)).
				FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			if ui.Button(c.Key("annot-color-reset"), tr("恢复默认")).Label(tr("恢复默认批注颜色")).Clicked() {
				if err := a.resetAnnotColors(); err != nil {
					st.err = err.Error()
				} else {
					st.load(a.annotColors())
					uiState.sel = 0
					st.err = ""
					st.msg = tr("已恢复默认的八种颜色")
					st.usageOn = false
				}
			}
		})

		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Padding(12, 14).Gap(8).Children(func() {
				ui.Row(c).FillWidth().Wrap().Gap(12).Padding(2, 0).Children(func() {
					for i := range st.names {
						idx := i
						name := strings.TrimSpace(st.names[idx])
						if name == "" {
							name = trf("颜色 %d", idx+1)
						}
						selected := idx == uiState.sel
						sw := ui.ButtonBase(c.Key(fmt.Sprintf("annot-swatch-%d", idx))).
							Width(42).Padding(2, 0).Radius(6).Cursor(ui.CursorPointer).
							Label(name).Tooltip(name + " " + st.hexes[idx])
						sw.Children(func() {
							ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
								ring := ui.Box(c).Size(34, 34).Radius(17).AlignItems(ui.Center).Justify(ui.Center)
								switch {
								case selected:
									ring.Border(2, t.Text).Padding(2)
								case sw.Hovered():
									ring.Border(1, t.TextMuted).Padding(3)
								default:
									ring.Padding(4)
								}
								ring.Children(func() {
									ui.Box(c).Size(26, 26).Radius(13).
										Background(ui.Hex(annotColorSwatchHex(st.hexes[idx]))).
										Border(1, t.Text.Alpha(0.14))
								})
								lbl := ui.Text(c, name).FontSize(11.5).LineHeight(1.22).SingleLine()
								if selected {
									lbl.FontWeight(600).TextColor(t.Text)
								} else {
									lbl.TextColor(t.TextMuted)
								}
							})
						})
						if sw.Clicked() {
							uiState.sel = idx
						}
					}

					canAdd := len(st.names) < reader.AnnotColorMax
					add := ui.ButtonBase(c.Key("annot-color-add")).
						Width(42).Padding(2, 0).Radius(6).
						Label(tr("添加")).Tooltip(tr("添加颜色")).Disabled(!canAdd)
					if canAdd {
						add.Cursor(ui.CursorPointer)
					}
					add.Children(func() {
						ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
							ring := ui.Box(c).Size(34, 34).AlignItems(ui.Center).Justify(ui.Center)
							ring.Children(func() {
								dashCol := t.TextMuted.Alpha(0.55)
								iconCol := t.TextMuted
								if !canAdd {
									dashCol = t.TextMuted.Alpha(0.25)
									iconCol = t.TextMuted.Alpha(0.35)
								} else if add.Hovered() {
									dashCol = t.Text
									iconCol = t.Text
								}
								circle := ui.Box(c).Size(26, 26).Radius(13).Background(t.Surface).AlignItems(ui.Center).Justify(ui.Center)
								circle.Draw(func(p *ui.Painter, r ui.Rect) {
									p.StrokeDashed(r, dashCol, r.W/2, 1)
								})
								circle.Children(func() {
									ui.Icon(c, icons.Get("plus")).FontSize(14).TextColor(iconCol)
								})
							})
							lblCol := t.TextMuted
							if !canAdd {
								lblCol = t.TextMuted.Alpha(0.45)
							}
							ui.Text(c, tr("添加")).FontSize(11.5).LineHeight(1.22).TextColor(lblCol).SingleLine()
						})
					})
					if add.Clicked() {
						st.add(a)
						if len(st.names) > 0 {
							uiState.sel = len(st.names) - 1
						}
					}
				})

				if len(st.names) > 0 {
					sel := uiState.sel
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Margin(4, 0, 0, 0).Padding(8, 10).Radius(8).Background(marginColor(t)).Children(func() {
						ui.Text(c, tr("名字")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
						if ui.TextInput(c.Key(fmt.Sprintf("annot-color-name-%d", sel)), &st.names[sel]).
							Width(96).FontSize(settingsRowLabel).Label(tr("颜色名字")).Changed() {
							st.save(a)
						}
						ui.Text(c, tr("颜色")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
						if ui.TextInput(c.Key(fmt.Sprintf("annot-color-hex-%d", sel)), &st.hexes[sel]).
							Width(84).FontSize(settingsRowLabel).FontFeatures("tnum").Label(tr("颜色值")).Changed() {
							st.save(a)
						}
						ui.Spacer(c)

						canLeft := sel > 0
						left := ui.ButtonBase(c.Key("annot-color-left")).Size(24, 24).Radius(6).
							Label(tr("前移")).Tooltip(tr("前移")).Disabled(!canLeft)
						if canLeft {
							left.Cursor(ui.CursorPointer)
							hovered := left.Hovered()
							if hovered {
								left.Background(t.SurfaceHover)
							}
							hoverFade(left, hovered)
						}
						leftCol := t.TextMuted
						if !canLeft {
							leftCol = t.TextMuted.Alpha(0.35)
						}
						left.Children(func() { ui.Icon(c, icons.Get("chevron-left")).FontSize(15).TextColor(leftCol) })
						if left.Clicked() {
							st.move(a, sel, -1)
							uiState.sel = sel - 1
						}

						canRight := sel < len(st.names)-1
						right := ui.ButtonBase(c.Key("annot-color-right")).Size(24, 24).Radius(6).
							Label(tr("后移")).Tooltip(tr("后移")).Disabled(!canRight)
						if canRight {
							right.Cursor(ui.CursorPointer)
							hovered := right.Hovered()
							if hovered {
								right.Background(t.SurfaceHover)
							}
							hoverFade(right, hovered)
						}
						rightCol := t.TextMuted
						if !canRight {
							rightCol = t.TextMuted.Alpha(0.35)
						}
						right.Children(func() { ui.Icon(c, icons.Get("chevron-right")).FontSize(15).TextColor(rightCol) })
						if right.Clicked() {
							st.move(a, sel, 1)
							uiState.sel = sel + 1
						}

						canDel := len(st.names) > reader.AnnotColorMin
						del := ui.ButtonBase(c.Key("annot-color-del")).Size(24, 24).Radius(6).
							Label(tr("删掉这个颜色")).Tooltip(tr("删掉这个颜色")).Disabled(!canDel)
						if canDel {
							del.Cursor(ui.CursorPointer)
							hovered := del.Hovered()
							if hovered {
								del.Background(t.SurfaceHover)
							}
							hoverFade(del, hovered)
						}
						delCol := t.Danger
						if !canDel {
							delCol = t.Danger.Alpha(0.35)
						}
						del.Children(func() { ui.Icon(c, icons.Get("trash-2")).FontSize(15).TextColor(delCol) })
						if del.Clicked() {
							st.remove(a, sel)
							if uiState.sel >= len(st.names) && len(st.names) > 0 {
								uiState.sel = len(st.names) - 1
							}
						}
					})
				}

				ui.Text(c, tr("颜色跟着文档同步；名字只存在这台电脑上，用来记它代表什么，比如「黄色 = 论点」。")).
					FontSize(12).LineHeight(1.42).TextColor(t.TextMuted).Margin(2, 0, 0, 0)
				if st.err != "" {
					ui.Text(c, st.err).FontSize(11).TextColor(t.Danger)
				}
				if st.msg != "" {
					ui.Text(c, st.msg).FontSize(11).TextColor(t.TextMuted)
				}
			})

			a.settingsRowSep(c)
			a.settingsReaderAnnotRows(c)
		})

		a.settingsAnnotColorLibrary(c, st)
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
	a.settingsCap(c, tr("文库里的批注"), func() {
		ui.Text(c, tr("一种颜色整批换成另一种")).FontSize(12).TextColor(t.TextMuted).SingleLine()
	})
	if !st.usageOn {
		st.usage = nil
		usage, err := a.annotColorUsage()
		if err != nil {
			a.settingsCard(c, func() {
				ui.Row(c).FillWidth().Padding(9, 14).MinHeight(40).AlignItems(ui.Center).Children(func() {
					ui.Text(c, err.Error()).FontSize(settingsRowDesc).TextColor(t.Danger)
				})
			})
			return
		}
		st.usage = usage
		st.usageOn = true
	}
	list := a.annotColors()
	order := annotColorUsageOrder(list, st.usage)
	if len(order) == 0 {
		a.settingsCard(c, func() {
			a.settingsRow(c, tr("文库里还没有批注"), "", nil)
		})
		return
	}
	maxTotal := 1
	for _, color := range order {
		if u := annotColorUsageFor(st.usage, color); u.Total > maxTotal {
			maxTotal = u.Total
		}
	}
	hasUndo := len(st.undo) > 0
	a.settingsCard(c, func() {
		for i, color := range order {
			if i > 0 {
				a.settingsRowSep(c)
			}
			u := annotColorUsageFor(st.usage, color)
			name := annotColorUsageLabel(list, color)
			swatchHex := annotColorSwatchHex(color)
			ratio := float32(u.Total) / float32(maxTotal)
			if ratio < 0.03 {
				ratio = 0.03
			}
			isFirst := i == 0
			isLast := i == len(order)-1 && !hasUndo
			fillCol := ui.Hex(swatchHex).Alpha(0.10)

			row := ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40)
			row.Draw(func(p *ui.Painter, r ui.Rect) {
				w := r.W * ratio
				if w <= 0 {
					return
				}
				rx := min(float32(9), w/2)
				var radii [4]float32
				if isFirst {
					radii[0] = rx
				}
				if isLast {
					radii[3] = rx
				}
				p.FillRadii(ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, radii, fillCol)
			})
			row.Children(func() {
				ui.Box(c).Size(10, 10).Radius(5).Background(ui.Hex(swatchHex)).Border(1, t.Text.Alpha(0.14)).Shrink(0)
				desc := ""
				if u.Total > u.Writable {
					desc = trf("其中 %d 条只读", u.Total-u.Writable)
				}
				a.settingsRowText(c, name, desc)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
					ui.Text(c, trf("%s 条", autobibThousands(u.Total))).
						FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
					btn := ui.Button(c.Key("annot-recolor:"+color), tr("改成…")).
						Label(trf("把「%s」的批注都改成…", name)).Disabled(u.Writable == 0)
					if btn.Clicked() {
						st.from, st.pick = color, true
					}
				})
			})
		}
		if hasUndo {
			a.settingsRowSep(c)
			a.settingsRow(c, trf("上一次改了 %d 条批注", len(st.undo)), "", func() {
				if ui.Button(c.Key("annot-recolor-undo"), tr("撤销")).Clicked() {
					if n := a.undoLibraryRecolor(st.undo); n > 0 {
						st.msg = trf("已撤销 %d 条批注的颜色", n)
					}
					st.undo = nil
					st.usageOn = false
				}
			})
		}
	})
	a.settingsAnnotRecolorDialogs(c, st)
}

func annotColorUsageLabel(list []reader.AnnotColor, color string) string {
	if strings.TrimSpace(color) == "" {
		return tr("没有颜色")
	}
	if name := reader.AnnotColorNameIn(list, color); name != "" {
		return annotColorShown(name)
	}
	if name := reader.DefaultAnnotColorName(color); name != "" {
		return annotColorShown(name) + tr("（调色板外）")
	}
	if hex, ok := reader.ParseAnnotColorHex(color); ok {
		return tr("调色板外 ") + hex
	}
	return color
}

func (a *App) settingsAnnotRecolorDialogs(c *ui.Context, st *annotColorEdit) {
	t := c.Theme()
	list := a.annotColors()
	from := st.from
	if st.pick {
		u := annotColorUsageFor(st.usage, from)
		marginDialog(c, &st.pick, 0.28, func(_, panel ui.Element) {
			panel.Width(320).Padding(14).Radius(10).Background(t.Background).Border(1, t.Border).
				Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.18))
			panel.Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, trf("把「%s」的批注改成", annotColorUsageLabel(list, from))).FontSize(13).Bold()
					ui.Text(c, trf("可改 %d 条，只读的 %d 条会跳过。", u.Writable, u.Total-u.Writable)).FontSize(11).TextColor(t.TextMuted)
					ui.Column(c).Gap(1).Children(func() {
						for _, col := range list {
							if col.Value == annotColorNormalized(from) {
								continue
							}
							row := ui.ButtonBase(c.Key("annot-recolor-to:"+col.Value)).Padding(4, 6).Radius(6).Label(tr("改成 ") + annotColorShown(col.Name))
							hovered := row.Hovered()
							if hovered {
								row.Background(t.SurfaceHover)
							}
							hoverFade(row, hovered)
							row.Children(func() {
								ui.Box(c).Size(12, 12).Radius(6).Background(ui.Hex(col.Value)).Border(1, t.Text.Alpha(0.15))
								ui.Text(c, annotColorShown(col.Name)).FontSize(12)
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
						if ui.Button(c.Key("annot-recolor-cancel"), tr("取消")).Clicked() {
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
	msg := trf("「%s」的批注共 %d 条，其中 %d 条只读会跳过。全都改成「%s」吗？",
		annotColorUsageLabel(list, from), u.Total, u.Total-u.Writable, annotColorLabel(list, st.to))
	switch marginAlert(c.Key("annot-recolor-confirm"), &st.ask, tr("改批注颜色"), msg, tr("取消"), tr("改成")) {
	case 1:
		changed, skipped, undo, err := a.recolorLibraryAnnots(from, st.to)
		if err != nil {
			st.msg = tr("改色失败：") + err.Error()
			return
		}
		st.undo = undo
		st.msg = trf("已把 %d 条批注改成「%s」", changed, annotColorLabel(list, st.to))
		if skipped > 0 {
			st.msg += trf("，跳过 %d 条只读批注", skipped)
		}
		st.usageOn = false
	}
}
