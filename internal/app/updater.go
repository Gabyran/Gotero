package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/store"
)

// 更新模块偏好键（存放在 store.Store prefs 表中）。
const (
	prefUpdatesAutoCheck      = "updates.autoCheck"
	prefUpdatesAutoDownload   = "updates.autoDownload"
	prefUpdatesPrereleases    = "updates.prereleases"
	prefUpdatesLastCheckedAt  = "updates.lastCheckedAt"
	prefUpdatesSkippedVersion = "updates.skippedVersion"
	prefUpdatesSnoozeUntil    = "updates.snoozeUntil"
	prefUpdatesSnoozedVersion = "updates.snoozedVersion"
)

// updateSnoozeDuration 参考 Magpie：点击胶囊 × 或「3 天后再提醒」暂缓提醒 3 天。
const updateSnoozeDuration = 72 * time.Hour

// 启动后首次检查延迟、常规自动轮询间隔、休眠唤醒兜底心跳与单次检查/下载超时。
const (
	updateAutoCheckInitialDelay = 5 * time.Second
	updateAutoCheckInterval     = 2 * time.Hour
	updateAutoCheckHeartbeat    = 10 * time.Minute
	updateCheckTimeout          = 45 * time.Second
	updateInstallTimeout        = 10 * time.Minute
)

// updateStatus 表示自动更新状态机的当前阶段。
type updateStatus string

const (
	updateIdle            updateStatus = "idle"
	updateChecking        updateStatus = "checking"
	updateUpToDate        updateStatus = "upToDate"
	updateAvailable       updateStatus = "available"
	updateDownloading     updateStatus = "downloading"
	updateReadyToRelaunch updateStatus = "readyToRelaunch"
	updateError           updateStatus = "error"
	updateUnconfigured    updateStatus = "unconfigured"
)

// updateCandidate 描述从更新源检查到的可安装版本。
type updateCandidate struct {
	Version string
	Notes   string
	Date    time.Time
	Install func(ctx context.Context, progress func(downloaded, total int64)) error
}

// updateBackend 抽象底层更新检查、安装与重启能力。
// 默认实现对接 mygo v0.8.3 的 mygo.Updater 与 mygo.App.Relaunch；
// 单元测试可注入 mock 实现，覆盖各类状态与交互场景。
type updateBackend interface {
	Enabled() bool
	Prereleases() bool
	SetPrereleases(on bool)
	SetSource(s mygo.UpdateSource)
	Check(ctx context.Context) (*updateCandidate, error)
	Relaunch()
}

// mygoUpdateBackend 为生产环境默认的签名自动更新后端。
// 启用方式：通过 `go tool mygo keygen` 生成签名密钥对，将公钥填入 mygo.json 的
// `updates.publicKey` 并配置公开下载源（`updates.url` 或公开仓库 `updates.github`），
// 私钥仅保存在 CI Secrets（MYGO_UPDATER_PRIVATE_KEY）中。
type mygoUpdateBackend struct{}

func (mygoUpdateBackend) Enabled() bool {
	return mygo.Updater.Enabled()
}

func (mygoUpdateBackend) Prereleases() bool {
	return mygo.Updater.Prereleases()
}

func (mygoUpdateBackend) SetPrereleases(on bool) {
	mygo.Updater.SetPrereleases(on)
}

func (mygoUpdateBackend) SetSource(s mygo.UpdateSource) {
	mygo.Updater.SetSource(s)
}

func (mygoUpdateBackend) Check(ctx context.Context) (*updateCandidate, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	if up == nil {
		return nil, nil
	}
	return &updateCandidate{
		Version: up.Version,
		Notes:   up.Notes,
		Date:    up.Date,
		Install: up.Install,
	}, nil
}

func (mygoUpdateBackend) Relaunch() {
	mygo.App.Relaunch()
}

