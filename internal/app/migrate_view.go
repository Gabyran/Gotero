package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/citations"
	"gotero/internal/datadir"
	"gotero/internal/importer"
	"gotero/internal/jrank"
	"gotero/internal/plugin"
	"gotero/internal/store"
)

var (
	migrateDetect        = importer.DetectZoteroDirs
	migrateProbe         = importer.Probe
	migrateRun           = importer.Migrate
	migrateDetectProfile = importer.DetectZoteroProfileForDataDir
	migrateProbeProfile  = importer.ProbeProfile
	migrateOnlineBaseURL = ""
)

const (
	migStepSource = iota + 1
	migStepPreview
	migStepConfirm
	migStepProgress
	migStepDone
	migStepAI
)

type migrateSignals struct {
	step         *ui.Signal[int]
	sel          *ui.Signal[string]
	online       *ui.Signal[bool]
	apiKey       *ui.Signal[string]
	withFiles    *ui.Signal[bool]
	onlineErr    *ui.Signal[string]
	targetDir    *ui.Signal[string]
	targetNote   *ui.Signal[string]
	targetErr    *ui.Signal[string]
	probing      *ui.Signal[bool]
	probeErr     *ui.Signal[string]
	relayProfile *ui.Signal[bool]
	stage        *ui.Signal[string]
	done         *ui.Signal[int]
	total        *ui.Signal[int]
	errMsg       *ui.Signal[string]
	rev          *ui.Signal[int]
	rcOpen       *ui.Signal[string]
}

type migrateState struct {
	once sync.Once
	s    *migrateSignals

	win   *mygo.Window
	step  int
	dirs  []string
	sel   string
	probe importer.Summary

	profile      importer.ProfileSummary
	relayProfile bool
	relayExtSel  map[string]*bool

	online    bool
	apiKey    string
	withFiles bool
	onlineErr string

	targetDir     string
	targetNote    string
	targetErr     string
	pickTargetDir func() (string, error)

	probing  bool
	probeErr string

	busy  bool
	stage string
	done  int
	total int

	detached        bool
	detachedAutoBib bool
	detachedJRank   bool
	detachedCited   bool
	detachedCapture bool
	detachedWebDAV  bool
	totalItems      int
	result          *importer.Result
	errMsg          string
	cancel          context.CancelFunc
	wait            chan struct{}
	focused         bool
	probeDone       func()
	rc              migReceiptState
}

func (m *migrateState) sig() *migrateSignals {
	m.once.Do(func() {
		m.s = &migrateSignals{
			step:         ui.NewSignal(m.step),
			sel:          ui.NewSignal(m.sel),
			online:       ui.NewSignal(m.online),
			apiKey:       ui.NewSignal(m.apiKey),
			withFiles:    ui.NewSignal(m.withFiles),
			onlineErr:    ui.NewSignal(m.onlineErr),
			targetDir:    ui.NewSignal(m.targetDir),
			targetNote:   ui.NewSignal(m.targetNote),
			targetErr:    ui.NewSignal(m.targetErr),
			probing:      ui.NewSignal(m.probing),
			probeErr:     ui.NewSignal(m.probeErr),
			relayProfile: ui.NewSignal(m.relayProfile),
			stage:        ui.NewSignal(m.stage),
			done:         ui.NewSignal(m.done),
			total:        ui.NewSignal(m.total),
			errMsg:       ui.NewSignal(m.errMsg),
			rev:          ui.NewSignal(0),
			rcOpen:       ui.NewSignal(m.rc.open),
		}
	})
	return m.s
}

func (m *migrateState) syncSignals() {
	ms := m.sig()
	ms.step.Set(m.step)
	ms.sel.Set(m.sel)
	ms.online.Set(m.online)
	ms.apiKey.Set(m.apiKey)
	ms.withFiles.Set(m.withFiles)
	ms.onlineErr.Set(m.onlineErr)
	ms.targetDir.Set(m.targetDir)
	ms.targetNote.Set(m.targetNote)
	ms.targetErr.Set(m.targetErr)
	ms.probing.Set(m.probing)
	ms.probeErr.Set(m.probeErr)
	ms.relayProfile.Set(m.relayProfile)
	ms.stage.Set(m.stage)
	ms.done.Set(m.done)
	ms.total.Set(m.total)
	ms.errMsg.Set(m.errMsg)
	ms.rcOpen.Set(m.rc.open)
	bumpRev(ms.rev)
}

func (m *migrateState) setProfileSummary(ps importer.ProfileSummary) {
	m.profile = ps
	m.relayProfile = ps.HasRelayData()
	m.relayExtSel = make(map[string]*bool, len(ps.Extensions))
	for _, ext := range ps.RelayableExtensions() {
		v := !ext.Skip
		m.relayExtSel[ext.ID] = &v
	}
	if m.s != nil {
		m.s.relayProfile.Set(m.relayProfile)
		bumpRev(m.s.rev)
	}
}

