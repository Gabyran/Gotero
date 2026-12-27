package app

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/sync"
)

const (
	prefWebDAVDownloadMode = sync.DownloadModePrefKey
	downloadModeAtSync     = sync.DownloadModeAtSync
	downloadModeOnDemand   = sync.DownloadModeOnDemand
)

func syncBiText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func (a *App) webdavDownloadMode() string {
	if a.st == nil {
		return downloadModeAtSync
	}
	if strings.EqualFold(strings.TrimSpace(a.st.Pref(prefWebDAVDownloadMode, "")), downloadModeOnDemand) {
		return downloadModeOnDemand
	}
	return downloadModeAtSync
}

func (a *App) webdavDownloadOnDemand() bool {
	return a.webdavDownloadMode() == downloadModeOnDemand
}

func (a *App) webdavResolvedTargetKey() string {
	if a.syncBackend() == syncBackendS3 {
		var bucket, ep, prefix string
		if a.st != nil {
			bucket = strings.TrimSpace(a.st.Pref(prefS3Bucket, ""))
			ep = strings.TrimSpace(a.st.Pref(prefS3Endpoint, ""))
			prefix = strings.TrimSpace(a.st.Pref(prefS3Prefix, ""))
		}
		if bucket == "" {
			return a.webdavTargetKey()
		}
		cfg := sync.S3Config{
			Endpoint: ep,
			Bucket:   bucket,
			Prefix:   prefix,
		}
		if norm, err := sync.NormalizeS3Config(sync.S3Config{
			Endpoint:        cfg.Endpoint,
			Bucket:          cfg.Bucket,
			Prefix:          cfg.Prefix,
			Region:          "auto",
			AccessKeyID:     "k",
			SecretAccessKey: "s",
		}); err == nil {
			return norm.CanonicalKey()
		}
		return cfg.CanonicalKey()
	}
	if u := normalizeWebDAVURL(a.webdavEffectiveURL()); u != "" {
		return u
	}
	return a.webdavTargetKey()
}

func downloadModeOptionLabels() []string {
	return []string{
		syncBiText("同步时下载全部", "Download All at Sync"),
		syncBiText("打开时按需下载", "Download As Needed"),
	}
}

func downloadModeOptionLabel(mode string) string {
	if mode == downloadModeOnDemand {
		return syncBiText("打开时按需下载", "Download As Needed")
	}
	return syncBiText("同步时下载全部", "Download All at Sync")
}

func downloadModeFromLabel(label string) string {
	if label == "打开时按需下载" || label == "Download As Needed" {
		return downloadModeOnDemand
	}
	return downloadModeAtSync
}

func formatSyncByteSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1024.0*1024.0*1024.0))
}

func (a *App) webdavAttachmentCacheCard(enabledSig *ui.Signal[bool]) {
	st := &a.webdavSync
	rev := st.sig()
	modeLabelSig := ui.NewSignal(downloadModeOptionLabel(a.webdavDownloadMode()))

	ui.Watch(func() int { return rev.Get() + a.sig().prefsRev.Get() }, func(int, int) {
		want := downloadModeOptionLabel(a.webdavDownloadMode())
		if modeLabelSig.Peek() != want {
			modeLabelSig.Set(want)
		}
	})

	a.settingsCard(func() {
		a.settingsRow(
			syncBiText("附件下载方式", "Attachment Download Mode"),
			syncBiText("选择同步时下载全部附件，或打开时按需下载以节省本机空间", "Download all attachments during sync, or download as needed when opened"),
			func() {
				marginSelect(modeLabelSig, downloadModeOptionLabels()).
					Style(s.FontSize(settingsTextSize), s.Width(168)).
					Label(syncBiText("附件下载方式", "Attachment Download Mode")).
					OnChange(func() {
						mode := downloadModeFromLabel(modeLabelSig.Peek())
						if a.st != nil {
							_ = a.st.SetPref(prefWebDAVDownloadMode, mode)
						}
						a.prefsChanged()
					})
			},
		)

		a.settingsRowSep()

		a.settingsRow(
			syncBiText("已同步附件缓存", "Synced Attachment Cache"),
			syncBiText("仅清理已确认同步且未打开的本地附件副本，不会影响未上传或外部链接附件", "Only removes cached copies of confirmed synced, unopened attachments"),
			func() {
				ui.Button(syncBiText("清理已同步附件缓存", "Clean Synced Attachment Cache")).
					Disabled(func() bool {
						rev.Get()
						_ = enabledSig.Get()
						return a.webdavSnapshotUI().busy
					}).
					OnClick(a.webdavCleanCacheClicked)
			},
		)

		ui.Show(func() bool {
			rev.Get()
			st.mu.Lock()
			msg := st.cacheEvictMsg
			st.mu.Unlock()
			return msg != ""
		}, func() {
			a.settingsRowSep()
			ui.Row().Style(s.Padding(spaceGroup, spaceInset)).Children(func() {
				ui.Text(func() string {
					rev.Get()
					st.mu.Lock()
					msg := st.cacheEvictMsg
					st.mu.Unlock()
					return msg
				}).Style(s.FontSize(settingsRowDesc), s.TextColor(func() s.Color {
					rev.Get()
					st.mu.Lock()
					kind := st.cacheEvictKind
					st.mu.Unlock()
					return webdavMsgColor(kind)
				}))
			})
		})
	})
}

