package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
)

func (a *App) settingsHeatBody() {
	c := ui.Current()
	rev := ui.NewSignal(0)
	colorErr := ui.NewSignal(a.heat.colorErr)
	initial := a.heat.colorDraft
	if initial == "" {
		initial = colorHex(a.heatColor(themeSnap(c)))
	}
	draft := ui.NewSignal(initial)
	synced := func() {
		colorErr.Set(a.heat.colorErr)
		bumpRev(rev)
	}
	recolored := func() {
		shown := a.heat.colorDraft
		if shown == "" {
			shown = colorHex(a.heatColor(c.Theme()))
		}
		draft.Set(shown)
		synced()
	}
	a.settingsCap(tr("怎么显示"), nil)
	a.settingsCard(func() {
		titleBar := ui.NewSignal(a.progressTitleEnabled())
		a.settingsSwitchRow(tr("在标题下方显示阅读进度"), "", titleBar, a.setProgressTitleEnabled)

		a.settingsRowSep()

		a.settingsRow(tr("热力图颜色"), "", func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				for _, preset := range heatPresets {
					name := tr(preset.Name)
					fill := func() s.Color { return preset.pick(margin(c.Theme())) }
					btn := ui.ButtonBase().Label(name).Tooltip(name + " " + colorHex(preset.pick(margin(themeSnap(c))))).OnClick(func() {
						a.setHeatColor(preset.Key)
						recolored()
					})
					hovered := ui.NewSignal(false)
					btn.OnHover(hovered.Set)
					btn.Style(s.Width(20), s.Height(20), s.Radius(10), s.NoShrink(true), s.Cursor(s.CursorPointer), s.Background(fill),
						s.Dynamic(func() s.Attr {
							rev.Get()
							if a.heatColorSpec() == preset.Key || hovered.Get() {
								return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Text))
							}
							return s.Of(s.BorderWidth(1), s.BorderColor(textTint(0.16)))
						}))
				}
				ui.TextInput(draft).OnChange(func() {
					v := draft.Peek()
					a.heat.colorDraft = v
					if _, ok := normalizeHex(v); ok || len(strings.TrimPrefix(strings.TrimSpace(v), "#")) >= 6 {
						a.setHeatColor(v)
					} else {
						a.heat.colorErr = ""
					}
					synced()
				}).Label(tr("热力图颜色值")).Style(s.Width(84), s.FontSize(settingsRowLabel), s.FontFeatures("tnum"))
				ui.Button(tr("恢复默认")).Label(tr("恢复默认热力图颜色")).OnClick(func() {
					a.resetHeatAppearance()
					recolored()
				})
			})
		})
		settingsRowError(colorErr.Get)

		a.settingsRowSep()

		strength := ui.NewSignal(a.heatStrength())
		labels := make([]string, len(heatStrengths))
		for i, level := range heatStrengths {
			labels[i] = tr(level.Name)
		}
		a.settingsRow(tr("热力图浓淡"), tr("同一档浓淡下，换任何颜色最深的那页看起来都一样重"), func() {
			ui.Segmented(strength, labels...).Label(tr("热力图浓淡")).Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
			onPick(strength, a.setHeatStrength)
		})

		ui.DynamicOn(rev.Get, func(int) { a.settingsHeatRecords(rev) })
	})
	a.pluginFoot(tr("只记在这台电脑，不上传也不同步；窗口不在前台或一分钟没动就不计时。"))
}

func (a *App) settingsHeatRecords(rev *ui.Signal[int]) {
	if a.st != nil {
		if pending := importer.CountPendingEtherealNotes(a.st); pending > 0 {
			a.settingsRowSep()
			a.settingsRow(tr("旧版 Ethereal Style 记录"), trf("检测到当前库里有 %d 条旧版阅读记录", pending), func() {
				ui.Button(tr("导入")).OnClick(func() {
					a.heatImportLegacy()
					bumpRev(rev)
				})
			})
		}
	}
	if a.heat.migrateMsg != "" {
		ui.Text(a.heat.migrateMsg).Style(s.Padding(0, spaceInset, spaceGroup, spaceInset), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	}

	a.settingsRowSep()

	var items, secs int
	if a.st != nil {
		items, secs = a.st.ReadTimeTotal()
	}
	if items <= 0 {
		a.settingsRow(tr("还没有阅读时长记录"), "", nil)
		return
	}
	a.settingsRow(
		trf("现在记着 %s 个条目、共 %s", autobibThousands(items), heatDuration(secs)),
		tr("只清一篇：在条目上右键 →「清除阅读时长」"),
		func() {
			clr := ui.Button("").Label(tr("清除全部…")).OnClick(func() {
				a.heatClearAll()
				bumpRev(rev)
			})
			clr.Children(func() {
				ui.Text(tr("清除全部…")).Style(s.FontSize(settingsRowLabel), s.TextColor(s.Palette.Danger), s.SingleLine(true))
			})
		})
}
