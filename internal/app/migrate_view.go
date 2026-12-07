package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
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

type migrateState struct {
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
	result     *importer.Result
	errMsg     string
	cancel     context.CancelFunc
	wait       chan struct{}
	focused    bool
	probeDone  func()
	rc         migReceiptState
}

func (m *migrateState) setProfileSummary(ps importer.ProfileSummary) {
	m.profile = ps
	m.relayProfile = ps.HasRelayData()
	m.relayExtSel = make(map[string]*bool, len(ps.Extensions))
	for _, ext := range ps.RelayableExtensions() {
		v := !ext.Skip
		m.relayExtSel[ext.ID] = &v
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

func (a *App) openMigration() {
	if a.mig.win != nil {
		a.mig.win.Focus()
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
	a.mig.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("从 Zotero 迁移"),
		Width:     580,
		Height:    480,
		MinWidth:  480,
		MinHeight: 380,
		Content:   ui.View(a.migrateView),
	})
	a.mig.win.OnClosed(func() { a.mig.win = nil })
	a.mig.win.Show()
	a.mig.win.Focus()
	if dir := importer.NewestZoteroDir(a.mig.dirs); dir != "" {
		a.migSelect(dir)
	}
}

func (a *App) migInvalidate() {
	if a.mig.win != nil {
		a.mig.win.Invalidate()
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
	if a.win == nil {
		f()
		return
	}
	done := make(chan struct{})
	a.win.Update(func() {
		f()
		close(done)
	})
	<-done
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
	a.migInvalidate()
	go func() {
		s, err := migrateProbe(dir)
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
				a.mig.probe = s
				if ps.ProfileDir != "" {
					a.mig.setProfileSummary(ps)
				}
			}
			if a.mig.probeDone != nil {
				a.mig.probeDone()
			}
			a.migInvalidate()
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
		a.migInvalidate()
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
		a.migInvalidate()
		return
	}
	if !a.mig.online && a.mig.sel != "" && (datadir.SamePath(dir, a.mig.sel) || datadir.Within(dir, a.mig.sel) || datadir.Within(a.mig.sel, dir)) {
		a.mig.targetErr = tr("Gotero 存储位置不能与 Zotero 数据目录相同或互相包含。")
		a.migInvalidate()
		return
	}
	if err := datadir.CheckWritable(dir); err != nil {
		a.mig.targetErr = trf("无法写入所选文件夹：%v", err)
		a.migInvalidate()
		return
	}
	kind, err := datadir.Inspect(dir)
	if err != nil {
		a.mig.targetErr = err.Error()
		a.migInvalidate()
		return
	}
	if kind == datadir.Other {
		a.mig.targetErr = tr("所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。")
		a.migInvalidate()
		return
	}
	a.mig.targetDir = dir
	a.migInvalidate()
}

func (a *App) migResetTargetDir() {
	a.mig.targetDir = ""
	a.mig.targetNote = ""
	a.mig.targetErr = ""
	a.migInvalidate()
}

func (a *App) migBegin() {
	a.mig.onlineErr = ""
	a.mig.targetErr = ""
	if a.mig.online && strings.TrimSpace(a.mig.apiKey) == "" {
		a.mig.onlineErr = tr("请输入 API 密钥。")
		a.migInvalidate()
		return
	}
	target := a.migTargetDir()
	switching := !datadir.SamePath(target, a.dir)
	if switching {
		if !a.mig.online && a.mig.sel != "" && (datadir.SamePath(target, a.mig.sel) || datadir.Within(target, a.mig.sel) || datadir.Within(a.mig.sel, target)) {
			a.mig.targetErr = tr("Gotero 存储位置不能与 Zotero 数据目录相同或互相包含。")
			a.migInvalidate()
			return
		}
		kind, err := datadir.Inspect(target)
		if err != nil {
			a.mig.targetErr = err.Error()
			a.migInvalidate()
			return
		}
		switch kind {
		case datadir.Other:
			a.mig.targetErr = tr("所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。")
			a.migInvalidate()
			return
		case datadir.Library:
			a.mig.step = migStepConfirm
			a.mig.focused = false
			a.migInvalidate()
			return
		}
		a.migStart()
		return
	}
	a.mig.totalItems = a.libraryItemCount()
	if a.mig.totalItems > 0 {
		a.mig.step = migStepConfirm
		a.mig.focused = false
		a.migInvalidate()
		return
	}
	a.migStart()
}

func (a *App) migStart() {
	if a.mig.busy {
		return
	}
	if a.mig.online {
		if strings.TrimSpace(a.mig.apiKey) == "" {
			a.mig.onlineErr = tr("请输入 API 密钥。")
			a.migInvalidate()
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
	a.migInvalidate()
	go a.runMigration(ctx)
}

func (a *App) migCancel() {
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
	a.runOnMain(func() {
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
		a.migInvalidate()
	})
	close(a.mig.wait)
}

func (a *App) runMigrationSource(ctx context.Context, target string) (*importer.Result, error) {
	progress := func(p importer.Progress) {
		stage := p.Stage
		if a.mig.online {
			stage = onlineStageLabel(stage)
		}
		a.runOnMain(func() {
			a.mig.stage = stage
			a.mig.done, a.mig.total = p.Done, p.Total
			a.migInvalidate()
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
		a.migInvalidate()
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
		restartAutoBib := a.mig.detachedAutoBib || a.win != nil
		restartJRank := a.mig.detachedJRank || a.win != nil
		restartCited := a.mig.detachedCited || a.win != nil
		restartCapture := a.mig.detachedCapture || a.win != nil
		restartWebDAV := a.mig.detachedWebDAV || a.win != nil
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
		a.mig.totalItems = a.libraryItemCount()
		if a.win != nil {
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
		a.reload()
	})
	a.bg(func() { st.WarmFind() })
	return nil
}

func (a *App) cancelMigrationAndWait() {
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

func (a *App) migrateView(c *ui.Context) {
	ui.Column(c).Fill().Padding(18).Gap(12).Children(func() {
		switch a.mig.step {
		case migStepPreview:
			a.migratePreviewView(c)
		case migStepConfirm:
			a.migrateConfirmView(c)
		case migStepProgress:
			a.migrateProgressView(c)
		case migStepDone:
			a.migrateDoneView(c)
		case migStepAI:
			a.migrateAIView(c)
		default:
			a.migrateSourceView(c)
		}
	})
}

func (a *App) migrateSourceView(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, tr("选择迁移来源")).FontSize(13).Bold()
	if ui.RadioGroup(c.Key("mig-source-group"), func() {
		ui.Radio(c.Key("mig-source-local"), &a.mig.online, false, tr("本机 Zotero 数据目录"))
		ui.Radio(c.Key("mig-source-online"), &a.mig.online, true, tr("从 zotero.org 在线读取一次"))
	}).Row().Gap(16).Label(tr("迁移来源")).Changed() {
		a.mig.onlineErr = ""
		a.migInvalidate()
	}
	if a.mig.online {
		a.migrateOnlineSource(c)
		return
	}
	if len(a.mig.dirs) == 0 {
		ui.Text(c, tr("这台电脑上没找到 Zotero 文库。放在别的地方的话点「选择文件夹」，或者从 zotero.org 读取一次。")).FontSize(12).TextColor(t.TextMuted)
	}
	ui.Scroll(c.Key("mig-dirs-scroll")).Grow(1).Children(func() {
		ui.Column(c).Gap(2).Children(func() {
			for _, dir := range a.mig.dirs {
				b := ui.ButtonBase(c.Key("mig-dir:"+dir)).Padding(6, 8).Radius(5).Label(dir)
				hovered := b.Hovered()
				if hovered {
					b.Background(t.SurfaceHover)
				}
				hoverFade(b, hovered)
				b.Children(func() {
					ui.Text(c, dir).FontSize(12).SingleLine().Selectable()
				})
				if b.Clicked() {
					a.migSelect(dir)
				}
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c.Key("mig-pick-folder"), tr("选择文件夹…")).Clicked() {
			a.migPickFolder()
		}
		if ui.Button(c.Key("mig-source-cancel"), tr("取消")).Clicked() {
			a.closeMigration()
		}
	})
}

func (a *App) migratePreviewView(c *ui.Context) {
	t := c.Theme()
	home, _ := os.UserHomeDir()
	ui.Text(c, tr("找到你的 Zotero 文库")).FontSize(13).Bold()
	ui.Text(c, displayDataDirPath(a.mig.sel, home)).FontSize(11).TextColor(t.TextMuted).SingleLine()
	switch {
	case a.mig.probing:
		ui.Progress(c, -1).Label(tr("正在读取"))
		ui.Text(c, tr("正在读取…")).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
	case a.mig.probeErr != "":
		ui.Text(c, a.mig.probeErr).FontSize(12).TextColor(t.Danger).Selectable()
		ui.Spacer(c)
	default:
		ui.Scroll(c.Key("mig-preview-scroll")).Grow(1).Children(func() {
			ui.Column(c).Gap(10).Children(func() {
				s := a.mig.probe
				rows := [][2]string{
					{tr("条目"), fmt.Sprint(s.Items)},
					{tr("附件"), fmt.Sprint(s.Attachments)},
					{tr("笔记"), fmt.Sprint(s.Notes)},
					{tr("批注"), fmt.Sprint(s.Annotations)},
					{tr("分类"), fmt.Sprint(s.Collections)},
					{tr("附件总大小"), formatBytes(s.StorageSize)},
				}
				ui.Column(c).Gap(4).Children(func() {
					for _, row := range rows {
						ui.Row(c).Gap(8).Children(func() {
							ui.Text(c, row[0]).FontSize(12).Width(116)
							ui.Text(c, row[1]).FontSize(12)
						})
					}
				})
				ui.Text(c, tr("只是复制一份过来，原来的 Zotero 不会被改。")).FontSize(11).TextColor(t.TextMuted)
				a.migrateTargetRow(c, "preview")
				if a.mig.profile.HasRelayData() {
					a.migrateProfileRelaySection(c, "preview")
				}
			})
		})
	}
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c.Key("mig-preview-back"), tr("换一个来源")).Clicked() {
			a.mig.step = migStepSource
			a.migInvalidate()
		}
		ready := !a.mig.probing && a.mig.probeErr == ""
		if ui.PrimaryButton(c.Key("mig-preview-start"), tr("开始迁移")).Disabled(!ready).Clicked() {
			a.migBegin()
		}
	})
}

func (a *App) migrateTargetRow(c *ui.Context, scope string) {
	t := c.Theme()
	home, _ := os.UserHomeDir()
	target := a.migTargetDir()
	ui.Column(c).FillWidth().Padding(10).Radius(6).Background(t.Surface).Gap(4).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, tr("Gotero 存储位置")).FontSize(12).Bold()
				pathDesc := displayDataDirPath(target, home)
				if a.dirFixed {
					pathDesc += " · " + tr("已由 GOTERO_DATA 环境变量指定")
				}
				ui.Text(c, pathDesc).FontSize(11).TextColor(t.TextMuted).SingleLine().Selectable()
			})
			if a.migUsingCustomTarget() && !a.dirFixed {
				if ui.Button(c.Key("mig-target-reset-"+scope), tr("恢复当前")).Clicked() {
					a.migResetTargetDir()
				}
			}
			if ui.Button(c.Key("mig-target-pick-"+scope), tr("更改…")).Disabled(a.dirFixed).Clicked() {
				a.migPickTargetFolder()
			}
		})
		if a.mig.targetNote != "" {
			ui.Text(c, a.mig.targetNote).FontSize(11).TextColor(t.TextMuted)
		}
		if a.mig.targetErr != "" {
			ui.Text(c, a.mig.targetErr).FontSize(11).TextColor(t.Danger)
		}
	})
}