func (m *migrateState) relayExtPtr(id string) *bool {
	if m.relayExtSel == nil {
		m.relayExtSel = map[string]*bool{}
	}
	if p, ok := m.relayExtSel[id]; ok && p != nil {
		return p
	}
	v := true
	m.relayExtSel[id] = &v
	return &v
}

func (m *migrateState) selectedRelayExtensionIDs() []string {
	ids := []string{}
	for _, ext := range m.profile.RelayableExtensions() {
		if m.relayExtSel == nil {
			ids = append(ids, ext.ID)
			continue
		}
		if p, ok := m.relayExtSel[ext.ID]; ok && p != nil && *p {
			ids = append(ids, ext.ID)
		}
	}
	return ids
}

func (a *App) migWindowPtr() *mygo.Window {
	if a == nil {
		return nil
	}
	h := a.hostApp()
	if h == nil {
		h = a
	}
	h.mu.Lock()
	w := h.mig.win
	h.mu.Unlock()
	return w
}

func (a *App) openMigration() {
	if h := a.hostApp(); h != nil && h != a {
		h.openMigration()
		return
	}
	if w := a.migWindowPtr(); w != nil {
		w.Focus()
		return
	}
	a.mig.step = migStepSource
	a.mig.dirs = migrateDetect()
	a.mig.sel = ""
	a.mig.probe = importer.Summary{}
	a.mig.profile = importer.ProfileSummary{}
	a.mig.relayProfile = false
	a.mig.relayExtSel = nil
	a.mig.probeErr = ""
	a.mig.probing = false
	a.mig.online = false
	a.mig.apiKey = ""
	a.mig.withFiles = true
	a.mig.onlineErr = ""
	a.mig.targetDir = ""
	a.mig.targetNote = ""
	a.mig.targetErr = ""
	a.mig.errMsg = ""
	a.mig.result = nil
	a.mig.focused = false
	a.mig.totalItems = a.libraryItemCount()
	a.mig.syncSignals()
	migWin := mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("从 Zotero 迁移"),
		Width:     580,
		Height:    480,
		MinWidth:  480,
		MinHeight: 380,
		Content:   ui.View(a.migrateView),
	})
	a.mu.Lock()
	a.mig.win = migWin
	a.mu.Unlock()
	migWin.OnClosed(func() {
		a.mu.Lock()
		if a.mig.win == migWin {
			a.mig.win = nil
		}
		a.mu.Unlock()
	})
	migWin.Show()
	migWin.Focus()
	if dir := importer.NewestZoteroDir(a.mig.dirs); dir != "" {
		a.migSelect(dir)
	}
}

func (a *App) libraryItemCount() int {
	if a.st == nil {
		return 0
	}
	items, _, _, _, err := a.st.Stats()
	if err != nil {
		return 0
	}
	return items
}

func (a *App) runOnMain(f func()) {
	if mygo.App.IsReady() {
		mygo.RunOnMain(f)
		return
	}
	if w := a.windowPtr(); w != nil {
		done := make(chan struct{})
		w.Update(func() {
			f()
			close(done)
		})
		<-done
		return
	}
	if act := a.activeApp(); act != nil && act != a {
		if w := act.windowPtr(); w != nil {
			done := make(chan struct{})
			w.Update(func() {
				f()
				close(done)
			})
			<-done
			return
		}
	}
	f()
}

func (a *App) migSelect(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	a.mig.sel = dir
	a.mig.step = migStepPreview
	a.mig.probing = true
	a.mig.probeErr = ""
	a.mig.probe = importer.Summary{}
	a.mig.profile = importer.ProfileSummary{}
	a.mig.relayProfile = false
	a.mig.relayExtSel = nil
	a.mig.focused = false
	a.mig.syncSignals()
	go func() {
		sum, err := migrateProbe(dir)
		var ps importer.ProfileSummary
		if err == nil && migrateDetectProfile != nil && migrateProbeProfile != nil {
			if pdir := strings.TrimSpace(migrateDetectProfile(dir)); pdir != "" {
				if probed, perr := migrateProbeProfile(pdir); perr == nil {
					ps = probed
				}
			}
		}
		a.runOnMain(func() {
			a.mig.probing = false
			if err != nil {
				a.mig.probeErr = err.Error()
			} else {
				a.mig.probe = sum
				if ps.ProfileDir != "" {
					a.mig.setProfileSummary(ps)
				}
			}
			a.mig.syncSignals()
			if a.mig.probeDone != nil {
				a.mig.probeDone()
			}
		})
	}()
}

func (a *App) migPickFolder() {
	paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择 Zotero 数据目录"), Directory: true})
	if err != nil || len(paths) == 0 {
		return
	}
	a.migSelect(paths[0])
}

