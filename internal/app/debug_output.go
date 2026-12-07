//go:build mygo_v0_pending

package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const debugStoreLimit = 2000

type debugOutput struct {
	mu        sync.Mutex
	on        bool
	limit     int
	lines     []string
	last      time.Time
	out       io.Writer
	onAdd     func()
	logDir    string
	logger    *rotatingLog
	exportMsg string
}

func (d *debugOutput) setDataDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.logDir == dir && d.logger != nil {
		return
	}
	d.logDir = dir
	d.logger = newRotatingLog(dir, defaultLogMaxBytes, defaultLogMaxFiles)
}

func (d *debugOutput) enabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.on
}

func (d *debugOutput) setEnabled(v bool) {
	d.mu.Lock()
	d.on = v
	if v {
		d.lines = nil
		d.last = time.Time{}
	}
	d.mu.Unlock()
}

func (d *debugOutput) clear() {
	d.mu.Lock()
	d.lines = nil
	d.mu.Unlock()
}

func (d *debugOutput) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.lines)
}

func (d *debugOutput) capLimit() int {
	if d.limit > 0 {
		return d.limit
	}
	return debugStoreLimit
}

func (d *debugOutput) setExportMsg(msg string) {
	d.mu.Lock()
	d.exportMsg = msg
	d.mu.Unlock()
}

func (d *debugOutput) getExportMsg() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.exportMsg
}

func (d *debugOutput) record(level int, msg string) bool {
	safeMsg := redactDiagnostics(msg)
	now := time.Now()

	d.mu.Lock()
	logger := d.logger
	on := d.on
	var line string
	var out io.Writer
	var notify func()
	if on {
		delta := 0
		if !d.last.IsZero() {
			delta = int(now.Sub(d.last) / time.Millisecond)
		}
		d.last = now
		line = fmt.Sprintf("(%d)(+%07d): %s", level, delta, safeMsg)
		d.lines = append(d.lines, line)
		if over := len(d.lines) - d.capLimit(); over > 0 {
			d.lines = append([]string(nil), d.lines[over:]...)
		}
		out = d.out
		if out == nil {
			out = os.Stderr
		}
		notify = d.onAdd
	}
	d.mu.Unlock()

	if logger != nil {
		_ = logger.writeLine(fmt.Sprintf("%s (%d) %s", now.UTC().Format(time.RFC3339), level, safeMsg))
	}
	if !on {
		return false
	}
	fmt.Fprintln(out, line)
	if notify != nil {
		notify()
	}
	return true
}

func (d *debugOutput) snapshot() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.lines) == 0 {
		return nil
	}
	return append([]string(nil), d.lines...)
}

func (d *debugOutput) text() string {
	return strings.Join(d.snapshot(), "\n")
}

type debugMenuRefs struct {
	toggle *mygo.MenuItem
	status *mygo.MenuItem
	clear  *mygo.MenuItem
}

func (a *App) debugMenuItems() []*mygo.MenuItem {
	a.dbg.setDataDir(a.dir)
	toggle := &mygo.MenuItem{ID: "debug-output-enable-disable", Label: a.debugToggleLabel(), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.toggleDebugStore()
	}}
	status := &mygo.MenuItem{ID: "debug-output-status", Label: a.debugStatusLabel(), Disabled: true}
	clear := &mygo.MenuItem{ID: "debug-output-clear", Label: tr("清空输出日志"), Disabled: a.dbg.count() == 0, Click: func(*mygo.MenuItem, *mygo.Window) {
		a.clearDebugOutput()
	}}
	a.dbgMenu = debugMenuRefs{toggle: toggle, status: status, clear: clear}
	a.dbg.onAdd = a.debugRecorded
	return []*mygo.MenuItem{
		toggle,
		mygo.Separator(),
		status,
		mygo.Separator(),
		{ID: "debug-output-view", Label: tr("查看输出日志"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.openDebugOutput()
		}},
		{ID: "debug-output-export", Label: tr("导出脱敏诊断日志…"), Click: func(*mygo.MenuItem, *mygo.Window) {
			_, _ = a.exportDebugDiagnostics()
		}},
		clear,
	}
}

func (a *App) debugToggleLabel() string {
	if a.dbg.enabled() {
		return tr("禁用")
	}
	return tr("启用")
}

