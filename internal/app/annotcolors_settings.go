package app

import (
	"fmt"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/reader"
)

type annotColorEdit struct {
	once    sync.Once
	rev     *ui.Signal[int]
	sel     *ui.Signal[int]
	nameSig *ui.Signal[string]
	hexSig  *ui.Signal[string]
	pickSig *ui.Signal[bool]
	askSig  *ui.Signal[bool]

	loaded  bool
	names   []string
	hexes   []string
	err     string
	msg     string
	from    string
	to      string
	undo    []annotColorChange
	usage   []annotColorUsage
	usageOn bool
}

func (st *annotColorEdit) init() {
	st.once.Do(func() {
		st.rev = ui.NewSignal(0)
		st.sel = ui.NewSignal(0)
		st.nameSig = ui.NewSignal("")
		st.hexSig = ui.NewSignal("")
		st.pickSig = ui.NewSignal(false)
		st.askSig = ui.NewSignal(false)
	})
}

func (st *annotColorEdit) syncEditor(idx int) {
	st.init()
	if idx < 0 || idx >= len(st.names) {
		st.nameSig.Set("")
		st.hexSig.Set("")
		return
	}
	st.nameSig.Set(st.names[idx])
	st.hexSig.Set(st.hexes[idx])
}

func (st *annotColorEdit) loadFields(list []reader.AnnotColor) {
	st.loaded = true
	st.names = make([]string, len(list))
	st.hexes = make([]string, len(list))
	for i, c := range list {
		st.names[i] = annotColorShown(c.Name)
		st.hexes[i] = c.Value
	}
}

func (st *annotColorEdit) load(list []reader.AnnotColor) {
	st.init()
	st.loadFields(list)
	if st.sel.Peek() >= len(st.names) {
		st.sel.Set(0)
	}
	st.syncEditor(st.sel.Peek())
	bumpRev(st.rev)
}

func (st *annotColorEdit) fill(list []reader.AnnotColor) {
	st.init()
	if !st.loaded || len(st.names) != len(list) {
		st.loadFields(list)
	}
}

func (st *annotColorEdit) build() []reader.AnnotColor {
	out := make([]reader.AnnotColor, 0, len(st.names))
	for i := range st.names {
		out = append(out, reader.AnnotColor{Value: st.hexes[i], Name: annotColorStored(st.names[i])})
	}
	return out
}

