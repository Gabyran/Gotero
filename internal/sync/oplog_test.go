package sync

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpLogNDJSONRoundTripAndLargePayload(t *testing.T) {
	largeHTML := "<p>" + strings.Repeat("x", 128*1024) + "</p>"
	notePayload, _ := json.Marshal(map[string]any{"key": "NOTE0001", "itemType": "note", "note": largeHTML})
	itemPayload, _ := json.Marshal(map[string]any{"key": "ITEM0001", "itemType": "book", "title": "New"})
	basePayload, _ := json.Marshal(map[string]any{"key": "ITEM0001", "itemType": "book", "title": "Old"})

	entries := []OpEntry{
		{
			Seq:         1,
			OpID:        "devA:1",
			HLC:         HLC{Wall: 1700000000100, Logical: 0, DeviceID: "devA"},
			DeviceID:    "devA",
			Library:     "users/1",
			EntityType:  OpEntityItem,
			EntityKey:   "ITEM0001",
			Op:          OpKindUpsert,
			Payload:     itemPayload,
			BasePayload: basePayload,
		},
		{
			Seq:        2,
			OpID:       "devA:2",
			HLC:        HLC{Wall: 1700000000200, Logical: 1, DeviceID: "devA"},
			DeviceID:   "devA",
			Library:    "users/1",
			EntityType: OpEntityNote,
			EntityKey:  "NOTE0001",
			Op:         OpKindUpsert,
			Payload:    notePayload,
		},
	}

	raw, err := MarshalOpLog(entries)
	if err != nil {
		t.Fatalf("MarshalOpLog: %v", err)
	}
	// Inject CRLF and blank lines to ensure parser tolerates them.
	withBlank := append(bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n")), []byte("\r\n\n")...)
	got, err := UnmarshalOpLog(withBlank)
	if err != nil {
		t.Fatalf("UnmarshalOpLog: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2", len(got))
	}
	m0, err := got[0].PayloadMap()
	if err != nil || m0["title"] != "New" {
		t.Fatalf("PayloadMap: %+v %v", m0, err)
	}
	b0, err := got[0].BasePayloadMap()
	if err != nil || b0["title"] != "Old" {
		t.Fatalf("BasePayloadMap: %+v %v", b0, err)
	}
	m1, err := got[1].PayloadMap()
	if err != nil || m1["note"] != largeHTML {
		t.Fatalf("large payload mismatch (len=%d)", len(got[1].Payload))
	}
}

func TestOpEntryValidationAndSort(t *testing.T) {
	bad := OpEntry{OpID: "1", DeviceID: "d", HLC: HLC{Wall: 1}, EntityType: "bogus", EntityKey: "k", Op: OpKindUpsert}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected validation error for bogus entityType")
	}

	a := OpEntry{OpID: "op2", DeviceID: "devB", HLC: HLC{Wall: 100, Logical: 0, DeviceID: "devB"}, EntityType: OpEntityTag, EntityKey: "k1", Op: OpKindUpsert}
	b := OpEntry{OpID: "op1", DeviceID: "devA", HLC: HLC{Wall: 100, Logical: 0, DeviceID: "devA"}, EntityType: OpEntityTag, EntityKey: "k2", Op: OpKindDelete}
	c := OpEntry{OpID: "op3", DeviceID: "devA", HLC: HLC{Wall: 101, Logical: 0, DeviceID: "devA"}, EntityType: OpEntityRelation, EntityKey: "k3", Op: OpKindUpsert}

	list := []OpEntry{c, a, b}
	SortOpEntries(list)
	if list[0].OpID != "op1" || list[1].OpID != "op2" || list[2].OpID != "op3" {
		t.Fatalf("unexpected sort order: %+v", list)
	}
}

func TestDeviceManifestAndCursorState(t *testing.T) {
	if got := DeviceManifestPath("dev-1"); got != "gotero-sync/dev-1/manifest.json" {
		t.Fatalf("DeviceManifestPath = %q", got)
	}
	if got := DeviceBatchPath("dev-1", 7); got != "gotero-sync/dev-1/ops-000000007.jsonl" {
		t.Fatalf("DeviceBatchPath = %q", got)
	}

	m := DeviceManifest{
		DeviceID: "dev-1",
		HeadSeq:  25,
		Batches: []OpBatchMeta{
			{BatchID: "b1", Filename: "ops-000000001.jsonl", MinSeq: 1, MaxSeq: 10, Count: 10},
			{BatchID: "b3", Filename: "ops-000000003.jsonl", MinSeq: 21, MaxSeq: 25, Count: 5},
			{BatchID: "b2", Filename: "ops-000000002.jsonl", MinSeq: 11, MaxSeq: 20, Count: 10},
		},
	}
	raw, err := EncodeDeviceManifest(m)
	if err != nil {
		t.Fatalf("EncodeDeviceManifest: %v", err)
	}
	dec, err := DecodeDeviceManifest(raw)
	if err != nil {
		t.Fatalf("DecodeDeviceManifest: %v", err)
	}
	pending := dec.PendingBatches(10)
	if len(pending) != 2 || pending[0].BatchID != "b2" || pending[1].BatchID != "b3" {
		t.Fatalf("PendingBatches(10) = %+v", pending)
	}

	var cur SyncCursorState
	cur.AdvanceRemote(DeviceCursor{DeviceID: "dev-2", LastSeq: 15, LastHLC: HLC{Wall: 200, DeviceID: "dev-2"}})
	cur.AdvanceRemote(DeviceCursor{DeviceID: "dev-2", LastSeq: 9, LastHLC: HLC{Wall: 100, DeviceID: "dev-2"}})
	if cur.RemoteSeq("dev-2") != 15 {
		t.Fatalf("cursor regressed to %d", cur.RemoteSeq("dev-2"))
	}
}
