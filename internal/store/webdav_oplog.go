package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	gosync "sync"

	"gotero/internal/sync"
)

const (
	metaDeviceID          = "device_id"
	metaDeviceFingerprint = "device_fingerprint"
	metaLastHLC           = "last_hlc"
	metaPushedSeq         = "pushed_seq"
	metaRemoteCursors     = "remote_cursors"
	metaOplogSuppress     = "oplog_suppress"
	metaDeviceHistory     = "device_history"
)

// deviceFingerprintFunc is overridden in tests to simulate moving a database to
// a different host without modifying the directory path.
var deviceFingerprintFunc = defaultDeviceFingerprint

type webdavSyncState struct {
	mu            gosync.Mutex
	suppressMu    gosync.Mutex
	suppressCond  *gosync.Cond
	suppressDepth int
	activeWrites  int
	deviceID      string
	fingerprint   string
	clock         *sync.Clock
}

func (w *webdavSyncState) cond() *gosync.Cond {
	if w.suppressCond == nil {
		w.suppressCond = gosync.NewCond(&w.suppressMu)
	}
	return w.suppressCond
}

// WebDAVConflict stores a losing/conflicting value recorded during sync so
// users can inspect or recover overwritten data without modal interruptions.
type WebDAVConflict struct {
	ID            int64             `json:"id"`
	EntityType    sync.OpEntityType `json:"entityType"`
	EntityKey     string            `json:"entityKey"`
	Field         string            `json:"field,omitempty"`
	LocalDevice   string            `json:"localDevice,omitempty"`
	RemoteDevice  string            `json:"remoteDevice,omitempty"`
	LocalHLC      sync.HLC          `json:"localHlc,omitempty"`
	RemoteHLC     sync.HLC          `json:"remoteHlc,omitempty"`
	Winner        string            `json:"winner"`
	LocalValue    string            `json:"localValue,omitempty"`
	RemoteValue   string            `json:"remoteValue,omitempty"`
	LocalPayload  string            `json:"localPayload,omitempty"`
	RemotePayload string            `json:"remotePayload,omitempty"`
	Resolved      bool              `json:"resolved"`
	CreatedAt     string            `json:"createdAt,omitempty"`
	ResolvedAt    string            `json:"resolvedAt,omitempty"`
}

func (s *Store) initWebDAVSync() error {
	if s.webdav == nil {
		s.webdav = &webdavSyncState{}
	}
	if err := s.initWebDAVTables(); err != nil {
		return err
	}
	if err := s.initWebDAVTriggers(); err != nil {
		return err
	}
	// Ensure echo suppression never remains stuck enabled after an unclean exit.
	if err := s.setSyncMeta(metaOplogSuppress, "0"); err != nil {
		return err
	}
	fp := deviceFingerprintFunc(s.dir)
	if _, _, err := s.ReconcileDeviceFingerprint(fp); err != nil {
		return err
	}
	var seed sync.HLC
	if raw, ok, err := s.syncMeta(metaLastHLC); err == nil && ok && raw != "" {
		if parsed, perr := sync.ParseHLC(raw); perr == nil {
			seed = parsed
		}
	}
	r, err := s.Query(`SELECT hlc FROM webdav_oplog WHERE hlc<>'' ORDER BY hlc DESC LIMIT 1`)
	if err == nil && r.Next() {
		if parsed, perr := sync.ParseHLC(r.Str("hlc")); perr == nil && parsed.After(seed) {
			seed = parsed
		}
	}
	s.webdav.mu.Lock()
	s.webdav.clock = sync.NewClock(s.webdav.deviceID, sync.WithInitialHLC(seed))
	s.webdav.mu.Unlock()
	return nil
}

func defaultDeviceFingerprint(dir string) string {
	host, _ := os.Hostname()
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}
	machineID := ""
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, rerr := os.ReadFile(p); rerr == nil {
			if trimmed := strings.TrimSpace(string(b)); trimmed != "" {
				machineID = trimmed
				break
			}
		}
	}
	h := sha256.New()
	h.Write([]byte(runtime.GOOS))
	h.Write([]byte{0})
	h.Write([]byte(runtime.GOARCH))
	h.Write([]byte{0})
	h.Write([]byte(host))
	h.Write([]byte{0})
	h.Write([]byte(machineID))
	h.Write([]byte{0})
	h.Write([]byte(absDir))
	return hex.EncodeToString(h.Sum(nil))
}

func newDeviceID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "dev-" + hex.EncodeToString(b[:]), nil
}