func (a *App) migTargetDir() string {
	if t := strings.TrimSpace(a.mig.targetDir); t != "" {
		return filepath.Clean(t)
	}
	return filepath.Clean(a.dir)
}

func (a *App) migUsingCustomTarget() bool {
	return strings.TrimSpace(a.mig.targetDir) != "" && !datadir.SamePath(a.mig.targetDir, a.dir)
}

func (a *App) migPickTargetFolder() {
	if a.dirFixed {
		return
	}
	var (
		dir string
		err error
	)
	if a.mig.pickTargetDir != nil {
		dir, err = a.mig.pickTargetDir()
	} else {
		var paths []string
		paths, err = a.openDialog(mygo.OpenDialogOptions{Title: tr("选择 Gotero 存储位置"), Directory: true})
		if len(paths) > 0 {
			dir = paths[0]
		}
	}
	if err != nil {
		a.mig.targetErr = err.Error()
		a.mig.syncSignals()
		return
	}
	if strings.TrimSpace(dir) == "" {
		return
	}
	a.migSetTargetDir(dir)
}

func (a *App) migSetTargetDir(dir string) {
	dir = filepath.Clean(strings.TrimSpace(dir))
	a.mig.targetErr = ""
	a.mig.targetNote = ""
	if datadir.IsRoot(dir) {
		dir = filepath.Join(dir, datadir.DefaultName)
		a.mig.targetNote = trf("不能直接使用磁盘根目录，已调整为 %s", dir)
	}
	if datadir.SamePath(dir, a.dir) {
		a.mig.targetDir = ""
		a.mig.syncSignals()
		return
	}
	if !a.mig.online && a.mig.sel != "" && (datadir.SamePath(dir, a.mig.sel) || datadir.Within(dir, a.mig.sel) || datadir.Within(a.mig.sel, dir)) {
		a.mig.targetErr = tr("Gotero 存储位置不能与 Zotero 数据目录相同或互相包含。")
		a.mig.syncSignals()
		return
	}
	if err := datadir.CheckWritable(dir); err != nil {
		a.mig.targetErr = trf("无法写入所选文件夹：%v", err)
		a.mig.syncSignals()
		return
	}
	kind, err := datadir.Inspect(dir)
	if err != nil {
		a.mig.targetErr = err.Error()
		a.mig.syncSignals()
		return
	}
	if kind == datadir.Other {
		a.mig.targetErr = tr("所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。")
		a.mig.syncSignals()
		return
	}
	a.mig.targetDir = dir
	a.mig.syncSignals()
}

func (a *App) migResetTargetDir() {
	a.mig.targetDir = ""
	a.mig.targetNote = ""
	a.mig.targetErr = ""
	a.mig.syncSignals()
}

func (a *App) migBegin() {
	if h := a.hostApp(); h != nil && h != a {
		h.migBegin()
		return
	}
	a.mig.onlineErr = ""
	a.mig.targetErr = ""
	if a.mig.online && strings.TrimSpace(a.mig.apiKey) == "" {
		a.mig.onlineErr = tr("请输入 API 密钥。")
		a.mig.syncSignals()
		return
	}
	target := a.migTargetDir()
	switching := !datadir.SamePath(target, a.dir)
	if switching {
		if !a.mig.online && a.mig.sel != "" && (datadir.SamePath(target, a.mig.sel) || datadir.Within(target, a.mig.sel) || datadir.Within(a.mig.sel, target)) {
			a.mig.targetErr = tr("Gotero 存储位置不能与 Zotero 数据目录相同或互相包含。")
			a.mig.syncSignals()
			return
		}
		kind, err := datadir.Inspect(target)
		if err != nil {
			a.mig.targetErr = err.Error()
			a.mig.syncSignals()
			return
		}
		switch kind {
		case datadir.Other:
			a.mig.targetErr = tr("所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。")
			a.mig.syncSignals()
			return
		case datadir.Library:
			a.mig.step = migStepConfirm
			a.mig.focused = false
			a.mig.syncSignals()
			return
		}
		a.migStart()
		return
	}
	a.mig.totalItems = a.libraryItemCount()
	if a.mig.totalItems > 0 {
		a.mig.step = migStepConfirm
		a.mig.focused = false
		a.mig.syncSignals()
		return
	}
	a.migStart()
}

func (a *App) migStart() {
	if h := a.hostApp(); h != nil && h != a {
		h.migStart()
		return
	}
	if a.mig.busy {
		return
	}
	if a.mig.online {
		if strings.TrimSpace(a.mig.apiKey) == "" {
			a.mig.onlineErr = tr("请输入 API 密钥。")
			a.mig.syncSignals()
			return
		}
	} else if a.mig.sel == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.mig.cancel = cancel
	a.mig.busy = true
	a.mig.step = migStepProgress
	a.mig.stage = tr("准备")
	a.mig.done, a.mig.total = 0, 1
	a.mig.errMsg = ""
	a.mig.result = nil
	a.mig.focused = false
	a.mig.wait = make(chan struct{})
	a.mig.syncSignals()
	go a.runMigration(ctx)
}

