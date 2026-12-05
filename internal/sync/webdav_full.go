package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	settingKeyFirstBackup = "_gotero_webdav_first_backup"
	settingPrefixMeta     = "_gotero_webdav_manifest:"
	settingPrefixHLC      = "_gotero_webdav_hlc:"
)

var webdavIgnoreFields = []string{"mtime", "md5", "dateAdded", "dateModified"}

// WebDAVLocalStore is the local database contract required by WebDAVFullSyncer.
// *store.Store satisfies WebDAVLocalStore directly.
type WebDAVLocalStore interface {
	Store
	DeviceID() string
	Clock() *Clock
	ObserveHLC(remote HLC) (HLC, error)
	PendingOplog(afterSeq int64) ([]OpEntry, error)
	MarkOplogPushed(upToSeq int64) error
	PushedSeq() (int64, error)
	SyncCursorState() (SyncCursorState, error)
	SaveRemoteCursor(cursor DeviceCursor) error
	RemoteCursor(deviceID string) (DeviceCursor, bool, error)
	SaveEntityBase(lib Library, entityType OpEntityType, entityKey string, payload json.RawMessage) error
	EntityBase(lib Library, entityType OpEntityType, entityKey string) (json.RawMessage, bool, error)
	ApplyRemote(fn func() error) error
}

// ConflictRecord captures a losing/conflicting value recorded silently during
// WebDAV sync so users can inspect or recover it later without modal prompts.
type ConflictRecord struct {
	EntityType    OpEntityType `json:"entityType"`
	EntityKey     string       `json:"entityKey"`
	Field         string       `json:"field,omitempty"`
	LocalDevice   string       `json:"localDevice,omitempty"`
	RemoteDevice  string       `json:"remoteDevice,omitempty"`
	LocalHLC      HLC          `json:"localHlc,omitempty"`
	RemoteHLC     HLC          `json:"remoteHlc,omitempty"`
	Winner        string       `json:"winner"`
	LocalValue    string       `json:"localValue,omitempty"`
	RemoteValue   string       `json:"remoteValue,omitempty"`
	LocalPayload  string       `json:"localPayload,omitempty"`
	RemotePayload string       `json:"remotePayload,omitempty"`
}

// ConflictRecorder persists ConflictRecord entries.
type ConflictRecorder interface {
	RecordConflict(ctx context.Context, c ConflictRecord) (int64, error)
}

// WebDAVSyncReport summarizes one run of WebDAVFullSyncer.
type WebDAVSyncReport struct {
	PushedOps     int
	PulledOps     int
	AppliedOps    int
	Conflicts     int
	Files         *FileReport
	BackupPath    string
	ProbeRequests int
}

// WebDAVFullSyncer implements lock-free, per-device append-only WebDAV full
// library synchronization over gotero-sync/<device-id>/ and zotero/<KEY>.zip.
type WebDAVFullSyncer struct {
	Store      WebDAVLocalStore
	Conflicts  ConflictRecorder
	OnConflict func(ctx context.Context, c ConflictRecord) error
	WebDAV     *WebDAVClient
	FileWebDAV *WebDAVClient
	Remote     RemoteStorage
	FileRemote RemoteStorage
	Files      FileStorage
	DBPath     string
	Status     func(Status)
	Now        func() time.Time
}

type manifestMeta struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Size         int64  `json:"size,omitempty"`
	HeadSeq      int64  `json:"headSeq"`
}

func bareETag(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[:2] == "W/" || s[:2] == "w/") {
		s = strings.TrimSpace(s[2:])
	}
	return strings.Trim(s, `"`)
}

func (m manifestMeta) matches(res DAVResource) bool {
	if res.Path == "" {
		return false
	}
	if a, b := bareETag(m.ETag), bareETag(res.ETag); a != "" && b != "" {
		return a == b
	}
	if m.LastModified != "" && res.LastModified != "" {
		return m.LastModified == res.LastModified && m.Size == res.Size
	}
	return false
}

type remoteDevice struct {
	deviceID    string
	manifestRes DAVResource
	hasManifest bool
}

type pendingKey struct {
	lib        string
	entityType OpEntityType
	entityKey  string
}

type pulledDeviceBatch struct {
	deviceID    string
	manifest    DeviceManifest
	manifestRes DAVResource
	maxSeq      int64
	maxHLC      HLC
	entries     []OpEntry
}

func (s *WebDAVFullSyncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *WebDAVFullSyncer) status(phase Phase, msg string) {
	if s.Status != nil {
		s.Status(Status{Phase: phase, Message: msg})
	}
}

func (s *WebDAVFullSyncer) remote() RemoteStorage {
	if s.Remote != nil {
		return s.Remote
	}
	return WebDAVRemote(s.WebDAV)
}

func (s *WebDAVFullSyncer) fileRemote() RemoteStorage {
	if s.FileRemote != nil {
		return s.FileRemote
	}
	if s.FileWebDAV != nil {
		return WebDAVRemote(s.FileWebDAV)
	}
	rem := s.remote()
	if rem == nil {
		return nil
	}
	return rem.Sub("zotero")
}

func normalizeLibrary(lib Library) Library {
	if lib.Type == "" && lib.ID == 0 {
		return Library{Type: UserLibrary, ID: 1}
	}
	if lib.Type == "" {
		lib.Type = UserLibrary
	}
	return lib
}

// BackupBeforeFirstSync creates a one-time backup of dbPath before the first
// WebDAV sync runs. Subsequent calls are no-ops once recorded in Store.
func (s *WebDAVFullSyncer) BackupBeforeFirstSync(ctx context.Context, dbPath string) (string, error) {
	if strings.TrimSpace(dbPath) == "" {
		return "", nil
	}
	if s.Store != nil {
		defaultLib := Library{Type: UserLibrary, ID: 1}
		if st, ok, err := s.Store.GetSetting(ctx, defaultLib, settingKeyFirstBackup); err == nil && ok {
			if existing, _ := st.Value.(string); existing != "" {
				return "", nil
			}
		}
	}
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}

	stamp := s.now().UTC().Format("20060102-150405")
	backupPath := fmt.Sprintf("%s.pre-webdav-%s.bak", dbPath, stamp)
	for i := 1; ; i++ {
		if _, err := os.Stat(backupPath); os.IsNotExist(err) {
			break
		}
		backupPath = fmt.Sprintf("%s.pre-webdav-%s-%d.bak", dbPath, stamp, i)
	}

	if err := copyFileAtomic(dbPath, backupPath); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar := dbPath + suffix
		if _, err := os.Stat(sidecar); err == nil {
			_ = copyFileAtomic(sidecar, backupPath+suffix)
		}
	}

	if s.Store != nil {
		defaultLib := Library{Type: UserLibrary, ID: 1}
		if err := s.Store.PutSetting(ctx, defaultLib, settingKeyFirstBackup, Setting{
			Value:  backupPath,
			Synced: true,
		}); err != nil {
			return backupPath, err
		}
	}
	return backupPath, nil
}

