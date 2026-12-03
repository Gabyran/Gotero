package store

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/reader"
	"gotero/internal/sync"
	"gotero/model"
)

func TestWebDAVTriggersCaptureAllEntities(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// 1. Collection create + rename
	collID, err := st.CreateCollection("Reading List", 0)
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if err := st.RenameCollection(collID, "ML Papers"); err != nil {
		t.Fatalf("RenameCollection: %v", err)
	}

	// 2. Item create + fields + creators + tags
	item1, err := st.CreateItem("journalArticle", collID)
	if err != nil {
		t.Fatalf("CreateItem item1: %v", err)
	}
	if err := st.SetField(item1, "title", "Attention Is All You Need"); err != nil {
		t.Fatalf("SetField: %v", err)
	}
	if err := st.SetCreators(item1, []model.Creator{{First: "Ashish", Last: "Vaswani", Role: "author"}}); err != nil {
		t.Fatalf("SetCreators: %v", err)
	}
	if err := st.SetTags(item1, []string{"transformers", "nlp"}); err != nil {
		t.Fatalf("SetTags: %v", err)
	}

	// 3. Second item + relation
	item2, err := st.CreateItem("book", 0)
	if err != nil {
		t.Fatalf("CreateItem item2: %v", err)
	}
	if err := st.AddRelated(item1, item2); err != nil {
		t.Fatalf("AddRelated: %v", err)
	}

	// 4. Note
	noteID, err := st.NewNote(item1, 0)
	if err != nil {
		t.Fatalf("NewNote: %v", err)
	}
	if err := st.SaveNote(noteID, "<p>Key insight</p>"); err != nil {
		t.Fatalf("SaveNote: %v", err)
	}

	// 5. Attachment + Annotation
	pdfPath := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	attID, err := st.AddAttachment(item1, pdfPath, false)
	if err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}
	_, attKey, err := st.itemLibKey(attID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAnnotation(ctx, reader.Annotation{
		Key:     "ANN10001",
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          attKey,
			AnnotationType:      "highlight",
			AnnotationText:      "scaled dot-product",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "3",
			AnnotationPosition:  `{"pageIndex":2,"rects":[[1,2,3,4]]}`,
			DateAdded:           "2026-12-02T00:00:00Z",
			DateModified:        "2026-12-02T00:00:00Z",
		},
	}); err != nil {
		t.Fatalf("SaveAnnotation: %v", err)
	}

	// 6. Trash (writes deleted table)
	if err := st.TrashItems([]int64{item2}); err != nil {
		t.Fatalf("TrashItems: %v", err)
	}

	entries, err := st.PendingOplog(0)
	if err != nil {
		t.Fatalf("PendingOplog: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("expected pending oplog entries")
	}

	seenTypes := map[sync.OpEntityType]bool{}
	var prevHLC sync.HLC
	for i, e := range entries {
		if err := e.Validate(); err != nil {
			t.Fatalf("entry[%d] invalid: %v (%+v)", i, err, e)
		}
		if !prevHLC.IsZero() && !e.HLC.After(prevHLC) {
			t.Fatalf("HLC not strictly increasing at %d: %v <= %v", i, e.HLC, prevHLC)
		}
		prevHLC = e.HLC
		seenTypes[e.EntityType] = true
	}

	for _, want := range []sync.OpEntityType{
		sync.OpEntityItem,
		sync.OpEntityCollection,
		sync.OpEntityTag,
		sync.OpEntityNote,
		sync.OpEntityAnnotation,
		sync.OpEntityRelation,
		sync.OpEntityDeleted,
	} {
		if !seenTypes[want] {
			t.Fatalf("missing entity type %q in oplog (seen=%v)", want, seenTypes)
		}
	}

	// Calling PendingOplog(0) again is idempotent (same OpIDs & HLCs).
	again, err := st.PendingOplog(0)
	if err != nil {
		t.Fatalf("PendingOplog again: %v", err)
	}
	if len(again) != len(entries) {
		t.Fatalf("idempotency length mismatch: %d vs %d", len(again), len(entries))
	}
	for i := range entries {
		if again[i].OpID != entries[i].OpID || !again[i].HLC.Equal(entries[i].HLC) {
			t.Fatalf("entry[%d] changed across PendingOplog calls: %+v vs %+v", i, again[i], entries[i])
		}
	}

	// Mark pushed and verify afterSeq / BasePayload on next edit.
	lastSeq := entries[len(entries)-1].Seq
	if err := st.MarkOplogPushed(lastSeq); err != nil {
		t.Fatalf("MarkOplogPushed: %v", err)
	}
	rem, err := st.PendingOplog(0)
	if err != nil {
		t.Fatalf("PendingOplog after push: %v", err)
	}
	if len(rem) != 0 {
		t.Fatalf("expected 0 pending after push, got %d", len(rem))
	}

	// Edit item1 again: BasePayload should hold the previously pushed state.
	if err := st.SetField(item1, "title", "Attention (Revised)"); err != nil {
		t.Fatalf("SetField revised: %v", err)
	}
	nextEntries, err := st.PendingOplog(lastSeq)
	if err != nil {
		t.Fatalf("PendingOplog(lastSeq): %v", err)
	}
	var itemUpsert *sync.OpEntry
	for i := range nextEntries {
		if nextEntries[i].EntityType == sync.OpEntityItem && nextEntries[i].Op == sync.OpKindUpsert {
			m, _ := nextEntries[i].PayloadMap()
			if m["title"] == "Attention (Revised)" {
				itemUpsert = &nextEntries[i]
				break
			}
		}
	}
	if itemUpsert == nil {
		t.Fatalf("expected revised item upsert in %+v", nextEntries)
	}
	baseMap, err := itemUpsert.BasePayloadMap()
	if err != nil || baseMap["title"] != "Attention Is All You Need" {
		t.Fatalf("expected BasePayload title 'Attention Is All You Need', got %+v (err=%v)", baseMap, err)
	}

	// Erase item2 and verify delete entry is captured.
	_, item2Key, err := st.itemLibKey(item2)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EraseItems([]int64{item2}); err != nil {
		t.Fatalf("EraseItems: %v", err)
	}
	afterErase, err := st.PendingOplog(itemUpsert.Seq)
	if err != nil {
		t.Fatalf("PendingOplog after erase: %v", err)
	}
	foundDelete := false
	for _, e := range afterErase {
		if e.EntityType == sync.OpEntityItem && e.EntityKey == item2Key && e.Op == sync.OpKindDelete {
			foundDelete = true
		}
	}
	if !foundDelete {
		t.Fatalf("expected delete op for %s in %+v", item2Key, afterErase)
	}
}

