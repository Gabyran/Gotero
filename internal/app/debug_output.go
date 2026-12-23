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
	s "github.com/egoist/mygo/style"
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

	sigOnce sync.Once
	rev     *ui.Signal[int]
}

func (d *debugOutput) revSig() *ui.Signal[int] {
	d.sigOnce.Do(func() {
		d.rev = ui.NewSignal(0)
	})
	return d.rev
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
		w.Update(func() { bumpRev(a.dbg.revSig()) })
		return
	}
	a.syncUI(func() { bumpRev(a.dbg.revSig()) })
}

func (a *App) exportDebugDiagnostics() (string, error) {
	a.dbg.setDataDir(a.dir)
	report, err := exportDiagnostics(a.dir, a.dbg.snapshot())
	if err != nil {
		msg := "导出诊断日志失败：" + err.Error()
		a.dbg.setExportMsg(msg)
		a.debugRecorded()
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
		a.debugRecorded()
		a.setStatus(msg)
		return "", err
	}
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		msg := "导出诊断日志失败：" + err.Error()
		a.dbg.setExportMsg(msg)
		a.debugRecorded()
		a.setStatus(msg)
		return "", err
	}
	msg := "已导出脱敏诊断日志：" + filepath.Base(path)
	a.dbg.setExportMsg(msg)
	a.debugRecorded()
	a.setStatus(msg)
	return path, nil
}

func (a *App) openDebugOutput() {
	a.dbg.setDataDir(a.dir)
	if w := a.debugWindow(); w != nil {
		w.Show()
		w.Focus()
		w.Update(func() { bumpRev(a.dbg.revSig()) })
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

type debugLineItem struct {
	idx  int
	text string
}

func (a *App) debugOutputView() {
	if a.st != nil {
		a.useTheme()
	}
	a.langScope(func() {
		a.dbg.setDataDir(a.dir)
		rev := a.dbg.revSig()
		lines := ui.NewMemoFunc(func() []debugLineItem {
			rev.Get()
			snap := a.dbg.snapshot()
			out := make([]debugLineItem, len(snap))
			for i, line := range snap {
				out[i] = debugLineItem{idx: i, text: line}
			}
			return out
		}, nil)

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Row().Style(s.Padding(spacePair, spaceGroup), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
				ui.Text(func() string {
					rev.Get()
					return a.debugStatusLabel()
				}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.Show(func() bool {
					rev.Get()
					return a.dbg.getExportMsg() != ""
				}, func() {
					ui.Text(func() string {
						rev.Get()
						return a.dbg.getExportMsg()
					}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Button("导出脱敏诊断日志…").Key("debug-output-view-export").OnClick(func() {
					_, _ = a.exportDebugDiagnostics()
				})
				ui.Button("清空").Key("debug-output-view-clear").
					Disabled(func() bool { return len(lines.Get()) == 0 }).
					OnClick(a.clearDebugOutput)
			})
			ui.Divider()
			ui.ScrollView().Style(s.Grow(1), s.Padding(spacePair, spacePair)).Children(func() {
				ui.Show(func() bool { return len(lines.Get()) == 0 }, func() {
					ui.Text("暂无调试输出。").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				}, func() {
					ui.For(lines, func(it debugLineItem) int { return it.idx }, func(it debugLineItem) {
						ui.Text(it.text).Style(s.FontSize(11), s.Font("monospace"), s.NoWrap(true)).Selectable()
					})
				})
			})
		})
	})
}