func copyFileAtomic(src, dst string) error {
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
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// Sync runs a full lock-free pull-then-push WebDAV synchronization round.
// When no local changes are pending and no remote device changed, Sync sends
// exactly 1 remote HTTP request (PROPFIND gotero-sync/).
func (s *WebDAVFullSyncer) Sync(ctx context.Context, lib Library) (*WebDAVSyncReport, error) {
	if s.Store == nil || s.remote() == nil {
		return nil, errors.New("sync: store and webdav client required")
	}
	lib = normalizeLibrary(lib)
	report := &WebDAVSyncReport{}

	if s.DBPath != "" {
		bp, err := s.BackupBeforeFirstSync(ctx, s.DBPath)
		if err != nil {
			return report, fmt.Errorf("sync: first-sync backup: %w", err)
		}
		report.BackupPath = bp
	}

	myDeviceID := s.Store.DeviceID()
	if strings.TrimSpace(myDeviceID) == "" {
		return report, errors.New("sync: local deviceID is empty")
	}

	pushedSeq, err := s.Store.PushedSeq()
	if err != nil {
		return report, err
	}
	pending, err := s.Store.PendingOplog(pushedSeq)
	if err != nil {
		return report, err
	}

	pendingByKey := make(map[pendingKey]OpEntry, len(pending))
	pendingItemByKey := make(map[string]OpEntry, len(pending))
	for _, p := range pending {
		pLib := p.Library
		if pLib == "" {
			pLib = lib.String()
		}
		pendingByKey[pendingKey{lib: pLib, entityType: p.EntityType, entityKey: p.EntityKey}] = p
		if isItemDomain(p.EntityType) {
			pendingItemByKey[pLib+"|"+p.EntityKey] = p
		}
	}

	// 1. Pull phase (1 PROPFIND probe + changed remote manifests/batches only).
	s.status(PhaseDownload, "checking remote changes")
	devices, err := s.discoverRemoteDevices(ctx, myDeviceID, false)
	report.ProbeRequests++
	if err != nil {
		return report, err
	}

	var pulledDevices []pulledDeviceBatch
	var metaUpdates []pulledDeviceBatch
	var allRemoteOps []OpEntry
	for _, dev := range devices {
		cursor, hasCursor, err := s.Store.RemoteCursor(dev.deviceID)
		if err != nil {
			return report, err
		}
		savedMeta := s.loadManifestMeta(ctx, lib, dev.deviceID)
		if hasCursor && dev.hasManifest && savedMeta.matches(dev.manifestRes) && cursor.LastSeq >= savedMeta.HeadSeq {
			continue
		}

		manifestBytes, err := s.remote().GetBytes(ctx, DeviceManifestPath(dev.deviceID))
		if err != nil {
			if IsStatus(err, 404) {
				continue
			}
			return report, err
		}
		manifest, err := DecodeDeviceManifest(manifestBytes)
		if err != nil {
			return report, fmt.Errorf("sync: decode manifest %s: %w", dev.deviceID, err)
		}

		batches := manifest.PendingBatches(cursor.LastSeq)
		if len(batches) == 0 {
			if dev.hasManifest {
				metaUpdates = append(metaUpdates, pulledDeviceBatch{
					deviceID:    dev.deviceID,
					manifest:    manifest,
					manifestRes: dev.manifestRes,
				})
			}
			continue
		}

		var devEntries []OpEntry
		maxSeq := cursor.LastSeq
		maxHLC := cursor.LastHLC
		for _, b := range batches {
			batchPath := b.Filename
			if !strings.HasPrefix(batchPath, SyncRootDir+"/") {
				batchPath = path.Join(DeviceLogDir(dev.deviceID), b.Filename)
			}
			raw, err := s.remote().GetBytes(ctx, batchPath)
			if err != nil {
				return report, err
			}
			if b.SHA256 != "" {
				sum := sha256Hex(raw)
				if sum != b.SHA256 {
					return report, fmt.Errorf("sync: batch %s sha256 mismatch: got %s want %s", batchPath, sum, b.SHA256)
				}
			}
			ops, err := UnmarshalOpLog(raw)
			if err != nil {
				return report, fmt.Errorf("sync: parse batch %s: %w", batchPath, err)
			}
			for _, op := range ops {
				if op.Seq > 0 && op.Seq <= cursor.LastSeq {
					continue
				}
				if op.Seq > maxSeq {
					maxSeq = op.Seq
				}
				if op.HLC.After(maxHLC) {
					maxHLC = op.HLC
				}
				devEntries = append(devEntries, op)
			}
		}
		if manifest.HeadSeq > maxSeq {
			maxSeq = manifest.HeadSeq
		}
		if manifest.HeadHLC.After(maxHLC) {
			maxHLC = manifest.HeadHLC
		}

		pulledDevices = append(pulledDevices, pulledDeviceBatch{
			deviceID:    dev.deviceID,
			manifest:    manifest,
			manifestRes: dev.manifestRes,
			maxSeq:      maxSeq,
			maxHLC:      maxHLC,
			entries:     devEntries,
		})
		allRemoteOps = append(allRemoteOps, devEntries...)
	}

	report.PulledOps = len(allRemoteOps)

	overriddenPush := map[int64]OpEntry{}
	supersededPush := map[int64]bool{}
	mergedBases := map[pendingKey]json.RawMessage{}
	pulledAttachment := false

	if len(allRemoteOps) > 0 {
		SortOpEntries(allRemoteOps)
		if err := s.Store.ApplyRemote(func() error {
			for _, op := range allRemoteOps {
				if _, err := s.Store.ObserveHLC(op.HLC); err != nil {
					return err
				}
				applied, attTouched, err := s.applyRemoteOp(ctx, lib, myDeviceID, op, pendingByKey, pendingItemByKey, overriddenPush, supersededPush, mergedBases, false, report)
				if err != nil {
					return err
				}
				if applied {
					report.AppliedOps++
				}
				if attTouched {
					pulledAttachment = true
				}
			}
			return nil
		}); err != nil {
			return report, err
		}

		for _, pd := range pulledDevices {
			if err := s.Store.SaveRemoteCursor(DeviceCursor{
				DeviceID:  pd.deviceID,
				LastSeq:   pd.maxSeq,
				LastHLC:   pd.maxHLC,
				UpdatedAt: s.now().UTC().Format(time.RFC3339),
			}); err != nil {
				return report, err
			}
			if pd.hasManifest() {
				if err := s.saveManifestMeta(ctx, lib, pd.deviceID, manifestMeta{
					ETag:         pd.manifestRes.ETag,
					LastModified: pd.manifestRes.LastModified,
					Size:         pd.manifestRes.Size,
					HeadSeq:      pd.manifest.HeadSeq,
				}); err != nil {
					return report, err
				}
			}
		}
	}
	for _, mu := range metaUpdates {
		if err := s.saveManifestMeta(ctx, lib, mu.deviceID, manifestMeta{
			ETag:         mu.manifestRes.ETag,
			LastModified: mu.manifestRes.LastModified,
			Size:         mu.manifestRes.Size,
			HeadSeq:      mu.manifest.HeadSeq,
		}); err != nil {
			return report, err
		}
	}

	// 2. Push phase (append to gotero-sync/<my-device-id>/ only).
	pushedAttachment := false
	if len(pending) > 0 {
		var toPush []OpEntry
		var maxPendingSeq int64
		for _, p := range pending {
			if p.Seq > maxPendingSeq {
				maxPendingSeq = p.Seq
			}
			if isAttachmentOp(p) {
				pushedAttachment = true
			}
			if supersededPush[p.Seq] {
				continue
			}
			if ov, ok := overriddenPush[p.Seq]; ok {
				toPush = append(toPush, ov)
			} else {
				toPush = append(toPush, p)
			}
		}

		if len(toPush) > 0 {
			s.status(PhaseUpload, fmt.Sprintf("uploading %d changes", len(toPush)))
			if err := s.pushDeviceBatch(ctx, lib, myDeviceID, toPush); err != nil {
				return report, err
			}
			report.PushedOps = len(toPush)
		}

		if err := s.Store.MarkOplogPushed(maxPendingSeq); err != nil {
			return report, err
		}
		for _, p := range toPush {
			opLib := parseOpLibrary(p.Library, lib)
			if p.Op == OpKindUpsert && len(p.Payload) > 0 {
				_ = s.Store.SaveEntityBase(opLib, p.EntityType, p.EntityKey, p.Payload)
			} else if p.Op == OpKindDelete {
				_ = s.Store.SaveEntityBase(opLib, p.EntityType, p.EntityKey, nil)
			}
			_ = s.saveEntityHLC(ctx, opLib, entityHLCKey(p.EntityType, p.EntityKey), p.HLC)
		}
	}

	// Restore exact post-merge entity bases so MarkOplogPushed never overwrites
	// merged state with pre-merge pending payloads.
	for pk, raw := range mergedBases {
		opLib := parseOpLibrary(pk.lib, lib)
		if err := s.Store.SaveEntityBase(opLib, pk.entityType, pk.entityKey, raw); err != nil {
			return report, err
		}
	}

	// 3. Attachment file sync (zotero/<KEY>.zip). Skip HTTP calls completely on idle rounds.
	if s.Files != nil {
		needsFiles, err := s.needsAttachmentSync(ctx, lib, pushedAttachment || pulledAttachment)
		if err != nil {
			return report, err
		}
		if needsFiles {
			fs := &FileSyncer{
				Store:  s.Store,
				Files:  s.Files,
				Mode:   FileModeWebDAV,
				Remote: s.fileRemote(),
				Status: s.Status,
				Now:    s.Now,
			}
			var fileRep *FileReport
			if err := s.Store.ApplyRemote(func() error {
				var ferr error
				fileRep, ferr = fs.Sync(ctx, lib)
				return ferr
			}); err != nil {
				report.Files = fileRep
				return report, err
			}
			report.Files = fileRep
		}
	}

	s.status(PhaseDone, "up to date")
	return report, nil
}

func (b pulledDeviceBatch) hasManifest() bool {
	return b.manifestRes.Path != ""
}

func (s *WebDAVFullSyncer) pushDeviceBatch(ctx context.Context, lib Library, myDeviceID string, entries []OpEntry) error {
	rem := s.remote()
	var manifest DeviceManifest
	manifestExists := false
	rawManifest, err := rem.GetBytes(ctx, DeviceManifestPath(myDeviceID))
	if err == nil {
		manifest, err = DecodeDeviceManifest(rawManifest)
		if err != nil {
			return fmt.Errorf("sync: decode local remote manifest: %w", err)
		}
		manifestExists = true
	} else if !IsStatus(err, 404) {
		return err
	}

	if !manifestExists {
		if err := rem.EnsureDir(ctx, DeviceLogDir(myDeviceID)); err != nil {
			return err
		}
		manifest = DeviceManifest{Version: 1, DeviceID: myDeviceID}
	}

	// Recover idempotently if an earlier attempt already uploaded this manifest
	// before MarkOplogPushed succeeded.
	var unsent []OpEntry
	for _, e := range entries {
		if e.Seq > 0 && e.Seq <= manifest.HeadSeq {
			continue
		}
		unsent = append(unsent, e)
	}
	if len(unsent) == 0 {
		return nil
	}

	rawBatch, err := MarshalOpLog(unsent)
	if err != nil {
		return err
	}
	batchNum := int64(len(manifest.Batches)) + 1
	for _, b := range manifest.Batches {
		if strings.HasPrefix(path.Base(b.Filename), "ops-") {
			stem := strings.TrimSuffix(strings.TrimPrefix(path.Base(b.Filename), "ops-"), ".jsonl")
			if n, perr := strconv.ParseInt(stem, 10, 64); perr == nil && n >= batchNum {
				batchNum = n + 1
			}
		}
	}

	batchPath := DeviceBatchPath(myDeviceID, batchNum)
	if err := rem.PutBytes(ctx, batchPath, rawBatch, "application/x-ndjson"); err != nil {
		return err
	}

	minSeq := unsent[0].Seq
	maxSeq := unsent[len(unsent)-1].Seq
	minHLC := unsent[0].HLC
	maxHLC := unsent[0].HLC
	for _, e := range unsent {
		if e.Seq < minSeq {
			minSeq = e.Seq
		}
		if e.Seq > maxSeq {
			maxSeq = e.Seq
		}
		if e.HLC.Before(minHLC) {
			minHLC = e.HLC
		}
		if e.HLC.After(maxHLC) {
			maxHLC = e.HLC
		}
	}
	if maxSeq > manifest.HeadSeq {
		manifest.HeadSeq = maxSeq
	}
	if maxHLC.After(manifest.HeadHLC) {
		manifest.HeadHLC = maxHLC
	}
	nowStr := s.now().UTC().Format(time.RFC3339)
	manifest.UpdatedAt = nowStr
	manifest.Batches = append(manifest.Batches, OpBatchMeta{
		BatchID:  fmt.Sprintf("%s-%09d", myDeviceID, batchNum),
		Filename: path.Base(batchPath),
		MinSeq:   minSeq,
		MaxSeq:   maxSeq,
		MinHLC:   minHLC,
		MaxHLC:   maxHLC,
		Count:    len(unsent),
		SHA256:   sha256Hex(rawBatch),
		Created:  nowStr,
	})

	encodedManifest, err := EncodeDeviceManifest(manifest)
	if err != nil {
		return err
	}
	return rem.PutBytes(ctx, DeviceManifestPath(myDeviceID), encodedManifest, "application/json")
}

func (s *WebDAVFullSyncer) discoverRemoteDevices(ctx context.Context, myDeviceID string, includeSelf bool) ([]remoteDevice, error) {
	resources, err := s.remote().List(ctx, SyncRootDir+"/", true)
	if err != nil {
		if IsStatus(err, 404) {
			return nil, nil
		}
		return nil, err
	}

	byDev := map[string]*remoteDevice{}
	for _, res := range resources {
		p := strings.TrimPrefix(res.Path, SyncRootDir)
		p = strings.TrimPrefix(p, "/")
		if p == "" {
			continue
		}
		parts := strings.SplitN(p, "/", 2)
		devID := parts[0]
		if devID == "" || (!includeSelf && devID == myDeviceID) {
			continue
		}
		rd, ok := byDev[devID]
		if !ok {
			rd = &remoteDevice{deviceID: devID}
			byDev[devID] = rd
		}
		if len(parts) == 2 && parts[1] == "manifest.json" {
			rd.manifestRes = res
			rd.hasManifest = true
		}
	}

	devIDs := make([]string, 0, len(byDev))
	for id := range byDev {
		devIDs = append(devIDs, id)
	}
	sort.Strings(devIDs)
	out := make([]remoteDevice, 0, len(devIDs))
	for _, id := range devIDs {
		out = append(out, *byDev[id])
	}
	return out, nil
}

func (s *WebDAVFullSyncer) applyRemoteOp(
	ctx context.Context,
	defaultLib Library,
	myDeviceID string,
	entry OpEntry,
	pendingByKey map[pendingKey]OpEntry,
	pendingItemByKey map[string]OpEntry,
	overriddenPush map[int64]OpEntry,
	supersededPush map[int64]bool,
	mergedBases map[pendingKey]json.RawMessage,
	forceRemote bool,
	report *WebDAVSyncReport,
) (applied bool, attTouched bool, err error) {
	opLib := parseOpLibrary(entry.Library, defaultLib)
	libStr := opLib.String()

	switch entry.EntityType {
	case OpEntityItem, OpEntityNote, OpEntityAnnotation, OpEntityCollection:
		objType := TypeItem
		if entry.EntityType == OpEntityCollection {
			objType = TypeCollection
		}

		var pendingOp *OpEntry
		if objType == TypeItem {
			if p, ok := pendingItemByKey[libStr+"|"+entry.EntityKey]; ok {
				cp := p
				pendingOp = &cp
			}
		} else {
			if p, ok := pendingByKey[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}]; ok {
				cp := p
				pendingOp = &cp
			}
		}

		hlcKey := entityHLCKey(entry.EntityType, entry.EntityKey)
		if objType == TypeItem {
			hlcKey = "item:" + entry.EntityKey
		}

		var localHLC HLC
		if !forceRemote {
			if pendingOp != nil {
				localHLC = pendingOp.HLC
			} else {
				localHLC = s.loadEntityHLC(ctx, opLib, hlcKey)
			}
		}

		localObj, localExists, err := s.Store.GetObject(ctx, opLib, objType, entry.EntityKey)
		if err != nil {
			return false, false, err
		}

		if entry.Op == OpKindDelete {
			if !localExists {
				if entry.HLC.After(localHLC) {
					_ = s.saveEntityHLC(ctx, opLib, hlcKey, entry.HLC)
				}
				if pendingOp != nil {
					supersededPush[pendingOp.Seq] = true
				}
				return true, false, nil
			}
			if localHLC.IsZero() || entry.HLC.After(localHLC) {
				if !localHLC.IsZero() || pendingOp != nil {
					localJSON, _ := json.Marshal(localObj.Data)
					_ = s.recordConflict(ctx, ConflictRecord{
						EntityType:    entry.EntityType,
						EntityKey:     entry.EntityKey,
						LocalDevice:   myDeviceID,
						RemoteDevice:  entry.DeviceID,
						LocalHLC:      localHLC,
						RemoteHLC:     entry.HLC,
						Winner:        "remote",
						LocalValue:    "present",
						RemoteValue:   "deleted",
						LocalPayload:  string(localJSON),
						RemotePayload: string(entry.Payload),
					})
					report.Conflicts++
				}
				if err := s.Store.DeleteObject(ctx, opLib, objType, entry.EntityKey); err != nil {
					return false, false, err
				}
				_ = s.Store.SaveEntityBase(opLib, entry.EntityType, entry.EntityKey, nil)
				mergedBases[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}] = nil
				_ = s.saveEntityHLC(ctx, opLib, hlcKey, entry.HLC)
				if pendingOp != nil {
					supersededPush[pendingOp.Seq] = true
				}
				return true, isAttachmentData(localObj.Data), nil
			}
			// Local edit is newer than remote delete.
			localJSON, _ := json.Marshal(localObj.Data)
			_ = s.recordConflict(ctx, ConflictRecord{
				EntityType:    entry.EntityType,
				EntityKey:     entry.EntityKey,
				LocalDevice:   myDeviceID,
				RemoteDevice:  entry.DeviceID,
				LocalHLC:      localHLC,
				RemoteHLC:     entry.HLC,
				Winner:        "local",
				LocalValue:    "present",
				RemoteValue:   "deleted",
				LocalPayload:  string(localJSON),
				RemotePayload: string(entry.Payload),
			})
			report.Conflicts++
			return false, false, nil
		}

		// OpKindUpsert
		remoteData, err := entry.PayloadMap()
		if err != nil {
			return false, false, err
		}
		if remoteData == nil {
			remoteData = map[string]any{}
		}
		remoteData["key"] = entry.EntityKey
		attTouched = isAttachmentData(remoteData)

		if !localExists {
			if !localHLC.IsZero() && localHLC.After(entry.HLC) {
				_ = s.recordConflict(ctx, ConflictRecord{
					EntityType:    entry.EntityType,
					EntityKey:     entry.EntityKey,
					LocalDevice:   myDeviceID,
					RemoteDevice:  entry.DeviceID,
					LocalHLC:      localHLC,
					RemoteHLC:     entry.HLC,
					Winner:        "local",
					LocalValue:    "deleted",
					RemoteValue:   "present",
					RemotePayload: string(entry.Payload),
				})
				report.Conflicts++
				return false, false, nil
			}
			if !localHLC.IsZero() {
				_ = s.recordConflict(ctx, ConflictRecord{
					EntityType:    entry.EntityType,
					EntityKey:     entry.EntityKey,
					LocalDevice:   myDeviceID,
					RemoteDevice:  entry.DeviceID,
					LocalHLC:      localHLC,
					RemoteHLC:     entry.HLC,
					Winner:        "remote",
					LocalValue:    "deleted",
					RemoteValue:   "present",
					RemotePayload: string(entry.Payload),
				})
				report.Conflicts++
			}
			if err := s.Store.PutObject(ctx, opLib, objType, &Object{
				Key:    entry.EntityKey,
				Synced: true,
				Data:   remoteData,
			}); err != nil {
				return false, false, err
			}
			rawRemote, _ := json.Marshal(remoteData)
			_ = s.Store.SaveEntityBase(opLib, entry.EntityType, entry.EntityKey, rawRemote)
			mergedBases[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}] = rawRemote
			_ = s.saveEntityHLC(ctx, opLib, hlcKey, entry.HLC)
			return true, attTouched, nil
		}

		attTouched = attTouched || isAttachmentData(localObj.Data)
		if localHLC.IsZero() {
			if err := s.Store.PutObject(ctx, opLib, objType, &Object{
				Key:    entry.EntityKey,
				Synced: true,
				Data:   remoteData,
			}); err != nil {
				return false, false, err
			}
			rawRemote, _ := json.Marshal(remoteData)
			_ = s.Store.SaveEntityBase(opLib, entry.EntityType, entry.EntityKey, rawRemote)
			mergedBases[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}] = rawRemote
			_ = s.saveEntityHLC(ctx, opLib, hlcKey, entry.HLC)
			return true, attTouched, nil
		}

		baseData, err := entry.BasePayloadMap()
		if err != nil {
			return false, false, err
		}
		if baseData == nil && pendingOp != nil {
			if rawBase, ok, berr := s.Store.EntityBase(opLib, entry.EntityType, entry.EntityKey); berr == nil && ok {
				baseData, _ = decodeJSONMap(rawBase)
			}
		}

		// Pass TypeItem to Reconcile so collection renames also surface FieldConflict
		// instead of auto-overwriting silently without conflict logging.
		res := Reconcile(TypeItem, baseData, localObj.Data, remoteData, webdavIgnoreFields)
		merged := cloneMap(localObj.Data)
		if merged == nil {
			merged = map[string]any{}
		}
		ApplyChanges(merged, res.Changes)

		localPayloadJSON, _ := json.Marshal(localObj.Data)
		remotePayloadJSON, _ := json.Marshal(remoteData)
		remoteWins := entry.HLC.After(localHLC)

		for _, fc := range res.Conflicts {
			winner := "local"
			if remoteWins {
				winner = "remote"
				ApplyChanges(merged, []Change{fc.Remote})
			}
			field := fc.Local.Field
			if field == "" {
				field = fc.Remote.Field
			}
			_ = s.recordConflict(ctx, ConflictRecord{
				EntityType:    entry.EntityType,
				EntityKey:     entry.EntityKey,
				Field:         field,
				LocalDevice:   myDeviceID,
				RemoteDevice:  entry.DeviceID,
				LocalHLC:      localHLC,
				RemoteHLC:     entry.HLC,
				Winner:        winner,
				LocalValue:    formatChangeValue(fc.Local),
				RemoteValue:   formatChangeValue(fc.Remote),
				LocalPayload:  string(localPayloadJSON),
				RemotePayload: string(remotePayloadJSON),
			})
			report.Conflicts++
		}

		if dm := latestDateModified(stringField(localObj.Data, "dateModified"), stringField(remoteData, "dateModified")); dm != "" {
			merged["dateModified"] = dm
		}
		if da := stringField(localObj.Data, "dateAdded"); da == "" {
			if rda := stringField(remoteData, "dateAdded"); rda != "" {
				merged["dateAdded"] = rda
			}
		}
		merged["key"] = entry.EntityKey

		if err := s.Store.PutObject(ctx, opLib, objType, &Object{
			Key:    entry.EntityKey,
			Synced: true,
			Data:   merged,
		}); err != nil {
			return false, false, err
		}

		mergedRaw, _ := json.Marshal(merged)
		maxHLC := entry.HLC
		if localHLC.After(maxHLC) {
			maxHLC = localHLC
		}
		_ = s.saveEntityHLC(ctx, opLib, hlcKey, maxHLC)
		_ = s.Store.SaveEntityBase(opLib, entry.EntityType, entry.EntityKey, mergedRaw)
		mergedBases[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}] = mergedRaw

		if pendingOp != nil {
			remDiff := Diff(remoteData, merged, webdavIgnoreFields)
			if len(remDiff) == 0 {
				supersededPush[pendingOp.Seq] = true
			} else {
				newHLC := s.Store.Clock().Now()
				ov := *pendingOp
				ov.HLC = newHLC
				ov.DeviceID = myDeviceID
				ov.Op = OpKindUpsert
				ov.Payload = mergedRaw
				ov.BasePayload = remotePayloadJSON
				overriddenPush[pendingOp.Seq] = ov
				pendingByKey[pendingKey{lib: libStr, entityType: entry.EntityType, entityKey: entry.EntityKey}] = ov
				if objType == TypeItem {
					pendingItemByKey[libStr+"|"+entry.EntityKey] = ov
				}
				_ = s.saveEntityHLC(ctx, opLib, hlcKey, newHLC)
			}
		}
		return true, attTouched, nil

	case OpEntityTag:
		return s.applyRemoteTag(ctx, opLib, entry, pendingByKey, forceRemote)
	case OpEntityRelation:
		return s.applyRemoteRelation(ctx, opLib, entry, pendingByKey, forceRemote)
	case OpEntityDeleted:
		return s.applyRemoteDeleted(ctx, opLib, entry, forceRemote)
	default:
		return false, false, nil
	}
}