func (s *Store) syncMeta(key string) (string, bool, error) {
	r, err := s.Query(`SELECT v FROM webdav_sync_meta WHERE k=?`, key)
	if err != nil {
		return "", false, err
	}
	if !r.Next() {
		return "", false, nil
	}
	return r.Str("v"), true, nil
}

func (s *Store) setSyncMeta(key, val string) error {
	return s.Exec(`INSERT INTO webdav_sync_meta(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, key, val)
}

// ReconcileDeviceFingerprint verifies the stored machine+directory fingerprint
// against fingerprint. If the database was copied to a new location or machine,
// it assigns a fresh device_id while preserving historical remote cursors.
func (s *Store) ReconcileDeviceFingerprint(fingerprint string) (rotated bool, deviceID string, err error) {
	if s.webdav == nil {
		s.webdav = &webdavSyncState{}
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()

	curID, hasID, err := s.syncMeta(metaDeviceID)
	if err != nil {
		return false, "", err
	}
	curFP, hasFP, err := s.syncMeta(metaDeviceFingerprint)
	if err != nil {
		return false, "", err
	}

	if !hasID || strings.TrimSpace(curID) == "" {
		id, derr := newDeviceID()
		if derr != nil {
			return false, "", derr
		}
		if err := s.setSyncMeta(metaDeviceID, id); err != nil {
			return false, "", err
		}
		if err := s.setSyncMeta(metaDeviceFingerprint, fingerprint); err != nil {
			return false, "", err
		}
		s.webdav.deviceID = id
		s.webdav.fingerprint = fingerprint
		if s.webdav.clock != nil {
			s.webdav.clock.SetDeviceID(id)
		}
		return false, id, nil
	}

	if hasFP && curFP == fingerprint {
		s.webdav.deviceID = curID
		s.webdav.fingerprint = curFP
		return false, curID, nil
	}

	// Fingerprint mismatch: database was copied or moved to a different machine/path.
	// Reassign device_id and preserve historical cursors.
	newID, derr := newDeviceID()
	if derr != nil {
		return false, "", derr
	}
	if err := s.recordPreviousDeviceLocked(curID); err != nil {
		return false, "", err
	}
	if err := s.preserveOldDeviceCursorLocked(curID); err != nil {
		return false, "", err
	}
	if err := s.setSyncMeta(metaDeviceID, newID); err != nil {
		return false, "", err
	}
	if err := s.setSyncMeta(metaDeviceFingerprint, fingerprint); err != nil {
		return false, "", err
	}
	s.webdav.deviceID = newID
	s.webdav.fingerprint = fingerprint
	if s.webdav.clock != nil {
		s.webdav.clock.SetDeviceID(newID)
	}
	return true, newID, nil
}

func (s *Store) recordPreviousDeviceLocked(oldID string) error {
	if oldID == "" {
		return nil
	}
	var hist []string
	if raw, ok, err := s.syncMeta(metaDeviceHistory); err == nil && ok && raw != "" {
		_ = json.Unmarshal([]byte(raw), &hist)
	}
	for _, id := range hist {
		if id == oldID {
			return nil
		}
	}
	hist = append(hist, oldID)
	raw, err := json.Marshal(hist)
	if err != nil {
		return err
	}
	return s.setSyncMeta(metaDeviceHistory, string(raw))
}

func (s *Store) preserveOldDeviceCursorLocked(oldID string) error {
	if oldID == "" {
		return nil
	}
	pushedSeq := s.pushedSeqLocked()
	if pushedSeq <= 0 {
		return nil
	}
	cursors, err := s.loadRemoteCursorsLocked()
	if err != nil {
		return err
	}
	if _, exists := cursors[oldID]; exists {
		return nil
	}
	var lastHLC sync.HLC
	if raw, ok, err := s.syncMeta(metaLastHLC); err == nil && ok && raw != "" {
		if parsed, perr := sync.ParseHLC(raw); perr == nil {
			lastHLC = parsed
		}
	}
	cursors[oldID] = sync.DeviceCursor{
		DeviceID: oldID,
		LastSeq:  pushedSeq,
		LastHLC:  lastHLC,
	}
	return s.saveRemoteCursorsLocked(cursors)
}

// DeviceID returns the stable local device identifier for WebDAV oplog writes.
func (s *Store) DeviceID() string {
	if s.webdav == nil {
		return ""
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	return s.webdav.deviceID
}

// DeviceFingerprint returns the active local machine+datadir fingerprint.
func (s *Store) DeviceFingerprint() string {
	if s.webdav == nil {
		return ""
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	return s.webdav.fingerprint
}

// Clock returns the Store's monotonic Hybrid Logical Clock.
func (s *Store) Clock() *sync.Clock {
	if s.webdav == nil {
		return nil
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	return s.webdav.clock
}

// NextHLC advances the Store's HLC and persists the watermark.
func (s *Store) NextHLC() (sync.HLC, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	h := s.webdav.clock.Now()
	if err := s.setSyncMeta(metaLastHLC, h.String()); err != nil {
		return sync.HLC{}, err
	}
	return h, nil
}

// ObserveHLC merges a remote HLC into the Store's clock and persists the watermark.
func (s *Store) ObserveHLC(remote sync.HLC) (sync.HLC, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	h, err := s.webdav.clock.Observe(remote)
	if err != nil {
		return sync.HLC{}, err
	}
	if err := s.setSyncMeta(metaLastHLC, h.String()); err != nil {
		return sync.HLC{}, err
	}
	return h, nil
}

// PendingOplog materializes unfinalized local trigger entries and returns all
// unpushed oplog entries with seq > afterSeq in sequence order.
func (s *Store) PendingOplog(afterSeq int64) ([]sync.OpEntry, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()

	if err := s.coalesceUnfinalizedLocked(); err != nil {
		return nil, err
	}

	r, err := s.Query(`SELECT seq, op_id, hlc, device_id, entity_type, entity_key, op, library, payload, base_payload
		FROM webdav_oplog WHERE seq > ? AND pushed = 0 ORDER BY seq ASC`, afterSeq)
	if err != nil {
		return nil, err
	}

	var entries []sync.OpEntry
	for r.Next() {
		seq := r.Int("seq")
		opID := r.Str("op_id")
		hlcStr := r.Str("hlc")
		devID := r.Str("device_id")
		entityType := sync.OpEntityType(r.Str("entity_type"))
		entityKey := r.Str("entity_key")
		opKind := sync.OpKind(r.Str("op"))
		libID := int(r.Int("library"))
		payloadStr := r.Str("payload")
		baseStr := r.Str("base_payload")

		lib := s.libraryOf(int64(libID))
		libName := libKey(lib)

		var hlc sync.HLC
		needsFinalize := opID == "" || hlcStr == ""
		if !needsFinalize {
			parsed, perr := sync.ParseHLC(hlcStr)
			if perr != nil {
				needsFinalize = true
			} else {
				hlc = parsed
			}
		}

		if needsFinalize {
			devID = s.webdav.deviceID
			hlc = s.webdav.clock.Now()
			opID = fmt.Sprintf("%s:%d", devID, seq)

			if payloadStr == "" {
				var matOp sync.OpKind
				payloadStr, matOp, err = s.materializePayloadLocked(lib, entityType, entityKey, opKind)
				if err != nil {
					return nil, err
				}
				opKind = matOp
			}
			if baseStr == "" {
				if base, ok, berr := s.entityBaseLocked(libName, entityType, entityKey); berr == nil && ok {
					baseStr = string(base)
				}
			}
			if err := s.Exec(`UPDATE webdav_oplog SET op_id=?, hlc=?, device_id=?, op=?, payload=?, base_payload=? WHERE seq=?`,
				opID, hlc.String(), devID, string(opKind), payloadStr, baseStr, seq); err != nil {
				return nil, err
			}
			if err := s.setSyncMeta(metaLastHLC, hlc.String()); err != nil {
				return nil, err
			}
		}

		entry := sync.OpEntry{
			Seq:        seq,
			OpID:       opID,
			HLC:        hlc,
			DeviceID:   devID,
			Library:    libName,
			EntityType: entityType,
			EntityKey:  entityKey,
			Op:         opKind,
		}
		if payloadStr != "" {
			entry.Payload = json.RawMessage(payloadStr)
		}
		if baseStr != "" {
			entry.BasePayload = json.RawMessage(baseStr)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// coalesceUnfinalizedLocked deduplicates unfinalized trigger rows emitted for the
// same (library, entity_type, entity_key) within a multi-statement local write
// (e.g. writeItem deleting & re-inserting fields/creators/tags), retaining the latest row.
func (s *Store) coalesceUnfinalizedLocked() error {
	return s.Exec(`DELETE FROM webdav_oplog
		WHERE op_id = ''
		  AND pushed = 0
		  AND seq NOT IN (
			SELECT MAX(seq) FROM webdav_oplog
			WHERE op_id = '' AND pushed = 0
			GROUP BY library, entity_type, entity_key
		  )`)
}

func (s *Store) materializePayloadLocked(lib sync.Library, entityType sync.OpEntityType, entityKey string, opKind sync.OpKind) (string, sync.OpKind, error) {
	if opKind == sync.OpKindDelete {
		raw, err := json.Marshal(map[string]any{"key": entityKey})
		return string(raw), sync.OpKindDelete, err
	}
	var objType sync.ObjectType
	switch entityType {
	case sync.OpEntityItem, sync.OpEntityNote, sync.OpEntityAnnotation:
		objType = sync.TypeItem
	case sync.OpEntityCollection:
		objType = sync.TypeCollection
	default:
		raw, err := json.Marshal(map[string]any{"key": entityKey})
		return string(raw), opKind, err
	}
	obj, ok, err := s.localObject(lib, objType, entityKey)
	if err != nil {
		return "", opKind, err
	}
	if !ok || obj == nil {
		raw, merr := json.Marshal(map[string]any{"key": entityKey})
		return string(raw), sync.OpKindDelete, merr
	}
	raw, err := json.Marshal(obj.Data)
	return string(raw), sync.OpKindUpsert, err
}

// MarkOplogPushed marks all oplog entries up to upToSeq as pushed, advances
// pushed_seq, and updates webdav_base_state for 3-way merge ancestors.
func (s *Store) MarkOplogPushed(upToSeq int64) error {
	if upToSeq <= 0 {
		return nil
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()

	r, err := s.Query(`SELECT seq, library, entity_type, entity_key, op, payload
		FROM webdav_oplog WHERE seq <= ? AND pushed = 0 ORDER BY seq ASC`, upToSeq)
	if err != nil {
		return err
	}
	for r.Next() {
		lib := libKey(s.libraryOf(r.Int("library")))
		et := sync.OpEntityType(r.Str("entity_type"))
		ek := r.Str("entity_key")
		op := sync.OpKind(r.Str("op"))
		payload := r.Str("payload")
		if op == sync.OpKindDelete {
			if err := s.deleteEntityBaseLocked(lib, et, ek); err != nil {
				return err
			}
		} else if payload != "" {
			if err := s.saveEntityBaseLocked(lib, et, ek, payload); err != nil {
				return err
			}
		}
	}
	if err := s.Exec(`UPDATE webdav_oplog SET pushed = 1 WHERE seq <= ? AND pushed = 0`, upToSeq); err != nil {
		return err
	}
	cur := s.pushedSeqLocked()
	if upToSeq > cur {
		return s.setSyncMeta(metaPushedSeq, strconv.FormatInt(upToSeq, 10))
	}
	return nil
}

// PushedSeq returns the highest local oplog sequence marked as pushed.
func (s *Store) PushedSeq() (int64, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	return s.pushedSeqLocked(), nil
}

func (s *Store) pushedSeqLocked() int64 {
	raw, ok, err := s.syncMeta(metaPushedSeq)
	if err != nil || !ok || raw == "" {
		return 0
	}
	n, _ := strconv.ParseInt(raw, 10, 64)
	return n
}

func (s *Store) loadRemoteCursorsLocked() (map[string]sync.DeviceCursor, error) {
	cursors := map[string]sync.DeviceCursor{}
	raw, ok, err := s.syncMeta(metaRemoteCursors)
	if err != nil {
		return nil, err
	}
	if ok && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cursors); err != nil {
			return nil, err
		}
	}
	return cursors, nil
}

func (s *Store) saveRemoteCursorsLocked(cursors map[string]sync.DeviceCursor) error {
	raw, err := json.Marshal(cursors)
	if err != nil {
		return err
	}
	return s.setSyncMeta(metaRemoteCursors, string(raw))
}

// SyncCursorState returns the local push watermark and all known remote device cursors.
func (s *Store) SyncCursorState() (sync.SyncCursorState, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	cursors, err := s.loadRemoteCursorsLocked()
	if err != nil {
		return sync.SyncCursorState{}, err
	}
	return sync.SyncCursorState{
		LocalDeviceID: s.webdav.deviceID,
		PushedSeq:     s.pushedSeqLocked(),
		RemoteCursors: cursors,
	}, nil
}

// SaveRemoteCursor monotonically advances and persists a remote device's pull cursor.
func (s *Store) SaveRemoteCursor(cursor sync.DeviceCursor) error {
	if strings.TrimSpace(cursor.DeviceID) == "" {
		return fmt.Errorf("store: remote cursor missing deviceId")
	}
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	cursors, err := s.loadRemoteCursorsLocked()
	if err != nil {
		return err
	}
	state := sync.SyncCursorState{RemoteCursors: cursors}
	state.AdvanceRemote(cursor)
	return s.saveRemoteCursorsLocked(state.RemoteCursors)
}

// RemoteCursor retrieves the persisted pull cursor for a remote device.
func (s *Store) RemoteCursor(deviceID string) (sync.DeviceCursor, bool, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	cursors, err := s.loadRemoteCursorsLocked()
	if err != nil {
		return sync.DeviceCursor{}, false, err
	}
	c, ok := cursors[deviceID]
	return c, ok, nil
}

// SaveEntityBase records the last synchronized JSON state for 3-way merge diffs.
func (s *Store) SaveEntityBase(lib sync.Library, entityType sync.OpEntityType, entityKey string, payload json.RawMessage) error {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	if len(payload) == 0 {
		return s.deleteEntityBaseLocked(libKey(lib), entityType, entityKey)
	}
	return s.saveEntityBaseLocked(libKey(lib), entityType, entityKey, string(payload))
}

// EntityBase retrieves the last synchronized JSON state for an entity.
func (s *Store) EntityBase(lib sync.Library, entityType sync.OpEntityType, entityKey string) (json.RawMessage, bool, error) {
	s.webdav.mu.Lock()
	defer s.webdav.mu.Unlock()
	return s.entityBaseLocked(libKey(lib), entityType, entityKey)
}

func (s *Store) saveEntityBaseLocked(lib string, entityType sync.OpEntityType, entityKey, payload string) error {
	return s.Exec(`INSERT INTO webdav_base_state(lib, entity_type, entity_key, payload, updated_at)
		VALUES(?,?,?,?,strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		ON CONFLICT(lib, entity_type, entity_key) DO UPDATE SET payload=excluded.payload, updated_at=excluded.updated_at`,
		lib, string(entityType), entityKey, payload)
}

func (s *Store) deleteEntityBaseLocked(lib string, entityType sync.OpEntityType, entityKey string) error {
	return s.Exec(`DELETE FROM webdav_base_state WHERE lib=? AND entity_type=? AND entity_key=?`,
		lib, string(entityType), entityKey)
}

func (s *Store) entityBaseLocked(lib string, entityType sync.OpEntityType, entityKey string) (json.RawMessage, bool, error) {
	r, err := s.Query(`SELECT payload FROM webdav_base_state WHERE lib=? AND entity_type=? AND entity_key=?`,
		lib, string(entityType), entityKey)
	if err != nil {
		return nil, false, err
	}
	if !r.Next() {
		return nil, false, nil
	}
	return json.RawMessage(r.Str("payload")), true, nil
}

// SaveConflict persists a sync conflict record (including the losing value) and
// returns its assigned row ID.
func (s *Store) SaveConflict(c WebDAVConflict) (int64, error) {
	if err := s.Exec(`INSERT INTO webdav_conflicts(
		entity_type, entity_key, field, local_device, remote_device,
		local_hlc, remote_hlc, winner, local_value, remote_value,
		local_payload, remote_payload, resolved
	) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		string(c.EntityType), c.EntityKey, c.Field, c.LocalDevice, c.RemoteDevice,
		c.LocalHLC.String(), c.RemoteHLC.String(), c.Winner, c.LocalValue, c.RemoteValue,
		c.LocalPayload, c.RemotePayload, boolInt(c.Resolved)); err != nil {
		return 0, err
	}
	r, err := s.Query(`SELECT last_insert_rowid() AS id`)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	return 0, nil
}

// ListConflicts returns all recorded WebDAV conflicts ordered newest-first.
func (s *Store) ListConflicts() ([]WebDAVConflict, error) {
	return s.queryConflicts(`SELECT id, entity_type, entity_key, field, local_device, remote_device,
		local_hlc, remote_hlc, winner, local_value, remote_value, local_payload, remote_payload,
		resolved, created_at, resolved_at FROM webdav_conflicts ORDER BY id DESC`)
}

// ListUnresolvedConflicts returns unresolved conflicts ordered newest-first.
func (s *Store) ListUnresolvedConflicts() ([]WebDAVConflict, error) {
	return s.queryConflicts(`SELECT id, entity_type, entity_key, field, local_device, remote_device,
		local_hlc, remote_hlc, winner, local_value, remote_value, local_payload, remote_payload,
		resolved, created_at, resolved_at FROM webdav_conflicts WHERE resolved=0 ORDER BY id DESC`)
}

// ResolveConflict marks a conflict record as resolved.
func (s *Store) ResolveConflict(id int64) error {
	return s.Exec(`UPDATE webdav_conflicts SET resolved=1, resolved_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=?`, id)
}

func (s *Store) queryConflicts(q string, args ...any) ([]WebDAVConflict, error) {
	r, err := s.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]WebDAVConflict, 0, r.Len())
	for r.Next() {
		var lhlc, rhlc sync.HLC
		if raw := r.Str("local_hlc"); raw != "" {
			lhlc, _ = sync.ParseHLC(raw)
		}
		if raw := r.Str("remote_hlc"); raw != "" {
			rhlc, _ = sync.ParseHLC(raw)
		}
		out = append(out, WebDAVConflict{
			ID:            r.Int("id"),
			EntityType:    sync.OpEntityType(r.Str("entity_type")),
			EntityKey:     r.Str("entity_key"),
			Field:         r.Str("field"),
			LocalDevice:   r.Str("local_device"),
			RemoteDevice:  r.Str("remote_device"),
			LocalHLC:      lhlc,
			RemoteHLC:     rhlc,
			Winner:        r.Str("winner"),
			LocalValue:    r.Str("local_value"),
			RemoteValue:   r.Str("remote_value"),
			LocalPayload:  r.Str("local_payload"),
			RemotePayload: r.Str("remote_payload"),
			Resolved:      r.Int("resolved") != 0,
			CreatedAt:     r.Str("created_at"),
			ResolvedAt:    r.Str("resolved_at"),
		})
	}
	return out, nil
}