func (st *annotColorEdit) save(a *App) {
	st.init()
	list, err := reader.ValidateAnnotColors(st.build())
	if err != nil {
		st.err = err.Error()
		bumpRev(st.rev)
		return
	}
	if err := a.saveAnnotColors(list); err != nil {
		st.err = err.Error()
		bumpRev(st.rev)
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
	bumpRev(st.rev)
}

func (st *annotColorEdit) add(a *App) {
	st.init()
	if len(st.names) >= reader.AnnotColorMax {
		return
	}
	value := annotColorNextFree(st.hexes)
	st.names = append(st.names, "新颜色")
	st.hexes = append(st.hexes, value)
	st.save(a)
}

func (st *annotColorEdit) remove(a *App, i int) {
	st.init()
	if len(st.names) <= reader.AnnotColorMin || i < 0 || i >= len(st.names) {
		return
	}
	st.names = append(st.names[:i:i], st.names[i+1:]...)
	st.hexes = append(st.hexes[:i:i], st.hexes[i+1:]...)
	st.save(a)
}

func (st *annotColorEdit) move(a *App, i, d int) {
	st.init()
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

func (a *App) settingsAnnotColors() {
	c := ui.Current()
	st := &a.set.colors
	st.init()
	st.fill(a.annotColors())

	ui.Watch(func() int { return a.sig().langRev.Get() }, func(int, int) {
		st.load(a.annotColors())
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
		a.settingsCap(tr("批注颜色"), func() {
			ui.Text(func() string {
				st.rev.Get()
				return fmt.Sprintf("%d / %d", len(st.names), reader.AnnotColorMax)
			}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Button(tr("恢复默认")).Label(tr("恢复默认批注颜色")).OnClick(func() {
				if err := a.resetAnnotColors(); err != nil {
					st.err = err.Error()
					bumpRev(st.rev)
				} else {
					st.sel.Set(0)
					st.err = ""
					st.msg = tr("已恢复默认的八种颜色")
					st.usageOn = false
					st.load(a.annotColors())
				}
			})
		})

		a.settingsCard(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup)).Children(func() {
				ui.Dynamic(func() {
					st.rev.Get()
					sel := st.sel.Peek()
					if sel < 0 || sel >= len(st.names) {
						sel = 0
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(spacePair), s.Padding(spaceHair, 0)).Children(func() {
						for i := range st.names {
							idx := i
							swatchName := func() string {
								st.rev.Get()
								if idx >= len(st.names) {
									return ""
								}
								n := strings.TrimSpace(st.names[idx])
								if n == "" {
									return trf("颜色 %d", idx+1)
								}
								return n
							}
							selected := func() bool { return st.sel.Get() == idx }
							ui.ButtonBase().Style(
								s.Width(42), s.Padding(spaceHair, 0), s.Radius(6), s.Cursor(s.CursorPointer),
							).Label(swatchName).Tooltip(func() string {
								st.rev.Get()
								if idx >= len(st.hexes) {
									return ""
								}
								return swatchName() + " " + st.hexes[idx]
							}).OnClick(func() {
								st.sel.Set(idx)
								st.syncEditor(idx)
							}).Children(func() {
								ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceTight)).Children(func() {
									ui.Box().Style(
										s.Width(34), s.Height(34), s.Radius(17),
										s.Align(s.Center), s.Justify(s.Center),
										s.Dynamic(func() s.Attr {
											if selected() {
												return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Text), s.Padding(spaceHair))
											}
											return s.Of(s.Padding(spaceTight), s.Hover(s.BorderWidth(1), s.BorderColor(s.Palette.TextMuted), s.Padding(spaceTight)))
										}),
									).Children(func() {
										ui.Box().Style(
											s.Width(26), s.Height(26), s.Radius(13),
											s.Background(func() s.Color {
												st.rev.Get()
												if idx >= len(st.hexes) {
													return s.Transparent
												}
												return s.Hex(annotColorSwatchHex(st.hexes[idx]))
											}),
											s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.14)),
										)
									})
									ui.Text(swatchName).Style(
										s.FontSize(11.5), s.LineHeight(1.22), s.SingleLine(true),
										s.Dynamic(func() s.Attr {
											if selected() {
												return s.Of(s.FontWeight(600), s.TextColor(s.Palette.Text))
											}
											return s.TextColor(s.Palette.TextMuted)
										}),
									)
								})
							})
						}

						canAdd := len(st.names) < reader.AnnotColorMax
						add := ui.ButtonBase().Style(
							s.Width(42), s.Padding(spaceHair, 0), s.Radius(6),
							s.Dynamic(func() s.Attr {
								if canAdd {
									return s.Cursor(s.CursorPointer)
								}
								return s.Attr{}
							}),
						).Label(tr("添加")).Tooltip(tr("添加颜色")).Disabled(!canAdd).OnClick(func() {
							st.add(a)
							if len(st.names) > 0 {
								last := len(st.names) - 1
								st.sel.Set(last)
								st.syncEditor(last)
							}
						})
						hovered := ui.NewSignal(false)
						add.OnHover(func(in bool) { hovered.Set(in) })
						add.Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceTight)).Children(func() {
								ui.Box().Style(s.Width(34), s.Height(34), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
									var circle ui.Element
									ui.Effect(func() {
										hovered.Get()
										if circle.Valid() {
											circle.Repaint()
										}
									})
									circle = ui.Box().Style(
										s.Width(26), s.Height(26), s.Radius(13),
										s.Background(s.Palette.Surface), s.Align(s.Center), s.Justify(s.Center),
									).Draw(func(p *ui.Painter, r ui.Rect) {
										t := c.Theme()
										dashCol := t.Resolve(t.TextMuted).Alpha(0.55)
										if !canAdd {
											dashCol = t.Resolve(t.TextMuted).Alpha(0.25)
										} else if hovered.Peek() {
											dashCol = t.Resolve(t.Text)
										}
										p.StrokeDashed(r, dashCol, r.W/2, 1)
									}).Children(func() {
										ui.Icon(icons.Get("plus")).Style(s.FontSize(14), s.TextColor(func() s.Color {
											if !canAdd {
												return s.Palette.TextMuted.Alpha(0.35)
											}
											if hovered.Get() {
												return s.Palette.Text
											}
											return s.Palette.TextMuted
										}))
									})
								})
								ui.Text(tr("添加")).Style(s.FontSize(11.5), s.LineHeight(1.22), s.SingleLine(true),
									s.TextColor(func() s.Color {
										if !canAdd {
											return s.Palette.TextMuted.Alpha(0.45)
										}
										return s.Palette.TextMuted
									}))
							})
						})
					})
				})

				ui.Show(func() bool {
					st.rev.Get()
					return len(st.names) > 0
				}, func() {
					ui.Row().Style(
						s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Margin(spaceTight, 0, 0, 0),
						s.Padding(spaceGroup, spacePair), s.Radius(8), s.Background(marginStyle.Margin),
					).Children(func() {
						ui.Text(tr("名字")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.TextInput(st.nameSig).OnChange(func() {
							idx := st.sel.Peek()
							if idx >= 0 && idx < len(st.names) {
								st.names[idx] = st.nameSig.Peek()
								st.save(a)
							}
						}).Style(s.Width(96), s.FontSize(settingsRowLabel)).Label(tr("颜色名字"))

						ui.Text(tr("颜色")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Margin(0, 0, 0, spaceGroup))
						ui.TextInput(st.hexSig).OnChange(func() {
							idx := st.sel.Peek()
							if idx >= 0 && idx < len(st.hexes) {
								st.hexes[idx] = st.hexSig.Peek()
								st.save(a)
							}
						}).Style(s.Width(84), s.FontSize(settingsRowLabel), s.FontFeatures("tnum")).Label(tr("颜色值"))

						ui.Spacer()

						canLeft := func() bool { return st.sel.Get() > 0 }
						ui.ButtonBase().Style(
							s.Width(24), s.Height(24), s.Radius(6),
							s.Dynamic(func() s.Attr {
								if canLeft() {
									return s.Of(s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
								}
								return s.Attr{}
							}),
						).Label(tr("前移")).Tooltip(tr("前移")).Disabled(func() bool { return !canLeft() }).OnClick(func() {
							sel := st.sel.Peek()
							if sel > 0 {
								st.move(a, sel, -1)
								st.sel.Set(sel - 1)
								st.syncEditor(sel - 1)
							}
						}).Children(func() {
							ui.Icon(icons.Get("chevron-left")).Style(s.FontSize(15), s.TextColor(func() s.Color {
								if !canLeft() {
									return s.Palette.TextMuted.Alpha(0.35)
								}
								return s.Palette.TextMuted
							}))
						})

						canRight := func() bool {
							st.rev.Get()
							return st.sel.Get() < len(st.names)-1
						}
						ui.ButtonBase().Style(
							s.Width(24), s.Height(24), s.Radius(6),
							s.Dynamic(func() s.Attr {
								if canRight() {
									return s.Of(s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
								}
								return s.Attr{}
							}),
						).Label(tr("后移")).Tooltip(tr("后移")).Disabled(func() bool { return !canRight() }).OnClick(func() {
							sel := st.sel.Peek()
							if sel < len(st.names)-1 {
								st.move(a, sel, 1)
								st.sel.Set(sel + 1)
								st.syncEditor(sel + 1)
							}
						}).Children(func() {
							ui.Icon(icons.Get("chevron-right")).Style(s.FontSize(15), s.TextColor(func() s.Color {
								if !canRight() {
									return s.Palette.TextMuted.Alpha(0.35)
								}
								return s.Palette.TextMuted
							}))
						})

						canDel := func() bool {
							st.rev.Get()
							return len(st.names) > reader.AnnotColorMin
						}
						ui.ButtonBase().Style(
							s.Width(24), s.Height(24), s.Radius(6),
							s.Dynamic(func() s.Attr {
								if canDel() {
									return s.Of(s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
								}
								return s.Attr{}
							}),
						).Label(tr("删掉这个颜色")).Tooltip(tr("删掉这个颜色")).Disabled(func() bool { return !canDel() }).OnClick(func() {
							sel := st.sel.Peek()
							st.remove(a, sel)
							next := sel
							if next >= len(st.names) && len(st.names) > 0 {
								next = len(st.names) - 1
							}
							st.sel.Set(next)
							st.syncEditor(next)
						}).Children(func() {
							ui.Icon(icons.Get("trash-2")).Style(s.FontSize(15), s.TextColor(func() s.Color {
								if !canDel() {
									return s.Palette.Danger.Alpha(0.35)
								}
								return s.Palette.Danger
							}))
						})
					})
				})

				ui.Text(tr("颜色跟着文档同步；名字只存在这台电脑上，用来记它代表什么，比如「黄色 = 论点」。")).
					Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0))
				ui.Show(func() bool { st.rev.Get(); return st.err != "" }, func() {
					ui.Text(func() string { st.rev.Get(); return st.err }).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
				})
				ui.Show(func() bool { st.rev.Get(); return st.msg != "" }, func() {
					ui.Text(func() string { st.rev.Get(); return st.msg }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})

			a.settingsRowSep()
			a.settingsReaderAnnotRows()
		})

		a.settingsAnnotColorLibrary(st)
	})
}