// updateSnapshot 为线程安全的 UI 只读快照。
type updateSnapshot struct {
	Status           updateStatus
	AvailableVersion string
	ReleaseNotes     string
	ReleaseDate      time.Time
	Progress         int
	DownloadedBytes  int64
	TotalBytes       int64
	ErrorMessage     string
	LastCheckedAt    string
	AutoCheck        bool
	AutoDownload     bool
	Prereleases      bool
	Enabled          bool
	HasCandidate     bool
	SkippedVersion   string
	SnoozeUntil      time.Time
	ModalOpen        bool
	PillVisible      bool
}

// updaterManager 管理更新检查、下载安装、重启触发与偏好持久化。
type updaterManager struct {
	mu          sync.Mutex
	st          *store.Store
	backend     updateBackend
	notify      func()
	onOpenAbout func()
	now         func() time.Time

	status                    updateStatus
	candidate                 *updateCandidate
	progress                  int
	downloaded                int64
	total                     int64
	errMsg                    string
	autoCheck                 bool
	autoDownload              bool
	prereleases               bool
	lastCheckedAt             string
	skippedVersion            string
	snoozeUntil               time.Time
	snoozedVersion            string
	modalOpen                 bool
	uiModalOpen               bool // UI 线程独占的稳定指针，供 marginDialog 驱动进出场动效
	bgChecking                bool
	checkGen                  uint64
	autoDownloadFailedVersion string

	pollMu     sync.Mutex
	pollCancel context.CancelFunc
	pollDone   chan struct{}
}

var (
	updaterRegistryMu sync.Mutex
	updaterRegistry   = map[*App]*updaterManager{}
)

func (a *App) updater() *updaterManager {
	if a == nil {
		return newUpdaterManager(nil, mygoUpdateBackend{}, nil, time.Now)
	}
	updaterRegistryMu.Lock()
	defer updaterRegistryMu.Unlock()
	if u, ok := updaterRegistry[a]; ok {
		u.bindStore(a.st)
		u.ensureOpenAbout(a.openAbout)
		return u
	}
	u := newUpdaterManager(a.st, mygoUpdateBackend{}, a.notifyAboutUpdate, time.Now)
	u.onOpenAbout = a.openAbout
	updaterRegistry[a] = u
	return u
}

func (a *App) setUpdaterBackend(b updateBackend) {
	u := a.updater()
	u.setBackend(b)
}