// SetOplogSuppressed toggles SQLite oplog trigger capture directly.
func (s *Store) SetOplogSuppressed(suppressed bool) error {
	val := "0"
	if suppressed {
		val = "1"
	}
	return s.setSyncMeta(metaOplogSuppress, val)
}

// IsOplogSuppressed reports whether oplog triggers are currently suppressed.
func (s *Store) IsOplogSuppressed() bool {
	v, ok, err := s.syncMeta(metaOplogSuppress)
	return err == nil && ok && v == "1"
}

// SuppressOplog executes fn while local SQLite change triggers are suppressed
// (re-entrant safe), preventing echo loops during remote replay.
func (s *Store) SuppressOplog(fn func() error) error {
	if s.webdav == nil {
		return fn()
	}
	s.webdav.suppressMu.Lock()
	for s.webdav.suppressDepth == 0 && s.webdav.activeWrites > 0 {
		s.webdav.cond().Wait()
	}
	if s.webdav.suppressDepth == 0 {
		if err := s.setSyncMeta(metaOplogSuppress, "1"); err != nil {
			s.webdav.suppressMu.Unlock()
			return err
		}
	}
	s.webdav.suppressDepth++
	s.webdav.suppressMu.Unlock()

	defer func() {
		s.webdav.suppressMu.Lock()
		s.webdav.suppressDepth--
		if s.webdav.suppressDepth == 0 {
			_ = s.setSyncMeta(metaOplogSuppress, "0")
			s.webdav.cond().Broadcast()
		}
		s.webdav.suppressMu.Unlock()
	}()

	return fn()
}

// WithOplogActive runs a local write fn while guaranteeing oplog triggers are
// not suppressed by a concurrent ApplyRemote / SuppressOplog replay window.
func (s *Store) WithOplogActive(fn func() error) error {
	if s == nil || s.webdav == nil {
		return fn()
	}
	s.webdav.suppressMu.Lock()
	for s.webdav.suppressDepth > 0 {
		s.webdav.cond().Wait()
	}
	s.webdav.activeWrites++
	s.webdav.suppressMu.Unlock()

	defer func() {
		s.webdav.suppressMu.Lock()
		s.webdav.activeWrites--
		if s.webdav.activeWrites == 0 {
			s.webdav.cond().Broadcast()
		}
		s.webdav.suppressMu.Unlock()
	}()

	return fn()
}

// ApplyRemote executes fn with oplog triggers suppressed so replaying remote
// changes into the local database never produces local echo oplog entries.
func (s *Store) ApplyRemote(fn func() error) error {
	return s.SuppressOplog(fn)
}
