package app

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/datadir"
)

func (a *App) pickDataDirPath() (string, error) {
	if a.set.pickDataDir != nil {
		return a.set.pickDataDir()
	}
	paths, err := a.openDialog(mygo.OpenDialogOptions{Title: "选择新的 gotero 数据目录", Directory: true})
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
		a.setSig().dataDirMsg.Set(err.Error())
		return
	}
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	a.setSig().dataDirMsg.Set("")
	if dir == filepath.Clean(a.dir) {
		a.setStatus("这已经是当前的数据目录")
		return
	}
	kind, err := datadir.Inspect(dir)
	if err != nil {
		a.setSig().dataDirMsg.Set(err.Error())
		return
	}
	a.set.dataDirTarget = dir
	switch kind {
	case datadir.Library:
		a.switchDataDir(dir, false)
	case datadir.Empty, datadir.Missing:
		a.setSig().dataDirMigAsk.Set(true)
	default:
		a.setSig().dataDirOtherAsk.Set(true)
	}
}

func (a *App) switchDataDir(dir string, migrate bool) {
	a.setSig().dataDirMsg.Set("")
	if migrate {
		if err := a.markDataDirPath(dir); err != nil {
			a.setSig().dataDirMsg.Set(err.Error())
			return
		}
		a.setSig().dataDirPending.Set(dir)
	} else {
		if err := a.saveDataDirPath(dir); err != nil {
			a.setSig().dataDirMsg.Set(err.Error())
			return
		}
		a.setSig().dataDirPending.Set("")
	}
	a.set.dataDirMigrate = migrate
	a.setSig().dataDirRestart.Set(true)
}

func (a *App) dataDirRestartText() string {
	if a.set.dataDirMigrate {
		return fmt.Sprintf("gotero 必须重启才能使变更生效。重启时会把数据目录复制到 %s。", a.setSig().dataDirPending.Peek())
	}
	return "gotero 必须重启才能使变更生效。"
}

func (a *App) settingsDataDirDialogs() {
	sg := a.setSig()
	marginAlert(sg.dataDirMigAsk, "目录为空",
		fmt.Sprintf("您选中的文件夹是空的。要把当前数据目录里的 %s 和 %s 复制到新位置吗？", datadir.Database, datadir.Storage),
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "使用新文件夹", OnClick: func() { a.switchDataDir(a.set.dataDirTarget, false) }},
		ui.AlertButton{Label: "迁移", OnClick: func() { a.switchDataDir(a.set.dataDirTarget, true) }})
	marginAlert(sg.dataDirOtherAsk, "目录非空",
		"您所选的目录非空，且它并非 gotero 数据目录。无论如何要在此目录里创建 gotero 文件吗？",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "创建", OnClick: func() { a.switchDataDir(a.set.dataDirTarget, false) }})
	marginAlertWith(sg.dataDirRestart,
		func() string { return "需要重新启动" },
		a.dataDirRestartText,
		ui.AlertButton{Label: "稍后重启"},
		ui.AlertButton{Label: "立即重启", OnClick: a.relaunchGotero})
}