func (s *WebDAVFullSyncer) applyRemoteTag(
	ctx context.Context,
	lib Library,
	entry OpEntry,
	pendingByKey map[pendingKey]OpEntry,
	forceRemote bool,
) (bool, bool, error) {
	m, err := entry.PayloadMap()
	if err != nil {
		return false, false, err
	}
	itemKey := stringField(m, "itemKey")
	tagName := strings.TrimSpace(stringField(m, "tag"))
	tagType := int(intField(m, "type"))
	if itemKey == "" || tagName == "" {
		if i := strings.IndexByte(entry.EntityKey, ':'); i > 0 {
			if itemKey == "" {
				itemKey = entry.EntityKey[:i]
			}
			if tagName == "" {
				tagName = strings.TrimSpace(entry.EntityKey[i+1:])
			}
		}
	}
	if itemKey == "" || tagName == "" {
		return false, false, nil
	}

	hlcKey := entityHLCKey(OpEntityTag, entry.EntityKey)
	if !forceRemote {
		localHLC := s.loadEntityHLC(ctx, lib, hlcKey)
		if p, ok := pendingByKey[pendingKey{lib: lib.String(), entityType: OpEntityTag, entityKey: entry.EntityKey}]; ok && p.HLC.After(localHLC) {
			localHLC = p.HLC
		}
		if !localHLC.IsZero() && localHLC.After(entry.HLC) {
			return false, false, nil
		}
	}

	obj, ok, err := s.Store.GetObject(ctx, lib, TypeItem, itemKey)
	if err != nil || !ok || obj == nil {
		return false, false, err
	}
	if obj.Data == nil {
		obj.Data = map[string]any{"key": itemKey}
	}

	existing := asTags(obj.Data["tags"])
	changed := false
	var nextTags []any
	if entry.Op == OpKindDelete {
		for _, t := range existing {
			if t.Tag == tagName {
				changed = true
				continue
			}
			nextTags = append(nextTags, tagJSON(t))
		}
	} else {
		found := false
		for _, t := range existing {
			if t.Tag == tagName {
				if t.Type != tagType {
					t.Type = tagType
					changed = true
				}
				found = true
			}
			nextTags = append(nextTags, tagJSON(t))
		}
		if !found {
			nextTags = append(nextTags, tagJSON(tagValue{Tag: tagName, Type: tagType}))
			changed = true
		}
	}
	_ = s.saveEntityHLC(ctx, lib, hlcKey, entry.HLC)
	if !changed {
		return true, false, nil
	}
	obj.Data["tags"] = nextTags
	obj.Synced = true
	if err := s.Store.PutObject(ctx, lib, TypeItem, obj); err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *WebDAVFullSyncer) applyRemoteRelation(
	ctx context.Context,
	lib Library,
	entry OpEntry,
	pendingByKey map[pendingKey]OpEntry,
	forceRemote bool,
) (bool, bool, error) {
	m, err := entry.PayloadMap()
	if err != nil {
		return false, false, err
	}
	itemKey := stringField(m, "itemKey")
	pred := stringField(m, "predicate")
	target := stringField(m, "object")
	if itemKey == "" || pred == "" || target == "" {
		parts := strings.SplitN(entry.EntityKey, "|", 3)
		if len(parts) == 3 {
			if itemKey == "" {
				itemKey = parts[0]
			}
			if pred == "" {
				pred = parts[1]
			}
			if target == "" {
				target = parts[2]
			}
		}
	}
	if itemKey == "" || pred == "" || target == "" {
		return false, false, nil
	}

	hlcKey := entityHLCKey(OpEntityRelation, entry.EntityKey)
	if !forceRemote {
		localHLC := s.loadEntityHLC(ctx, lib, hlcKey)
		if p, ok := pendingByKey[pendingKey{lib: lib.String(), entityType: OpEntityRelation, entityKey: entry.EntityKey}]; ok && p.HLC.After(localHLC) {
			localHLC = p.HLC
		}
		if !localHLC.IsZero() && localHLC.After(entry.HLC) {
			return false, false, nil
		}
	}

	obj, ok, err := s.Store.GetObject(ctx, lib, TypeItem, itemKey)
	if err != nil || !ok || obj == nil {
		return false, false, err
	}
	if obj.Data == nil {
		obj.Data = map[string]any{"key": itemKey}
	}

	rels := asRelations(obj.Data["relations"])
	changed := false
	if entry.Op == OpKindDelete {
		list := rels[pred]
		var kept []string
		for _, v := range list {
			if v == target {
				changed = true
				continue
			}
			kept = append(kept, v)
		}
		if len(kept) == 0 {
			delete(rels, pred)
		} else {
			rels[pred] = kept
		}
	} else {
		if !contains(rels[pred], target) {
			rels[pred] = append(rels[pred], target)
			sort.Strings(rels[pred])
			changed = true
		}
	}

	_ = s.saveEntityHLC(ctx, lib, hlcKey, entry.HLC)
	if !changed {
		return true, false, nil
	}
	relMap := make(map[string]any, len(rels))
	for k, v := range rels {
		arr := make([]any, len(v))
		for i, s := range v {
			arr[i] = s
		}
		relMap[k] = arr
	}
	obj.Data["relations"] = relMap
	obj.Synced = true
	if err := s.Store.PutObject(ctx, lib, TypeItem, obj); err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *WebDAVFullSyncer) applyRemoteDeleted(ctx context.Context, lib Library, entry OpEntry, forceRemote bool) (bool, bool, error) {
	m, err := entry.PayloadMap()
	if err != nil {
		return false, false, err
	}
	objKind := stringField(m, "object")
	key := stringField(m, "key")
	if objKind != "item" || key == "" {
		return false, false, nil
	}
	if !forceRemote {
		itemHLC := s.loadEntityHLC(ctx, lib, "item:"+key)
		if !itemHLC.IsZero() && itemHLC.After(entry.HLC) {
			return false, false, nil
		}
	}
	obj, ok, err := s.Store.GetObject(ctx, lib, TypeItem, key)
	if err != nil || !ok || obj == nil {
		return false, false, err
	}
	wantDeleted := entry.Op != OpKindDelete
	if boolField(obj.Data, "deleted") == wantDeleted {
		return true, false, nil
	}
	if obj.Data == nil {
		obj.Data = map[string]any{"key": key}
	}
	if wantDeleted {
		obj.Data["deleted"] = true
	} else {
		delete(obj.Data, "deleted")
	}
	obj.Synced = true
	if err := s.Store.PutObject(ctx, lib, TypeItem, obj); err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *WebDAVFullSyncer) needsAttachmentSync(ctx context.Context, lib Library, dirty bool) (bool, error) {
	if dirty {
		return true, nil
	}
	items, err := s.Store.ListObjects(ctx, lib, TypeItem)
	if err != nil {
		return false, err
	}
	for _, it := range items {
		if boolField(it.Data, "deleted") {
			continue
		}
		info, ok := GetAttachmentInfo(it.Data)
		if !ok {
			continue
		}
		stat, err := s.Files.Stat(ctx, it.Key)
		if err != nil {
			return true, nil
		}
		if !stat.Exists {
			if info.MD5 != "" || info.MTime != 0 {
				return true, nil
			}
			continue
		}
		if info.MD5 == "" || info.MTime == 0 || stat.ModTime != info.MTime {
			return true, nil
		}
	}
	return false, nil
}

