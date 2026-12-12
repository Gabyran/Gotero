package wordint

import (
	"embed"
	"errors"
	"fmt"
	"os"
)

//go:generate go run ../../cmd/buildworddotm

//go:embed assets/wordwin
var winAssets embed.FS

const (
	winTemplateAssetPath = winInstallAssetDir + "/" + winTemplateFileName
	winVBASourcePath     = winInstallAssetDir + "/Gotero.bas"
	winRibbonAssetPath   = winInstallAssetDir + "/customUI.xml"

	winInstallNoTemplateText = "当前安装包未内置 Windows 版 Word 插件模板（Gotero.dotm），请重新下载安装完整版本。"
	winInstallNoWordText     = "未找到 Microsoft Word 启动文件夹。请先安装并打开一次 Word，再返回此处安装。"
)

var errWinNoTemplate = errors.New(winInstallNoTemplateText)

func winTemplateBytes() ([]byte, bool) {
	data, err := winAssets.ReadFile(winTemplateAssetPath)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func winVBASource() ([]byte, bool) {
	data, err := winAssets.ReadFile(winVBASourcePath)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func winRibbonXML() ([]byte, bool) {
	data, err := winAssets.ReadFile(winRibbonAssetPath)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

func winInstallCheck(wordFound bool, dirs []string, tmpl []byte, tmplOK bool) InstallState {
	st := InstallState{WordFound: wordFound}
	if !tmplOK {
		return st
	}
	installed := 0
	current := 0
	for _, dir := range dirs {
		ok, same := installFileMatches(winTemplatePath(dir), tmpl)
		if !ok {
			continue
		}
		installed++
		if same {
			current++
		}
	}
	st.Installed = installed > 0
	st.Outdated = st.Installed && current != installed
	return st
}

func winInstallDirs(dirs []string, tmpl []byte) error {
	if len(dirs) == 0 {
		return errors.New(winInstallNoWordText)
	}
	if len(tmpl) == 0 {
		return errWinNoTemplate
	}
	var first error
	written := 0
	for _, dir := range dirs {
		if err := installWriteFile(winTemplatePath(dir), tmpl); err != nil {
			if first == nil {
				first = fmt.Errorf("没法把模板放进 %s：%v", dir, err)
			}
			continue
		}
		written++
	}
	if written == 0 {
		return first
	}
	return nil
}

func winUninstallDirs(dirs []string) error {
	var first error
	for _, dir := range dirs {
		if err := os.Remove(winTemplatePath(dir)); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

func winFoundWord(dirs []string, registered bool) bool {
	if registered {
		return true
	}
	for _, dir := range dirs {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}