func annotColorSwatchHex(value string) string {
	if hex, ok := reader.ParseAnnotColorHex(value); ok {
		return hex
	}
	return reader.DefaultAnnotColors[0].Value
}

func (a *App) settingsAnnotColorLibrary(st *annotColorEdit) {
	st.init()
	a.settingsCap(tr("文库里的批注"), func() {
		ui.Text(tr("一种颜色整批换成另一种")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
	ui.Dynamic(func() {
		st.rev.Get()
		a.sig().prefsRev.Get()
		if !st.usageOn {
			st.usage = nil
			usage, err := a.annotColorUsage()
			if err != nil {
				a.settingsCard(func() {
					ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.MinHeight(40), s.Align(s.Center)).Children(func() {
						ui.Text(err.Error()).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.Danger))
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
			a.settingsCard(func() {
				a.settingsRow(tr("文库里还没有批注"), "", nil)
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
		a.settingsCard(func() {
			for i, color := range order {
				if i > 0 {
					a.settingsRowSep()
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
				fillCol := s.Hex(swatchHex).Alpha(0.10)

				colVal := color
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).
					Draw(func(p *ui.Painter, r ui.Rect) {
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
					}).Children(func() {
					ui.Box().Style(
						s.Width(10), s.Height(10), s.Radius(5),
						s.Background(s.Hex(swatchHex)), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.14)), s.NoShrink(true),
					)
					desc := ""
					if u.Total > u.Writable {
						desc = trf("其中 %d 条只读", u.Total-u.Writable)
					}
					a.settingsRowText(name, desc)
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Text(trf("%s 条", autobibThousands(u.Total))).
							Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						ui.Button(tr("改成…")).
							Label(trf("把「%s」的批注都改成…", name)).Disabled(u.Writable == 0).OnClick(func() {
							st.from = colVal
							st.pickSig.Set(true)
						})
					})
				})
			}
			if hasUndo {
				a.settingsRowSep()
				a.settingsRow(trf("上一次改了 %d 条批注", len(st.undo)), "", func() {
					ui.Button(tr("撤销")).OnClick(func() {
						if n := a.undoLibraryRecolor(st.undo); n > 0 {
							st.msg = trf("已撤销 %d 条批注的颜色", n)
						}
						st.undo = nil
						st.usageOn = false
						bumpRev(st.rev)
					})
				})
			}
		})
	})
	a.settingsAnnotRecolorDialogs(st)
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

func (a *App) settingsAnnotRecolorDialogs(st *annotColorEdit) {
	st.init()
	marginDialog(st.pickSig, 0.28, func(_, panel ui.Element) {
		panel.Style(
			s.Width(320), s.Padding(spaceInset), s.Radius(10),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.18)}),
		)
		panel.Children(func() {
			list := a.annotColors()
			from := st.from
			u := annotColorUsageFor(st.usage, from)
			ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Text(trf("把「%s」的批注改成", annotColorUsageLabel(list, from))).Style(s.FontSize(13), s.FontWeight(s.Bold))
				ui.Text(trf("可改 %d 条，只读的 %d 条会跳过。", u.Writable, u.Total-u.Writable)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Column().Style(s.Gap(0)).Children(func() {
					for _, col := range list {
						col := col
						if col.Value == annotColorNormalized(from) {
							continue
						}
						ui.ButtonBase().Style(
							s.Padding(spaceTight, spaceGroup), s.Radius(6),
							hoverFade(s.Background(s.Palette.SurfaceHover)),
						).Label(tr("改成 ") + annotColorShown(col.Name)).OnClick(func() {
							st.to = col.Value
							st.pickSig.Set(false)
							st.askSig.Set(true)
						}).Children(func() {
							ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6),
								s.Background(s.Hex(col.Value)), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.15)))
							ui.Text(annotColorShown(col.Name)).Style(s.FontSize(12))
							ui.Spacer()
							ui.Text(col.Value).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						})
					}
				})
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Spacer()
					ui.Button(tr("取消")).OnClick(func() {
						st.pickSig.Set(false)
					})
				})
			})
		})
	})

	marginAlertWith(st.askSig,
		func() string { return tr("改批注颜色") },
		func() string {
			list := a.annotColors()
			from := st.from
			u := annotColorUsageFor(st.usage, from)
			return trf("「%s」的批注共 %d 条，其中 %d 条只读会跳过。全都改成「%s」吗？",
				annotColorUsageLabel(list, from), u.Total, u.Total-u.Writable, annotColorLabel(list, st.to))
		},
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("改成"), OnClick: func() {
			list := a.annotColors()
			changed, skipped, undo, err := a.recolorLibraryAnnots(st.from, st.to)
			if err != nil {
				st.msg = tr("改色失败：") + err.Error()
				bumpRev(st.rev)
				return
			}
			st.undo = undo
			st.msg = trf("已把 %d 条批注改成「%s」", changed, annotColorLabel(list, st.to))
			if skipped > 0 {
				st.msg += trf("，跳过 %d 条只读批注", skipped)
			}
			st.usageOn = false
			bumpRev(st.rev)
		}},
	)
}
