package app

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"syscall"

	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
	"gotero/internal/sync"
)

func (a *App) migrateOnlineSource(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Gap(6).Children(func() {
		in := ui.TextInput(c.Key("mig-online-apikey"), &a.mig.apiKey).Grow(1).AutoFocus().Password().
			Placeholder(tr("粘贴 zotero.org 的 API 密钥")).Label(tr("API 密钥"))
		switch {
		case in.Submitted():
			a.migBegin()
		case in.Changed():
			a.mig.onlineErr = ""
			a.migInvalidate()
		}
		ui.Text(c, tr("密钥只用于这次读取，不会保存，也不会写进日志。")).FontSize(11).TextColor(t.TextMuted)
		ui.Checkbox(c.Key("mig-online-files"), &a.mig.withFiles, tr("同时下载附件文件"))
		ui.Text(c, tr("没有本地 Zotero 数据时可以用这个方式；群组文库不会导入。")).FontSize(11).TextColor(t.TextMuted)
		a.migrateTargetRow(c, "online")
	})
	if a.mig.onlineErr != "" {
		ui.Text(c, a.mig.onlineErr).FontSize(12).TextColor(t.Danger)
	}
	ui.Spacer(c)
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c.Key("mig-online-cancel"), tr("取消")).Clicked() {
			a.closeMigration()
		}
		ready := strings.TrimSpace(a.mig.apiKey) != ""
		if ui.PrimaryButton(c.Key("mig-online-start"), tr("开始迁移")).Disabled(!ready).Clicked() {
			a.migBegin()
		}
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
