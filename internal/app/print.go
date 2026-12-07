//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

func (a *App) printDir() string {
	return filepath.Join(os.TempDir(), "gotero-print")
}

func (a *App) cleanPrintDir() {
	os.RemoveAll(a.printDir())
}

func (a *App) printReader() {
	tab := a.tabs().cur
	if tab == nil || tab.att == 0 {
		a.setStatus("先打开一个文档再打印")
		return
	}
	a.printAttachmentPDF(tab.att)
}

func (a *App) printAttachmentPDF(att int64) {
	t, ok := a.pdfExportTarget(att)
	if !ok {
		a.setStatus("没有可打印的 PDF")
		return
	}
	if t.path == "" {
		if t.err != nil {
			a.setStatus(t.err.Error())
			return
		}
		a.setStatus("找不到文件：" + t.name)
		return
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		dir := a.printDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			a.setStatus("打印出错：" + err.Error())
			return
		}
		name := t.name
		if name == "" {
			name = t.key + ".pdf"
		}
		path := filepath.Join(dir, name)
		a.setStatus("正在准备打印…")
		if _, err := a.exportPDFToPath(ctx, t, path); err != nil {
			a.logf("print: %v", err)
			a.setStatus("打印出错：" + err.Error())
			return
		}
		open := mygo.Shell.OpenPath
		if a.openPath != nil {
			open = a.openPath
		}
		if err := open(path); err != nil {
			a.setStatus(err.Error())
			return
		}
		a.setStatus("已准备打印：" + filepath.Base(path))
	})
}
