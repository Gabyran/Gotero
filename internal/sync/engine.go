package sync

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

var (
	ErrConflict           = errors.New("sync: unresolved conflict")
	ErrObjectConflict     = errors.New("sync: object conflict requires a full sync")
	ErrTooManyRestarts    = errors.New("sync: too many restarts")
	ErrLibraryVersionDown = errors.New("sync: remote library version went backwards")
)

type Phase string

const (
	PhaseUpload   Phase = "upload"
	PhaseDownload Phase = "download"
	PhaseFiles    Phase = "files"
	PhaseFullText Phase = "fulltext"
	PhaseDone     Phase = "done"
)

type Status struct {
	Phase   Phase
	Message string
}

type ConflictChoice int

const (
	ChooseRemote ConflictChoice = iota + 1
	ChooseLocal
	ChooseMerged
)

type ConflictRequest struct {
	Library       Library
	Type          ObjectType
	Key           string
	Local         map[string]any
	Remote        map[string]any
	LocalDeleted  bool
	RemoteDeleted bool
	Fields        []FieldConflict
}

type ConflictResponse struct {
	Choice ConflictChoice
	Merged map[string]any
}

type ConflictResolver interface {
	Resolve(ctx context.Context, req ConflictRequest) (ConflictResponse, error)
}

type ConflictResolverFunc func(ctx context.Context, req ConflictRequest) (ConflictResponse, error)

func (f ConflictResolverFunc) Resolve(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
	return f(ctx, req)
}

type Engine struct {
	Client                   *Client
	Store                    Store
	Schema                   *Schema
	Resolver                 ConflictResolver
	UploadBatchSize          int
	DeletionBatchSize        int
	MaxUploadTries           int
	MaxIterations            int
	RestartDelays            []time.Duration
	Status                   func(Status)
	Sleep                    func(ctx context.Context, d time.Duration) error
	IncludeStorageProperties bool

	failedItems []string
	restartPos  int
}

type Report struct {
	LibraryVersion int
	Downloaded     int
	Uploaded       int
	Deleted        int
	Settings       int
	Conflicts      int
	Files          *FileReport
	FullText       *FullTextReport
}

func (e *Engine) schema() *Schema {
	if e.Schema != nil {
		return e.Schema
	}
	return MustSchema()
}

func (e *Engine) status(phase Phase, msg string) {
	if e.Status != nil {
		e.Status(Status{Phase: phase, Message: msg})
	}
}

func (e *Engine) sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	if e.Sleep != nil {
		return e.Sleep(ctx, d)
	}
	return sleepCtx(ctx, d)
}

func (e *Engine) restartDelay() time.Duration {
	delays := e.RestartDelays
	if len(delays) == 0 {
		delays = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 60 * time.Second}
	}
	idx := e.restartPos
	if idx >= len(delays) {
		idx = len(delays) - 1
	}
	e.restartPos++
	return delays[idx]
}

func (e *Engine) batchSize() int {
	if e.UploadBatchSize > 0 {
		return e.UploadBatchSize
	}
	return 10
}

func (e *Engine) deletionBatchSize() int {
	if e.DeletionBatchSize > 0 {
		return e.DeletionBatchSize
	}
	return 25
}

func (e *Engine) maxTries() int {
	if e.MaxUploadTries > 0 {
		return e.MaxUploadTries
	}
	return 5
}

func (e *Engine) maxIterations() int {
	if e.MaxIterations > 0 {
		return e.MaxIterations
	}
	return 20
}

type uploadOutcome int

const (
	uploadSuccess uploadOutcome = iota + 1
	uploadNothing
	uploadLibraryConflict
	uploadObjectConflict
)

