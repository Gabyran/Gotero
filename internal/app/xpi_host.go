package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/importer"
	"gotero/internal/plugin"
	"gotero/internal/xpi"
)

const (
	xpiStateStarting = "starting"
	xpiStateRunning  = "running"
	xpiStateOff      = "off"
	xpiStateFailed   = "failed"

	xpiNotZoteroError = "这不是 Zotero 插件"
	xpiInstallTimeout = 60 * time.Second
	xpiActionTimeout  = 30 * time.Second
)

type appPluginLibrary struct {
	*xpi.StoreLibrary
	a *App
}

func (l *appPluginLibrary) SaveItem(d *xpi.ItemData) error {
	if err := l.StoreLibrary.SaveItem(d); err != nil {
		return err
	}
	l.a.schedulePluginRefresh()
	return nil
}

func (l *appPluginLibrary) NotifyWritten() {
	l.a.schedulePluginRefresh()
}

type pluginsPageState struct {
	toast      string
	flash      string
	installing bool
	ask        bool
	refresh    atomic.Bool
}

func (a *App) startXPI() {
	lib := &appPluginLibrary{StoreLibrary: xpi.NewStoreLibrary(a.st, 0), a: a}
	m, err := xpi.NewManager(filepath.Join(a.dir, "extensions"), lib)
	if err != nil {
		fmt.Fprintln(os.Stderr, "xpi:", err)
		return
	}
	a.xpi = m
	m.OnChange(func() {
		if a.win != nil {
			a.win.Update(a.pluginsChanged)
		}
		if a.plugWin != nil {
			a.plugWin.Update(func() {})
		}
	})
	a.startXPIBridge()
	a.discardBuiltinXPIs()
	m.StartAll()
}

func (a *App) discardBuiltinXPIs() {
	var names []string
	for _, file := range a.xpi.XPIFiles() {
		ext, ok := importer.InspectXPI(file)
		if !ok || !ext.Builtin && !ext.Skip {
			continue
		}
		if err := a.xpi.Discard(file, ext.ID); err != nil {
			fmt.Fprintln(os.Stderr, "xpi:", err)
			continue
		}
		names = append(names, ext.Name)
	}
	if len(names) > 0 {
		a.setStatus(trf("%s 的功能 Gotero 已内置，数据已迁过来，原插件已删除", strings.Join(names, tr("、"))))
	}
}

func (a *App) stopXPI() {
	if a.xpi == nil {
		return
	}
	a.stopXPIBridge()
	a.closePluginViews()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	a.xpi.Close(ctx)
}

func (a *App) schedulePluginRefresh() {
	if a == nil || !a.plugXPI.refresh.CompareAndSwap(false, true) {
		return
	}
	time.AfterFunc(300*time.Millisecond, func() {
		a.onUI(func() {
			a.plugXPI.refresh.Store(false)
			a.refreshPluginViews()
		})
	})
}

func (a *App) refreshPluginViews() {
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	a.flushNote()
	a.refreshLibrary(a.selID)
	if a.plugWin != nil {
		a.plugWin.Update(func() {})
	}
}

func (a *App) xpiPlugins() []xpi.PluginInfo {
	if a.xpi == nil {
		return nil
	}
	return a.xpi.Plugins()
}

func (a *App) nativePlugins() []plugin.PluginInfo {
	if a.plugins == nil {
		return nil
	}
	list := a.plugins.Plugins()
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func xpiPluginKey(id string) string      { return "xpi:" + id }
func nativePluginKey(name string) string { return "native:" + name }

func findXPIPlugin(list []xpi.PluginInfo, id string) (xpi.PluginInfo, bool) {
	for _, p := range list {
		if p.ID == id {
			return p, true
		}
	}
	return xpi.PluginInfo{}, false
}

func findNativePlugin(list []plugin.PluginInfo, name string) (plugin.PluginInfo, bool) {
	for _, p := range list {
		if p.Name == name {
			return p, true
		}
	}
	return plugin.PluginInfo{}, false
}

func firstPluginKey(xpis []xpi.PluginInfo, natives []plugin.PluginInfo) string {
	if len(xpis) > 0 {
		return xpiPluginKey(xpis[0].ID)
	}
	if len(natives) > 0 {
		return nativePluginKey(natives[0].Name)
	}
	if bs := builtinPlugins(); len(bs) > 0 {
		return builtinPluginKey(bs[0].ID)
	}
	return ""
}

func pluginKeyPresent(key string, xpis []xpi.PluginInfo, natives []plugin.PluginInfo) bool {
	switch {
	case strings.HasPrefix(key, "xpi:"):
		_, ok := findXPIPlugin(xpis, strings.TrimPrefix(key, "xpi:"))
		return ok
	case strings.HasPrefix(key, "native:"):
		_, ok := findNativePlugin(natives, strings.TrimPrefix(key, "native:"))
		return ok
	case isBuiltinSel(key):
		_, ok := findBuiltinPlugin(strings.TrimPrefix(key, "builtin:"))
		return ok
	}
	return false
}

func (a *App) pickPlugin(xpis []xpi.PluginInfo, natives []plugin.PluginInfo) {
	if pluginKeyPresent(a.plugSel, xpis, natives) {
		return
	}
	a.plugSel = firstPluginKey(xpis, natives)
}

func (a *App) installXPIPlugin() {
	if a.xpi == nil || a.plugXPI.installing {
		return
	}
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:   "选择 Zotero 插件",
		Parent:  a.plugWin,
		Filters: []mygo.FileFilter{{Name: "Zotero 插件", Extensions: []string{"xpi"}}},
	})
	if err != nil {
		a.plugXPI.flash = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	src := paths[0]
	a.plugXPI.installing = true
	a.plugXPI.flash = ""
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiInstallTimeout)
		info, err := a.xpi.Install(ctx, src)
		cancel()
		a.onUI(func() {
			a.plugXPI.installing = false
			if err != nil {
				a.plugXPI.flash = xpiInstallErrorText(err)
			} else {
				a.plugSel = xpiPluginKey(info.ID)
				a.plugXPI.toast = "已安装 " + info.Name
			}
			if a.plugWin != nil {
				a.plugWin.Update(func() {})
			}
		})
	})
}

func xpiInstallErrorText(err error) string {
	if err == nil {
		return ""
	}
	if err.Error() == xpiNotZoteroError {
		return "这个文件不是 Zotero 插件"
	}
	return err.Error()
}

func (a *App) uninstallXPIPlugin(id string) {
	if a.xpi == nil {
		return
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiActionTimeout)
		err := a.xpi.Uninstall(ctx, id)
		cancel()
		a.onUI(func() {
			if err != nil {
				a.plugXPI.flash = err.Error()
			} else {
				a.plugXPI.flash = ""
				a.plugSel = firstPluginKey(a.xpiPlugins(), a.nativePlugins())
			}
			if a.plugWin != nil {
				a.plugWin.Update(func() {})
			}
		})
	})
}

func (a *App) setXPIPluginEnabled(id string, on bool) {
	if a.xpi == nil {
		return
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiActionTimeout)
		err := a.xpi.SetEnabled(ctx, id, on)
		cancel()
		if err != nil {
			a.onUI(func() {
				a.plugXPI.flash = err.Error()
				if a.plugWin != nil {
					a.plugWin.Update(func() {})
				}
			})
		}
	})
}