func (a *App) migCancel() {
	if h := a.hostApp(); h != nil && h != a {
		h.migCancel()
		return
	}
	if a.mig.cancel != nil {
		a.mig.cancel()
	}
}

func (a *App) runMigration(ctx context.Context) {
	empty := a.mig.totalItems == 0
	prevDir := filepath.Clean(a.dir)
	target := a.migTargetDir()
	switching := !datadir.SamePath(target, prevDir)

	res, err := a.runMigrationSource(ctx, target)
	if err == nil && switching {
		if saveErr := a.saveDataDirPath(target); saveErr != nil {
			err = saveErr
		} else {
			a.runOnMain(func() {
				a.dir = target
				a.dbg.setDataDir(a.dir)
				a.set.dataDirPending = ""
				a.set.dataDirMsg = ""
				a.syncDataDirSignals()
				if a.plugins != nil {
					if h, herr := plugin.NewHost(filepath.Join(configDir(), "plugins.toml"), filepath.Join(a.dir, "plugins")); herr == nil {
						a.plugins.Close()
						a.plugins = h
						a.plugins.OnStatus(a.setStatus)
					}
				}
			})
		}
	}
	needReopen := a.currentStore() == nil || (switching && err == nil)
	if !needReopen {
		a.runOnMain(func() { needReopen = a.mig.detached })
	}
	var reopenErr error
	if needReopen {
		reopenErr = a.reopenAfterMigration()
	}
	var aiSrcs []importer.ExternalAISource
	if err == nil && reopenErr == nil && res != nil {
		aiSrcs = detectExternalAI()
	}
	if err == nil && reopenErr == nil && res != nil && !switching && empty && res.Backup != "" {
		os.RemoveAll(res.Backup)
	}
	a.onUI(func() {
		a.mig.busy = false
		a.mig.step = migStepDone
		switch {
		case err != nil:
			a.mig.errMsg = a.migErrorText(err)
		case reopenErr != nil:
			a.mig.errMsg = tr("重新打开文库失败：") + reopenErr.Error()
		default:
			a.mig.result = res
			a.mig.rc = migReceiptState{}
			a.migOfferExternalAI(aiSrcs)
		}
		a.mig.syncSignals()
	})
	close(a.mig.wait)
}

func (a *App) runMigrationSource(ctx context.Context, target string) (*importer.Result, error) {
	progress := func(p importer.Progress) {
		stage := p.Stage
		if a.mig.online {
			stage = onlineStageLabel(stage)
		}
		a.onUI(func() {
			a.mig.stage = stage
			a.mig.done, a.mig.total = p.Done, p.Total
			ms := a.mig.sig()
			ms.stage.Set(stage)
			ms.done.Set(p.Done)
			ms.total.Set(p.Total)
		})
	}
	beforeSwap := func() error { return a.detachForMigration() }
	if a.mig.online {
		return importer.PullOnline(ctx, importer.OnlineOptions{
			APIKey:             strings.TrimSpace(a.mig.apiKey),
			BaseURL:            migrateOnlineBaseURL,
			DataDir:            target,
			WithFiles:          a.mig.withFiles,
			Replace:            true,
			PreserveLocalState: importer.Bool(true),
			BeforeSwap:         beforeSwap,
			Progress:           progress,
		})
	}
	opts := importer.MigrateOptions{
		ZoteroDir:          a.mig.sel,
		DataDir:            target,
		Replace:            true,
		PreserveLocalState: importer.Bool(true),
		Progress:           progress,
		BeforeSwap:         beforeSwap,
	}
	if a.mig.relayProfile && a.mig.profile.ProfileDir != "" {
		opts.ProfileDir = a.mig.profile.ProfileDir
		opts.RelayProfile = true
		opts.RelayExtensionIDs = a.mig.selectedRelayExtensionIDs()
	}
	return migrateRun(ctx, opts)
}