// ResetToRemote ("还原成网盘版") wipes the local library's objects and
// replays all remote device logs from sequence 0 cleanly without emitting local
// delete oplogs.
func (s *WebDAVFullSyncer) ResetToRemote(ctx context.Context, lib Library) (*WebDAVSyncReport, error) {
	if s.Store == nil || s.remote() == nil {
		return nil, errors.New("sync: store and webdav client required")
	}
	lib = normalizeLibrary(lib)
	report := &WebDAVSyncReport{}

	// Discard any unpushed local oplogs so they are never pushed back.
	if pushedSeq, err := s.Store.PushedSeq(); err == nil {
		if pending, perr := s.Store.PendingOplog(pushedSeq); perr == nil && len(pending) > 0 {
			if err := s.Store.MarkOplogPushed(pending[len(pending)-1].Seq); err != nil {
				return report, err
			}
		}
	}

	myDeviceID := s.Store.DeviceID()
	devices, err := s.discoverRemoteDevices(ctx, myDeviceID, true)
	report.ProbeRequests++
	if err != nil {
		return report, err
	}

	var allOps []OpEntry
	var pulled []pulledDeviceBatch
	for _, dev := range devices {
		manifestBytes, err := s.remote().GetBytes(ctx, DeviceManifestPath(dev.deviceID))
		if err != nil {
			if IsStatus(err, 404) {
				continue
			}
			return report, err
		}
		manifest, err := DecodeDeviceManifest(manifestBytes)
		if err != nil {
			return report, fmt.Errorf("sync: decode manifest %s: %w", dev.deviceID, err)
		}
		batches := manifest.PendingBatches(0)
		var devOps []OpEntry
		maxSeq := int64(0)
		var maxHLC HLC
		for _, b := range batches {
			batchPath := b.Filename
			if !strings.HasPrefix(batchPath, SyncRootDir+"/") {
				batchPath = path.Join(DeviceLogDir(dev.deviceID), b.Filename)
			}
			raw, err := s.remote().GetBytes(ctx, batchPath)
			if err != nil {
				return report, err
			}
			ops, err := UnmarshalOpLog(raw)
			if err != nil {
				return report, err
			}
			for _, op := range ops {
				if op.Seq > maxSeq {
					maxSeq = op.Seq
				}
				if op.HLC.After(maxHLC) {
					maxHLC = op.HLC
				}
				devOps = append(devOps, op)
			}
		}
		if manifest.HeadSeq > maxSeq {
			maxSeq = manifest.HeadSeq
		}
		if manifest.HeadHLC.After(maxHLC) {
			maxHLC = manifest.HeadHLC
		}
		pulled = append(pulled, pulledDeviceBatch{
			deviceID:    dev.deviceID,
			manifest:    manifest,
			manifestRes: dev.manifestRes,
			maxSeq:      maxSeq,
			maxHLC:      maxHLC,
			entries:     devOps,
		})
		allOps = append(allOps, devOps...)
	}

	SortOpEntries(allOps)
	report.PulledOps = len(allOps)

	if err := s.Store.ApplyRemote(func() error {
		for _, typ := range []ObjectType{TypeItem, TypeCollection, TypeSearch} {
			objs, err := s.Store.ListObjects(ctx, lib, typ)
			if err != nil {
				return err
			}
			for _, obj := range objs {
				if err := s.Store.DeleteObject(ctx, lib, typ, obj.Key); err != nil {
					return err
				}
				et := OpEntityItem
				if typ == TypeCollection {
					et = OpEntityCollection
				}
				_ = s.Store.SaveEntityBase(opLibFrom(lib), et, obj.Key, nil)
				_ = s.saveEntityHLC(ctx, lib, entityHLCKey(et, obj.Key), HLC{})
			}
		}

		emptyPending := map[pendingKey]OpEntry{}
		emptyPendingItems := map[string]OpEntry{}
		overridden := map[int64]OpEntry{}
		superseded := map[int64]bool{}
		bases := map[pendingKey]json.RawMessage{}

		for _, op := range allOps {
			if _, err := s.Store.ObserveHLC(op.HLC); err != nil {
				return err
			}
			applied, _, err := s.applyRemoteOp(ctx, lib, myDeviceID, op, emptyPending, emptyPendingItems, overridden, superseded, bases, true, report)
			if err != nil {
				return err
			}
			if applied {
				report.AppliedOps++
			}
		}
		return nil
	}); err != nil {
		return report, err
	}

	for _, pd := range pulled {
		if pd.deviceID == myDeviceID {
			continue
		}
		if err := s.Store.SaveRemoteCursor(DeviceCursor{
			DeviceID:  pd.deviceID,
			LastSeq:   pd.maxSeq,
			LastHLC:   pd.maxHLC,
			UpdatedAt: s.now().UTC().Format(time.RFC3339),
		}); err != nil {
			return report, err
		}
		if pd.hasManifest() {
			if err := s.saveManifestMeta(ctx, lib, pd.deviceID, manifestMeta{
				ETag:         pd.manifestRes.ETag,
				LastModified: pd.manifestRes.LastModified,
				Size:         pd.manifestRes.Size,
				HeadSeq:      pd.manifest.HeadSeq,
			}); err != nil {
				return report, err
			}
		}
	}

	if s.Files != nil {
		fs := &FileSyncer{
			Store:  s.Store,
			Files:  s.Files,
			Mode:   FileModeWebDAV,
			Remote: s.fileRemote(),
			Status: s.Status,
			Now:    s.Now,
		}
		var fileRep *FileReport
		if err := s.Store.ApplyRemote(func() error {
			var ferr error
			fileRep, ferr = fs.Sync(ctx, lib)
			return ferr
		}); err != nil {
			report.Files = fileRep
			return report, err
		}
		report.Files = fileRep
	}
	return report, nil
}