func (a *App) migrateConfirmView(c *ui.Context) {
	t := c.Theme()
	home, _ := os.UserHomeDir()
	target := a.migTargetDir()
	switching := a.migUsingCustomTarget()
	ui.Text(c, tr("确认迁移")).FontSize(13).Bold()
	ui.Scroll(c.Key("mig-confirm-scroll")).Grow(1).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			if switching {
				ui.Text(c, tr("所选存储位置已有 Gotero 文库，会被整体替换，并自动切换到该位置。")).FontSize(12)
				ui.Text(c, tr("若目标文库已有设置与插件，迁移时会自动保留（旧文库也会留一份备份）。")).FontSize(12)
			} else {
				ui.Text(c, trf("当前文库有 %d 个条目，会被整体替换。", a.mig.totalItems)).FontSize(12)
				ui.Text(c, tr("若当前文库已有设置与插件，迁移时会自动保留（旧文库也会留一份备份）。")).FontSize(12)
			}
			ui.Text(c, trf("旧数据保留在 %s.before-migration-<时间>（在所在文件夹里）。", filepath.Base(target))).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, displayDataDirPath(filepath.Dir(target), home)).FontSize(11).TextColor(t.TextMuted).SingleLine().Selectable()
			if !a.mig.online && a.mig.profile.HasRelayData() {
				a.migrateProfileRelaySection(c, "confirm")
			}
		})
	})
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		cancel := ui.Button(c.Key("mig-confirm-cancel"), tr("取消"))
		if !a.mig.focused {
			a.mig.focused = true
			cancel.Focus()
		}
		if cancel.Clicked() {
			if a.mig.online {
				a.mig.step = migStepSource
			} else {
				a.mig.step = migStepPreview
			}
			a.migInvalidate()
		}
		if ui.PrimaryButton(c.Key("mig-confirm-ok"), tr("确认迁移")).Label(tr("确认并开始迁移")).Clicked() {
			a.migStart()
		}
	})
}

