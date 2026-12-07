package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsLocate() {
	url := ui.NewSignal(a.st.Pref(prefOpenURLResolver, ""))
	name := ui.NewSignal(a.st.Pref(prefOpenURLName, ""))
	a.settingsLiveRow(tr("图书馆定位（OpenURL）"), func() string {
		n := name.Get()
		if n == "" {
			n = tr("自定义")
		}
		return tr("OpenURL 解析器") + " · " + n
	}, nil, func() {
		ui.Button(tr("查看解析器列表")).OnClick(func() { a.openExternalURL(openURLResolversURL) })
		ui.TextInput(url).Placeholder(tr("基准网址")).OnChange(func() {
			v := url.Peek()
			if err := a.st.SetPref(prefOpenURLResolver, v); err != nil {
				a.setStatus(err.Error())
				return
			}
			if err := a.st.SetPref(prefOpenURLName, ""); err != nil {
				a.setStatus(err.Error())
				return
			}
			name.Set("")
		}).Label(tr("基准网址")).Style(s.Width(180), s.FontSize(settingsRowLabel))
	})
}