func (a *App) notifyAboutUpdate() {
	if a == nil {
		return
	}
	if a.aboutWin != nil {
		a.aboutWin.Update(func() {})
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (u *updaterManager) ensureOpenAbout(fn func()) {
	if fn == nil {
		return
	}
	u.mu.Lock()
	if u.onOpenAbout == nil {
		u.onOpenAbout = fn
	}
	u.mu.Unlock()
}

func (u *updaterManager) setOpenAbout(fn func()) {
	u.mu.Lock()
	u.onOpenAbout = fn
	u.mu.Unlock()
}

func (u *updaterManager) openAbout() {
	u.mu.Lock()
	fn := u.onOpenAbout
	u.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (u *updaterManager) OpenChangelogModal() {
	u.mu.Lock()
	u.modalOpen = true
	u.mu.Unlock()
	u.emitChange()
}

func (u *updaterManager) CloseChangelogModal() {
	u.mu.Lock()
	changed := u.modalOpen
	u.modalOpen = false
	u.mu.Unlock()
	if changed {
		u.emitChange()
	}
}

func (u *updaterManager) ChangelogModalOpen() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.modalOpen
}

// SnoozePill 暂缓当前版本的顶栏更新胶囊 3 天（参考 Magpie），并关闭预告弹层。
func (u *updaterManager) SnoozePill() error {
	u.mu.Lock()
	until := u.now().UTC().Add(updateSnoozeDuration)
	ver := ""
	if u.candidate != nil {
		ver = normalizeUpdateVersion(u.candidate.Version)
	}
	u.snoozeUntil = until
	u.snoozedVersion = ver
	u.modalOpen = false
	st := u.st
	u.mu.Unlock()

	var err error
	if st != nil {
		if e := st.SetPref(prefUpdatesSnoozeUntil, until.Format(time.RFC3339)); e != nil {
			err = e
		}
		if e := st.SetPref(prefUpdatesSnoozedVersion, ver); e != nil && err == nil {
			err = e
		}
	}
	u.emitChange()
	return err
}

// SkipAvailableVersion 跳过当前候选版本（直到发布更新版本前不再显示顶栏胶囊），并关闭预告弹层。
func (u *updaterManager) SkipAvailableVersion() error {
	u.mu.Lock()
	ver := ""
	if u.candidate != nil {
		ver = normalizeUpdateVersion(u.candidate.Version)
	}
	u.skippedVersion = ver
	u.modalOpen = false
	st := u.st
	u.mu.Unlock()

	var err error
	if st != nil {
		err = st.SetPref(prefUpdatesSkippedVersion, ver)
	}
	u.emitChange()
	return err
}

func (u *updaterManager) pillVisibleLocked() bool {
	switch u.status {
	case updateDownloading, updateReadyToRelaunch:
		return true
	case updateAvailable:
		ver := ""
		if u.candidate != nil {
			ver = normalizeUpdateVersion(u.candidate.Version)
		}
		if ver != "" && u.skippedVersion != "" && ver == u.skippedVersion {
			return false
		}
		if !u.snoozeUntil.IsZero() && u.now().Before(u.snoozeUntil) {
			if u.snoozedVersion == "" || ver == "" || ver == u.snoozedVersion {
				return false
			}
		}
		return true
	case updateError:
		if u.candidate == nil {
			return false
		}
		ver := normalizeUpdateVersion(u.candidate.Version)
		if !u.snoozeUntil.IsZero() && u.now().Before(u.snoozeUntil) {
			if u.snoozedVersion == "" || ver == "" || ver == u.snoozedVersion {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (u *updaterManager) PillVisible() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.pillVisibleLocked()
}

func newUpdaterManager(st *store.Store, backend updateBackend, notify func(), now func() time.Time) *updaterManager {
	if backend == nil {
		backend = mygoUpdateBackend{}
	}
	if now == nil {
		now = time.Now
	}
	u := &updaterManager{
		backend:      backend,
		notify:       notify,
		now:          now,
		autoCheck:    true,
		autoDownload: true,
		status:       updateIdle,
	}
	u.loadPrefsLocked(st)
	if !u.backend.Enabled() {
		u.status = updateUnconfigured
	}
	return u
}

func (u *updaterManager) bindStore(st *store.Store) {
	if st == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.st == st {
		return
	}
	u.loadPrefsLocked(st)
}

func (u *updaterManager) loadPrefsLocked(st *store.Store) {
	u.st = st
	if st != nil {
		u.autoCheck = st.PrefBool(prefUpdatesAutoCheck, true)
		u.autoDownload = st.PrefBool(prefUpdatesAutoDownload, true)
		u.prereleases = st.PrefBool(prefUpdatesPrereleases, false)
		u.lastCheckedAt = strings.TrimSpace(st.Pref(prefUpdatesLastCheckedAt, ""))
		u.skippedVersion = normalizeUpdateVersion(st.Pref(prefUpdatesSkippedVersion, ""))
		u.snoozedVersion = normalizeUpdateVersion(st.Pref(prefUpdatesSnoozedVersion, ""))
		if raw := strings.TrimSpace(st.Pref(prefUpdatesSnoozeUntil, "")); raw != "" {
			if ts, err := time.Parse(time.RFC3339, raw); err == nil {
				u.snoozeUntil = ts
			}
		}
	}
	u.backend.SetPrereleases(u.prereleases)
}

func (u *updaterManager) setBackend(b updateBackend) {
	if b == nil {
		b = mygoUpdateBackend{}
	}
	u.mu.Lock()
	u.checkGen++
	u.backend = b
	u.backend.SetPrereleases(u.prereleases)
	u.candidate = nil
	u.progress = 0
	u.downloaded = 0
	u.total = 0
	u.errMsg = ""
	u.modalOpen = false
	u.autoDownloadFailedVersion = ""
	if !u.backend.Enabled() {
		u.status = updateUnconfigured
	} else {
		u.status = updateIdle
	}
	u.mu.Unlock()
	u.emitChange()
}

func (u *updaterManager) SetSource(s mygo.UpdateSource) {
	u.mu.Lock()
	b := u.backend
	u.mu.Unlock()
	b.SetSource(s)
}

func (u *updaterManager) emitChange() {
	if u.notify != nil {
		u.notify()
	}
}

func (u *updaterManager) snapshot() updateSnapshot {
	u.mu.Lock()
	defer u.mu.Unlock()
	snap := updateSnapshot{
		Status:          u.status,
		Progress:        u.progress,
		DownloadedBytes: u.downloaded,
		TotalBytes:      u.total,
		ErrorMessage:    u.errMsg,
		LastCheckedAt:   u.lastCheckedAt,
		AutoCheck:       u.autoCheck,
		AutoDownload:    u.autoDownload,
		Prereleases:     u.prereleases,
		Enabled:         u.backend.Enabled(),
		HasCandidate:    u.candidate != nil,
		SkippedVersion:  u.skippedVersion,
		SnoozeUntil:     u.snoozeUntil,
		ModalOpen:       u.modalOpen,
		PillVisible:     u.pillVisibleLocked(),
	}
	if u.candidate != nil {
		snap.AvailableVersion = u.candidate.Version
		snap.ReleaseNotes = u.candidate.Notes
		snap.ReleaseDate = u.candidate.Date
	}
	return snap
}

func (u *updaterManager) AutoCheck() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.autoCheck
}

func (u *updaterManager) SetAutoCheck(on bool) error {
	u.mu.Lock()
	u.autoCheck = on
	st := u.st
	u.mu.Unlock()
	var err error
	if st != nil {
		err = st.SetPref(prefUpdatesAutoCheck, boolPrefValue(on))
	}
	u.emitChange()
	return err
}

func (u *updaterManager) AutoDownload() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.autoDownload
}

func (u *updaterManager) SetAutoDownload(on bool) error {
	u.mu.Lock()
	u.autoDownload = on
	if on {
		u.autoDownloadFailedVersion = ""
	}
	st := u.st
	u.mu.Unlock()
	var err error
	if st != nil {
		err = st.SetPref(prefUpdatesAutoDownload, boolPrefValue(on))
	}
	u.emitChange()
	return err
}

func (u *updaterManager) Prereleases() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.prereleases
}

func (u *updaterManager) SetPrereleases(on bool) error {
	u.mu.Lock()
	u.prereleases = on
	u.backend.SetPrereleases(on)
	st := u.st
	u.mu.Unlock()
	var err error
	if st != nil {
		err = st.SetPref(prefUpdatesPrereleases, boolPrefValue(on))
	}
	u.emitChange()
	return err
}

func (u *updaterManager) LastCheckedAt() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lastCheckedAt
}

// CheckAsync 在后台触发一次更新检查；若正在检查或下载中则忽略重复触发。
func (u *updaterManager) CheckAsync() {
	u.mu.Lock()
	if u.status == updateChecking || u.status == updateDownloading {
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		_ = u.Check(ctx)
	}()
}

// MaybeAutoCheck 在启用自动检查且构建已配置签名公钥时，于后台温和检查更新（绝不自动静默重启）。
func (u *updaterManager) MaybeAutoCheck() bool {
	u.mu.Lock()
	should := u.autoCheck && u.backend.Enabled() && u.status == updateIdle
	u.mu.Unlock()
	if !should {
		return false
	}
	u.CheckAsync()
	return true
}

// BackgroundCheck 执行一次静默后台检查：仅在开启自动检查且构建已启用更新时运行；
// 不会在网络瞬断时用错误覆盖已有状态，也不会干扰下载中或待重启状态。
func (u *updaterManager) BackgroundCheck(ctx context.Context) error {
	u.mu.Lock()
	if !u.autoCheck || u.bgChecking || u.status == updateChecking || u.status == updateDownloading || u.status == updateReadyToRelaunch {
		u.mu.Unlock()
		return nil
	}
	backend := u.backend
	if !backend.Enabled() {
		u.mu.Unlock()
		return nil
	}
	backend.SetPrereleases(u.prereleases)
	u.bgChecking = true
	gen := u.checkGen
	u.mu.Unlock()

	cand, err := backend.Check(ctx)
	nowStr := u.now().UTC().Format(time.RFC3339)

	u.mu.Lock()
	u.bgChecking = false
	if ctx.Err() != nil || u.checkGen != gen {
		u.mu.Unlock()
		return err
	}
	if u.status == updateChecking || u.status == updateDownloading || u.status == updateReadyToRelaunch {
		u.mu.Unlock()
		return nil
	}
	if err != nil {
		if errors.Is(err, mygo.ErrUpdatesDisabled) {
			u.status = updateUnconfigured
			u.candidate = nil
			u.errMsg = ""
			u.mu.Unlock()
			u.emitChange()
			return err
		}
		u.mu.Unlock()
		return err
	}

	u.lastCheckedAt = nowStr
	if cand == nil {
		u.status = updateUpToDate
		u.candidate = nil
	} else {
		u.status = updateAvailable
		u.candidate = cand
	}
	u.errMsg = ""
	st := u.st
	u.mu.Unlock()

	if st != nil {
		_ = st.SetPref(prefUpdatesLastCheckedAt, nowStr)
	}
	u.emitChange()
	return nil
}

func (u *updaterManager) shouldStartAutoDownload() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.autoCheck || !u.autoDownload || u.status != updateAvailable || u.candidate == nil || u.candidate.Install == nil {
		return false
	}
	ver := normalizeUpdateVersion(u.candidate.Version)
	if ver != "" {
		if u.skippedVersion != "" && ver == u.skippedVersion {
			return false
		}
		if !u.snoozeUntil.IsZero() && u.now().Before(u.snoozeUntil) {
			if u.snoozedVersion == "" || ver == u.snoozedVersion {
				return false
			}
		}
		if u.autoDownloadFailedVersion != "" && ver == u.autoDownloadFailedVersion {
			return false
		}
	}
	return true
}

