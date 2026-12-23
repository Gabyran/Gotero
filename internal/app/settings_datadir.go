package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/datadir"
)

func (a *App) syncDataDirSignals() {
	sg := a.setSig()
	sg.dataDirMsg.Set(a.set.dataDirMsg)
	sg.dataDirPending.Set(a.set.dataDirPending)
	sg.dataDirRootAsk.Set(a.set.dataDirRootAsk)
	sg.dataDirMigAsk.Set(a.set.dataDirMigAsk)
	sg.dataDirOtherAsk.Set(a.set.dataDirOtherAsk)
	sg.dataDirRestart.Set(a.set.dataDirRestart)
}

func displayDataDirPath(dir, home string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if runtime.GOOS == "windows" {
		return filepath.Clean(dir)
	}
	return autobibShortPath(dir, home)
}

func (a *App) pickDataDirPath() (string, error) {
	if a.set.pickDataDir != nil {
		return a.set.pickDataDir()
	}
	paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择新的 Gotero 数据目录"), Directory: true})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (a *App) saveDataDirPath(dir string) error {
	if a.set.saveDataDir != nil {
		return a.set.saveDataDir(dir)
	}
	return datadir.SetDataDir(datadir.ConfigDir(), dir)
}

func (a *App) markDataDirPath(dir string) error {
	if a.set.markDataDir != nil {
		return a.set.markDataDir(dir)
	}
	return datadir.MarkPending(datadir.ConfigDir(), dir)
}

func (a *App) cancelDataDirPath() error {
	if a.set.cancelDataDir != nil {
		return a.set.cancelDataDir()
	}
	return datadir.CancelPending(datadir.ConfigDir())
}

func (a *App) relaunchGotero() {
	if a.set.relaunchApp != nil {
		a.set.relaunchApp()
		return
	}
	mygo.App.Relaunch()
}

func (a *App) changeDataDir() {
	dir, err := a.pickDataDirPath()
	if err != nil {
		a.set.dataDirMsg = err.Error()
		a.setSig().dataDirMsg.Set(a.set.dataDirMsg)
		return
	}
	if strings.TrimSpace(dir) == "" {
		return
	}
	a.applyPickedDataDir(dir)
}

func (a *App) applyPickedDataDir(dir string) {
	sg := a.setSig()
	dir = filepath.Clean(strings.TrimSpace(dir))
	a.set.dataDirMsg = ""
	sg.dataDirMsg.Set("")
	if datadir.SamePath(dir, a.dir) {
		a.setStatus(tr("这已经是当前的数据目录"))
		return
	}
	if datadir.IsRoot(dir) {
		a.set.dataDirRootRaw = dir
		a.set.dataDirRootSuggested = filepath.Join(dir, datadir.DefaultName)
		a.set.dataDirRootAsk = true
		sg.dataDirRootAsk.Set(true)
		return
	}
	if datadir.Within(dir, a.dir) || datadir.Within(a.dir, dir) {
		a.set.dataDirMsg = tr("新数据目录不能与当前数据目录互相包含。")
		sg.dataDirMsg.Set(a.set.dataDirMsg)
		return
	}
	if err := datadir.CheckWritable(dir); err != nil {
		a.set.dataDirMsg = trf("无法写入所选文件夹：%v", err)
		sg.dataDirMsg.Set(a.set.dataDirMsg)
		return
	}
	kind, err := datadir.Inspect(dir)
	if err != nil {
		a.set.dataDirMsg = err.Error()
		sg.dataDirMsg.Set(a.set.dataDirMsg)
		return
	}
	a.set.dataDirTarget = dir
	switch kind {
	case datadir.Library:
		a.switchDataDir(dir, false)
	case datadir.Empty, datadir.Missing:
		a.set.dataDirMigAsk = true
		sg.dataDirMigAsk.Set(true)
	default:
		a.set.dataDirOtherAsk = true
		sg.dataDirOtherAsk.Set(true)
	}
}

func (a *App) cancelPendingDataDir() {
	sg := a.setSig()
	if err := a.cancelDataDirPath(); err != nil {
		a.set.dataDirMsg = err.Error()
		sg.dataDirMsg.Set(a.set.dataDirMsg)
		return
	}
	a.set.dataDirPending = ""
	a.set.dataDirMigrate = false
	a.set.dataDirMsg = ""
	sg.dataDirPending.Set("")
	sg.dataDirMsg.Set("")
	a.setStatus(tr("已取消数据目录迁移"))
}