func (a *App) debugStatusLabel() string {
	return trf("已记录 %d 行", a.dbg.count())
}

func (a *App) toggleDebugStore() {
	a.dbg.setDataDir(a.dir)
	a.dbg.setEnabled(!a.dbg.enabled())
	a.debugRecorded()
}

func (a *App) clearDebugOutput() {
	a.dbg.clear()
	a.debugRecorded()
}

func (a *App) updateDebugMenu() {
	if a.dbgMenu.toggle == nil {
		return
	}
	a.dbgMenu.toggle.SetLabel(a.debugToggleLabel())
	a.dbgMenu.status.SetLabel(a.debugStatusLabel())
	a.dbgMenu.clear.SetEnabled(a.dbg.count() > 0)
}

func (a *App) debugWindow() *mygo.Window {
	a.dbgWinMu.Lock()
	defer a.dbgWinMu.Unlock()
	return a.debugWin
}

func (a *App) setDebugWindow(w *mygo.Window) {
	a.dbgWinMu.Lock()
	a.debugWin = w
	a.dbgWinMu.Unlock()
}

func (a *App) debugRecorded() {
	a.updateDebugMenu()
	if w := a.debugWindow(); w != nil {
		w.Update(func() {})
	}
}

func (a *App) exportDebugDiagnostics() (string, error) {
	a.dbg.setDataDir(a.dir)
	report, err := exportDiagnostics(a.dir, a.dbg.snapshot())
	if err != nil {
		msg := "导出诊断日志失败：" + err.Error()
		a.dbg.setExportMsg(msg)
		a.setStatus(msg)
		return "", err
	}
	defaultName := "gotero-diagnostics-" + time.Now().Format("20060102-150405") + ".txt"
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       tr("导出脱敏诊断日志"),
		DefaultPath: defaultName,
		Filters:     []mygo.FileFilter{{Name: tr("诊断日志"), Extensions: []string{"txt", "log"}}},
	})
	if err != nil {
		msg := "导出诊断日志失败：" + err.Error()
		a.dbg.setExportMsg(msg)
		a.setStatus(msg)
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		msg := "导出诊断日志失败：" + err.Error()
		a.dbg.setExportMsg(msg)
		a.setStatus(msg)
		return "", err
	}
	msg := "已导出脱敏诊断日志：" + filepath.Base(path)
	a.dbg.setExportMsg(msg)
	a.setStatus(msg)
	return path, nil
}

func (a *App) openDebugOutput() {
	a.dbg.setDataDir(a.dir)
	if w := a.debugWindow(); w != nil {
		w.Show()
		w.Focus()
		w.Update(func() {})
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("调试输出"),
		Width:     760,
		Height:    520,
		MinWidth:  520,
		MinHeight: 360,
		StateKey:  "debug-output",
		Content:   ui.View(a.debugOutputView),
	})
	a.setDebugWindow(w)
	w.OnClosed(func() { a.setDebugWindow(nil) })
	w.Show()
	w.Focus()
}

func (a *App) debugOutputView(c *ui.Context) {
	a.dbg.setDataDir(a.dir)
	t := c.Theme()
	lines := a.dbg.snapshot()
	exportMsg := a.dbg.getExportMsg()
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Padding(12, 8).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, a.debugStatusLabel()).FontSize(11.5).TextColor(t.TextMuted).Grow(1)
			if exportMsg != "" {
				ui.Text(c, exportMsg).FontSize(11).TextColor(t.TextMuted)
			}
			if ui.Button(c.Key("debug-output-view-export"), "导出脱敏诊断日志…").Clicked() {
				_, _ = a.exportDebugDiagnostics()
			}
			if ui.Button(c.Key("debug-output-view-clear"), "清空").Disabled(len(lines) == 0).Clicked() {
				a.clearDebugOutput()
			}
		})
		ui.Divider(c)
		ui.Scroll(c).Grow(1).Padding(10, 12).Children(func() {
			if len(lines) == 0 {
				ui.Text(c, "暂无调试输出。").FontSize(11.5).TextColor(t.TextMuted)
				return
			}
			for _, line := range lines {
				ui.Text(c, line).FontSize(11).Font("monospace").NoWrap().Selectable()
			}
		})
	})
}
