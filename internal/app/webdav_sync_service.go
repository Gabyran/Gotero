package app

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	gosync "sync"
	"time"

	"gotero/internal/store"
	"gotero/internal/sync"
)

const (
	prefWebDAVEnabled     = "sync.webdav.enabled"
	prefWebDAVURL         = "sync.webdav.url"
	prefWebDAVUsername    = "sync.webdav.username"
	prefWebDAVPassword    = "sync.webdav.password"
	prefWebDAVAuto        = "sync.webdav.auto"
	prefWebDAVIntervalSec = "sync.webdav.intervalSec"

	prefWebDAVInitializedURL = "sync.webdav.initializedURL"
	prefWebDAVLastSyncAt     = "sync.webdav.lastSyncAt"
	prefWebDAVLastSummary    = "sync.webdav.lastSummary"

	defaultWebDAVIntervalSec = 300
	minWebDAVIntervalSec     = 10
)

const (
	webdavMsgNone = iota
	webdavMsgOK
	webdavMsgWarn
	webdavMsgErr
)

const (
	webdavWizardMerge           = "merge"
	webdavWizardResetRemote     = "reset_remote"
	webdavWizardOverwriteRemote = "overwrite_remote"
)

var webdavURLUserInfoRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/@:\s]+):([^/@\s]+)@`)

// WebDAVSyncOptions configures testable overrides for WebDAV full-library sync.
type WebDAVSyncOptions struct {
	HTTPClient *http.Client
	MockURL    string
	Files      sync.FileStorage
	Now        func() time.Time
	NewClient  func(rawURL, username, password string) *sync.WebDAVClient
}

type storeConflictRecorder struct {
	st *store.Store
}

func (r storeConflictRecorder) RecordConflict(ctx context.Context, c sync.ConflictRecord) (int64, error) {
	if r.st == nil {
		return 0, errors.New("sync: store is nil")
	}
	return r.st.SaveConflict(store.WebDAVConflict{
		EntityType:    c.EntityType,
		EntityKey:     c.EntityKey,
		Field:         c.Field,
		LocalDevice:   c.LocalDevice,
		RemoteDevice:  c.RemoteDevice,
		LocalHLC:      c.LocalHLC,
		RemoteHLC:     c.RemoteHLC,
		Winner:        c.Winner,
		LocalValue:    c.LocalValue,
		RemoteValue:   c.RemoteValue,
		LocalPayload:  c.LocalPayload,
		RemotePayload: c.RemotePayload,
	})
}

// NewStoreWebDAVSyncer adapts sync.WebDAVFullSyncer to *store.Store, wiring
// conflict recording, local attachment FileStorage, and DBPath for automatic
// first-sync database backups.
func NewStoreWebDAVSyncer(st *store.Store, dbPath string, client *sync.WebDAVClient, opts ...WebDAVSyncOptions) *sync.WebDAVFullSyncer {
	var opt WebDAVSyncOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	var files sync.FileStorage = st
	if opt.Files != nil {
		files = opt.Files
	}
	return &sync.WebDAVFullSyncer{
		Store:     st,
		Conflicts: storeConflictRecorder{st: st},
		WebDAV:    client,
		Files:     files,
		DBPath:    dbPath,
		Now:       opt.Now,
	}
}

type webdavSyncState struct {
	mu   gosync.Mutex
	opts WebDAVSyncOptions

	loaded        bool
	urlInput      string
	userInput     string
	passInput     string
	intervalLabel string

	busy       bool
	phaseText  string
	verifyMsg  string
	verifyKind int
	syncMsg    string
	syncKind   int

	probedURL     string
	remoteHasData bool
	wizardOpen    bool
	wizardChoice  string

	conflictsLoaded  bool
	conflicts        []store.WebDAVConflict
	expandedConflict int64

	askResetRemote     bool
	askOverwriteRemote bool

	lastReport     *sync.WebDAVSyncReport
	lastBackupPath string

	schedMu     gosync.Mutex
	schedStop   chan struct{}
	schedWake   chan struct{}
	schedDone   chan struct{}
	activeMu    gosync.Mutex
	activeAbort context.CancelFunc
	wg          gosync.WaitGroup
}

// ConfigureWebDAVSync injects mock WebDAV endpoints, HTTP transports, clock, or
// file storage for unit tests and ui.NewTester end-to-end tests.
func (a *App) ConfigureWebDAVSync(opts WebDAVSyncOptions) {
	a.webdavSync.mu.Lock()
	a.webdavSync.opts = opts
	if opts.MockURL != "" && strings.TrimSpace(a.webdavSync.urlInput) == "" {
		if a.st == nil || strings.TrimSpace(a.st.Pref(prefWebDAVURL, "")) == "" {
			a.webdavSync.urlInput = opts.MockURL
		}
	}
	a.webdavSync.mu.Unlock()
}

func (a *App) webdavNow() time.Time {
	a.webdavSync.mu.Lock()
	fn := a.webdavSync.opts.Now
	a.webdavSync.mu.Unlock()
	if fn != nil {
		return fn()
	}
	return time.Now()
}

func (a *App) webdavDBPath() string {
	if strings.TrimSpace(a.dir) == "" {
		return ""
	}
	return filepath.Join(a.dir, "gotero.db")
}

func (a *App) webdavEnabled() bool {
	if a.st == nil {
		return false
	}
	return a.st.PrefBool(prefWebDAVEnabled, false)
}

func (a *App) webdavAutoEnabled() bool {
	if a.st == nil {
		return false
	}
	return a.st.PrefBool(prefWebDAVAuto, true)
}

func (a *App) webdavIntervalSec() int {
	if a.st == nil {
		return defaultWebDAVIntervalSec
	}
	raw := strings.TrimSpace(a.st.Pref(prefWebDAVIntervalSec, ""))
	if raw == "" {
		return defaultWebDAVIntervalSec
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return defaultWebDAVIntervalSec
	}
	if n < minWebDAVIntervalSec {
		return minWebDAVIntervalSec
	}
	return n
}

func (a *App) webdavEffectiveURL() string {
	if a.st != nil {
		if u := strings.TrimSpace(a.st.Pref(prefWebDAVURL, "")); u != "" {
			return u
		}
	}
	a.webdavSync.mu.Lock()
	mockURL := strings.TrimSpace(a.webdavSync.opts.MockURL)
	a.webdavSync.mu.Unlock()
	return mockURL
}

func normalizeWebDAVURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

func redactWebDAVSecrets(msg, rawURL, username, password string) string {
	if msg == "" {
		return ""
	}
	out := webdavURLUserInfoRe.ReplaceAllString(msg, "${1}:***@")
	if parsed, err := url.Parse(strings.TrimSpace(rawURL)); err == nil && parsed.User != nil {
		if upass, ok := parsed.User.Password(); ok && upass != "" {
			out = replaceSecretVariants(out, parsed.User.Username(), upass)
		}
	}
	if password != "" {
		out = replaceSecretVariants(out, username, password)
	}
	return out
}

func replaceSecretVariants(msg, username, secret string) string {
	if secret == "" {
		return msg
	}
	candidates := []string{
		secret,
		url.QueryEscape(secret),
		url.PathEscape(secret),
	}
	if username != "" {
		token := base64.StdEncoding.EncodeToString([]byte(username + ":" + secret))
		candidates = append(candidates, token)
	}
	tokenNoUser := base64.StdEncoding.EncodeToString([]byte(":" + secret))
	candidates = append(candidates, tokenNoUser)

	out := msg
	for _, c := range candidates {
		if c != "" {
			out = strings.ReplaceAll(out, c, "***")
		}
	}
	return out
}

func (a *App) webdavRedact(msg string) string {
	var rawURL, user, pass string
	if a.st != nil {
		rawURL = a.st.Pref(prefWebDAVURL, "")
		user = a.st.Pref(prefWebDAVUsername, "")
		pass = a.st.Pref(prefWebDAVPassword, "")
	}
	a.webdavSync.mu.Lock()
	inURL := a.webdavSync.urlInput
	inUser := a.webdavSync.userInput
	inPass := a.webdavSync.passInput
	a.webdavSync.mu.Unlock()

	out := redactWebDAVSecrets(msg, rawURL, user, pass)
	out = redactWebDAVSecrets(out, inURL, inUser, inPass)
	return out
}

func (a *App) webdavLogf(format string, args ...any) {
	raw := fmt.Sprintf(format, args...)
	a.logf("%s", a.webdavRedact(raw))
}

func (a *App) webdavFormatError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return tr("操作已取消")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return tr("连接超时，请检查网盘地址或网络状况")
	}
	var apiErr *sync.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return trf("认证失败：请检查用户名与应用密码是否正确（HTTP %d）", apiErr.Status)
		case http.StatusNotFound:
			return tr("网盘路径不存在，请检查网盘地址（HTTP 404）")
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			return trf("网盘服务繁忙或触发限流，请稍后再试（HTTP %d）", apiErr.Status)
		default:
			return trf("网盘请求失败（HTTP %d）", apiErr.Status)
		}
	}
	return a.webdavRedact(err.Error())
}

func (a *App) webdavLoadState() {
	if a.st == nil {
		return
	}
	s := &a.webdavSync
	s.mu.Lock()
	if s.loaded {
		s.mu.Unlock()
		if !s.conflictsLoaded {
			a.webdavReloadConflicts()
		}
		return
	}
	s.loaded = true
	s.urlInput = a.st.Pref(prefWebDAVURL, "")
	if strings.TrimSpace(s.urlInput) == "" && s.opts.MockURL != "" {
		s.urlInput = s.opts.MockURL
	}
	s.userInput = a.st.Pref(prefWebDAVUsername, "")
	s.passInput = a.st.Pref(prefWebDAVPassword, "")
	s.intervalLabel = webdavIntervalOptionLabel(a.webdavIntervalSec())
	if s.wizardChoice == "" {
		s.wizardChoice = webdavWizardMerge
	}
	s.mu.Unlock()
	a.webdavReloadConflicts()
}

func (a *App) webdavSaveCredentials() {
	if a.st == nil {
		return
	}
	s := &a.webdavSync
	s.mu.Lock()
	u := strings.TrimSpace(s.urlInput)
	user := strings.TrimSpace(s.userInput)
	pass := s.passInput
	s.mu.Unlock()

	_ = a.st.SetPref(prefWebDAVURL, u)
	_ = a.st.SetPref(prefWebDAVUsername, user)
	_ = a.st.SetPref(prefWebDAVPassword, pass)
}

func (a *App) webdavBuildClient() (*sync.WebDAVClient, string, error) {
	rawURL := a.webdavEffectiveURL()
	normURL := normalizeWebDAVURL(rawURL)
	if normURL == "" {
		return nil, "", errors.New(tr("请先填写 WebDAV 网盘地址"))
	}
	parsed, err := url.Parse(normURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, "", errors.New(tr("网盘地址格式不正确，请填写以 https:// 开头的完整地址"))
	}

	var user, pass string
	if a.st != nil {
		user = strings.TrimSpace(a.st.Pref(prefWebDAVUsername, ""))
		pass = a.st.Pref(prefWebDAVPassword, "")
	}

	a.webdavSync.mu.Lock()
	opts := a.webdavSync.opts
	a.webdavSync.mu.Unlock()

	if opts.NewClient != nil {
		c := opts.NewClient(normURL, user, pass)
		if c != nil && c.HTTP == nil && opts.HTTPClient != nil {
			c.HTTP = opts.HTTPClient
		}
		return c, normURL, nil
	}

	client := &sync.WebDAVClient{
		RootURL:  normURL,
		Username: user,
		Password: pass,
		HTTP:     opts.HTTPClient,
	}
	return client, normURL, nil
}

func (a *App) webdavNewSyncer(client *sync.WebDAVClient) *sync.WebDAVFullSyncer {
	a.webdavSync.mu.Lock()
	opts := a.webdavSync.opts
	a.webdavSync.mu.Unlock()

	syncer := NewStoreWebDAVSyncer(a.st, a.webdavDBPath(), client, opts)
	syncer.Status = func(st sync.Status) {
		phaseLabel := webdavPhaseChinese(st.Phase)
		if phaseLabel == "" {
			return
		}
		a.onUI(func() {
			a.webdavSync.mu.Lock()
			a.webdavSync.phaseText = phaseLabel
			a.webdavSync.mu.Unlock()
			a.webdavInvalidateUI()
		})
	}
	return syncer
}

func webdavPhaseChinese(p sync.Phase) string {
	switch p {
	case sync.PhaseDownload:
		return tr("正在检查网盘更新…")
	case sync.PhaseUpload:
		return tr("正在上传本机变更…")
	case sync.PhaseFiles:
		return tr("正在同步文库内附件…")
	case sync.PhaseDone:
		return ""
	default:
		return tr("正在同步…")
	}
}

func (a *App) webdavEnsureUserLibrary() sync.Library {
	if a.st == nil {
		return sync.Library{Type: sync.UserLibrary, ID: 1}
	}
	_ = a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`)
	id := a.userLib(context.Background())
	if id <= 0 {
		id = 1
	}
	return sync.Library{Type: sync.UserLibrary, ID: int64(id)}
}