// StartAutoCheck 启动后台自动检查与定时轮询循环（幂等）。
func (u *updaterManager) StartAutoCheck(initialDelay, interval time.Duration) {
	u.startAutoCheckLoop(initialDelay, interval, updateAutoCheckHeartbeat)
}

func (u *updaterManager) startAutoCheckLoop(initialDelay, interval, heartbeat time.Duration) {
	if interval <= 0 {
		interval = updateAutoCheckInterval
	}
	if initialDelay < 0 {
		initialDelay = 0
	}

	u.pollMu.Lock()
	if u.pollCancel != nil {
		u.pollMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	u.pollCancel = cancel
	u.pollDone = done
	u.pollMu.Unlock()

	go func() {
		defer close(done)
		var lastAttempt time.Time
		runOnce := func() {
			lastAttempt = u.now().Round(0)
			reqCtx, reqCancel := context.WithTimeout(ctx, updateCheckTimeout)
			err := u.BackgroundCheck(reqCtx)
			reqCancel()
			if err != nil || ctx.Err() != nil {
				return
			}
			if u.shouldStartAutoDownload() {
				dlCtx, dlCancel := context.WithTimeout(ctx, updateInstallTimeout)
				_ = u.install(dlCtx, true)
				dlCancel()
			}
		}

		if initialDelay > 0 {
			timer := time.NewTimer(initialDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		} else if ctx.Err() != nil {
			return
		}
		runOnce()

		tickInterval := interval
		useWallClock := false
		if heartbeat > 0 && interval > heartbeat {
			tickInterval = heartbeat
			useWallClock = true
		}
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if useWallClock && !lastAttempt.IsZero() && u.now().Round(0).Sub(lastAttempt) < interval {
					continue
				}
				runOnce()
			}
		}
	}()
}

