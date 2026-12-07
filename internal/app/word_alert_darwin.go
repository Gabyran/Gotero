//go:build darwin && mygo_v0_pending

package app

import (
	"errors"

	"gotero/internal/wordint"
)

const wordAutomationSettingsURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_Automation"

func wordAlertFor(err error) wordAlertContent {
	switch {
	case errors.Is(err, wordint.ErrAutomationDenied):
		return wordAlertContent{
			title:    "Gotero 还不能控制 Word",
			body:     "打开系统设置的「隐私与安全性 > 自动化」，在 Gotero 下面勾上 Microsoft Word，然后回 Word 再点一次",
			settings: true,
		}
	case errors.Is(err, wordint.ErrArchMismatch):
		return wordAlertContent{
			title: "Gotero 连不上这个版本的 Word",
			body:  "在访达里选中 Microsoft Word，按 Command+I，取消勾选「使用 Rosetta 打开」，重启 Word 再试",
		}
	}
	return wordAlertOther(err)
}

func wordAlertNeeded(err error) bool {
	var unshown *wordint.UnshownError
	return errors.Is(err, wordint.ErrAutomationDenied) ||
		errors.Is(err, wordint.ErrArchMismatch) ||
		errors.As(err, &unshown)
}