func (a *App) detachForMigration() error {
	if h := a.hostApp(); h != nil && h != a {
		return h.detachForMigration()
	}
	var ab *autobib.Runner
	var jr *jrank.Service
	var ci *citations.Service
	a.runOnMain(func() {
		a.mig.detached = true
		a.mig.detachedAutoBib = a.autobib != nil
		a.mig.detachedJRank = a.jrank != nil
		a.mig.detachedCited = a.cited != nil
		a.mig.detachedCapture = a.captureServer() != nil
		a.webdavSync.schedMu.Lock()
		a.mig.detachedWebDAV = a.webdavSync.schedStop != nil
		a.webdavSync.schedMu.Unlock()

		a.saveWindowSession()
		a.closeSecondaryWindowsForMigration()
		a.closeAllTabs()
		a.cancelFindPDF()
		a.flushNote()
		a.stopControlServer()
		a.stopConnector()
		a.stopCaptureServer()
		a.stopXPI()
		a.xpi = nil
		a.shutdownTranslate()
		ab, a.autobib = a.autobib, nil
		jr, a.jrank = a.jrank, nil
		ci, a.cited = a.cited, nil
	})
	a.stopWebDAVSync()
	if ab != nil {
		ab.Stop()
	}
	if jr != nil {
		jr.Close()
	}
	if ci != nil {
		ci.Close()
	}
	a.imp.wg.Wait()
	a.mu.Lock()
	st := a.st
	a.st = nil
	a.mu.Unlock()
	if st != nil {
		st.Close()
	}
	return nil
}

func (a *App) stopConnector() {
	if a.conn != nil {
		_ = a.conn.Close()
		a.conn = nil
	}
}

func (a *App) shutdownTranslate() {
	a.transMu.Lock()
	a.transSvc = nil
	a.transMu.Unlock()
}

func (a *App) reopenAfterMigration() error {
	if h := a.hostApp(); h != nil && h != a {
		return h.reopenAfterMigration()
	}
	st, err := store.Open(filepath.Join(a.dir, "gotero.db"))
	if err != nil {
		return err
	}
	a.mu.Lock()
	prev := a.st
	a.st = st
	a.mu.Unlock()
	if prev != nil && prev != st {
		prev.Close()
	}
	a.useAIIconDir()
	a.runOnMain(func() {
		wc := a.windows()
		wc.mu.Lock()
		needHostWin := wc.migNeedHostW
		wc.migNeedHostW = false
		wc.mu.Unlock()
		hasWin := a.windowPtr() != nil || needHostWin
		restartAutoBib := a.mig.detachedAutoBib || hasWin
		restartJRank := a.mig.detachedJRank || hasWin
		restartCited := a.mig.detachedCited || hasWin
		restartCapture := a.mig.detachedCapture || hasWin
		restartWebDAV := a.mig.detachedWebDAV || hasWin
		a.mig.detached = false
		a.mig.detachedAutoBib = false
		a.mig.detachedJRank = false
		a.mig.detachedCited = false
		a.mig.detachedCapture = false
		a.mig.detachedWebDAV = false
		a.stats = ""
		if restartJRank {
			a.startJournalRank()
		}
		if restartCited {
			a.startCitationCounts()
		}
		a.load()
		a.trReset()
		if restartAutoBib {
			a.startAutoBib()
		}
		if needHostWin {
			a.mountMainWindow(nil)
			wc.active.Store(a)
		}
		a.mountPendingWindows()
		a.mig.totalItems = a.libraryItemCount()
		if a.windowPtr() != nil {
			a.startTranslators()
			a.startConnector()
			a.startControlServer()
			a.startXPI()
		}
		if restartCapture {
			a.startCaptureServer()
		}
		if restartWebDAV {
			a.startWebDAVSync()
		}
		a.eachWindow(func(w *App) {
			if w == a {
				return
			}
			w.st = a.st
			w.jrank = a.jrank
			w.cited = a.cited
			w.autobib = a.autobib
			w.xpi = a.xpi
		})
		a.reload()
	})
	a.bg(func() { st.WarmFind() })
	return nil
}

func (a *App) cancelMigrationAndWait() {
	if h := a.hostApp(); h != nil && h != a {
		h.cancelMigrationAndWait()
		return
	}
	if a.mig.cancel != nil {
		a.mig.cancel()
	}
	if a.mig.wait == nil {
		return
	}
	select {
	case <-a.mig.wait:
	case <-time.After(15 * time.Second):
	}
}

func (a *App) migrateView() {
	a.useTheme()
	a.langScope(func() {
		ms := a.mig.sig()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
			ui.DynamicOn(ms.step.Get, func(step int) {
				switch step {
				case migStepPreview:
					a.migratePreviewView()
				case migStepConfirm:
					a.migrateConfirmView()
				case migStepProgress:
					a.migrateProgressView()
				case migStepDone:
					a.migrateDoneView()
				case migStepAI:
					a.migrateAIView()
				default:
					a.migrateSourceView()
				}
			})
		})
	})
}

