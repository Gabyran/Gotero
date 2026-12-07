//go:build mygo_v0_pending

package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *App) askBasePathChange(dir string) {
	if basePathWithinDataDir(dir, a.dir) {
		a.set.baseDirErr = true
		return
	}
	plan, err := a.st.PlanBaseAttachmentPathChange(dir)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.set.baseNew = dir
	a.set.baseClear = false
	a.set.baseToRel = len(plan.ToRelative)
	a.set.baseToAbs = len(plan.ToAbsolute)
	a.set.baseAsk = true
}

func (a *App) askClearBasePath() {
	plan, err := a.st.PlanClearBaseAttachmentPath()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.set.baseNew = ""
	a.set.baseClear = true
	a.set.baseToRel = 0
	a.set.baseToAbs = len(plan.ToAbsolute)
	a.set.baseAsk = true
}

func (a *App) applyBasePathChange() {
	var err error
	if a.set.baseClear {
		_, err = a.st.ClearBaseAttachmentPath()
	} else {
		_, err = a.st.ApplyBaseAttachmentPathChange(a.set.baseNew)
	}
	if err != nil {
		a.setStatus(err.Error())
	}
	a.set.baseCount = -1
}

func (a *App) settingsBasePathDialogs(c *ui.Context) {
	if a.set.baseDirErr {
		marginAlert(c, &a.set.baseDirErr, "错误", basePathWithinDataDirPrompt, "确定")
	}
	if !a.set.baseAsk {
		return
	}
	title, msg, button := basePathPrompt(a.set.baseClear, a.set.baseToRel, a.set.baseToAbs)
	if marginAlert(c, &a.set.baseAsk, title, msg, "取消", button) == 1 {
		a.applyBasePathChange()
	}
	if !a.set.baseAsk {
		a.set.baseNew = ""
		a.set.baseClear = false
		a.set.baseToRel = 0
		a.set.baseToAbs = 0
	}
}

const basePathWithinDataDirPrompt = "不能将链接附件基础目录设在 gotero 数据目录内。"

func basePathWithinDataDir(dir, dataDir string) bool {
	if dir == "" || dataDir == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dataDir), filepath.Clean(dir))
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func basePathPrompt(clear bool, toRel, toAbs int) (title, msg, button string) {
	if clear {
		parts := []string{"新建链接附件时将使用绝对路径"}
		if toAbs > 0 {
			parts = append(parts, fmt.Sprintf("旧基础目录下的 %d 个链接附件将改为使用绝对路径", toAbs))
		}
		return "恢复使用绝对路径", basePathSentences(parts...), "清除基础目录设置"
	}
	parts := []string{"此目录下的链接附件将使用相对路径保存"}
	if toRel > 0 {
		parts = append(parts, fmt.Sprintf("新基础目录下已有 %d 个链接附件", toRel))
	}
	if toAbs > 0 {
		parts = append(parts, fmt.Sprintf("旧基础目录下的 %d 个链接附件将改为使用绝对路径", toAbs))
	}
	return "确认链接附件基础目录", basePathSentences(parts...), "更改基础目录设置"
}

func basePathSentences(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSuffix(strings.TrimSpace(part), "。")
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, "。") + "。"
}
