//go:build windows && mygo_v0_pending

package app

import (
	"errors"

	"gotero/internal/wordint"
)

const wordAutomationSettingsURL = ""

func wordAlertFor(err error) wordAlertContent {
	switch {
	case errors.Is(err, wordint.ErrWordNotRunning):
		return wordAlertContent{
			title: "Word 没打开",
			body:  "先打开 Word，再打开要插引文的文档，然后回 Word 里点一次按钮",
		}
	case errors.Is(err, wordint.ErrWordNotInstalled):
		return wordAlertContent{
			title: "没找到 Word",
			body:  "这台电脑上没找到 Microsoft Word（WPS 文字也行）。装好以后重启 Gotero 再试",
		}
	case errors.Is(err, wordint.ErrNoDocument):
		return wordAlertContent{
			title: "Word 里没有文档",
			body:  "先在 Word 里新建或者打开一个文档，再点一次按钮",
		}
	case errors.Is(err, wordint.ErrDocumentReadOnly):
		return wordAlertContent{
			title: "这个文档是只读的",
			body:  "多半是从邮件或网上下载的。在 Word 里「文件 > 另存为」存一份到本地，再插引文",
		}
	case errors.Is(err, wordint.ErrDocumentProtected):
		return wordAlertContent{
			title: "文档被保护了",
			body:  "在 Word 里打开「审阅 > 限制编辑」，点「停止保护」（可能要密码），然后回 Gotero 再试一次",
		}
	case errors.Is(err, wordint.ErrArchMismatch):
		return wordAlertContent{
			title: "Gotero 和 Word 对不上",
			body:  "Gotero 和 Word 的位数不一样，或者 Word 的注册信息坏了。装和 Word 位数一致的 Gotero（64 位 Office 就装 64 位 Gotero），还不行就在「应用和功能」里修复一下 Office",
		}
	case errors.Is(err, wordint.ErrAutomationDenied):
		return wordAlertContent{
			title: "系统不让 Gotero 操作 Word",
			body:  "安全软件或者公司的组策略拦住了跨程序调用。把 Gotero 加进信任列表，或者请管理员放开对 Word 的自动化权限，再试一次",
		}
	case errors.Is(err, wordint.ErrMacrosDisabled):
		return wordAlertContent{
			title: "Word 把宏关掉了",
			body:  "打开「文件 > 选项 > 信任中心 > 信任中心设置 > 宏设置」，选「启用所有宏」，或者把 Word 的启动文件夹加进「受信任位置」，然后重启 Word",
		}
	}
	return wordAlertOther(err)
}

func wordAlertNeeded(err error) bool {
	var unshown *wordint.UnshownError
	return errors.Is(err, wordint.ErrAutomationDenied) ||
		errors.Is(err, wordint.ErrArchMismatch) ||
		errors.Is(err, wordint.ErrWordNotRunning) ||
		errors.Is(err, wordint.ErrWordNotInstalled) ||
		errors.Is(err, wordint.ErrNoDocument) ||
		errors.Is(err, wordint.ErrDocumentReadOnly) ||
		errors.Is(err, wordint.ErrDocumentProtected) ||
		errors.Is(err, wordint.ErrMacrosDisabled) ||
		errors.As(err, &unshown)
}