func (a *App) migrateProfileRelaySection(c *ui.Context, scope string) {
	t := c.Theme()
	ui.Column(c).Padding(10).Radius(6).Background(t.Surface).Gap(6).Children(func() {
		if ui.Checkbox(c.Key("mig-relay-profile-"+scope), &a.mig.relayProfile, tr("同时接力本机 Zotero 插件与偏好设置")).Changed() {
			a.migInvalidate()
		}
		relayable := a.mig.profile.RelayableExtensions()
		builtins := a.mig.profile.BuiltinExtensions()
		if !a.mig.relayProfile {
			ui.Text(c, trf("已检测到 %d 项偏好设置、%d 个可接力插件（只读读取，不会改动原 Zotero 目录）。",
				len(a.mig.profile.MappedPrefs), len(relayable))).FontSize(11).TextColor(t.TextMuted)
			return
		}
		if len(a.mig.profile.MappedPrefs) > 0 {
			ui.Text(c, tr("偏好设置：")+summarizeRelayedPrefs(a.mig.profile.MappedPrefs)).FontSize(11).TextColor(t.TextMuted)
		}
		if len(relayable) > 0 {
			ui.Text(c, trf("可接力插件（%d 个）：", len(relayable))).FontSize(11).TextColor(t.TextMuted)
			ui.Column(c).Gap(4).Children(func() {
				for _, ext := range relayable {
					label := ext.Name
					if ext.PrefCount > 0 {
						label = trf("%s（含 %d 项插件偏好）", ext.Name, ext.PrefCount)
					}
					if ext.Skip && ext.SkipReason != "" {
						label = trf("%s（%s）", ext.Name, tr(ext.SkipReason))
					}
					if ui.Checkbox(c.Key("mig-relay-ext-"+scope+":"+ext.ID), a.mig.relayExtPtr(ext.ID), label).Changed() {
						a.migInvalidate()
					}
				}
			})
		}
		if len(builtins) > 0 {
			names := make([]string, 0, len(builtins))
			for _, ext := range builtins {
				names = append(names, ext.Name)
			}
			ui.Text(c, tr("Gotero 已内置，数据直接迁过来，不用再装这些插件：")+strings.Join(names, tr("、"))).FontSize(11).TextColor(t.TextMuted)
		}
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

func (a *App) migrateProgressView(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, tr("正在迁移")).FontSize(13).Bold()
	stage := a.mig.stage
	if stage == "" {
		stage = tr("准备")
	} else {
		stage = tr(stage)
	}
	value := -1.0
	if a.mig.total > 0 {
		value = float64(a.mig.done) / float64(a.mig.total)
	}
	ui.Progress(c, value).Label(tr("迁移进度"))
	ui.Text(c, fmt.Sprintf("%s %d/%d", stage, a.mig.done, a.mig.total)).FontSize(12).TextColor(t.TextMuted)
	ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
		if ui.Button(c.Key("mig-progress-cancel"), tr("取消")).Clicked() {
			a.migCancel()
		}
	})
}

