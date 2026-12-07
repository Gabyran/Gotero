//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsLocate(c *ui.Context) {
	if !a.set.openURLSet {
		a.set.openURLSet = true
		a.set.openURL = a.st.Pref(prefOpenURLResolver, "")
	}
	name := a.st.Pref(prefOpenURLName, "")
	if name == "" {
		name = tr("自定义")
	}
	a.settingsRow(c, tr("图书馆定位（OpenURL）"), tr("OpenURL 解析器")+" · "+name, func() {
		if ui.Button(c.Key("openurl.resolvers"), tr("查看解析器列表")).Clicked() {
			a.openExternalURL(openURLResolversURL)
		}
		if ui.TextInput(c.Key("openurl.baseURL"), &a.set.openURL).Width(180).FontSize(settingsRowLabel).Placeholder(tr("基准网址")).Label(tr("基准网址")).Changed() {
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