func (a *App) webdavLocalObjectCount() int {
	if a.st == nil {
		return 0
	}
	ctx := context.Background()
	lib := a.webdavEnsureUserLibrary()
	count := 0
	if items, err := a.st.ListObjects(ctx, lib, sync.TypeItem); err == nil {
		for _, it := range items {
			if del, _ := it.Data["deleted"].(bool); !del {
				count++
			}
		}
	}
	if colls, err := a.st.ListObjects(ctx, lib, sync.TypeCollection); err == nil {
		count += len(colls)
	}
	return count
}

func (a *App) webdavFirstSyncDone(normURL string) bool {
	if a.st == nil || normURL == "" {
		return false
	}
	initURL := normalizeWebDAVURL(a.st.Pref(prefWebDAVInitializedURL, ""))
	if initURL != "" {
		return initURL == normURL
	}
	if cs, err := a.st.SyncCursorState(); err == nil {
		if cs.PushedSeq > 0 || len(cs.RemoteCursors) > 0 {
			_ = a.st.SetPref(prefWebDAVInitializedURL, normURL)
			return true
		}
	}
	return false
}

func (a *App) webdavMarkFirstSyncDone(normURL string) {
	if a.st == nil || normURL == "" {
		return
	}
	_ = a.st.SetPref(prefWebDAVInitializedURL, normalizeWebDAVURL(normURL))
}