// OverwriteRemote ("上传覆盖网盘") publishes a causal snapshot from this
// device with HLC strictly greater than all known remote operations (including
// explicit deletes for remote-only keys), without writing to any peer device's
// WebDAV directory.
func (s *WebDAVFullSyncer) OverwriteRemote(ctx context.Context, lib Library) (*WebDAVSyncReport, error) {
	if s.Store == nil || s.remote() == nil {
		return nil, errors.New("sync: store and webdav client required")
	}
	lib = normalizeLibrary(lib)
	report := &WebDAVSyncReport{}
	myDeviceID := s.Store.DeviceID()
	if strings.TrimSpace(myDeviceID) == "" {
		return report, errors.New("sync: local deviceID is empty")
	}

	// Mark any local unpushed oplog consumed because we are emitting a full
	// authoritative snapshot for all current objects.
	if pushedSeq, err := s.Store.PushedSeq(); err == nil {
		if pending, perr := s.Store.PendingOplog(pushedSeq); perr == nil && len(pending) > 0 {
			if err := s.Store.MarkOplogPushed(pending[len(pending)-1].Seq); err != nil {
				return report, err
			}
		}
	}

	devices, err := s.discoverRemoteDevices(ctx, myDeviceID, true)
	report.ProbeRequests++
	if err != nil {
		return report, err
	}

	remoteLive := map[pendingKey]bool{}
	var maxRemoteHLC HLC
	var peerCursors []pulledDeviceBatch

	for _, dev := range devices {
		manifestBytes, err := s.remote().GetBytes(ctx, DeviceManifestPath(dev.deviceID))
		if err != nil {
			if IsStatus(err, 404) {
				continue
			}
			return report, err
		}
		manifest, err := DecodeDeviceManifest(manifestBytes)
		if err != nil {
			return report, fmt.Errorf("sync: decode manifest %s: %w", dev.deviceID, err)
		}
		if manifest.HeadHLC.After(maxRemoteHLC) {
			maxRemoteHLC = manifest.HeadHLC
		}
		batches := manifest.PendingBatches(0)
		maxSeq := manifest.HeadSeq
		maxHLC := manifest.HeadHLC
		for _, b := range batches {
			batchPath := b.Filename
			if !strings.HasPrefix(batchPath, SyncRootDir+"/") {
				batchPath = path.Join(DeviceLogDir(dev.deviceID), b.Filename)
			}
			raw, err := s.remote().GetBytes(ctx, batchPath)
			if err != nil {
				return report, err
			}
			ops, err := UnmarshalOpLog(raw)
			if err != nil {
				return report, err
			}
			for _, op := range ops {
				if op.HLC.After(maxRemoteHLC) {
					maxRemoteHLC = op.HLC
				}
				if op.HLC.After(maxHLC) {
					maxHLC = op.HLC
				}
				if op.Seq > maxSeq {
					maxSeq = op.Seq
				}
				opLib := parseOpLibrary(op.Library, lib).String()
				et := op.EntityType
				if isItemDomain(et) {
					et = OpEntityItem
				}
				if et == OpEntityItem || et == OpEntityCollection {
					pk := pendingKey{lib: opLib, entityType: et, entityKey: op.EntityKey}
					if op.Op == OpKindDelete {
						delete(remoteLive, pk)
					} else {
						remoteLive[pk] = true
					}
				}
			}
		}
		if dev.deviceID != myDeviceID {
			peerCursors = append(peerCursors, pulledDeviceBatch{
				deviceID:    dev.deviceID,
				manifest:    manifest,
				manifestRes: dev.manifestRes,
				maxSeq:      maxSeq,
				maxHLC:      maxHLC,
			})
		}
	}

	if !maxRemoteHLC.IsZero() {
		if _, err := s.Store.ObserveHLC(maxRemoteHLC); err != nil {
			return report, err
		}
	}

	localLive := map[pendingKey]bool{}
	var ops []OpEntry
	var seqCounter int64 = 1

	colls, err := s.Store.ListObjects(ctx, lib, TypeCollection)
	if err != nil {
		return report, err
	}
	for _, c := range colls {
		hlc := s.Store.Clock().Now()
		raw, _ := json.Marshal(c.Data)
		pk := pendingKey{lib: lib.String(), entityType: OpEntityCollection, entityKey: c.Key}
		localLive[pk] = true
		ops = append(ops, OpEntry{
			Seq:        seqCounter,
			OpID:       fmt.Sprintf("%s:ov-%d-%d", myDeviceID, hlc.Wall, seqCounter),
			HLC:        hlc,
			DeviceID:   myDeviceID,
			Library:    lib.String(),
			EntityType: OpEntityCollection,
			EntityKey:  c.Key,
			Op:         OpKindUpsert,
			Payload:    raw,
		})
		seqCounter++
	}

	items, err := s.Store.ListObjects(ctx, lib, TypeItem)
	if err != nil {
		return report, err
	}
	// Put parent items before child notes/attachments/annotations.
	sort.SliceStable(items, func(i, j int) bool {
		pi := stringField(items[i].Data, "parentItem") != ""
		pj := stringField(items[j].Data, "parentItem") != ""
		if pi != pj {
			return !pi
		}
		return items[i].Key < items[j].Key
	})
	for _, it := range items {
		hlc := s.Store.Clock().Now()
		raw, _ := json.Marshal(it.Data)
		et := OpEntityItem
		switch stringField(it.Data, "itemType") {
		case "note":
			et = OpEntityNote
		case "annotation":
			et = OpEntityAnnotation
		}
		localLive[pendingKey{lib: lib.String(), entityType: OpEntityItem, entityKey: it.Key}] = true
		ops = append(ops, OpEntry{
			Seq:        seqCounter,
			OpID:       fmt.Sprintf("%s:ov-%d-%d", myDeviceID, hlc.Wall, seqCounter),
			HLC:        hlc,
			DeviceID:   myDeviceID,
			Library:    lib.String(),
			EntityType: et,
			EntityKey:  it.Key,
			Op:         OpKindUpsert,
			Payload:    raw,
		})
		seqCounter++
	}

	// Emit delete ops for any remote-only collections/items absent locally.
	var delKeys []pendingKey
	for pk := range remoteLive {
		if !localLive[pk] {
			delKeys = append(delKeys, pk)
		}
	}
	sort.Slice(delKeys, func(i, j int) bool {
		if delKeys[i].entityType != delKeys[j].entityType {
			return delKeys[i].entityType < delKeys[j].entityType
		}
		return delKeys[i].entityKey < delKeys[j].entityKey
	})
	for _, pk := range delKeys {
		hlc := s.Store.Clock().Now()
		raw, _ := json.Marshal(map[string]any{"key": pk.entityKey})
		ops = append(ops, OpEntry{
			Seq:        seqCounter,
			OpID:       fmt.Sprintf("%s:ov-%d-%d", myDeviceID, hlc.Wall, seqCounter),
			HLC:        hlc,
			DeviceID:   myDeviceID,
			Library:    pk.lib,
			EntityType: pk.entityType,
			EntityKey:  pk.entityKey,
			Op:         OpKindDelete,
			Payload:    raw,
		})
		seqCounter++
	}

	if len(ops) > 0 {
		// Rebase synthetic snapshot sequences above any existing local HeadSeq
		// so they won't collide with prior batches on our own manifest.
		if err := s.pushSnapshotBatch(ctx, myDeviceID, ops); err != nil {
			return report, err
		}
		report.PushedOps = len(ops)
		for _, op := range ops {
			opLib := parseOpLibrary(op.Library, lib)
			if op.Op == OpKindUpsert {
				_ = s.Store.SaveEntityBase(opLib, op.EntityType, op.EntityKey, op.Payload)
			} else {
				_ = s.Store.SaveEntityBase(opLib, op.EntityType, op.EntityKey, nil)
			}
			_ = s.saveEntityHLC(ctx, opLib, entityHLCKey(op.EntityType, op.EntityKey), op.HLC)
		}
	}

	for _, pc := range peerCursors {
		if err := s.Store.SaveRemoteCursor(DeviceCursor{
			DeviceID:  pc.deviceID,
			LastSeq:   pc.maxSeq,
			LastHLC:   pc.maxHLC,
			UpdatedAt: s.now().UTC().Format(time.RFC3339),
		}); err != nil {
			return report, err
		}
		if pc.hasManifest() {
			if err := s.saveManifestMeta(ctx, lib, pc.deviceID, manifestMeta{
				ETag:         pc.manifestRes.ETag,
				LastModified: pc.manifestRes.LastModified,
				Size:         pc.manifestRes.Size,
				HeadSeq:      pc.manifest.HeadSeq,
			}); err != nil {
				return report, err
			}
		}
	}

	if s.Files != nil {
		fs := &FileSyncer{
			Store:  s.Store,
			Files:  s.Files,
			Mode:   FileModeWebDAV,
			Remote: s.fileRemote(),
			Status: s.Status,
			Now:    s.Now,
		}
		var fileRep *FileReport
		if err := s.Store.ApplyRemote(func() error {
			var ferr error
			fileRep, ferr = fs.Sync(ctx, lib)
			return ferr
		}); err != nil {
			report.Files = fileRep
			return report, err
		}
		report.Files = fileRep
	}
	return report, nil
}

