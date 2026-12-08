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
			return tr("填入高校或机构图书馆的文献查询地址，即可在工具栏一键查找全文")
		}
		return n + " · " + tr("用于在工具栏一键查找机构全文")
	}, nil, func() {
		ui.Button(tr("查看解析器列表")).OnClick(func() { a.openExternalURL(openURLResolversURL) })
		ui.TextInput(url).Placeholder(tr("例如 https://library.example.edu/openurl")).OnChange(func() {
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
