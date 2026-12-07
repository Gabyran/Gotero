//go:build mygo_v0_pending

package app

import (
	"fmt"
	"sort"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/xpi"
)

func (a *App) pluginSections(c *ui.Context, t *ui.Theme) {
	if a.detail == nil {
		return
	}
	for _, sv := range a.xpiViews.svies {
		if sv.opened {
			a.xsetPushItem(sv, a.detail.ID)
		}
	}
	secs := append([]xpi.SectionInfo(nil), a.xpiViews.sections...)
	sort.SliceStable(secs, func(i, j int) bool {
		if secs[i].Label != secs[j].Label {
			return secs[i].Label < secs[j].Label
		}
		if secs[i].PluginID != secs[j].PluginID {
			return secs[i].PluginID < secs[j].PluginID
		}
		return secs[i].PaneID < secs[j].PaneID
	})
	for _, sec := range secs {
		a.xsetSection(c, t, sec)
	}
}

func (a *App) xsetSection(c *ui.Context, t *ui.Theme, sec xpi.SectionInfo) {
	key := xsetSectionKey(sec)
	open := a.xsetSectionOpen(key)
	p := ui.CollapsibleBase(c.Key("xpi-sec-"+key), &open)
	p.Trigger.Padding(9, 0, 6, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Get("chevron-right")).FontSize(11).TextColor(t.TextMuted).Rotate(90 * p.Progress())
		ui.Text(c, sec.Label).Bold().FontSize(12.5)
		ui.Spacer(c)
		ui.Text(c, a.xsetPluginLabel(sec.PluginID)+" 插件").FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	p.Panel(func() {
		ui.Column(c).Gap(4).Padding(0, 0, 8, 0).Children(func() {
			a.xsetSectionBody(c, t, sec, open)
		})
	})
	a.paneSection(p.Trigger, "puzzle", sec.Label)
	a.xsetSetSectionOpen(key, open)
	ui.Divider(c)
}

func (a *App) xsetPluginLabel(pluginID string) string {
	for _, p := range a.xpiPlugins() {
		if p.ID == pluginID && p.Name != "" {
			return p.Name
		}
	}
	return pluginID
}

func (a *App) xsetSectionBody(c *ui.Context, t *ui.Theme, sec xpi.SectionInfo, open bool) {
	sv := a.xsetSectionHostIf(sec, open)
	if sv == nil {
		return
	}
	switch {
	case sv.loading:
		ui.Text(c, "正在加载…").FontSize(12).TextColor(t.TextMuted)
	case sv.err != nil:
		ui.Text(c, "这个插件的内容打不开").FontSize(12).TextColor(t.TextMuted).Tooltip(sv.err.Error())
	case sv.host == nil || sv.host.Root() == nil:
		ui.Text(c, "暂无内容").FontSize(12).TextColor(t.TextMuted)
	default:
		a.renderPluginView(c, t, sv.host)
		if n := sv.host.Unsupported(); n > 0 {
			ui.Text(c, fmt.Sprintf("有 %d 处内容显示不了", n)).FontSize(11).TextColor(t.TextMuted)
		}
	}
}