func (a *App) webdavProbeRemoteHasData(ctx context.Context, client *sync.WebDAVClient) (bool, error) {
	resources, err := client.Propfind(ctx, sync.SyncRootDir+"/", "1")
	if err != nil {
		if !sync.IsStatus(err, http.StatusNotFound) {
			return false, err
		}
	} else {
		for _, res := range resources {
			clean := strings.Trim(res.Path, "/")
			if clean != "" && clean != sync.SyncRootDir {
				return true, nil
			}
		}
	}

	fileRes, ferr := client.Sub("zotero").Propfind(ctx, "", "1")
	if ferr != nil {
		if sync.IsStatus(ferr, http.StatusNotFound) {
			return false, nil
		}
		return false, ferr
	}
	for _, res := range fileRes {
		clean := strings.Trim(res.Path, "/")
		if strings.HasSuffix(clean, ".zip") || strings.HasSuffix(clean, ".prop") {
			return true, nil
		}
	}
	return false, nil
}

func (a *App) webdavEnsureSafetyBackup(ctx context.Context, syncer *sync.WebDAVFullSyncer, tag string) (string, error) {
	dbPath := a.webdavDBPath()
	if dbPath == "" {
		return "", nil
	}
	bp, err := syncer.BackupBeforeFirstSync(ctx, dbPath)
	if err != nil {
		return "", err
	}
	if bp != "" {
		return bp, nil
	}
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	stamp := a.webdavNow().UTC().Format("20060102-150405")
	backupPath := fmt.Sprintf("%s.pre-%s-%s.bak", dbPath, tag, stamp)
	for i := 1; ; i++ {
		if _, err := os.Stat(backupPath); os.IsNotExist(err) {
			break
		}
		backupPath = fmt.Sprintf("%s.pre-%s-%s-%d.bak", dbPath, tag, stamp, i)
	}
	if err := copyWebDAVBackupFile(dbPath, backupPath); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := dbPath + suffix
		if _, err := os.Stat(sidecar); err == nil {
			_ = copyWebDAVBackupFile(sidecar, backupPath+suffix)
		}
	}
	return backupPath, nil
}

func copyWebDAVBackupFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func formatWebDAVReportSummary(rep *sync.WebDAVSyncReport) string {
	if rep == nil {
		return tr("上传 0 · 下载 0 · 跳过 0 · 附件 0 个")
	}
	up := rep.PushedOps
	down := rep.AppliedOps
	skip := rep.PulledOps - rep.AppliedOps
	if skip < 0 {
		skip = 0
	}
	attCount := 0
	if rep.Files != nil {
		attCount = rep.Files.Uploaded + rep.Files.Downloaded + rep.Files.Skipped
		skip += rep.Files.Skipped
	}
	summary := trf("上传 %d · 下载 %d · 跳过 %d · 附件 %d 个", up, down, skip, attCount)
	if rep.Conflicts > 0 {
		summary += trf(" · 冲突 %d 处（已保留未采用内容）", rep.Conflicts)
	}
	return summary
}

func (a *App) webdavBeginAsync() (context.Context, func(), bool) {
	s := &a.webdavSync
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		return nil, nil, false
	}
	s.busy = true
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	s.activeMu.Lock()
	s.activeAbort = cancel
	s.activeMu.Unlock()

	s.wg.Add(1)
	done := func() {
		cancel()
		s.activeMu.Lock()
		s.activeAbort = nil
		s.activeMu.Unlock()
		s.wg.Done()
	}
	return ctx, done, true
}