func (s *WebDAVFullSyncer) pushSnapshotBatch(ctx context.Context, myDeviceID string, ops []OpEntry) error {
	rem := s.remote()
	var manifest DeviceManifest
	manifestExists := false
	rawManifest, err := rem.GetBytes(ctx, DeviceManifestPath(myDeviceID))
	if err == nil {
		manifest, err = DecodeDeviceManifest(rawManifest)
		if err != nil {
			return err
		}
		manifestExists = true
	} else if !IsStatus(err, 404) {
		return err
	}
	if !manifestExists {
		if err := rem.EnsureDir(ctx, DeviceLogDir(myDeviceID)); err != nil {
			return err
		}
		manifest = DeviceManifest{Version: 1, DeviceID: myDeviceID}
	}
	baseSeq := manifest.HeadSeq
	for i := range ops {
		ops[i].Seq = baseSeq + int64(i+1)
	}
	return s.pushDeviceBatch(ctx, Library{Type: UserLibrary, ID: 1}, myDeviceID, ops)
}

func (s *WebDAVFullSyncer) recordConflict(ctx context.Context, c ConflictRecord) error {
	if s.Conflicts != nil {
		if _, err := s.Conflicts.RecordConflict(ctx, c); err != nil {
			return err
		}
	}
	if s.OnConflict != nil {
		if err := s.OnConflict(ctx, c); err != nil {
			return err
		}
	}
	return nil
}

