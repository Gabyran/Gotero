package app

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) attachMenu(m *ui.Menu) {
	m.Item(tr("添加文件…")).OnClick(func() { a.wp2bAddFiles(0, false) })
	m.Item(tr("添加文件链接…")).OnClick(func() { a.wp2bAddFiles(0, true) })
	m.Separator()
	id := a.wp2bSelectedID()
	one := id != 0 && a.wp2bIsRegular(id) && a.wp2bChosenLen() <= 1
	m.Item(tr("附加文件…")).Disabled(!one).OnClick(func() { a.wp2bAddFiles(id, false) })
	m.Item(tr("附加文件链接…")).Disabled(!one).OnClick(func() { a.wp2bAddFiles(id, true) })
	m.Item(tr("添加网页链接…")).Disabled(!one).OnClick(func() { a.openLinkURI(id) })
}

func (a *App) openLinkedURL(att int64) bool {
	lib, key, err := a.st.ItemLibrary(att)
	if err != nil {
		return false
	}
	item, err := a.st.Item(context.Background(), lib, key)
	if err != nil || item.Data.LinkMode != "linked_url" {
		return false
	}
	url := strings.TrimSpace(item.Data.URL)
	if url == "" {
		a.setStatus(tr("找不到链接：") + item.Data.Title)
		return true
	}
	open := mygo.Shell.OpenExternal
	if a.openURL != nil {
		open = a.openURL
	}
	if err := open(url); err != nil {
		a.setStatus(err.Error())
	}
	return true
}