func TestWebDAVApplyRemoteSuppressesEcho(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// Replay remote objects inside ApplyRemote: must generate ZERO oplog entries.
	err := st.ApplyRemote(func() error {
		if err := st.PutObject(ctx, userLib, sync.TypeCollection, &sync.Object{
			Key:  "RCOL0001",
			Data: map[string]any{"key": "RCOL0001", "name": "Remote Coll"},
		}); err != nil {
			return err
		}
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{
			Key: "RITM0001",
			Data: map[string]any{
				"key":         "RITM0001",
				"itemType":    "book",
				"title":       "Remote Book",
				"collections": []any{"RCOL0001"},
				"tags":        []any{map[string]any{"tag": "remote"}},
			},
		}); err != nil {
			return err
		}
		return st.Exec(`INSERT INTO relations(item, predicate, object) VALUES((SELECT id FROM items WHERE key='RITM0001'), 'dc:relation', 'http://zotero.org/users/1/items/OTHER1')`)
	})
	if err != nil {
		t.Fatalf("ApplyRemote: %v", err)
	}
	if st.IsOplogSuppressed() {
		t.Fatal("oplog suppression should be cleared after ApplyRemote")
	}
	pending, err := st.PendingOplog(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("expected 0 echo oplog entries after ApplyRemote, got %+v", pending)
	}

	// Even when ApplyRemote returns an error, suppression must be restored.
	sentinel := errors.New("boom")
	err = st.ApplyRemote(func() error {
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("got err=%v want=%v", err, sentinel)
	}
	if st.IsOplogSuppressed() {
		t.Fatal("oplog suppression leaked after error")
	}

	// Subsequent local edit DOES emit oplog.
	if _, err := st.CreateItem("journalArticle", 0); err != nil {
		t.Fatal(err)
	}
	pending, err = st.PendingOplog(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].EntityType != sync.OpEntityItem {
		t.Fatalf("expected 1 local oplog entry after ApplyRemote, got %+v", pending)
	}
}

