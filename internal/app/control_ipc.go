package app

import (
	"context"
	"errors"
	"log"
	"runtime"
	"strings"

	"gotero/internal/control"
	"gotero/internal/ops"
	"gotero/internal/platform"
	"gotero/internal/store"
)

func (a *App) opsRegistry() *ops.Registry {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.opsReg == nil {
		a.opsReg = ops.NewRegistry()
	}
	return a.opsReg
}

func (a *App) currentStore() *store.Store {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	st := a.st
	a.mu.Unlock()
	return st
}

func (a *App) opsEnv() *ops.Env {
	a.mu.Lock()
	st := a.st
	dir := a.dir
	a.mu.Unlock()
	return &ops.Env{
		Store:       st,
		DataDir:     dir,
		OnChange:    a.applyOpsChanges,
		SyncNow:     a.opsSyncNow,
		ReplaceFile: a.opsReplaceFile,
	}
}

func (a *App) opsReplaceFile(path string, data []byte) error {
	if platform.Normalize(runtime.GOOS) != platform.Windows {
		return ops.WriteFileAtomic(path, data)
	}
	var released []*nativeReader
	runSync := func(fn func()) {
		if a.win != nil {
			done := make(chan struct{})
			a.win.Update(func() {
				fn()
				close(done)
			})
			<-done
			return
		}
		fn()
	}
	runSync(func() {
		released = a.releaseReaderDocsForPath(path, nil)
	})
	err := ops.WriteFileAtomic(path, data)
	if len(released) > 0 {
		runSync(func() {
			for _, rd := range released {
				_ = rd.reopenDocument()
			}
		})
	}
	return err
}

func (a *App) opsSyncNow(ctx context.Context) (any, error) {
	if !a.webdavEnabled() {
		return nil, errors.New("尚未启用 WebDAV 同步，请先在设置中开启并配置网盘连接")
	}
	a.onUI(func() {
		a.webdavLoadState()
		a.webdavSyncNow()
	})
	return map[string]any{
		"started": true,
		"message": "已触发后台 WebDAV 同步",
	}, nil
}

func (a *App) startControlServer() {
	if a == nil {
		return
	}
	a.mu.Lock()
	st := a.st
	dir := a.dir
	already := a.ctrl != nil
	a.mu.Unlock()
	if st == nil || strings.TrimSpace(dir) == "" || already {
		return
	}
	srv, err := control.Start(control.Config{
		DataDir:  dir,
		Version:  "0.1.0",
		Registry: a.opsRegistry(),
		Env:      a.opsEnv,
	})
	if err != nil {
		log.Printf("control server: %v", err)
		return
	}
	a.mu.Lock()
	if a.ctrl != nil || a.st == nil {
		a.mu.Unlock()
		_ = srv.Close()
		return
	}
	a.ctrl = srv
	a.mu.Unlock()
}

func (a *App) stopControlServer() {
	if a == nil {
		return
	}
	a.mu.Lock()
	srv := a.ctrl
	a.ctrl = nil
	a.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
}

func (a *App) applyOpsChanges(cs ops.ChangeSet) {
	if a == nil || cs.IsEmpty() {
		return
	}
	a.onUI(func() {
		if a.st == nil {
			return
		}
		if cs.LibraryDirty || len(cs.ItemKeys) > 0 || len(cs.CollectionKeys) > 0 || len(cs.AttachmentKeys) > 0 || cs.NotesChanged {
			keep := a.selID
			a.detail = nil
			a.refreshLibrary(keep)
		}
		if len(cs.AnnotationsKeys) > 0 {
			annotSet := opsKeySet(cs.AnnotationsKeys)
			if ts := a.tabs(); ts != nil {
				for _, tab := range ts.list {
					if tab != nil && tab.r != nil && annotSet[tab.key] {
						tab.r.loadAnnotations()
					}
				}
			}
		}
		if len(cs.PDFRewrittenKeys) > 0 {
			pdfSet := opsKeySet(cs.PDFRewrittenKeys)
			if ts := a.tabs(); ts != nil {
				for _, tab := range ts.list {
					if tab != nil && tab.r != nil && pdfSet[tab.key] {
						page := tab.r.currentPage()
						if err := tab.r.reopenDocument(); err == nil {
							tab.r.loadAnnotations()
							tab.r.openPage = clampInt(page, 0, max(0, tab.r.pages-1))
						}
					}
				}
			}
		}
		if cs.PrefsDirty {
			a.applyLanguage()
			a.applyColorScheme()
			a.applySearchKeys()
			if a.settingsWin != nil {
				a.settingsWin.Invalidate()
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		}
		if cs.AutoBibDirty && a.autobib != nil {
			a.autobib.Kick()
		}
		if a.win != nil {
			a.win.Invalidate()
		}
	})
}

func opsKeySet(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		if k != "" {
			out[k] = true
		}
	}
	return out
}
