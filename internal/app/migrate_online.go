package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"syscall"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
	"gotero/internal/sync"
)

func (a *App) migrateOnlineSource() {
	ms := a.mig.sig()
	ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
		ui.TextInput(ms.apiKey).Password(true).Placeholder(tr("粘贴 zotero.org 的 API 密钥")).
			OnChange(func() {
				a.mig.apiKey = ms.apiKey.Peek()
				a.mig.onlineErr = ""
				ms.onlineErr.Set("")
			}).
			OnSubmit(a.migBegin).
			Key("mig-online-apikey").AutoFocus().Label(tr("API 密钥")).Style(s.Grow(1))
		ui.Text(tr("密钥只用于这次读取，不会保存，也不会写进日志。")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Checkbox(ms.withFiles, tr("同时下载附件文件")).Key("mig-online-files").OnChange(func() {
			a.mig.withFiles = ms.withFiles.Peek()
		})
		ui.Text(tr("没有本地 Zotero 数据时可以用这个方式；群组文库不会导入。")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		a.migrateTargetRow("online")
	})
	ui.Show(func() bool { return ms.onlineErr.Get() != "" }, func() {
		ui.Text(ms.onlineErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
	ui.Spacer()
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button(tr("取消")).Key("mig-online-cancel").OnClick(a.closeMigration)
		ui.PrimaryButton(tr("开始迁移")).Key("mig-online-start").
			Disabled(func() bool { return strings.TrimSpace(ms.apiKey.Get()) == "" }).
			OnClick(a.migBegin)
	})
}

func (a *App) migErrorText(err error) string {
	if err == nil {
		return ""
	}
	if !a.mig.online {
		return err.Error()
	}
	return onlineErrorText(err)
}

func onlineErrorText(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return tr("已取消，旧文库没有改动。")
	case errors.Is(err, importer.ErrOnlineInvalidKey), errors.Is(err, sync.ErrForbidden):
		return tr("API 密钥无效，请检查后重试。")
	case errors.Is(err, importer.ErrOnlineNoReadAccess):
		return tr("这个 API 密钥没有文库读取权限，请在 zotero.org 的密钥设置里允许读取文库。")
	case errors.Is(err, importer.ErrDiskFull), errors.Is(err, syscall.ENOSPC):
		return tr("磁盘空间不足，请清理空间后重试。")
	case onlineNetworkFailed(err):
		return tr("连不上 zotero.org，请检查网络后重试。")
	}
	return tr("读取失败：") + err.Error()
}

func onlineNetworkFailed(err error) bool {
	var urlerr *url.Error
	if errors.As(err, &urlerr) {
		return true
	}
	var neterr net.Error
	return errors.As(err, &neterr)
}

func onlineStageLabel(stage string) string {
	switch stage {
	case "collections":
		return tr("读取分类")
	case "searches":
		return tr("读取已保存搜索")
	case "items":
		return tr("读取条目")
	case "files":
		return tr("下载附件")
	}
	return stage
}
