package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"gotero/internal/platform"
)

func (a *App) fileHandler(pref string) string {
	if a == nil || a.st == nil {
		return ""
	}
	return strings.TrimSpace(a.st.Pref(pref, ""))
}

func fileHandlerAppName(appPath string) string {
	trimmed := strings.TrimSpace(appPath)
	trimmed = strings.TrimRight(trimmed, `/\`)
	if trimmed == "" {
		return ""
	}
	base := trimmed
	if i := strings.LastIndexAny(trimmed, `/\`); i >= 0 {
		base = trimmed[i+1:]
	}
	lower := strings.ToLower(base)
	for _, ext := range []string{".app", ".exe", ".desktop"} {
		if strings.HasSuffix(lower, ext) && len(base) > len(ext) {
			return base[:len(base)-len(ext)]
		}
	}
	return base
}

func handlerAppDialogOptions(goos string) mygo.OpenDialogOptions {
	o := mygo.OpenDialogOptions{
		Title:       tr("选择默认应用程序"),
		ButtonLabel: tr("选择"),
	}
	switch platform.Normalize(goos) {
	case platform.Darwin:
		o.DefaultPath = "/Applications"
		o.Filters = []mygo.FileFilter{{Name: tr("应用程序"), Extensions: []string{"app"}}}
	case platform.Windows:
		if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
			o.DefaultPath = pf
		}
		o.Filters = []mygo.FileFilter{{Name: tr("应用程序"), Extensions: []string{"exe"}}}
	}
	return o
}

func (a *App) chooseHandlerApp() (string, error) {
	opts := handlerAppDialogOptions(runtime.GOOS)
	if a.settingsWin != nil {
		opts.Parent = a.settingsWin
	}
	paths, err := a.openDialog(opts)
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return strings.TrimSpace(paths[0]), nil
}

func openWithAppCommand(goos, appPath, filePath string) (string, []string, bool, error) {
	appPath = strings.TrimSpace(appPath)
	filePath = strings.TrimSpace(filePath)
	if appPath == "" || filePath == "" {
		return "", nil, false, errors.New("application and file path are required")
	}
	switch platform.Normalize(goos) {
	case platform.Darwin:
		clean := strings.TrimRight(appPath, "/")
		if strings.HasSuffix(strings.ToLower(clean), ".app") || !strings.Contains(clean, "/") {
			return "open", []string{"-a", clean, filePath}, true, nil
		}
		return appPath, []string{filePath}, false, nil
	case platform.Windows:
		return appPath, []string{filePath}, false, nil
	default:
		if strings.HasSuffix(strings.ToLower(appPath), ".desktop") {
			return "gio", []string{"launch", appPath, filePath}, false, nil
		}
		return appPath, []string{filePath}, false, nil
	}
}

func openPathWithApp(appPath, filePath string) error {
	appPath = strings.TrimSpace(appPath)
	filePath = strings.TrimSpace(filePath)
	if appPath == "" {
		return errors.New(tr("找不到所选应用"))
	}
	if strings.ContainsAny(appPath, `/\`) ||
		strings.HasSuffix(strings.ToLower(strings.TrimRight(appPath, `/\`)), ".app") ||
		strings.HasSuffix(strings.ToLower(appPath), ".exe") ||
		strings.HasSuffix(strings.ToLower(appPath), ".desktop") {
		if _, err := os.Stat(appPath); err != nil {
			return fmt.Errorf("%s: %w", tr("找不到所选应用"), err)
		}
	}
	if abs, err := filepath.Abs(filePath); err == nil {
		filePath = abs
	}
	name, args, wait, err := openWithAppCommand(runtime.GOOS, appPath, filePath)
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	if wait {
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return fmt.Errorf("%s: %s", tr("找不到所选应用"), msg)
			}
			return err
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (a *App) openExternalWithApp(att int64, appPath string) {
	if a.openLinkedURL(att) {
		return
	}
	path, err := a.filePathOf(att)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	open := openPathWithApp
	if a.openWithApp != nil {
		open = a.openWithApp
	}
	if err := open(appPath, path); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) openAttachmentWithHandler(att int64, handler string) {
	handler = strings.TrimSpace(handler)
	if handler == "" || handler == "system" {
		a.openExternal(att)
		return
	}
	a.openExternalWithApp(att, handler)
}
