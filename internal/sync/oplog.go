package sync

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

const SyncRootDir = "gotero-sync"

type OpEntityType string

const (
	OpEntityItem       OpEntityType = "item"
	OpEntityCollection OpEntityType = "collection"
	OpEntityTag        OpEntityType = "tag"
	OpEntityNote       OpEntityType = "note"
	OpEntityAnnotation OpEntityType = "annotation"
	OpEntityRelation   OpEntityType = "relation"
	OpEntityDeleted    OpEntityType = "deleted"
)

func (t OpEntityType) Valid() bool {
	switch t {
	case OpEntityItem, OpEntityCollection, OpEntityTag,
		OpEntityNote, OpEntityAnnotation, OpEntityRelation, OpEntityDeleted:
		return true
	}
	return false
}

type OpKind string

const (
	OpKindUpsert OpKind = "upsert"
	OpKindDelete OpKind = "delete"
)

func (k OpKind) Valid() bool {
	return k == OpKindUpsert || k == OpKindDelete
}

type OpEntry struct {
	Seq         int64           `json:"seq,omitempty"`
	OpID        string          `json:"opId"`
	HLC         HLC             `json:"hlc"`
	DeviceID    string          `json:"deviceId"`
	Library     string          `json:"library,omitempty"`
	EntityType  OpEntityType    `json:"entityType"`
	EntityKey   string          `json:"entityKey"`
	Op          OpKind          `json:"op"`
	Payload     json.RawMessage `json:"payload,omitempty"`
	BasePayload json.RawMessage `json:"basePayload,omitempty"`
}

func (e OpEntry) Validate() error {
	if strings.TrimSpace(e.OpID) == "" {
		return errors.New("sync: oplog entry missing opId")
	}
	if strings.TrimSpace(e.DeviceID) == "" {
		return errors.New("sync: oplog entry missing deviceId")
	}
	if e.HLC.IsZero() {
		return errors.New("sync: oplog entry missing hlc")
	}
	if !e.EntityType.Valid() {
		return fmt.Errorf("sync: invalid oplog entityType %q", e.EntityType)
	}
	if strings.TrimSpace(e.EntityKey) == "" {
		return errors.New("sync: oplog entry missing entityKey")
	}
	if !e.Op.Valid() {
		return fmt.Errorf("sync: invalid oplog op %q", e.Op)
	}
	if len(bytes.TrimSpace(e.Payload)) > 0 && !json.Valid(e.Payload) {
		return errors.New("sync: oplog entry payload is not valid JSON")
	}
	if len(bytes.TrimSpace(e.BasePayload)) > 0 && !json.Valid(e.BasePayload) {
		return errors.New("sync: oplog entry basePayload is not valid JSON")
	}
	return nil
}

func (e OpEntry) PayloadMap() (map[string]any, error) {
	return decodeJSONMap(e.Payload)
}

func (e OpEntry) BasePayloadMap() (map[string]any, error) {
	return decodeJSONMap(e.BasePayload)
}

func decodeJSONMap(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

func SortOpEntries(entries []OpEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if cmp := entries[i].HLC.Compare(entries[j].HLC); cmp != 0 {
			return cmp < 0
		}
		if entries[i].OpID != entries[j].OpID {
			return entries[i].OpID < entries[j].OpID
		}
		return entries[i].Seq < entries[j].Seq
	})
}

func EncodeOpLog(w io.Writer, entries []OpEntry) error {
	bw := bufio.NewWriter(w)
	for i, e := range entries {
		if err := e.Validate(); err != nil {
			return fmt.Errorf("entry[%d]: %w", i, err)
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("entry[%d]: %w", i, err)
		}
		if _, err := bw.Write(raw); err != nil {
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			return err
		}
	}
	return bw.Flush()
}