// StopAutoCheck 停止后台自动轮询并等待退出，防止与退出时的数据库关闭竞态。
func (u *updaterManager) StopAutoCheck() {
	u.pollMu.Lock()
	cancel := u.pollCancel
	done := u.pollDone
	u.pollCancel = nil
	u.pollDone = nil
	u.pollMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (a *App) startAutoUpdateCheck() {
	if a == nil {
		return
	}
	a.updater().StartAutoCheck(updateAutoCheckInitialDelay, updateAutoCheckInterval)
}

func (a *App) stopAutoUpdateCheck() {
	if a == nil {
		return
	}
	updaterRegistryMu.Lock()
	u := updaterRegistry[a]
	updaterRegistryMu.Unlock()
	if u != nil {
		u.StopAutoCheck()
	}
}

// Check 执行同步更新检查并推进状态机。
func (u *updaterManager) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.status == updateChecking || u.status == updateDownloading {
		u.mu.Unlock()
		return nil
	}
	u.checkGen++
	backend := u.backend
	if !backend.Enabled() {
		u.status = updateUnconfigured
		u.candidate = nil
		u.errMsg = ""
		u.mu.Unlock()
		u.emitChange()
		return mygo.ErrUpdatesDisabled
	}
	backend.SetPrereleases(u.prereleases)
	u.status = updateChecking
	u.errMsg = ""
	u.progress = 0
	u.downloaded = 0
	u.total = 0
	u.mu.Unlock()
	u.emitChange()

	cand, err := backend.Check(ctx)
	nowStr := u.now().UTC().Format(time.RFC3339)

	u.mu.Lock()
	st := u.st
	if err != nil {
		if errors.Is(err, mygo.ErrUpdatesDisabled) {
			u.status = updateUnconfigured
			u.candidate = nil
			u.errMsg = ""
		} else {
			u.status = updateError
			u.candidate = nil
			u.errMsg = friendlyUpdateError(err)
		}
		u.mu.Unlock()
		u.emitChange()
		return err
	}

	u.lastCheckedAt = nowStr
	if cand == nil {
		u.status = updateUpToDate
		u.candidate = nil
	} else {
		u.status = updateAvailable
		u.candidate = cand
	}
	u.errMsg = ""
	u.mu.Unlock()

	if st != nil {
		_ = st.SetPref(prefUpdatesLastCheckedAt, nowStr)
	}
	u.emitChange()
	return nil
}

