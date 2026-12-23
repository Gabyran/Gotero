package app

import (
	"fmt"
	"sort"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/xpi"
)

func (a *App) pluginSections(t *ui.Theme) {
	rev := a.xpiViews.sig()
	ui.Dynamic(func() {
		rev.Get()
		d := a.sig().detail.Get()
		if d == nil {
			return
		}
		for _, sv := range a.xpiViews.svies {
			if sv.opened {
				a.xsetPushItem(sv, d.ID)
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
			a.xsetSection(t, sec)
		}
	})
}

func (a *App) xsetSection(t *ui.Theme, sec xpi.SectionInfo) {
	key := xsetSectionKey(sec)
	open := ui.NewSignal(a.xsetSectionOpen(key))
	ui.Watch(open.Get, func(on, _ bool) {
		a.xsetSetSectionOpen(key, on)
	})
	p := ui.CollapsibleBase(open)
	p.Trigger.Key("xpi-sec-" + key).Style(s.Padding(spaceGroup, 0, spaceGroup, 0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Icon(icons.Get("chevron-right")).Style(
			s.FontSize(11), s.TextColor(s.Palette.TextMuted),
			s.When(open, s.Rotate(90)),
			ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}),
		)
		ui.Text(sec.Label).Style(s.FontWeight(s.Bold), s.FontSize(12.5))
		ui.Spacer()
		ui.Text(a.xsetPluginLabel(sec.PluginID)+" 插件").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
	p.Panel(func(ui.Element) {
		ui.Column().Style(s.Gap(spaceTight), s.Padding(0, 0, spaceGroup, 0)).Children(func() {
			a.xsetSectionBody(t, sec, open.Peek())
		})
	})
	a.paneSection(p.Trigger, "puzzle", sec.Label)
	ui.Divider()
}

func (a *App) xsetPluginLabel(pluginID string) string {
	for _, p := range a.xpiPlugins() {
		if p.ID == pluginID && p.Name != "" {
			return p.Name
		}
	}
	return pluginID
}

func (a *App) xsetSectionBody(t *ui.Theme, sec xpi.SectionInfo, open bool) {
	sv := a.xsetSectionHostIf(sec, open)
	if sv == nil {
		return
	}
	switch {
	case sv.loading:
		ui.Text("正在加载…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	case sv.err != nil:
		ui.Text("这个插件的内容打不开").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(sv.err.Error())
	case sv.host == nil || sv.host.Root() == nil:
		ui.Text("暂无内容").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	default:
		a.renderPluginView(t, sv.host)
		if n := sv.host.Unsupported(); n > 0 {
			ui.Text(fmt.Sprintf("有 %d 处内容显示不了", n)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	}
}