func TestWebDAVFingerprintProtectionOnCopiedDB(t *testing.T) {
	dirA := filepath.Join(t.TempDir(), "machine-a")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	dbA := filepath.Join(dirA, "gotero.db")

	stA, err := Open(dbA)
	if err != nil {
		t.Fatal(err)
	}
	if err := stA.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	devA := stA.DeviceID()
	if devA == "" {
		t.Fatal("expected non-empty DeviceID")
	}

	// Record a local change, push it, and save a peer remote cursor.
	if _, err := stA.CreateItem("book", 0); err != nil {
		t.Fatal(err)
	}
	entries, err := stA.PendingOplog(0)
	if err != nil || len(entries) == 0 {
		t.Fatalf("PendingOplog: %+v %v", entries, err)
	}
	if err := stA.MarkOplogPushed(entries[len(entries)-1].Seq); err != nil {
		t.Fatal(err)
	}
	peerCursor := sync.DeviceCursor{
		DeviceID:    "dev-peer-99",
		LastSeq:     42,
		LastBatchID: "ops-000000042.jsonl",
		LastHLC:     sync.HLC{Wall: 1700000001234, Logical: 3, DeviceID: "dev-peer-99"},
	}
	if err := stA.SaveRemoteCursor(peerCursor); err != nil {
		t.Fatal(err)
	}
	if err := stA.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen at same directory -> same DeviceID.
	stA2, err := Open(dbA)
	if err != nil {
		t.Fatal(err)
	}
	if stA2.DeviceID() != devA {
		t.Fatalf("reopen changed DeviceID: got %q want %q", stA2.DeviceID(), devA)
	}
	if err := stA2.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate copying the entire database directory to another machine / directory.
	dirB := filepath.Join(t.TempDir(), "machine-b")
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	dbB := filepath.Join(dirB, "gotero.db")
	copySQLiteFile(t, dbA, dbB)

	stB, err := Open(dbB)
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()

	devB := stB.DeviceID()
	if devB == "" || devB == devA {
		t.Fatalf("expected new DeviceID after DB copy, got %q (same as %q)", devB, devA)
	}

	// Historical peer cursor and old device cursor must be preserved!
	state, err := stB.SyncCursorState()
	if err != nil {
		t.Fatal(err)
	}
	if state.LocalDeviceID != devB {
		t.Fatalf("LocalDeviceID = %q want %q", state.LocalDeviceID, devB)
	}
	if got := state.RemoteSeq("dev-peer-99"); got != 42 {
		t.Fatalf("peer cursor lost: got %d want 42", got)
	}
	if got := state.RemoteSeq(devA); got != entries[len(entries)-1].Seq {
		t.Fatalf("old device cursor not preserved: got %d want %d", got, entries[len(entries)-1].Seq)
	}

	// Also verify explicit ReconcileDeviceFingerprint with simulated host change.
	rotated, devC, err := stB.ReconcileDeviceFingerprint("simulated-host-c-fingerprint")
	if err != nil || !rotated || devC == devB || devC == devA {
		t.Fatalf("ReconcileDeviceFingerprint: rotated=%v devC=%q err=%v", rotated, devC, err)
	}
	if stB.Clock().DeviceID() != devC {
		t.Fatalf("clock DeviceID = %q want %q", stB.Clock().DeviceID(), devC)
	}
}

func TestWebDAVConflictsAndCrashRecovery(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gotero.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	id, err := st.SaveConflict(WebDAVConflict{
		EntityType:    sync.OpEntityItem,
		EntityKey:     "ITEM1234",
		Field:         "title",
		LocalDevice:   st.DeviceID(),
		RemoteDevice:  "dev-remote",
		LocalHLC:      sync.HLC{Wall: 1700000000100, Logical: 0, DeviceID: st.DeviceID()},
		RemoteHLC:     sync.HLC{Wall: 1700000000200, Logical: 1, DeviceID: "dev-remote"},
		Winner:        "remote",
		LocalValue:    `"Old Local Title"`,
		RemoteValue:   `"Winning Remote Title"`,
		LocalPayload:  `{"title":"Old Local Title"}`,
		RemotePayload: `{"title":"Winning Remote Title"}`,
	})
	if err != nil || id <= 0 {
		t.Fatalf("SaveConflict: id=%d err=%v", id, err)
	}

	unresolved, err := st.ListUnresolvedConflicts()
	if err != nil || len(unresolved) != 1 || unresolved[0].LocalValue != `"Old Local Title"` {
		t.Fatalf("ListUnresolvedConflicts: %+v %v", unresolved, err)
	}
	if err := st.ResolveConflict(id); err != nil {
		t.Fatalf("ResolveConflict: %v", err)
	}
	unresolved, err = st.ListUnresolvedConflicts()
	if err != nil || len(unresolved) != 0 {
		t.Fatalf("expected 0 unresolved after resolve, got %+v %v", unresolved, err)
	}
	all, err := st.ListConflicts()
	if err != nil || len(all) != 1 || !all[0].Resolved {
		t.Fatalf("ListConflicts: %+v %v", all, err)
	}

	// Simulate crash leaving oplog_suppress='1' before Close, then reopen.
	if err := st.SetOplogSuppressed(true); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()

	st2, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if st2.IsOplogSuppressed() {
		t.Fatal("expected oplog_suppress to reset to 0 on Open")
	}

	// Verify JSON marshaling of OpEntry list from PendingOplog works end-to-end.
	if err := st2.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := st2.CreateItem("book", 0); err != nil {
		t.Fatal(err)
	}
	ops, err := st2.PendingOplog(0)
	if err != nil || len(ops) != 1 {
		t.Fatalf("PendingOplog after reopen: %+v %v", ops, err)
	}
	ndjson, err := sync.MarshalOpLog(ops)
	if err != nil {
		t.Fatalf("MarshalOpLog: %v", err)
	}
	roundTrip, err := sync.UnmarshalOpLog(ndjson)
	if err != nil || len(roundTrip) != 1 || roundTrip[0].EntityKey != ops[0].EntityKey {
		t.Fatalf("UnmarshalOpLog: %+v %v", roundTrip, err)
	}
	_ = json.Valid(ndjson)
}

func copySQLiteFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