func (a *App) webdavCleanCacheClicked() {
	if a.st == nil {
		return
	}
	if !a.webdavEnabled() {
		msg := syncBiText("请先开启同步后再清理已同步附件缓存", "Enable sync before cleaning synced attachment cache")
		a.webdavSync.mu.Lock()
		a.webdavSync.cacheEvictKind = webdavMsgWarn
		a.webdavSync.cacheEvictMsg = msg
		a.webdavSync.mu.Unlock()
		a.setStatus(msg)
		a.webdavInvalidateUI()
		return
	}
	a.webdavSync.mu.Lock()
	a.webdavSync.cacheEvictMsg = syncBiText("正在清理已同步附件缓存…", "Cleaning synced attachment cache…")
	a.webdavSync.cacheEvictKind = webdavMsgNone
	a.webdavSync.mu.Unlock()
	a.webdavInvalidateUI()

	a.bg(func() {
		rep, err := a.evictAttachmentCache(0)
		a.onUI(func() {
			a.webdavSync.mu.Lock()
			if err != nil {
				a.webdavSync.cacheEvictKind = webdavMsgErr
				a.webdavSync.cacheEvictMsg = syncBiText("清理附件缓存失败：", "Failed to clean attachment cache: ") + err.Error()
			} else {
				a.webdavSync.cacheEvictKind = webdavMsgOK
				if i18n.Current() == i18n.EnUS {
					a.webdavSync.cacheEvictMsg = fmt.Sprintf("Cleaned %d synced attachment caches, freed %s", rep.EvictedCount, formatSyncByteSize(rep.FreedBytes))
				} else {
					a.webdavSync.cacheEvictMsg = fmt.Sprintf("已清理 %d 个已同步附件缓存，释放 %s", rep.EvictedCount, formatSyncByteSize(rep.FreedBytes))
				}
			}
			msg := a.webdavSync.cacheEvictMsg
			a.webdavSync.mu.Unlock()
			a.setStatus(msg)
			a.webdavInvalidateUI()
		})
	})
}

func (a *App) openAttachmentKeys() map[string]bool {
	openKeys := map[string]bool{}
	for _, t := range a.allTabs() {
		if t == nil || t.kind != tabReader {
			continue
		}
		if t.key != "" {
			openKeys[t.key] = true
		} else if t.att != 0 && a.st != nil {
			if k, err := a.st.ItemKey(t.att); err == nil && k != "" {
				openKeys[k] = true
			}
		}
	}
	for _, pw := range a.popoutWindows() {
		if pw == nil {
			continue
		}
		if pw.tab != nil && pw.tab.key != "" {
			openKeys[pw.tab.key] = true
		} else if pw.att != 0 && a.st != nil {
			if k, err := a.st.ItemKey(pw.att); err == nil && k != "" {
				openKeys[k] = true
			}
		}
	}
	return openKeys
}

func (a *App) pendingOplogKeys() map[string]bool {
	pendingKeys := map[string]bool{}
	if a.st == nil {
		return pendingKeys
	}
	pushedSeq, err := a.st.PushedSeq()
	if err != nil {
		return pendingKeys
	}
	entries, err := a.st.PendingOplog(pushedSeq)
	if err != nil {
		return pendingKeys
	}
	for _, e := range entries {
		if e.EntityKey != "" {
			pendingKeys[e.EntityKey] = true
		}
	}
	return pendingKeys
}

func (a *App) isOnDemandFetching(attKey string) bool {
	a.webdavSync.mu.Lock()
	defer a.webdavSync.mu.Unlock()
	if a.webdavSync.onDemandFetching == nil {
		return false
	}
	return a.webdavSync.onDemandFetching[attKey]
}

func (a *App) evictAttachmentCache(maxBytes int64) (sync.EvictReport, error) {
	if a.st == nil || strings.TrimSpace(a.dir) == "" || !a.webdavEnabled() {
		return sync.EvictReport{}, nil
	}
	rem, tk, _, err := a.webdavBuildRemote()
	if err != nil || rem == nil {
		return sync.EvictReport{}, nil
	}
	targetKey := tk
	if targetKey == "" {
		targetKey = a.webdavResolvedTargetKey()
	}
	if targetKey == "" {
		return sync.EvictReport{}, nil
	}
	fileRem := rem.Sub("zotero")

	storageDir := filepath.Join(a.dir, "storage")
	openKeys := a.openAttachmentKeys()
	pendingKeys := a.pendingOplogKeys()
	lib := a.webdavEnsureUserLibrary()
	ctx := context.Background()

	return sync.EvictAttachmentCache(storageDir, maxBytes, func(attKey string) bool {
		return a.isAttachmentSafeToEvict(ctx, lib, targetKey, fileRem, attKey, openKeys, pendingKeys)
	})
}

