package app

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsLocate(c *ui.Context) {
	a.settingsSection(c, tr("图书馆定位"))
	a.settingsHint(c, tr("图书馆定位可使用学校或机构图书馆的 OpenURL 解析器在线查找馆藏资源。"))
	if !a.set.openURLSet {
		a.set.openURLSet = true
		a.set.openURL = a.st.Pref(prefOpenURLResolver, "")
	}
	name := a.st.Pref(prefOpenURLName, "")
	if name == "" {
		name = tr("自定义")
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("解析器："))
		ui.Text(c, name).FontSize(settingsTextSize).Grow(1).SingleLine()
		if ui.Button(c, tr("查看解析器列表")).Clicked() {
			a.openExternalURL(openURLResolversURL)
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("基准网址："))
		if ui.TextInput(c, &a.set.openURL).FontSize(settingsTextSize).Grow(1).Label(tr("基准网址")).Changed() {
			if err := a.st.SetPref(prefOpenURLResolver, a.set.openURL); err != nil {
				a.setStatus(err.Error())
				return
			}
			if err := a.st.SetPref(prefOpenURLName, ""); err != nil {
				a.setStatus(err.Error())
			}
		}
	})
}