func (s *WebDAVFullSyncer) loadManifestMeta(ctx context.Context, lib Library, deviceID string) manifestMeta {
	st, ok, err := s.Store.GetSetting(ctx, lib, settingPrefixMeta+deviceID)
	if err != nil || !ok {
		return manifestMeta{}
	}
	raw, _ := st.Value.(string)
	if raw == "" {
		return manifestMeta{}
	}
	var m manifestMeta
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}

func (s *WebDAVFullSyncer) saveManifestMeta(ctx context.Context, lib Library, deviceID string, m manifestMeta) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return s.Store.PutSetting(ctx, lib, settingPrefixMeta+deviceID, Setting{
		Value:  string(raw),
		Synced: true,
	})
}

func (s *WebDAVFullSyncer) loadEntityHLC(ctx context.Context, lib Library, key string) HLC {
	st, ok, err := s.Store.GetSetting(ctx, lib, settingPrefixHLC+key)
	if err != nil || !ok {
		return HLC{}
	}
	raw, _ := st.Value.(string)
	if raw == "" {
		return HLC{}
	}
	h, err := ParseHLC(raw)
	if err != nil {
		return HLC{}
	}
	return h
}

func (s *WebDAVFullSyncer) saveEntityHLC(ctx context.Context, lib Library, key string, h HLC) error {
	val := ""
	if !h.IsZero() {
		val = h.String()
	}
	return s.Store.PutSetting(ctx, lib, settingPrefixHLC+key, Setting{
		Value:  val,
		Synced: true,
	})
}

