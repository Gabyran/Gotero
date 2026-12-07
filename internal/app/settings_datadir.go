package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/datadir"
)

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
	paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择新的 gotero 数据目录"), Directory: true})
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
		return
	}
	if strings.TrimSpace(dir) == "" {
		return
	}
	a.applyPickedDataDir(dir)
}

func (a *App) applyPickedDataDir(dir string) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	a.set.dataDirMsg = ""
	if datadir.SamePath(dir, a.dir) {
		a.setStatus(tr("这已经是当前的数据目录"))
		return
	}
	if datadir.IsRoot(dir) {
		a.set.dataDirRootRaw = dir
		a.set.dataDirRootSuggested = filepath.Join(dir, datadir.DefaultName)
		a.set.dataDirRootAsk = true
		return
	}
	if datadir.Within(dir, a.dir) || datadir.Within(a.dir, dir) {
		a.set.dataDirMsg = tr("新数据目录不能与当前数据目录互相包含。")
		return
	}
	if err := datadir.CheckWritable(dir); err != nil {
		a.set.dataDirMsg = trf("无法写入所选文件夹：%v", err)
		return
	}
	kind, err := datadir.Inspect(dir)
	if err != nil {
		a.set.dataDirMsg = err.Error()
		return
	}
	a.set.dataDirTarget = dir
	switch kind {
	case datadir.Library:
		a.switchDataDir(dir, false)
	case datadir.Empty, datadir.Missing:
		a.set.dataDirMigAsk = true
	default:
		a.set.dataDirOtherAsk = true
	}
}

func (a *App) cancelPendingDataDir() {
	if err := a.cancelDataDirPath(); err != nil {
		a.set.dataDirMsg = err.Error()
		return
	}
	a.set.dataDirPending = ""
	a.set.dataDirMigrate = false
	a.set.dataDirMsg = ""
	a.setStatus(tr("已取消数据目录迁移"))
}

func (a *App) switchDataDir(dir string, migrate bool) {
	a.set.dataDirMsg = ""
	if migrate {
		if err := a.markDataDirPath(dir); err != nil {
			a.set.dataDirMsg = err.Error()
			return
		}
		a.set.dataDirPending = dir
	} else {
		if err := a.saveDataDirPath(dir); err != nil {
			a.set.dataDirMsg = err.Error()
			return
		}
		a.set.dataDirPending = ""
	}
	a.set.dataDirMigrate = migrate
	a.set.dataDirRestart = true
}

func (a *App) dataDirRestartText() string {
	if a.set.dataDirMigrate {
		home, _ := os.UserHomeDir()
		return trf("gotero 必须重启才能使变更生效。重启时会把数据目录复制到 %s。", displayDataDirPath(a.set.dataDirPending, home))
	}
	return tr("gotero 必须重启才能使变更生效。")
}

func (a *App) settingsDataDirRow(c *ui.Context, keyPrefix string, showHint bool) {
	t := c.Theme()
	home, _ := os.UserHomeDir()
	dataDesc := displayDataDirPath(a.dir, home)
	if a.dirFixed {
		dataDesc += " · " + tr("已由 GOTERO_DATA 环境变量指定")
	} else if showHint {
		dataDesc += " · " + tr("存放文库数据库、PDF 附件与本地模型")
	}
	if a.set.dataDirPending != "" {
		dataDesc += "\n" + trf("重启 gotero 后会把数据目录复制到 %s", displayDataDirPath(a.set.dataDirPending, home))
	}
	a.settingsRow(c, tr("数据目录"), dataDesc, func() {
		if ui.Button(c.Key(keyPrefix+".revealDataDir"), revealLabel()).Clicked() {
			a.revealPathInFinder(a.dir)
		}
		if ui.Button(c.Key(keyPrefix+".changeDataDir"), tr("更改…")).Disabled(a.dirFixed).Clicked() {
			a.changeDataDir()
		}
	})
	if a.set.dataDirPending != "" && !a.dirFixed {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 14, 8, 14).Gap(8).Children(func() {
			if ui.Button(c.Key(keyPrefix+".cancelDataDir"), tr("取消迁移")).Clicked() {
				a.cancelPendingDataDir()
			}
			if ui.Button(c.Key(keyPrefix+".relaunchDataDir"), tr("立即重启")).Clicked() {
				a.relaunchGotero()
			}
		})
	}
	if a.set.dataDirMsg != "" {
		ui.Text(c, a.set.dataDirMsg).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
	}
	a.settingsDataDirDialogs(c)
}

func (a *App) settingsDataDirDialogs(c *ui.Context) {
	if marginAlert(c, &a.set.dataDirRootAsk, tr("不能使用磁盘根目录"),
		trf("不能直接存放在磁盘根目录 %s，是否改用 %s？", a.set.dataDirRootRaw, a.set.dataDirRootSuggested),
		tr("取消"), trf("使用 %s", datadir.DefaultName)) == 1 {
		a.applyPickedDataDir(a.set.dataDirRootSuggested)
	}
	switch marginAlert(c, &a.set.dataDirMigAsk, tr("目录为空"),
		trf("您选中的文件夹是空的。要把当前数据目录里的 %s 和 %s 复制到新位置吗？", datadir.Database, datadir.Storage),
		tr("取消"), tr("使用新文件夹"), tr("迁移")) {
	case 1:
		a.switchDataDir(a.set.dataDirTarget, false)
	case 2:
		a.switchDataDir(a.set.dataDirTarget, true)
	}
	if marginAlert(c, &a.set.dataDirOtherAsk, tr("目录非空"),
		tr("您所选的目录非空，且它并非 gotero 数据目录。无论如何要在此目录里创建 gotero 文件吗？"),
		tr("取消"), tr("创建")) == 1 {
		a.switchDataDir(a.set.dataDirTarget, false)
	}
	if marginAlert(c, &a.set.dataDirRestart, tr("需要重新启动"), a.dataDirRestartText(), tr("稍后重启"), tr("立即重启")) == 1 {
		a.relaunchGotero()
	}
}