func (a *App) webdavInvalidateUI() {
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
}

// webdavVerifyConnection checks WebDAV connectivity and permissions via
// EnsureRoot + Propfind and checks whether first-connection wizard is needed.
func (a *App) webdavVerifyConnection() {
	a.webdavSaveCredentials()
	client, normURL, err := a.webdavBuildClient()
	if err != nil {
		a.webdavSync.mu.Lock()
		a.webdavSync.verifyMsg = err.Error()
		a.webdavSync.verifyKind = webdavMsgErr
		a.webdavSync.mu.Unlock()
		a.webdavInvalidateUI()
		return
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.verifyMsg = tr("正在验证连接…")
	a.webdavSync.verifyKind = webdavMsgNone
	a.webdavSync.phaseText = tr("正在验证连接…")
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.webdavLogf("webdav verify start: url=%s user=%s password=***", normURL, client.Username)

	a.bg(func() {
		defer done()
		vErr := client.EnsureRoot(ctx)
		if vErr == nil {
			_, vErr = client.Propfind(ctx, "", "1")
		}
		var hasRemote bool
		if vErr == nil {
			hasRemote, vErr = a.webdavProbeRemoteHasData(ctx, client)
		}

		if vErr != nil {
			msg := a.webdavFormatError(vErr)
			a.webdavLogf("webdav verify failed: %s", msg)
			a.onUI(func() {
				a.webdavSync.mu.Lock()
				a.webdavSync.busy = false
				a.webdavSync.phaseText = ""
				a.webdavSync.verifyMsg = tr("连接失败：") + msg
				a.webdavSync.verifyKind = webdavMsgErr
				a.webdavSync.mu.Unlock()
				a.webdavInvalidateUI()
			})
			return
		}

		localCount := a.webdavLocalObjectCount()
		firstDone := a.webdavFirstSyncDone(normURL)
		needWizard := !firstDone && (hasRemote || localCount > 0)

		a.webdavLogf("webdav verify ok: url=%s remoteHasData=%v localCount=%d", normURL, hasRemote, localCount)
		a.onUI(func() {
			a.webdavSync.mu.Lock()
			a.webdavSync.busy = false
			a.webdavSync.phaseText = ""
			a.webdavSync.probedURL = normURL
			a.webdavSync.remoteHasData = hasRemote
			if hasRemote {
				a.webdavSync.verifyMsg = tr("连接成功，网盘可正常读写（检测到网盘中已有同步数据）")
			} else {
				a.webdavSync.verifyMsg = tr("连接成功，网盘可正常读写")
			}
			a.webdavSync.verifyKind = webdavMsgOK
			if needWizard {
				a.webdavSync.wizardOpen = true
				if a.webdavSync.wizardChoice == "" {
					a.webdavSync.wizardChoice = webdavWizardMerge
				}
			}
			a.webdavSync.mu.Unlock()
			a.webdavInvalidateUI()
		})
	})
}

// webdavSyncNow triggers a manual WebDAV synchronization round if enabled.
func (a *App) webdavSyncNow() {
	if !a.webdavEnabled() {
		return
	}
	a.webdavSaveCredentials()
	client, normURL, err := a.webdavBuildClient()
	if err != nil {
		a.webdavSync.mu.Lock()
		a.webdavSync.syncMsg = err.Error()
		a.webdavSync.syncKind = webdavMsgErr
		a.webdavSync.mu.Unlock()
		a.webdavInvalidateUI()
		return
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.syncMsg = ""
	a.webdavSync.syncKind = webdavMsgNone
	a.webdavSync.phaseText = tr("正在准备同步…")
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.bg(func() {
		defer done()
		if !a.webdavFirstSyncDone(normURL) {
			hasRemote, perr := a.webdavProbeRemoteHasData(ctx, client)
			if perr != nil {
				msg := a.webdavFormatError(perr)
				a.webdavLogf("webdav pre-sync probe failed: %s", msg)
				a.onUI(func() {
					a.webdavSync.mu.Lock()
					a.webdavSync.busy = false
					a.webdavSync.phaseText = ""
					a.webdavSync.syncMsg = tr("同步失败：") + msg
					a.webdavSync.syncKind = webdavMsgErr
					a.webdavSync.mu.Unlock()
					a.webdavInvalidateUI()
				})
				return
			}
			localCount := a.webdavLocalObjectCount()
			if hasRemote || localCount > 0 {
				a.onUI(func() {
					a.webdavSync.mu.Lock()
					a.webdavSync.busy = false
					a.webdavSync.phaseText = ""
					a.webdavSync.probedURL = normURL
					a.webdavSync.remoteHasData = hasRemote
					a.webdavSync.wizardOpen = true
					if a.webdavSync.wizardChoice == "" {
						a.webdavSync.wizardChoice = webdavWizardMerge
					}
					a.webdavSync.syncMsg = tr("首次连接检测到已有文库数据，请先在「首次连接向导」中选择同步方式。")
					a.webdavSync.syncKind = webdavMsgWarn
					a.webdavSync.mu.Unlock()
					a.webdavInvalidateUI()
				})
				return
			}
		}

		a.webdavExecuteMode(ctx, client, normURL, webdavWizardMerge, false)
	})
}

// webdavConfirmFirstSync executes the option selected in the First Connection Wizard.
func (a *App) webdavConfirmFirstSync() {
	if !a.webdavEnabled() {
		return
	}
	a.webdavSaveCredentials()
	client, normURL, err := a.webdavBuildClient()
	if err != nil {
		a.webdavSync.mu.Lock()
		a.webdavSync.syncMsg = err.Error()
		a.webdavSync.syncKind = webdavMsgErr
		a.webdavSync.mu.Unlock()
		a.webdavInvalidateUI()
		return
	}

	a.webdavSync.mu.Lock()
	mode := a.webdavSync.wizardChoice
	a.webdavSync.mu.Unlock()
	if mode == "" {
		mode = webdavWizardMerge
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.syncMsg = ""
	a.webdavSync.syncKind = webdavMsgNone
	a.webdavSync.phaseText = tr("正在备份本地文库并执行首次同步…")
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.bg(func() {
		defer done()
		a.webdavExecuteMode(ctx, client, normURL, mode, true)
	})
}

func (a *App) webdavRunResetToRemote() {
	if !a.webdavEnabled() {
		return
	}
	a.webdavSaveCredentials()
	client, normURL, err := a.webdavBuildClient()
	if err != nil {
		a.webdavSync.mu.Lock()
		a.webdavSync.syncMsg = err.Error()
		a.webdavSync.syncKind = webdavMsgErr
		a.webdavSync.mu.Unlock()
		a.webdavInvalidateUI()
		return
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.syncMsg = ""
	a.webdavSync.syncKind = webdavMsgNone
	a.webdavSync.phaseText = tr("正在自动备份并还原成网盘版…")
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.bg(func() {
		defer done()
		a.webdavExecuteMode(ctx, client, normURL, webdavWizardResetRemote, true)
	})
}

func (a *App) webdavRunOverwriteRemote() {
	if !a.webdavEnabled() {
		return
	}
	a.webdavSaveCredentials()
	client, normURL, err := a.webdavBuildClient()
	if err != nil {
		a.webdavSync.mu.Lock()
		a.webdavSync.syncMsg = err.Error()
		a.webdavSync.syncKind = webdavMsgErr
		a.webdavSync.mu.Unlock()
		a.webdavInvalidateUI()
		return
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.syncMsg = ""
	a.webdavSync.syncKind = webdavMsgNone
	a.webdavSync.phaseText = tr("正在自动备份并上传覆盖网盘…")
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.bg(func() {
		defer done()
		a.webdavExecuteMode(ctx, client, normURL, webdavWizardOverwriteRemote, true)
	})
}

func (a *App) webdavExecuteMode(ctx context.Context, client *sync.WebDAVClient, normURL, mode string, forceSafetyBackup bool) {
	lib := a.webdavEnsureUserLibrary()
	syncer := a.webdavNewSyncer(client)

	a.webdavLogf("webdav sync start: mode=%s url=%s user=%s password=***", mode, normURL, client.Username)

	var backupPath string
	if forceSafetyBackup {
		tag := "webdav"
		switch mode {
		case webdavWizardResetRemote:
			tag = "reset-remote"
		case webdavWizardOverwriteRemote:
			tag = "overwrite-remote"
		}
		bp, berr := a.webdavEnsureSafetyBackup(ctx, syncer, tag)
		if berr != nil {
			msg := a.webdavFormatError(berr)
			a.webdavLogf("webdav backup failed: %s", msg)
			a.onUI(func() {
				a.webdavSync.mu.Lock()
				a.webdavSync.busy = false
				a.webdavSync.phaseText = ""
				a.webdavSync.syncMsg = tr("备份本地文库失败，未执行同步：") + msg
				a.webdavSync.syncKind = webdavMsgErr
				a.webdavSync.mu.Unlock()
				a.webdavInvalidateUI()
			})
			return
		}
		backupPath = bp
	}

	var rep *sync.WebDAVSyncReport
	var err error
	switch mode {
	case webdavWizardResetRemote:
		rep, err = syncer.ResetToRemote(ctx, lib)
	case webdavWizardOverwriteRemote:
		rep, err = syncer.OverwriteRemote(ctx, lib)
	default:
		rep, err = syncer.Sync(ctx, lib)
	}

	if rep != nil && rep.BackupPath != "" && backupPath == "" {
		backupPath = rep.BackupPath
	}

	if err != nil {
		msg := a.webdavFormatError(err)
		a.webdavLogf("webdav sync failed: mode=%s err=%s", mode, msg)
		a.onUI(func() {
			a.webdavSync.mu.Lock()
			a.webdavSync.busy = false
			a.webdavSync.phaseText = ""
			a.webdavSync.syncMsg = tr("同步失败：") + msg
			a.webdavSync.syncKind = webdavMsgErr
			a.webdavSync.mu.Unlock()
			a.setStatus(tr("WebDAV 同步失败：") + msg)
			a.webdavInvalidateUI()
		})
		return
	}

	a.webdavMarkFirstSyncDone(normURL)
	stamp := a.webdavNow().Format("2006-01-02 15:04:05")
	summary := formatWebDAVReportSummary(rep)
	if a.st != nil {
		_ = a.st.SetPref(prefWebDAVLastSyncAt, stamp)
		_ = a.st.SetPref(prefWebDAVLastSummary, summary)
	}

	var doneText string
	switch mode {
	case webdavWizardResetRemote:
		doneText = tr("已按网盘内容还原本地文库")
	case webdavWizardOverwriteRemote:
		doneText = tr("已将这台电脑的文库上传覆盖到网盘")
	default:
		doneText = tr("同步完成")
	}
	if backupPath != "" {
		doneText += trf("（已自动备份本地数据库：%s）", filepath.Base(backupPath))
	}

	a.webdavLogf("webdav sync ok: mode=%s summary=%s", mode, summary)
	conflicts, _ := a.st.ListUnresolvedConflicts()

	a.onUI(func() {
		a.webdavSync.mu.Lock()
		a.webdavSync.busy = false
		a.webdavSync.phaseText = ""
		a.webdavSync.wizardOpen = false
		a.webdavSync.lastReport = rep
		if backupPath != "" {
			a.webdavSync.lastBackupPath = backupPath
		}
		a.webdavSync.syncMsg = doneText
		a.webdavSync.syncKind = webdavMsgOK
		a.webdavSync.conflicts = conflicts
		a.webdavSync.conflictsLoaded = true
		a.webdavSync.mu.Unlock()

		if a.cur.kind != "" {
			a.refreshLibrary(a.selID)
		} else {
			a.stats = ""
		}
		a.setStatus(tr("WebDAV：") + doneText)
		a.webdavInvalidateUI()
	})
}

func (a *App) webdavReloadConflicts() {
	if a.st == nil {
		return
	}
	list, err := a.st.ListUnresolvedConflicts()
	if err != nil {
		a.webdavLogf("list unresolved conflicts: %v", err)
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.conflicts = list
	a.webdavSync.conflictsLoaded = true
	a.webdavSync.mu.Unlock()
}

func (a *App) webdavResolveConflict(id int64) {
	if a.st == nil {
		return
	}
	if err := a.st.ResolveConflict(id); err != nil {
		a.setStatus(tr("标记冲突失败：") + a.webdavFormatError(err))
		return
	}
	a.webdavSync.mu.Lock()
	if a.webdavSync.expandedConflict == id {
		a.webdavSync.expandedConflict = 0
	}
	a.webdavSync.mu.Unlock()
	a.webdavReloadConflicts()
	a.setStatus(tr("已将该条冲突标记为已处理"))
	a.webdavInvalidateUI()
}

// startWebDAVSync starts the background periodic WebDAV sync scheduler.
func (a *App) startWebDAVSync() {
	if a.st == nil {
		return
	}
	s := &a.webdavSync
	s.schedMu.Lock()
	if s.schedStop != nil {
		s.schedMu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	wakeCh := make(chan struct{}, 1)
	doneCh := make(chan struct{})
	s.schedStop = stopCh
	s.schedWake = wakeCh
	s.schedDone = doneCh
	s.schedMu.Unlock()

	go func() {
		defer close(doneCh)
		timer := time.NewTimer(time.Duration(a.webdavIntervalSec()) * time.Second)
		defer timer.Stop()

		resetTimer := func() {
			d := time.Duration(a.webdavIntervalSec()) * time.Second
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d)
		}

		for {
			select {
			case <-stopCh:
				return
			case <-wakeCh:
				resetTimer()
			case <-timer.C:
				a.webdavAutoTick(stopCh)
				resetTimer()
			}
		}
	}()
}

func (a *App) wakeWebDAVSyncScheduler() {
	s := &a.webdavSync
	s.schedMu.Lock()
	wake := s.schedWake
	s.schedMu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

func (a *App) webdavAutoTick(stopCh <-chan struct{}) {
	if !a.webdavEnabled() || !a.webdavAutoEnabled() {
		return
	}
	client, normURL, err := a.webdavBuildClient()
	if err != nil || !a.webdavFirstSyncDone(normURL) {
		return
	}
	select {
	case <-stopCh:
		return
	default:
	}

	ctx, done, ok := a.webdavBeginAsync()
	if !ok {
		return
	}
	defer done()
	a.webdavExecuteMode(ctx, client, normURL, webdavWizardMerge, false)
}

// stopWebDAVSync stops the periodic WebDAV sync scheduler and waits for any
// in-flight sync operation to complete before database shutdown.
func (a *App) stopWebDAVSync() {
	s := &a.webdavSync
	s.schedMu.Lock()
	stopCh := s.schedStop
	doneCh := s.schedDone
	s.schedStop = nil
	s.schedWake = nil
	s.schedDone = nil
	s.schedMu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	s.activeMu.Lock()
	if s.activeAbort != nil {
		s.activeAbort()
	}
	s.activeMu.Unlock()

	if doneCh != nil {
		<-doneCh
	}
	s.wg.Wait()
}