func (a *App) switchDataDir(dir string, migrate bool) {
	sg := a.setSig()
	a.set.dataDirMsg = ""
	sg.dataDirMsg.Set("")
	if migrate {
		if err := a.markDataDirPath(dir); err != nil {
			a.set.dataDirMsg = err.Error()
			sg.dataDirMsg.Set(a.set.dataDirMsg)
			return
		}
		a.set.dataDirPending = dir
		sg.dataDirPending.Set(dir)
	} else {
		if err := a.saveDataDirPath(dir); err != nil {
			a.set.dataDirMsg = err.Error()
			sg.dataDirMsg.Set(a.set.dataDirMsg)
			return
		}
		a.set.dataDirPending = ""
		sg.dataDirPending.Set("")
	}
	a.set.dataDirMigrate = migrate
	a.set.dataDirRestart = true
	sg.dataDirRestart.Set(true)
}

func (a *App) dataDirRestartText() string {
	if a.set.dataDirMigrate {
		home, _ := os.UserHomeDir()
		return trf("Gotero 必须重启才能使变更生效。重启时会把数据目录复制到 %s。", displayDataDirPath(a.setSig().dataDirPending.Peek(), home))
	}
	return tr("Gotero 必须重启才能使变更生效。")
}

func (a *App) settingsDataDirRow(keyPrefix string, showHint bool) {
	sg := a.setSig()
	pending := sg.dataDirPending
	home, _ := os.UserHomeDir()
	a.settingsLiveRow(tr("数据目录"), func() string {
		desc := displayDataDirPath(a.dir, home)
		if a.dirFixed {
			desc += " · " + tr("已由 GOTERO_DATA 环境变量指定")
		} else if showHint {
			desc += " · " + tr("存放文库数据库、PDF 附件与本地模型")
		}
		if to := pending.Get(); to != "" {
			desc += "\n" + trf("重启 Gotero 后会把数据目录复制到 %s", displayDataDirPath(to, home))
		}
		return desc
	}, nil, func() {
		ui.Button(revealLabel()).Key(keyPrefix + ".revealDataDir").OnClick(func() { a.revealPathInFinder(a.dir) })
		ui.Button(tr("更改…")).Key(keyPrefix + ".changeDataDir").Disabled(a.dirFixed).OnClick(a.changeDataDir)
	})
	ui.Show(func() bool { return pending.Get() != "" && !a.dirFixed }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, spaceInset, spaceGroup, spaceInset), s.Gap(spaceGroup)).Children(func() {
			ui.Button(tr("取消迁移")).Key(keyPrefix + ".cancelDataDir").OnClick(a.cancelPendingDataDir)
			ui.Button(tr("立即重启")).Key(keyPrefix + ".relaunchDataDir").OnClick(a.relaunchGotero)
		})
	})
	settingsRowError(sg.dataDirMsg.Get)
	a.settingsDataDirDialogs()
}

func (a *App) settingsDataDirDialogs() {
	sg := a.setSig()
	ui.Watch(sg.dataDirRootAsk.Get, func(now, _ bool) { a.set.dataDirRootAsk = now })
	ui.Watch(sg.dataDirMigAsk.Get, func(now, _ bool) { a.set.dataDirMigAsk = now })
	ui.Watch(sg.dataDirOtherAsk.Get, func(now, _ bool) { a.set.dataDirOtherAsk = now })
	ui.Watch(sg.dataDirRestart.Get, func(now, _ bool) { a.set.dataDirRestart = now })

	marginAlertWith(sg.dataDirRootAsk,
		func() string { return tr("不能使用磁盘根目录") },
		func() string {
			return trf("不能直接存放在磁盘根目录 %s，是否改用 %s？", a.set.dataDirRootRaw, a.set.dataDirRootSuggested)
		},
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: trf("使用 %s", datadir.DefaultName), OnClick: func() { a.applyPickedDataDir(a.set.dataDirRootSuggested) }})
	marginAlert(sg.dataDirMigAsk, tr("目录为空"),
		trf("您选中的文件夹是空的。要把当前数据目录里的 %s 和 %s 复制到新位置吗？", datadir.Database, datadir.Storage),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("使用新文件夹"), OnClick: func() { a.switchDataDir(a.set.dataDirTarget, false) }},
		ui.AlertButton{Label: tr("迁移"), OnClick: func() { a.switchDataDir(a.set.dataDirTarget, true) }})
	marginAlert(sg.dataDirOtherAsk, tr("目录非空"),
		tr("您所选的目录非空，且它并非 Gotero 数据目录。无论如何要在此目录里创建 Gotero 文件吗？"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("创建"), OnClick: func() { a.switchDataDir(a.set.dataDirTarget, false) }})
	marginAlertWith(sg.dataDirRestart,
		func() string { return tr("需要重新启动") },
		a.dataDirRestartText,
		ui.AlertButton{Label: tr("稍后重启")},
		ui.AlertButton{Label: tr("立即重启"), OnClick: a.relaunchGotero})
}