func (e *Engine) Run(ctx context.Context, lib Library) (*Report, error) {
	if e.Client == nil || e.Store == nil {
		return nil, errors.New("sync: client and store required")
	}
	report := &Report{}
	e.failedItems = nil
	e.restartPos = 0
	canWrite := true
	info, infoErr := e.Client.GetKeyInfo(ctx, false)
	if infoErr != nil {
		if lib.Type == UserLibrary && lib.ID == 0 {
			return nil, infoErr
		}
	} else {
		if lib.Type == UserLibrary && lib.ID == 0 {
			lib.ID = info.UserID
		}
		canWrite = info.CanWrite(lib)
	}

	firstDownload := true
	autoReset := false
	for iter := 0; iter < e.maxIterations(); iter++ {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		outcome := uploadSuccess
		if !canWrite {
			outcome = uploadNothing
		}
		if canWrite {
			e.status(PhaseUpload, "uploading changes")
			var err error
			outcome, err = e.upload(ctx, lib, report)
			if err != nil {
				return report, err
			}
		}
		switch outcome {
		case uploadSuccess, uploadObjectConflict:
			if outcome == uploadObjectConflict {
				if autoReset {
					return report, ErrObjectConflict
				}
				autoReset = true
				if _, _, err := e.download(ctx, lib, 0, report); err != nil {
					return report, err
				}
				continue
			}
			version, _ := e.Store.LibraryVersion(ctx, lib)
			report.LibraryVersion = version
			e.status(PhaseDone, "up to date")
			return report, nil
		case uploadLibraryConflict:
			if !firstDownload {
				if err := e.sleep(ctx, e.restartDelay()); err != nil {
					return report, err
				}
			}
			fallthrough
		case uploadNothing:
			e.status(PhaseDownload, "downloading changes")
			changed, restart, err := e.download(ctx, lib, -1, report)
			if err != nil {
				if errors.Is(err, ErrLibraryVersionDown) {
					if err := e.resetVersion(ctx, lib); err != nil {
						return report, err
					}
					continue
				}
				return report, err
			}
			firstDownload = false
			if restart {
				if err := e.sleep(ctx, e.restartDelay()); err != nil {
					return report, err
				}
				continue
			}
			if outcome == uploadLibraryConflict {
				continue
			}
			if !changed || !canWrite {
				version, _ := e.Store.LibraryVersion(ctx, lib)
				report.LibraryVersion = version
				e.status(PhaseDone, "up to date")
				return report, nil
			}
		}
	}
	return report, ErrTooManyRestarts
}

func (e *Engine) resetVersion(ctx context.Context, lib Library) error {
	if err := e.Store.SetLibraryVersion(ctx, lib, 0); err != nil {
		return err
	}
	return e.Store.SetStorageVersion(ctx, lib, 0)
}

func (e *Engine) FullSync(ctx context.Context, lib Library) (*Report, error) {
	if e.Client == nil || e.Store == nil {
		return nil, errors.New("sync: client and store required")
	}
	if lib.Type == UserLibrary && lib.ID == 0 {
		info, err := e.Client.GetKeyInfo(ctx, false)
		if err != nil {
			return nil, err
		}
		lib.ID = info.UserID
	}
	report := &Report{}
	e.failedItems = nil
	e.restartPos = 0
	_, restart, err := e.download(ctx, lib, 0, report)
	if err != nil {
		return report, err
	}
	if restart {
		return report, ErrTooManyRestarts
	}
	outcome, err := e.upload(ctx, lib, report)
	if err != nil {
		return report, err
	}
	if outcome == uploadLibraryConflict || outcome == uploadObjectConflict {
		return report, ErrObjectConflict
	}
	version, _ := e.Store.LibraryVersion(ctx, lib)
	report.LibraryVersion = version
	return report, nil
}