func MarshalOpLog(entries []OpEntry) ([]byte, error) {
	var buf bytes.Buffer
	if err := EncodeOpLog(&buf, entries); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func DecodeOpLog(r io.Reader) ([]OpEntry, error) {
	br := bufio.NewReaderSize(r, 64*1024)
	var entries []OpEntry
	lineNo := 0
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			trimmed := bytes.TrimSpace(line)
			if len(trimmed) > 0 {
				var e OpEntry
				if uerr := json.Unmarshal(trimmed, &e); uerr != nil {
					return nil, fmt.Errorf("sync: decode oplog line %d: %w", lineNo, uerr)
				}
				if verr := e.Validate(); verr != nil {
					return nil, fmt.Errorf("sync: validate oplog line %d: %w", lineNo, verr)
				}
				entries = append(entries, e)
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("sync: read oplog line %d: %w", lineNo+1, err)
		}
	}
	return entries, nil
}

func UnmarshalOpLog(data []byte) ([]OpEntry, error) {
	return DecodeOpLog(bytes.NewReader(data))
}

func DeviceLogDir(deviceID string) string {
	return path.Join(SyncRootDir, deviceID)
}

func DeviceManifestPath(deviceID string) string {
	return path.Join(SyncRootDir, deviceID, "manifest.json")
}

func DeviceBatchPath(deviceID string, batchSeq int64) string {
	return path.Join(SyncRootDir, deviceID, fmt.Sprintf("ops-%09d.jsonl", batchSeq))
}

type OpBatchMeta struct {
	BatchID  string `json:"batchId"`
	Filename string `json:"filename"`
	MinSeq   int64  `json:"minSeq"`
	MaxSeq   int64  `json:"maxSeq"`
	MinHLC   HLC    `json:"minHlc"`
	MaxHLC   HLC    `json:"maxHlc"`
	Count    int    `json:"count"`
	SHA256   string `json:"sha256,omitempty"`
	Created  string `json:"created,omitempty"`
}

type DeviceManifest struct {
	Version   int           `json:"version"`
	DeviceID  string        `json:"deviceId"`
	UpdatedAt string        `json:"updatedAt,omitempty"`
	HeadSeq   int64         `json:"headSeq"`
	HeadHLC   HLC           `json:"headHlc,omitempty"`
	Batches   []OpBatchMeta `json:"batches"`
}

func (m DeviceManifest) PendingBatches(afterSeq int64) []OpBatchMeta {
	var out []OpBatchMeta
	for _, b := range m.Batches {
		if b.MaxSeq > afterSeq {
			out = append(out, b)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].MinSeq != out[j].MinSeq {
			return out[i].MinSeq < out[j].MinSeq
		}
		return out[i].MaxSeq < out[j].MaxSeq
	})
	return out
}

func EncodeDeviceManifest(m DeviceManifest) ([]byte, error) {
	if m.Version == 0 {
		m.Version = 1
	}
	return json.MarshalIndent(m, "", "  ")
}

func DecodeDeviceManifest(data []byte) (DeviceManifest, error) {
	var m DeviceManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return DeviceManifest{}, err
	}
	return m, nil
}

type DeviceCursor struct {
	DeviceID    string `json:"deviceId"`
	LastSeq     int64  `json:"lastSeq"`
	LastBatchID string `json:"lastBatchId,omitempty"`
	LastHLC     HLC    `json:"lastHlc,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

type SyncCursorState struct {
	LocalDeviceID string                  `json:"localDeviceId"`
	PushedSeq     int64                   `json:"pushedSeq"`
	RemoteCursors map[string]DeviceCursor `json:"remoteCursors,omitempty"`
}

func (s SyncCursorState) RemoteSeq(deviceID string) int64 {
	if s.RemoteCursors == nil {
		return 0
	}
	return s.RemoteCursors[deviceID].LastSeq
}

func (s *SyncCursorState) AdvanceRemote(c DeviceCursor) {
	if c.DeviceID == "" {
		return
	}
	if s.RemoteCursors == nil {
		s.RemoteCursors = map[string]DeviceCursor{}
	}
	prev := s.RemoteCursors[c.DeviceID]
	if c.LastSeq < prev.LastSeq {
		c.LastSeq = prev.LastSeq
	}
	if prev.LastHLC.After(c.LastHLC) {
		c.LastHLC = prev.LastHLC
	}
	s.RemoteCursors[c.DeviceID] = c
}