func (a *App) isAttachmentSafeToEvict(ctx context.Context, lib sync.Library, targetKey string, fileRem sync.RemoteStorage, attKey string, openKeys, pendingKeys map[string]bool) bool {
	if attKey == "" || targetKey == "" || openKeys[attKey] || pendingKeys[attKey] || a.isOnDemandFetching(attKey) {
		return false
	}
	obj, ok, err := a.st.GetObject(ctx, lib, sync.TypeItem, attKey)
	if err != nil || !ok || obj == nil {
		return false
	}
	if del, _ := obj.Data["deleted"].(bool); del {
		return false
	}
	if !sync.IsFileAttachment(obj.Data) {
		return false
	}

	r, err := a.st.Query(`SELECT a.path
		FROM items i JOIN attachments a ON a.item=i.id
		WHERE i.library=? AND i.key=? AND i.deleted=0`, int(lib.ID), attKey)
	if err != nil || !r.Next() {
		return false
	}
	if !strings.HasPrefix(r.Str("path"), "storage:") {
		return false
	}

	stat, err := a.st.Stat(ctx, attKey)
	if err != nil || !stat.Exists {
		return false
	}
	rc, err := a.st.Open(ctx, attKey)
	if err != nil {
		return false
	}
	h := md5.New()
	_, copyErr := io.Copy(h, rc)
	_ = rc.Close()
	if copyErr != nil {
		return false
	}
	localMD5 := hex.EncodeToString(h.Sum(nil))
	if localMD5 == "" {
		return false
	}

	confirmedMD5, hasConfirmed, err := sync.GetConfirmedRemoteFileHash(ctx, a.st, lib, targetKey, attKey)
	if err != nil || !hasConfirmed || confirmedMD5 == "" || confirmedMD5 != localMD5 {
		return false
	}

	if fileRem == nil {
		return false
	}
	_, remoteHash, rok, rerr := fileRem.Properties(ctx, attKey)
	if rerr != nil {
		return false
	}
	if !rok || remoteHash == "" || remoteHash != localMD5 {
		_ = sync.DeleteConfirmedRemoteFileHash(ctx, a.st, lib, targetKey, attKey)
		return false
	}
	return true
}

func (a *App) maybeFetchAttachmentOnDemand(attID int64, content, find string) bool {
	if a.st == nil || !a.webdavEnabled() || !a.webdavDownloadOnDemand() {
		return false
	}
	if path, err := a.st.AttachmentLocalPath(attID); err == nil && path != "" {
		return false
	}
	attKey, err := a.st.ItemKey(attID)
	if err != nil || attKey == "" {
		return false
	}
	ctx := context.Background()
	lib := a.webdavEnsureUserLibrary()
	obj, ok, err := a.st.GetObject(ctx, lib, sync.TypeItem, attKey)
	if err != nil || !ok || obj == nil {
		return false
	}
	info, isFile := sync.GetAttachmentInfo(obj.Data)
	if !isFile {
		return false
	}
	if !obj.Synced && info.MD5 == "" && info.MTime == 0 {
		return false
	}

	a.webdavSync.mu.Lock()
	if a.webdavSync.onDemandFetching == nil {
		a.webdavSync.onDemandFetching = map[string]bool{}
	}
	if a.webdavSync.onDemandFetching[attKey] {
		a.webdavSync.mu.Unlock()
		a.setStatus(syncBiText("正在按需下载附件…", "Downloading attachment on demand…"))
		return true
	}
	a.webdavSync.onDemandFetching[attKey] = true
	a.webdavSync.mu.Unlock()

	a.setStatus(syncBiText("正在按需下载附件…", "Downloading attachment on demand…"))

	a.bg(func() {
		var fetchErr error
		remote, _, _, berr := a.webdavBuildRemote()
		if berr != nil {
			fetchErr = berr
		} else {
			syncer := a.webdavNewRemoteSyncer(remote)
			fetchErr = syncer.FetchAttachmentOnDemand(context.Background(), lib, attKey)
			if fetchErr == nil {
				_ = a.st.Exec(`UPDATE attachments SET sync_state=1 WHERE item=?`, attID)
			}
		}

		a.onUI(func() {
			a.webdavSync.mu.Lock()
			delete(a.webdavSync.onDemandFetching, attKey)
			a.webdavSync.mu.Unlock()

			if fetchErr != nil {
				a.setStatus(syncBiText("按需下载附件失败：", "On-demand attachment download failed: ") + a.webdavFormatError(fetchErr))
				return
			}
			a.setStatus(syncBiText("附件下载完成，正在打开…", "Attachment downloaded, opening…"))
			a.openAttachmentDirect(attID, content, find)
		})
	})
	return true
}