func (e *Engine) hasQueued(ctx context.Context, lib Library) (bool, error) {
	for _, typ := range []ObjectType{TypeCollection, TypeSearch, TypeItem} {
		keys, err := e.Store.QueuedKeys(ctx, lib, typ)
		if err != nil {
			return false, err
		}
		if len(keys) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (e *Engine) hasUnsynced(ctx context.Context, lib Library, skipQueued bool) (bool, error) {
	for _, typ := range []ObjectType{TypeCollection, TypeSearch, TypeItem} {
		keys, err := e.Store.UnsyncedKeys(ctx, lib, typ)
		if err != nil {
			return false, err
		}
		if !skipQueued {
			if len(keys) > 0 {
				return true, nil
			}
			continue
		}
		queued, err := e.Store.QueuedKeys(ctx, lib, typ)
		if err != nil {
			return false, err
		}
		q := make(map[string]bool, len(queued))
		for _, k := range queued {
			q[k] = true
		}
		for _, k := range keys {
			if !q[k] {
				return true, nil
			}
		}
	}
	return false, nil
}

func (e *Engine) download(ctx context.Context, lib Library, forcedSince int, report *Report) (changed bool, restart bool, err error) {
	storedVersion, err := e.Store.LibraryVersion(ctx, lib)
	if err != nil {
		return false, false, err
	}
	since := storedVersion
	if forcedSince >= 0 {
		since = forcedSince
	}
	newVersion := 0

	for attempt := 0; ; attempt++ {
		if attempt > e.maxIterations() {
			return false, false, ErrTooManyRestarts
		}
		settings, err := e.Client.GetSettings(ctx, lib, since)
		if err != nil {
			return false, false, err
		}
		restartNeeded := false
		if settings.Unmodified {
			queued, err := e.hasQueued(ctx, lib)
			if err != nil {
				return false, false, err
			}
			if !queued {
				break
			}
			newVersion = since
		} else {
			if settings.LibraryVersion < since && since > 0 {
				return false, false, ErrLibraryVersionDown
			}
			newVersion = settings.LibraryVersion
			for key, setting := range settings.Settings {
				if err := e.Store.PutSetting(ctx, lib, key, setting); err != nil {
					return false, false, err
				}
				report.Settings++
			}
		}

		for _, typ := range []ObjectType{TypeCollection, TypeSearch, TypeItem} {
			if typ == TypeItem {
				r, err := e.downloadUpdated(ctx, lib, typ, since, newVersion, true, report)
				if err != nil {
					return false, false, err
				}
				if r {
					restartNeeded = true
					break
				}
			}
			r, err := e.downloadUpdated(ctx, lib, typ, since, newVersion, false, report)
			if err != nil {
				return false, false, err
			}
			if r {
				restartNeeded = true
				break
			}
		}
		if restartNeeded {
			return false, true, nil
		}

		r, err := e.downloadDeletions(ctx, lib, since, newVersion, report)
		if err != nil {
			return false, false, err
		}
		if r {
			return false, true, nil
		}
		break
	}

	if newVersion > 0 {
		if err := e.Store.SetLibraryVersion(ctx, lib, newVersion); err != nil {
			return false, false, err
		}
		if err := e.Store.SetStorageVersion(ctx, lib, newVersion); err != nil {
			return false, false, err
		}
	}
	changed, err = e.hasUnsynced(ctx, lib, true)
	if err != nil {
		return false, false, err
	}
	return changed, false, nil
}

func (e *Engine) downloadUpdated(ctx context.Context, lib Library, typ ObjectType, since, newVersion int, top bool, report *Report) (restart bool, err error) {
	versions, version, err := e.Client.GetVersions(ctx, lib, typ, since, top)
	if err != nil {
		return false, err
	}
	if version != newVersion {
		return true, nil
	}
	objects, err := e.Store.ListObjects(ctx, lib, typ)
	if err != nil {
		return false, err
	}
	localVersions := make(map[string]int, len(objects))
	for _, obj := range objects {
		localVersions[obj.Key] = obj.Version
	}
	var keys []string
	for key, ver := range versions {
		if localVersions[key] == ver {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var queuedKeys []string
	if typ != TypeItem || !top {
		queuedKeys, err = e.Store.QueuedKeys(ctx, lib, typ)
		if err != nil {
			return false, err
		}
		if len(e.failedItems) > 0 && typ == TypeItem {
			queuedKeys = diffStrings(queuedKeys, e.failedItems)
		}
		if len(e.failedItems) > 0 && typ == TypeItem && !top {
			keys = diffStrings(keys, e.failedItems)
		}
	}
	keys = uniqueStrings(append(keys, queuedKeys...))
	if len(keys) == 0 {
		return false, nil
	}

	e.status(PhaseDownload, fmt.Sprintf("downloading %d %s", len(keys), typ.Plural()))
	remoteObjects, err := e.Client.DownloadObjects(ctx, lib, typ, keys)
	if err != nil {
		return false, err
	}
	seen := make(map[string]bool, len(remoteObjects))
	var failed []string
	var missing []string
	var processedKeys []string
	for _, remote := range remoteObjects {
		seen[remote.Key] = true
		processed, err := e.processObject(ctx, lib, typ, remote, report)
		if err != nil {
			if errors.Is(err, ErrConflict) {
				return false, err
			}
			failed = append(failed, remote.Key)
			continue
		}
		if processed {
			report.Downloaded++
			processedKeys = append(processedKeys, remote.Key)
		}
	}
	if len(processedKeys) > 0 {
		if err := e.Store.UnqueueKeys(ctx, lib, typ, processedKeys...); err != nil {
			return false, err
		}
	}
	for _, key := range keys {
		if !seen[key] {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		if err := e.Store.UnqueueKeys(ctx, lib, typ, missing...); err != nil {
			return false, err
		}
	}
	if len(failed) > 0 {
		if err := e.Store.QueueKeys(ctx, lib, typ, failed...); err != nil {
			return false, err
		}
		if typ == TypeItem {
			e.failedItems = failed
		}
	} else if typ == TypeItem {
		e.failedItems = nil
	}
	return false, nil
}

func (e *Engine) processObject(ctx context.Context, lib Library, typ ObjectType, remote RemoteObject, report *Report) (bool, error) {
	if remote.Data == nil {
		remote.Data = map[string]any{}
	}
	if _, ok := remote.Data["key"]; !ok {
		remote.Data["key"] = remote.Key
	}
	if _, ok := remote.Data["version"]; !ok {
		remote.Data["version"] = remote.Version
	}
	if err := e.schema().ValidateObject(typ, remote.Data); err != nil {
		return false, err
	}

	local, exists, err := e.Store.GetObject(ctx, lib, typ, remote.Key)
	if err != nil {
		return false, err
	}
	if !exists {
		deletedLocally, err := e.isLocallyDeleted(ctx, lib, typ, remote.Key)
		if err != nil {
			return false, err
		}
		if deletedLocally {
			if typ == TypeItem {
				if boolField(remote.Data, "deleted") {
					if err := e.Store.RemoveDeleted(ctx, lib, typ, remote.Key); err != nil {
						return false, err
					}
					return true, nil
				}
				resp, err := e.resolve(ctx, ConflictRequest{
					Library: lib, Type: typ, Key: remote.Key,
					Local:        map[string]any{"deleted": true},
					LocalDeleted: true,
					Remote:       remote.Data,
				})
				if err != nil {
					return false, err
				}
				if resp.Choice == ChooseRemote {
					if err := e.Store.RemoveDeleted(ctx, lib, typ, remote.Key); err != nil {
						return false, err
					}
					if err := e.Store.PutObject(ctx, lib, typ, &Object{Key: remote.Key, Version: remote.Version, Synced: true, Data: remote.Data}); err != nil {
						return false, err
					}
					if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
						return false, err
					}
					return true, nil
				}
				return true, nil
			}
			if err := e.Store.RemoveDeleted(ctx, lib, typ, remote.Key); err != nil {
				return false, err
			}
		}
		obj := &Object{Key: remote.Key, Version: remote.Version, Synced: true, Data: remote.Data}
		if err := e.Store.PutObject(ctx, lib, typ, obj); err != nil {
			return false, err
		}
		if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
			return false, err
		}
		return true, nil
	}

	if local.Synced {
		local.Data = remote.Data
		local.Version = remote.Version
		local.Synced = true
		if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
			return false, err
		}
		if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
			return false, err
		}
		return true, nil
	}

	original, hasCache, err := e.Store.GetCache(ctx, lib, typ, remote.Key, local.Version)
	if err != nil {
		return false, err
	}
	if !hasCache {
		original = nil
	}
	result := Reconcile(typ, original, local.Data, remote.Data, []string{"mtime", "md5", "dateAdded", "dateModified"})

	if len(result.Changes) == 0 && len(result.Conflicts) == 0 {
		local.Version = remote.Version
		local.Synced = !result.LocalChanged
		if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
			return false, err
		}
		if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
			return false, err
		}
		return true, nil
	}

	if len(result.Conflicts) > 0 {
		resp, err := e.resolve(ctx, ConflictRequest{
			Library: lib, Type: typ, Key: remote.Key,
			Local:  local.Data,
			Remote: remote.Data,
			Fields: result.Conflicts,
		})
		if err != nil {
			return false, err
		}
		report.Conflicts++
		switch resp.Choice {
		case ChooseRemote:
			local.Data = remote.Data
			local.Version = remote.Version
			local.Synced = true
			if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
				return false, err
			}
			if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
				return false, err
			}
			return true, nil
		case ChooseMerged:
			data := resp.Merged
			if data == nil {
				data = local.Data
				ApplyChanges(data, result.Changes)
			}
			if err := e.schema().ValidateObject(typ, data); err != nil {
				return false, err
			}
			data["key"] = remote.Key
			data["version"] = remote.Version
			local.Data = data
			local.Version = remote.Version
			local.Synced = false
			if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
				return false, err
			}
			if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
				return false, err
			}
			return true, nil
		default:
			local.Version = remote.Version
			local.Synced = false
			if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
				return false, err
			}
			if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, remote.Data); err != nil {
				return false, err
			}
			return true, nil
		}
	}

	data := local.Data
	ApplyChanges(data, result.Changes)
	if v, ok := remote.Data["dateAdded"]; ok {
		data["dateAdded"] = v
	}
	if v, ok := remote.Data["dateModified"]; ok {
		data["dateModified"] = v
	}
	data["key"] = remote.Key
	data["version"] = remote.Version
	local.Data = data
	local.Version = remote.Version
	local.Synced = !result.LocalChanged
	if err := e.Store.PutObject(ctx, lib, typ, local); err != nil {
		return false, err
	}
	cacheData := remote.Data
	if !result.LocalChanged {
		cacheData = data
	}
	if err := e.Store.PutCache(ctx, lib, typ, remote.Key, remote.Version, cacheData); err != nil {
		return false, err
	}
	return true, nil
}

