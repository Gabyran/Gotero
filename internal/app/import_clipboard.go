package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/translate"
)

const importClipboardNoData = "剪贴板中没有可导入的数据。"

func (a *App) importFromClipboard() {
	read := mygo.Clipboard.ReadText
	if a.imp.clipText != nil {
		read = a.imp.clipText
	}
	text := strings.TrimSpace(read())
	if text == "" {
		a.setStatus(tr(importClipboardNoData))
		return
	}
	a.setStatus(tr("正在导入…"))
	a.bg(func() {
		if err := a.importText(text); err != nil {
			a.setStatus(err.Error())
		}
	})
}

func (a *App) importText(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	svc, release, err := a.translator(ctx)
	if err != nil {
		a.logf("translate: %v", err)
		return errors.New(tr("识别出错：") + err.Error())
	}
	defer release()
	res, err := svc.Import(ctx, []byte(text), translate.ImportOptions{KeepCitationKeys: true})
	if err != nil {
		a.logf("import: %v", err)
		if errors.Is(err, translate.ErrNoTranslator) || errors.Is(err, translate.ErrUnknownTranslator) {
			return errors.New(tr(importClipboardNoData))
		}
		return errors.New(tr("导入出错：") + err.Error())
	}
	if len(res.Items) == 0 {
		return errors.New(tr(importClipboardNoData))
	}
	lib, target := a.importDestination(ctx)
	n, attach, err := a.saveTranslatedImport(ctx, lib, target, *res, "", "", false)
	if err != nil {
		return err
	}
	a.logAttachmentProblems(attach)
	msg := trf("已从剪贴板导入 %d 个条目", n)
	if res.Translator != nil && res.Translator.Label != "" {
		msg += "（" + res.Translator.Label + "）"
	}
	a.setStatus(msg + attachSummary(attach))
	return nil
}

func (a *App) openInBrowser(url string) {
	open := mygo.Shell.OpenExternal
	if a.openURL != nil {
		open = a.openURL
	}
	if err := open(url); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) toolsMenuItems() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{Label: tr("管理附件"), Submenu: a.manageAttachmentsItems()},
		{Label: tr("安装浏览器扩展…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openCaptureInstallWizard() }},
		{Label: tr("插件…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openPlugins() }},
		{Label: tr("重新加载插件"), Click: func(*mygo.MenuItem, *mygo.Window) { a.plugins.Reload() }},
		{Label: tr("重建索引"), Click: func(*mygo.MenuItem, *mygo.Window) { a.rebuildFulltext() }},
		mygo.Separator(),
		{Label: tr("RTF 扫描"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openRTFScan() }},
	}
}

func (a *App) helpMenuItems() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{Label: tr("支持与文档"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openInBrowser("https://gotero.org") }},
		{Label: tr("更新日志"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openWhatsNewManual() }},
		{Label: tr("故障排除信息"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openInBrowser("https://github.com/Gabyran/gotero/issues") }},
		{Label: tr("论坛"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openInBrowser("https://github.com/Gabyran/gotero") }},
		mygo.Separator(),
		{Label: tr("调试日志"), Submenu: a.debugMenuItems()},
		mygo.Separator(),
		{Label: tr("关于 Gotero"), Click: func(*mygo.MenuItem, *mygo.Window) { a.openAbout() }},
	}
}
