//go:build windows

package wordint

import "os"

func installCheck() InstallState {
	dirs := winStartupDirList()
	tmpl, ok := winTemplateBytes()
	return winInstallCheck(winFoundWord(dirs, winOfficeRegistered()), dirs, tmpl, ok)
}

func installRun() error {
	tmpl, ok := winTemplateBytes()
	if !ok {
		return errWinNoTemplate
	}
	return winInstallDirs(winStartupDirList(), tmpl)
}

func installRemove() error {
	return winUninstallDirs(winStartupDirList())
}

func installExtractDylib(string) (string, error) {
	return "", nil
}

func winTemplateInstalled() bool {
	for _, dir := range winStartupDirList() {
		if _, err := os.Stat(winTemplatePath(dir)); err == nil {
			return true
		}
	}
	return false
}