func (e *Engine) resolve(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
	if e.Resolver == nil {
		return ConflictResponse{}, fmt.Errorf("%w: %s/%s", ErrConflict, req.Type, req.Key)
	}
	return e.Resolver.Resolve(ctx, req)
}

func (e *Engine) isLocallyDeleted(ctx context.Context, lib Library, typ ObjectType, key string) (bool, error) {
	keys, err := e.Store.DeletedKeys(ctx, lib, typ)
	if err != nil {
		return false, err
	}
	for _, k := range keys {
		if k == key {
			return true, nil
		}
	}
	return false, nil
}

func (e *Engine) downloadDeletions(ctx context.Context, lib Library, since, newVersion int, report *Report) (restart bool, err error) {
	res, err := e.Client.GetDeleted(ctx, lib, since)
	if err != nil {
		return false, err
	}
	if res.LibraryVersion != newVersion {
		return true, nil
	}
	deleted := res.Deleted
	if deleted == nil || deleted.Count() == 0 {
		return false, nil
	}
	e.status(PhaseDownload, fmt.Sprintf("applying %d remote deletions", deleted.Count()))
	for _, pair := range []struct {
		typ  ObjectType
		keys []string
	}{
		{TypeCollection, deleted.Collections},
		{TypeSearch, deleted.Searches},
		{TypeItem, deleted.Items},
	} {
		for _, key := range pair.keys {
			local, exists, err := e.Store.GetObject(ctx, lib, pair.typ, key)
			if err != nil {
				return false, err
			}
			if !exists {
				if err := e.Store.RemoveDeleted(ctx, lib, pair.typ, key); err != nil {
					return false, err
				}
				continue
			}
			if local.Synced {
				if err := e.removeLocal(ctx, lib, pair.typ, key); err != nil {
					return false, err
				}
				report.Deleted++
				continue
			}
			if pair.typ == TypeItem && boolField(local.Data, "deleted") {
				if err := e.removeLocal(ctx, lib, pair.typ, key); err != nil {
					return false, err
				}
				report.Deleted++
				continue
			}
			if pair.typ != TypeItem {
				local.Version = 0
				local.Synced = false
				if err := e.Store.PutObject(ctx, lib, pair.typ, local); err != nil {
					return false, err
				}
				continue
			}
			resp, err := e.resolve(ctx, ConflictRequest{
				Library:       lib,
				Type:          pair.typ,
				Key:           key,
				Local:         local.Data,
				Remote:        map[string]any{"deleted": true},
				RemoteDeleted: true,
			})
			if err != nil {
				return false, err
			}
			report.Conflicts++
			if resp.Choice == ChooseRemote {
				if err := e.removeLocal(ctx, lib, pair.typ, key); err != nil {
					return false, err
				}
				report.Deleted++
				continue
			}
			local.Version = 0
			local.Synced = false
			if err := e.Store.PutObject(ctx, lib, pair.typ, local); err != nil {
				return false, err
			}
		}
	}
	return false, nil
}