func entityHLCKey(et OpEntityType, key string) string {
	if isItemDomain(et) {
		return "item:" + key
	}
	return string(et) + ":" + key
}

func isItemDomain(et OpEntityType) bool {
	return et == OpEntityItem || et == OpEntityNote || et == OpEntityAnnotation
}

func isAttachmentData(data map[string]any) bool {
	return IsFileAttachment(data)
}

func isAttachmentOp(e OpEntry) bool {
	if e.EntityType != OpEntityItem || len(e.Payload) == 0 {
		return false
	}
	m, err := e.PayloadMap()
	if err != nil {
		return false
	}
	return IsFileAttachment(m)
}

func opLibFrom(lib Library) Library {
	return normalizeLibrary(lib)
}

func parseOpLibrary(raw string, fallback Library) Library {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if strings.HasPrefix(raw, "users/") {
		if id, err := strconv.ParseInt(strings.TrimPrefix(raw, "users/"), 10, 64); err == nil {
			return Library{Type: UserLibrary, ID: id}
		}
	}
	if strings.HasPrefix(raw, "groups/") {
		if id, err := strconv.ParseInt(strings.TrimPrefix(raw, "groups/"), 10, 64); err == nil {
			return Library{Type: GroupLibrary, ID: id}
		}
	}
	return fallback
}

func formatChangeValue(c Change) string {
	if c.Op == OpDelete {
		return "<deleted>"
	}
	raw, err := json.Marshal(c.Value)
	if err != nil {
		return fmt.Sprint(c.Value)
	}
	return string(raw)
}

func latestDateModified(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if a >= b {
		return a
	}
	return b
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
