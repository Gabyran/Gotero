package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type menuDrag struct {
	from int
}

func (a *App) settingsMenus(c *ui.Context) {
	t := c.Theme()
	a.settingsSection(c, tr("条目右键菜单"))
	a.settingsHint(c, tr("勾上要显示的项，按住左边的小把手上下拖动就能调顺序。设置会存在这台电脑上。"))
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, tr("恢复默认")).FontSize(settingsTextSize).Clicked() {
			a.resetItemMenu()
		}
		a.settingsHint(c, tr("只影响条目右键菜单，别的菜单不变。"))
	})
	st := a.menuCfg()
	ui.Column(c).Gap(1).Children(func() {
		for i, label := range st.order {
			a.menuConfigRow(c, t, label, i)
		}
	})
	if len(st.seen) > 0 {
		a.settingsSection(c, tr("按当前内容出现的项"))
		a.settingsHint(c, tr("这些项只在特定条目上出现，看过一次菜单后就会记在这里。"))
		ui.Column(c).Gap(1).Children(func() {
			for _, label := range a.menuRankedLabels() {
				if menuIndexOf(st.order, label) >= 0 {
					continue
				}
				on := !st.hidden[label]
				if ui.Checkbox(c, &on, tr(label)).FontSize(settingsTextSize).Changed() {
					a.setMenuItemHidden(label, !on)
				}
			}
		})
	}
}

func menuIndexOf(list []string, label string) int {
	for i, l := range list {
		if l == label {
			return i
		}
	}
	return -1
}

func (a *App) menuConfigRow(c *ui.Context, t *ui.Theme, label string, i int) {
	st := a.menuCfg()
	row := ui.Row(c).Padding(2, 4).Gap(8).Radius(5).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Drag(menuDrag{from: i})
	at := ui.ButtonBase(c.Key(fmt.Sprintf("menudrag%d", i))).Size(16, 22).Shrink(0).Radius(4).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorGrab).
		Label(trf("拖动第 %d 项", i+1)).Tooltip(tr("拖动排序"))
	at.Drag(menuDrag{from: i})
	at.Children(func() {
		ui.Icon(c, icons.Get("grip-vertical")).FontSize(11).TextColor(t.TextMuted)
	})
	if d, over := ui.DragOver[menuDrag](row); over && d.from != i {
		row.Background(t.Accent.Alpha(0.15))
	}
	if d, ok := ui.Drop[menuDrag](row); ok && d.from != i {
		a.menuMoveEntry(d.from, i)
	}
	row.Children(func() {
		on := !st.hidden[label]
		if ui.Checkbox(c, &on, tr(label)).FontSize(settingsTextSize).Changed() {
			a.setMenuItemHidden(label, !on)
		}
	})
}