func (e *Engine) removeLocal(ctx context.Context, lib Library, typ ObjectType, key string) error {
	if err := e.Store.DeleteObject(ctx, lib, typ, key); err != nil {
		return err
	}
	if err := e.Store.UnqueueKeys(ctx, lib, typ, key); err != nil {
		return err
	}
	return e.Store.RemoveDeleted(ctx, lib, typ, key)
}

func (e *Engine) upload(ctx context.Context, lib Library, report *Report) (uploadOutcome, error) {
	libraryVersion, err := e.Store.LibraryVersion(ctx, lib)
	if err != nil {
		return uploadSuccess, err
	}
	settingsUploaded := false
	uploadNeeded := false

	settings, err := e.Store.Settings(ctx, lib)
	if err != nil {
		return uploadSuccess, err
	}
	var unsyncedSettings map[string]any
	var settingKeys []string
	for key, s := range settings {
		if !s.Synced {
			if unsyncedSettings == nil {
				unsyncedSettings = map[string]any{}
			}
			unsyncedSettings[key] = map[string]any{"value": s.Value}
			settingKeys = append(settingKeys, key)
		}
	}
	sort.Strings(settingKeys)
	if len(settingKeys) > 0 {
		for start := 0; start < len(settingKeys); start += 250 {
			end := start + 250
			if end > len(settingKeys) {
				end = len(settingKeys)
			}
			batch := make(map[string]any, end-start)
			for _, key := range settingKeys[start:end] {
				batch[key] = unsyncedSettings[key]
			}
			result, version, err := e.Client.UploadSettings(ctx, lib, libraryVersion, batch)
			if err != nil {
				if errors.Is(err, ErrPrecondition) {
					return uploadLibraryConflict, nil
				}
				return uploadSuccess, err
			}
			libraryVersion = version
			if err := e.Store.SetLibraryVersion(ctx, lib, libraryVersion); err != nil {
				return uploadSuccess, err
			}
			if err := markSettingsSynced(ctx, e.Store, lib, settingKeys[start:end], libraryVersion, result); err != nil {
				return uploadSuccess, err
			}
			report.Settings += end - start
		}
		settingsUploaded = true
	}

	deletedSettingKeys, err := e.Store.DeletedKeys(ctx, lib, TypeSetting)
	if err != nil {
		return uploadSuccess, err
	}
	for start := 0; start < len(deletedSettingKeys); start += e.deletionBatchSize() {
		end := start + e.deletionBatchSize()
		if end > len(deletedSettingKeys) {
			end = len(deletedSettingKeys)
		}
		batch := deletedSettingKeys[start:end]
		version, err := e.Client.DeleteSettings(ctx, lib, libraryVersion, batch)
		if err != nil {
			if errors.Is(err, ErrPrecondition) {
				return uploadLibraryConflict, nil
			}
			return uploadSuccess, err
		}
		libraryVersion = version
		if err := e.Store.SetLibraryVersion(ctx, lib, libraryVersion); err != nil {
			return uploadSuccess, err
		}
		if err := e.Store.RemoveDeleted(ctx, lib, TypeSetting, batch...); err != nil {
			return uploadSuccess, err
		}
		settingsUploaded = true
	}

	for _, typ := range []ObjectType{TypeCollection, TypeSearch, TypeItem} {
		unsynced, err := e.Store.UnsyncedKeys(ctx, lib, typ)
		if err != nil {
			return uploadSuccess, err
		}
		queued, err := e.Store.QueuedKeys(ctx, lib, typ)
		if err != nil {
			return uploadSuccess, err
		}
		skip := make(map[string]bool, len(queued))
		for _, k := range queued {
			skip[k] = true
		}
		var keys []string
		for _, k := range unsynced {
			if !skip[k] {
				keys = append(keys, k)
			}
		}
		deletions, err := e.Store.DeletedKeys(ctx, lib, typ)
		if err != nil {
			return uploadSuccess, err
		}
		if len(keys) > 0 {
			uploadNeeded = true
			e.status(PhaseUpload, fmt.Sprintf("uploading %d %s", len(keys), typ.Plural()))
			version, outcome, err := e.uploadObjects(ctx, lib, typ, libraryVersion, keys, report)
			if err != nil {
				return outcome, err
			}
			if outcome != uploadSuccess {
				return outcome, nil
			}
			libraryVersion = version
		}
		if len(deletions) > 0 {
			uploadNeeded = true
			for start := 0; start < len(deletions); start += e.deletionBatchSize() {
				end := start + e.deletionBatchSize()
				if end > len(deletions) {
					end = len(deletions)
				}
				batch := deletions[start:end]
				version, err := e.Client.UploadDeletions(ctx, lib, typ, libraryVersion, batch)
				if err != nil {
					if errors.Is(err, ErrPrecondition) {
						return uploadLibraryConflict, nil
					}
					return uploadSuccess, err
				}
				libraryVersion = version
				if err := e.Store.SetLibraryVersion(ctx, lib, libraryVersion); err != nil {
					return uploadSuccess, err
				}
				if err := e.Store.RemoveDeleted(ctx, lib, typ, batch...); err != nil {
					return uploadSuccess, err
				}
				report.Deleted += len(batch)
			}
		}
	}

	if !uploadNeeded && !settingsUploaded {
		return uploadNothing, nil
	}
	return uploadSuccess, nil
}