func (a *App) migrateSourceView() {
	ms := a.mig.sig()
	ui.Text(tr("选择迁移来源")).Style(s.FontSize(13), s.FontWeight(s.Bold))
	ui.RadioGroup(func() {
		ui.Radio(ms.online, false, tr("本机 Zotero 数据目录")).Key("mig-source-local").OnChange(func() {
			a.mig.online = false
			a.mig.onlineErr = ""
			ms.onlineErr.Set("")
		})
		ui.Radio(ms.online, true, tr("从 zotero.org 在线读取一次")).Key("mig-source-online").OnChange(func() {
			a.mig.online = true
			a.mig.onlineErr = ""
			ms.onlineErr.Set("")
		})
	}).Key("mig-source-group").Style(s.Direction(s.Horizontal), s.Gap(spaceInset)).Label(tr("迁移来源"))

	ui.Show(ms.online, func() {
		a.migrateOnlineSource()
	}, func() {
		ui.DynamicOn(ms.rev.Get, func(int) {
			if len(a.mig.dirs) == 0 {
				ui.Text(tr("这台电脑上没找到 Zotero 文库。放在别的地方的话点「选择文件夹」，或者从 zotero.org 读取一次。")).
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
			ui.ScrollView().Key("mig-dirs-scroll").Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight)).Children(func() {
					for _, dir := range a.mig.dirs {
						dir := dir
						ui.ButtonBase().Key("mig-dir:"+dir).
							Style(s.Padding(spaceGroup, spaceGroup), s.Radius(5), hoverFade(s.Background(s.Palette.SurfaceHover))).
							Label(dir).
							OnClick(func() { a.migSelect(dir) }).
							Children(func() {
								ui.Text(dir).Style(s.FontSize(12), s.SingleLine(true)).Selectable()
							})
					}
				})
			})
		})
		ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
			ui.Button(tr("选择文件夹…")).Key("mig-pick-folder").OnClick(a.migPickFolder)
			ui.Button(tr("取消")).Key("mig-source-cancel").OnClick(a.closeMigration)
		})
	})
}

func (a *App) migratePreviewView() {
	ms := a.mig.sig()
	home, _ := os.UserHomeDir()
	ui.Text(tr("找到你的 Zotero 文库")).Style(s.FontSize(13), s.FontWeight(s.Bold))
	ui.Text(func() string { return displayDataDirPath(ms.sel.Get(), home) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))

	ui.DynamicOn(func() int {
		if ms.probing.Get() {
			return 0
		}
		if ms.probeErr.Get() != "" {
			return 1
		}
		ms.rev.Get()
		return 2
	}, func(state int) {
		switch state {
		case 0:
			ui.ProgressBar(-1.0).Label(tr("正在读取"))
			ui.Text(tr("正在读取…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
		case 1:
			ui.Text(ms.probeErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).Selectable()
			ui.Spacer()
		default:
			ui.ScrollView().Key("mig-preview-scroll").Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Gap(spacePair)).Children(func() {
					sum := a.mig.probe
					rows := [][2]string{
						{tr("条目"), fmt.Sprint(sum.Items)},
						{tr("附件"), fmt.Sprint(sum.Attachments)},
						{tr("笔记"), fmt.Sprint(sum.Notes)},
						{tr("批注"), fmt.Sprint(sum.Annotations)},
						{tr("分类"), fmt.Sprint(sum.Collections)},
						{tr("附件总大小"), formatBytes(sum.StorageSize)},
					}
					ui.Column().Style(s.Gap(spaceTight)).Children(func() {
						for _, row := range rows {
							ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
								ui.Text(row[0]).Style(s.FontSize(12), s.Width(116))
								ui.Text(row[1]).Style(s.FontSize(12))
							})
						}
					})
					ui.Text(tr("只是复制一份过来，原来的 Zotero 不会被改。")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					a.migrateTargetRow("preview")
					if a.mig.profile.HasRelayData() {
						a.migrateProfileRelaySection("preview")
					}
				})
			})
		}
	})

	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button(tr("换一个来源")).Key("mig-preview-back").OnClick(func() {
			a.mig.step = migStepSource
			ms.step.Set(migStepSource)
		})
		ui.PrimaryButton(tr("开始迁移")).Key("mig-preview-start").
			Disabled(func() bool { return ms.probing.Get() || ms.probeErr.Get() != "" }).
			OnClick(a.migBegin)
	})
}