// InstallAsync 在后台下载并安装已发现的新版本，完成后进入待重启状态，不强制静默重启。
func (u *updaterManager) InstallAsync() {
	u.mu.Lock()
	canInstall := (u.status == updateAvailable || u.status == updateError) && u.candidate != nil && u.candidate.Install != nil
	u.mu.Unlock()
	if !canInstall {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), updateInstallTimeout)
		defer cancel()
		_ = u.Install(ctx)
	}()
}

// Install 同步下载并安装已检查到的新版本，期间实时更新下载进度百分比。
func (u *updaterManager) Install(ctx context.Context) error {
	return u.install(ctx, false)
}

func (u *updaterManager) install(ctx context.Context, silentError bool) error {
	u.mu.Lock()
	canRun := u.status == updateAvailable || (!silentError && u.status == updateError)
	if !canRun || u.candidate == nil || u.candidate.Install == nil {
		u.mu.Unlock()
		if silentError {
			return nil
		}
		return errors.New(tr("当前没有可安装的更新"))
	}
	cand := u.candidate
	ver := normalizeUpdateVersion(cand.Version)
	gen := u.checkGen
	u.status = updateDownloading
	u.progress = 0
	u.downloaded = 0
	u.total = 0
	u.errMsg = ""
	if !silentError {
		u.autoDownloadFailedVersion = ""
	}
	u.mu.Unlock()
	u.emitChange()

	lastPct := -1
	err := cand.Install(ctx, func(downloaded, total int64) {
		pct := 0
		if total > 0 {
			pct = int((downloaded * 100) / total)
			if pct < 0 {
				pct = 0
			} else if pct > 100 {
				pct = 100
			}
		}
		u.mu.Lock()
		if u.checkGen != gen {
			u.mu.Unlock()
			return
		}
		u.downloaded = downloaded
		u.total = total
		u.progress = pct
		changed := pct != lastPct || (downloaded > 0 && lastPct < 0)
		lastPct = pct
		u.mu.Unlock()
		if changed {
			u.emitChange()
		}
	})

	u.mu.Lock()
	if u.checkGen != gen {
		u.mu.Unlock()
		return err
	}
	if err != nil {
		if silentError {
			u.status = updateAvailable
			u.progress = 0
			u.downloaded = 0
			u.total = 0
			u.errMsg = ""
			if ctx.Err() == nil && ver != "" {
				u.autoDownloadFailedVersion = ver
			}
			u.mu.Unlock()
			u.emitChange()
			return err
		}
		u.status = updateError
		u.errMsg = friendlyUpdateError(err)
		u.mu.Unlock()
		u.emitChange()
		return err
	}
	u.status = updateReadyToRelaunch
	u.progress = 100
	u.errMsg = ""
	u.autoDownloadFailedVersion = ""
	u.mu.Unlock()
	u.emitChange()
	return nil
}