func markSettingsSynced(ctx context.Context, store Store, lib Library, keys []string, version int, result *UploadResult) error {
	failed := make(map[string]bool)
	if result != nil {
		for _, f := range result.Failed {
			failed[f.Key] = true
		}
	}
	for _, key := range keys {
		if failed[key] {
			continue
		}
		s, ok, err := store.GetSetting(ctx, lib, key)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		s.Synced = true
		s.Version = version
		if err := store.PutSetting(ctx, lib, key, s); err != nil {
			return err
		}
	}
	return nil
}

type pendingUpload struct {
	key    string
	obj    *Object
	tries  int
	failed bool
}

func (e *Engine) uploadObjects(ctx context.Context, lib Library, typ ObjectType, libraryVersion int, keys []string, report *Report) (int, uploadOutcome, error) {
	var queue []*pendingUpload
	for _, key := range keys {
		obj, exists, err := e.Store.GetObject(ctx, lib, typ, key)
		if err != nil {
			return libraryVersion, uploadSuccess, err
		}
		if !exists {
			continue
		}
		queue = append(queue, &pendingUpload{key: key, obj: obj})
	}

	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return libraryVersion, uploadSuccess, err
		}
		var batch []*pendingUpload
		consumed := 0
		for consumed < len(queue) && len(batch) < e.batchSize() {
			item := queue[consumed]
			consumed++
			if item.failed || item.tries >= e.maxTries() {
				continue
			}
			batch = append(batch, item)
		}
		if len(batch) == 0 {
			break
		}
		queue = queue[consumed:]

		payload := make([]map[string]any, 0, len(batch))
		valid := make([]*pendingUpload, 0, len(batch))
		for _, item := range batch {
			data := cloneMap(item.obj.Data)
			if data == nil {
				data = map[string]any{}
			}
			data["key"] = item.key
			if item.obj.Version > 0 {
				data["version"] = item.obj.Version
			} else {
				data["version"] = 0
			}
			if typ == TypeItem && !e.IncludeStorageProperties {
				delete(data, "md5")
				delete(data, "mtime")
			}
			if err := e.schema().ValidateObject(typ, data); err != nil {
				item.failed = true
				continue
			}
			payload = append(payload, data)
			valid = append(valid, item)
		}
		if len(payload) == 0 {
			continue
		}

		result, newVersion, err := e.Client.UploadObjects(ctx, lib, typ, libraryVersion, payload)
		if err != nil {
			if errors.Is(err, ErrPrecondition) {
				return libraryVersion, uploadLibraryConflict, nil
			}
			return libraryVersion, uploadSuccess, err
		}
		libraryVersion = newVersion
		if err := e.Store.SetLibraryVersion(ctx, lib, libraryVersion); err != nil {
			return libraryVersion, uploadSuccess, err
		}

		successKeys := make(map[string]bool, len(valid))
		successData := make(map[string]map[string]any, len(valid))
		for _, remote := range result.Successful {
			successKeys[remote.Key] = true
			successData[remote.Key] = remote.Data
		}
		for _, key := range result.Unchanged {
			successKeys[key] = true
			successData[key] = nil
		}
		failedKeys := make(map[string]ObjectFailure, len(result.Failed))
		for _, f := range result.Failed {
			failedKeys[f.Key] = f
		}

		progress := 0
		for _, item := range valid {
			if successKeys[item.key] {
				progress++
				if data, ok := successData[item.key]; ok && data != nil {
					stored := cloneMap(item.obj.Data)
					if stored == nil {
						stored = map[string]any{}
					}
					for k, v := range data {
						stored[k] = v
					}
					item.obj.Data = stored
					if v := int(intField(stored, "version")); v > 0 {
						item.obj.Version = v
					}
					if err := e.Store.PutCache(ctx, lib, typ, item.key, item.obj.Version, stored); err != nil {
						return libraryVersion, uploadSuccess, err
					}
				} else {
					item.obj.Version = libraryVersion
					if item.obj.Data != nil {
						item.obj.Data["version"] = libraryVersion
					}
				}
				item.obj.Synced = true
				if err := e.Store.PutObject(ctx, lib, typ, item.obj); err != nil {
					return libraryVersion, uploadSuccess, err
				}
				report.Uploaded++
				continue
			}
			if f, ok := failedKeys[item.key]; ok {
				if f.Code == 404 || f.Code == 412 {
					return libraryVersion, uploadObjectConflict, nil
				}
				if f.Code < 500 {
					item.failed = true
				} else {
					item.tries++
					queue = append(queue, item)
				}
				continue
			}
			item.tries++
			queue = append(queue, item)
		}
		if progress == 0 {
			return libraryVersion, uploadSuccess, fmt.Errorf("sync: no progress during upload")
		}
	}
	return libraryVersion, uploadSuccess, nil
}

func diffStrings(a, b []string) []string {
	drop := make(map[string]bool, len(b))
	for _, v := range b {
		drop[v] = true
	}
	var out []string
	for _, v := range a {
		if !drop[v] {
			out = append(out, v)
		}
	}
	return out
}

func uniqueStrings(list []string) []string {
	seen := make(map[string]bool, len(list))
	var out []string
	for _, v := range list {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