func (a *App) migrateTargetRow(scope string) {
	ms := a.mig.sig()
	home, _ := os.UserHomeDir()
	pathDesc := func() string {
		_ = ms.targetDir.Get()
		desc := displayDataDirPath(a.migTargetDir(), home)
		if a.dirFixed {
			desc += " · " + tr("已由 GOTERO_DATA 环境变量指定")
		}
		return desc
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair), s.Radius(6), s.Background(s.Palette.Surface), s.Gap(spaceTight)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(tr("Gotero 存储位置")).Style(s.FontSize(12), s.FontWeight(s.Bold))
				ui.Text(pathDesc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Selectable()
			})
			ui.Show(func() bool {
				_ = ms.targetDir.Get()
				return a.migUsingCustomTarget() && !a.dirFixed
			}, func() {
				ui.Button(tr("恢复当前")).Key("mig-target-reset-" + scope).OnClick(a.migResetTargetDir)
			})
			ui.Button(tr("更改…")).Key("mig-target-pick-" + scope).Disabled(a.dirFixed).OnClick(a.migPickTargetFolder)
		})
		ui.Show(func() bool { return ms.targetNote.Get() != "" }, func() {
			ui.Text(ms.targetNote).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		ui.Show(func() bool { return ms.targetErr.Get() != "" }, func() {
			ui.Text(ms.targetErr).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) migrateConfirmView() {
	ms := a.mig.sig()
	home, _ := os.UserHomeDir()
	ui.Text(tr("确认迁移")).Style(s.FontSize(13), s.FontWeight(s.Bold))
	ui.ScrollView().Key("mig-confirm-scroll").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
			ui.Text(func() string {
				ms.rev.Get()
				_ = ms.targetDir.Get()
				if a.migUsingCustomTarget() {
					return tr("所选存储位置已有 Gotero 文库，会被整体替换，并自动切换到该位置。")
				}
				return trf("当前文库有 %d 个条目，会被整体替换。", a.mig.totalItems)
			}).Style(s.FontSize(12))
			ui.Text(func() string {
				ms.rev.Get()
				_ = ms.targetDir.Get()
				if a.migUsingCustomTarget() {
					return tr("若目标文库已有设置与插件，迁移时会自动保留（旧文库也会留一份备份）。")
				}
				return tr("若当前文库已有设置与插件，迁移时会自动保留（旧文库也会留一份备份）。")
			}).Style(s.FontSize(12))
			ui.Text(func() string {
				_ = ms.targetDir.Get()
				return trf("旧数据保留在 %s.before-migration-<时间>（在所在文件夹里）。", filepath.Base(a.migTargetDir()))
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Text(func() string {
				_ = ms.targetDir.Get()
				return displayDataDirPath(filepath.Dir(a.migTargetDir()), home)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Selectable()
			ui.Show(func() bool {
				ms.rev.Get()
				return !ms.online.Get() && a.mig.profile.HasRelayData()
			}, func() {
				a.migrateProfileRelaySection("confirm")
			})
		})
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button(tr("取消")).Key("mig-confirm-cancel").AutoFocus().OnClick(func() {
			if a.mig.online {
				a.mig.step = migStepSource
			} else {
				a.mig.step = migStepPreview
			}
			ms.step.Set(a.mig.step)
		})
		ui.PrimaryButton(tr("确认迁移")).Key("mig-confirm-ok").Label(tr("确认并开始迁移")).OnClick(a.migStart)
	})
}

func (a *App) migrateProfileRelaySection(scope string) {
	ms := a.mig.sig()
	relayable := a.mig.profile.RelayableExtensions()
	builtins := a.mig.profile.BuiltinExtensions()
	ui.Column().Style(s.Padding(spacePair), s.Radius(6), s.Background(s.Palette.Surface), s.Gap(spaceGroup)).Children(func() {
		ui.Checkbox(ms.relayProfile, tr("同时接力本机 Zotero 插件与偏好设置")).Key("mig-relay-profile-" + scope).OnChange(func() {
			a.mig.relayProfile = ms.relayProfile.Peek()
		})
		ui.Show(ms.relayProfile, func() {
			if len(a.mig.profile.MappedPrefs) > 0 {
				ui.Text(tr("偏好设置：")+summarizeRelayedPrefs(a.mig.profile.MappedPrefs)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			if len(relayable) > 0 {
				ui.Text(trf("可接力插件（%d 个）：", len(relayable))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Column().Style(s.Gap(spaceTight)).Children(func() {
					for _, ext := range relayable {
						ext := ext
						label := ext.Name
						if ext.PrefCount > 0 {
							label = trf("%s（含 %d 项插件偏好）", ext.Name, ext.PrefCount)
						}
						if ext.Skip && ext.SkipReason != "" {
							label = trf("%s（%s）", ext.Name, tr(ext.SkipReason))
						}
						ptr := a.mig.relayExtPtr(ext.ID)
						sig := ui.NewSignal(*ptr)
						ui.Checkbox(sig, label).Key("mig-relay-ext-" + scope + ":" + ext.ID).OnChange(func() {
							*ptr = sig.Peek()
						})
					}
				})
			}
			if len(builtins) > 0 {
				names := make([]string, 0, len(builtins))
				for _, ext := range builtins {
					names = append(names, ext.Name)
				}
				ui.Text(tr("Gotero 已内置，数据直接迁过来，不用再装这些插件：")+strings.Join(names, tr("、"))).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		}, func() {
			ui.Text(trf("已检测到 %d 项偏好设置、%d 个可接力插件（只读读取，不会改动原 Zotero 目录）。",
				len(a.mig.profile.MappedPrefs), len(relayable))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func translateRelayedPrefLabel(lbl string) string {
	switch {
	case strings.HasPrefix(lbl, "默认翻译服务："):
		return tr("默认翻译服务：") + tr(strings.TrimPrefix(lbl, "默认翻译服务："))
	case strings.HasPrefix(lbl, "翻译目标语言："):
		return tr("翻译目标语言：") + tr(strings.TrimPrefix(lbl, "翻译目标语言："))
	}
	return tr(lbl)
}

func summarizeRelayedPrefs(prefs []importer.RelayedPref) string {
	const maxShow = 4
	labels := make([]string, 0, min(len(prefs), maxShow))
	seen := map[string]bool{}
	total := 0
	for _, p := range prefs {
		lbl := strings.TrimSpace(p.Label)
		if lbl == "" || seen[lbl] {
			continue
		}
		seen[lbl] = true
		total++
		if len(labels) < maxShow {
			labels = append(labels, translateRelayedPrefLabel(lbl))
		}
	}
	if total == 0 {
		return ""
	}
	if total > maxShow {
		return trf("%s 等 %d 项", strings.Join(labels, tr("、")), total)
	}
	return strings.Join(labels, tr("、"))
}

func (a *App) migrateProgressView() {
	ms := a.mig.sig()
	ui.Text(tr("正在迁移")).Style(s.FontSize(13), s.FontWeight(s.Bold))
	ui.ProgressBar(func() float64 {
		tot := ms.total.Get()
		if tot > 0 {
			return float64(ms.done.Get()) / float64(tot)
		}
		return -1.0
	}).Label(tr("迁移进度"))
	ui.Text(func() string {
		stage := ms.stage.Get()
		if stage == "" {
			stage = tr("准备")
		} else {
			stage = tr(stage)
		}
		return fmt.Sprintf("%s %d/%d", stage, ms.done.Get(), ms.total.Get())
	}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
		ui.Button(tr("取消")).Key("mig-progress-cancel").OnClick(a.migCancel)
	})
}

func (a *App) migrateDoneView() {
	ms := a.mig.sig()
	ui.DynamicOn(ms.rev.Get, func(int) {
		if a.mig.errMsg != "" {
			ui.Text(tr("迁移失败")).Style(s.FontSize(13), s.FontWeight(s.Bold))
			ui.Text(a.mig.errMsg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)).Selectable()
			ui.Spacer()
		} else {
			res := a.mig.result
			ui.ScrollView().Key("mig-done-scroll").Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
					ui.Text(tr("迁移完成")).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.3))
					if res == nil {
						return
					}
					ui.Text(trf("已导入 %d 个条目，%d 个附件复制失败。", res.Items, res.CloneFailed)).
						Style(s.FontSize(12.5), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted))
					muted := func(str string) {
						ui.Text(str).Style(s.FontSize(11.5), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
					}
					if res.PreservedPrefs > 0 || res.PreservedExtensions > 0 {
						muted(trf("已保留当前文库原有设置与插件（%d 项偏好设置、%d 个插件）。", res.PreservedPrefs, res.PreservedExtensions))
					}
					if res.RelayedPrefs > 0 || res.RelayedExtensions > 0 || res.RelayedPluginPrefs > 0 {
						muted(trf("已接力 Zotero 偏好与插件（%d 项偏好设置、%d 个插件）。", res.RelayedPrefs+res.RelayedPluginPrefs, res.RelayedExtensions))
					}
					if res.ImportedReadTime > 0 || res.ImportedProgress > 0 {
						muted(trf("已迁移阅读记录（%d 条阅读热力图、%d 条阅读进度）。", res.ImportedReadTime, res.ImportedProgress))
					}
					if res.Notice != "" {
						muted(res.Notice)
					}
					a.migReceiptCard(res.Receipts)
				})
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			if res := a.mig.result; res != nil && res.Backup != "" && a.mig.errMsg == "" {
				ui.Text(tr("备份：")+res.Backup).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1)).Selectable()
			}
			ui.Spacer()
			ui.PrimaryButton(tr("完成")).Key("mig-done-ok").OnClick(a.closeMigration)
		})
	})
}

func (a *App) closeMigration() {
	if h := a.hostApp(); h != nil && h != a {
		h.closeMigration()
		return
	}
	a.mu.Lock()
	w := a.mig.win
	a.mig.win = nil
	a.mu.Unlock()
	if w != nil {
		w.Close()
	}
	a.mig.apiKey = ""
	a.mig.withFiles = true
	a.mig.online = false
	a.mig.onlineErr = ""
	a.mig.profile = importer.ProfileSummary{}
	a.mig.relayProfile = false
	a.mig.relayExtSel = nil
	a.mig.syncSignals()
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	for _, u := range units {
		f /= unit
		if f < unit {
			return fmt.Sprintf("%.1f %s", f, u)
		}
	}
	return fmt.Sprintf("%.1f PB", f/unit)
}