// Relaunch 仅在更新安装完成后触发应用重启。
func (u *updaterManager) Relaunch() bool {
	u.mu.Lock()
	ready := u.status == updateReadyToRelaunch
	backend := u.backend
	st := u.st
	u.mu.Unlock()
	if !ready {
		return false
	}
	if st != nil && strings.TrimSpace(st.Pref(prefUpdatesLastSeenVersion, "")) == "" {
		if cur := normalizeUpdateVersion(appVersion()); cur != "" && !isDevAppVersion(cur) {
			_ = st.SetPref(prefUpdatesLastSeenVersion, cur)
		}
	}
	backend.Relaunch()
	return true
}

func boolPrefValue(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func normalizeUpdateVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}

func formatUpdateVersion(v string) string {
	v = normalizeUpdateVersion(v)
	if v == "" {
		return ""
	}
	return "v" + v
}

func isPrereleaseVersion(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return strings.Contains(s, "-beta") || strings.Contains(s, "-alpha") || strings.Contains(s, "-rc")
}

func formatUpdateBytes(n int64) string {
	if n <= 0 {
		return ""
	}
	const mb = 1024 * 1024
	const kb = 1024
	if n >= mb {
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	}
	return fmt.Sprintf("%d KB", max(int64(1), (n+kb/2)/kb))
}

func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, prefix := range []string{
		"mygo: checking for updates: ",
		"mygo: installing the update: ",
		"mygo: ",
	} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	return msg
}

func updateStatusText(snap updateSnapshot) string {
	switch snap.Status {
	case updateChecking:
		return tr("正在检查更新…")
	case updateUpToDate:
		return tr("当前已是最新版本")
	case updateAvailable:
		return trf("发现新版本 %s", formatUpdateVersion(snap.AvailableVersion))
	case updateDownloading:
		if snap.TotalBytes > 0 {
			return trf("正在下载 %d%%", snap.Progress)
		}
		return tr("正在下载更新…")
	case updateReadyToRelaunch:
		return trf("新版本 %s 已安装，重启后生效", formatUpdateVersion(snap.AvailableVersion))
	case updateError:
		if snap.ErrorMessage != "" {
			return tr("更新未能完成：") + snap.ErrorMessage
		}
		return tr("更新未能完成，请稍后重试")
	case updateUnconfigured:
		return tr("当前构建未启用自动更新")
	default:
		return tr("尚未检查更新")
	}
}

func formatLastCheckedText(ts string) string {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return tr("上次检查：") + ts
	}
	return tr("上次检查：") + t.Local().Format("2006-01-02 15:04")
}