func (a *App) migrateDoneView(c *ui.Context) {
	t := c.Theme()
	if a.mig.errMsg != "" {
		ui.Text(c, tr("迁移失败")).FontSize(13).Bold()
		ui.Text(c, a.mig.errMsg).FontSize(12).TextColor(t.Danger).Selectable()
		ui.Spacer(c)
	} else {
		res := a.mig.result
		ui.Scroll(c.Key("mig-done-scroll")).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, tr("迁移完成")).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.3)
				if res == nil {
					return
				}
				ui.Text(c, trf("已导入 %d 个条目，%d 个附件复制失败。", res.Items, res.CloneFailed)).FontSize(12.5).LineHeight(1.5).TextColor(t.TextMuted)
				muted := func(s string) { ui.Text(c, s).FontSize(11.5).LineHeight(1.45).TextColor(t.TextMuted) }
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
				a.migReceiptCard(c, res.Receipts)
			})
		})
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		if res := a.mig.result; res != nil && res.Backup != "" && a.mig.errMsg == "" {
			ui.Text(c, tr("备份：")+res.Backup).FontSize(11).TextColor(t.TextMuted).SingleLine().Selectable().Shrink(1)
		}
		ui.Spacer(c)
		if ui.PrimaryButton(c.Key("mig-done-ok"), tr("完成")).Clicked() {
			a.closeMigration()
		}
	})
}

func (a *App) closeMigration() {
	if w := a.mig.win; w != nil {
		a.mig.win = nil
		w.Close()
	}
	a.mig.apiKey = ""
	a.mig.withFiles = true
	a.mig.online = false
	a.mig.onlineErr = ""
	a.mig.profile = importer.ProfileSummary{}
	a.mig.relayProfile = false
	a.mig.relayExtSel = nil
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
