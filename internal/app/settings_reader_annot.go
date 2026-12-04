package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
)

func (a *App) settingsHeatCard(c *ui.Context) {
	t := c.Theme()
	a.settingsCap(c, tr("阅读热度"), nil)
	a.settingsCard(c, func() {
		on := a.heatEnabled()
		if a.settingsSwitchRow(c, "heat.enabled",
			tr("记录每页读了多久"),
			tr("在标题下画出热度条。只记在这台电脑，不上传也不同步；窗口不在前台或一分钟没动就不计时"),
			&on) {
			a.setHeatEnabled(on)
		}

		a.settingsRowSep(c)

		titleBar := a.progressTitleEnabled()
		if a.settingsSwitchRow(c, "reader.progressTitleBar",
			tr("在标题下方显示阅读进度"),
			"",
			&titleBar) {
			a.setProgressTitleEnabled(titleBar)
		}

		a.settingsRowSep(c)

		spec := a.heatColorSpec()
		col := a.heatColor(t)
		a.settingsRow(c, tr("热力图颜色"), "", func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
				for _, preset := range heatPresets {
					preset := preset
					pc := preset.pick(margin(t))
					name := tr(preset.Name)
					btn := ui.ButtonBase(c.Key("heat-preset-"+preset.Key)).
						Size(20, 20).Radius(10).Shrink(0).Cursor(ui.CursorPointer).
						Background(pc).Label(name).Tooltip(name + " " + colorHex(pc))
					if spec == preset.Key || btn.Hovered() {
						btn.Border(2, t.Text)
					} else {
						btn.Border(1, t.Text.Alpha(0.16))
					}
					if btn.Clicked() {
						a.setHeatColor(preset.Key)
					}
				}
				draft := a.heat.colorDraft
				if draft == "" {
					draft = colorHex(col)
				}
				if ui.TextInput(c.Key("heat-color-hex"), &draft).
					Width(84).FontSize(settingsRowLabel).FontFeatures("tnum").
					Label(tr("热力图颜色值")).Changed() {
					a.heat.colorDraft = draft
					if _, ok := normalizeHex(draft); ok {
						a.setHeatColor(draft)
					} else if len(strings.TrimPrefix(strings.TrimSpace(draft), "#")) >= 6 {
						a.setHeatColor(draft)
					} else {
						a.heat.colorErr = ""
					}
				}
				if a.settingsQuietButton(c, "heat-color-reset", tr("恢复默认")).Label(tr("恢复默认热力图颜色")).Clicked() {
					a.resetHeatAppearance()
				}
			})
		})
		if a.heat.colorErr != "" {
			ui.Text(c, a.heat.colorErr).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
		}

		a.settingsRowSep(c)

		strength := a.heatStrength()
		strengthLabels := make([]string, len(heatStrengths))
		for i, s := range heatStrengths {
			strengthLabels[i] = tr(s.Name)
		}
		a.settingsRow(c, tr("热力图浓淡"), tr("同一档浓淡下，换任何颜色最深的那页看起来都一样重"), func() {
			if ui.Segmented(c.Key("heat-strength"), &strength, strengthLabels...).
				FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("热力图浓淡")).Changed() {
				a.setHeatStrength(strength)
			}
		})

		if a.st != nil {
			if pending := importer.CountPendingEtherealNotes(a.st); pending > 0 {
				a.settingsRowSep(c)
				a.settingsRow(c, tr("旧版 Ethereal Style 记录"), trf("检测到当前库里有 %d 条旧版阅读记录", pending), func() {
					if ui.Button(c.Key("heat-import-ethereal"), tr("导入")).Clicked() {
						a.heatImportLegacy()
					}
				})
			}
		}
		if a.heat.migrateMsg != "" {
			ui.Text(c, a.heat.migrateMsg).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.TextMuted)
		}

		a.settingsRowSep(c)

		var items, secs int
		if a.st != nil {
			items, secs = a.st.ReadTimeTotal()
		}
		if items <= 0 {
			a.settingsRow(c, tr("还没有阅读时长记录"), "", nil)
			return
		}
		a.settingsRow(c,
			trf("现在记着 %s 个条目、共 %s", autobibThousands(items), heatDuration(secs)),
			tr("只清一篇：在条目上右键 →「清除阅读时长」"),
			func() {
				clr := ui.Button(c.Key("heat-clear-all"), "").Label(tr("清除全部…"))
				clr.Children(func() {
					ui.Text(c, tr("清除全部…")).FontSize(settingsRowLabel).TextColor(t.Danger).SingleLine()
				})
				if clr.Clicked() {
					a.heatClearAll()
				}
			})
	})
}
