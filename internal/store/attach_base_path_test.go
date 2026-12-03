package store

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gotero/internal/sync"
)

func baseLinkedAttachment(t *testing.T, st *Store, key, path string) int64 {
	t.Helper()
	id := libItem(t, st, key, "attachment", "PDF", 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,'linked_file','application/pdf',?)`, id, path); err != nil {
		t.Fatal(err)
	}
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true,
		Data: map[string]any{"itemType": "attachment", "linkMode": "linked_file", "path": path, "title": "PDF"}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func basePathFile(t *testing.T, base, rel string) string {
	t.Helper()
	file := filepath.Join(base, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func attachmentStoredPath(t *testing.T, st *Store, id int64) string {
	t.Helper()
	path, _, err := st.AttachmentPath(id)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBaseAttachmentPathChangeRoundTrip(t *testing.T) {
	st, _ := libStore(t)
	base := t.TempDir()
	outside := t.TempDir()
	inside1 := basePathFile(t, base, filepath.Join("papeles", "uno.pdf"))
	inside2 := basePathFile(t, base, "dos.pdf")
	outsideFile := basePathFile(t, outside, "fuera.pdf")

	first := baseLinkedAttachment(t, st, "ATTBASE10", inside1)
	second := baseLinkedAttachment(t, st, "ATTBASE11", inside2)
	kept := baseLinkedAttachment(t, st, "ATTBASE12", outsideFile)
	storage := baseLinkedAttachment(t, st, "ATTBASE13", "storage:algo.pdf")

	plan, err := st.PlanBaseAttachmentPathChange(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.ToRelative) != 2 || len(plan.ToAbsolute) != 0 || plan.Count() != 2 {
		t.Fatalf("plan = %+v", plan)
	}

	applied, err := st.ApplyBaseAttachmentPathChange(base)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Count() != 2 {
		t.Fatalf("applied = %+v", applied)
	}
	if got := st.Pref(BaseAttachmentPathPref, ""); got != base {
		t.Fatalf("pref = %q", got)
	}
	if got := st.Pref(SaveRelativeAttachmentPathPref, ""); got != "true" {
		t.Fatalf("saveRelativeAttachmentPath = %q", got)
	}
	if got := attachmentStoredPath(t, st, first); got != "attachments:"+filepath.Join("papeles", "uno.pdf") {
		t.Fatalf("first path = %q", got)
	}
	if got := attachmentStoredPath(t, st, second); got != "attachments:dos.pdf" {
		t.Fatalf("second path = %q", got)
	}
	if got := attachmentStoredPath(t, st, kept); got != outsideFile {
		t.Fatalf("outside path changed to %q", got)
	}
	if got := attachmentStoredPath(t, st, storage); got != "storage:algo.pdf" {
		t.Fatalf("storage path changed to %q", got)
	}
	if got, err := st.AttachmentLocalPath(first); err != nil || got != inside1 {
		t.Fatalf("local path = %q %v", got, err)
	}
	data, ok := syncData(t, st, sync.TypeItem, "ATTBASE10")
	if !ok || data["path"] != "attachments:"+filepath.Join("papeles", "uno.pdf") {
		t.Fatalf("sync json path = %v", data["path"])
	}
	pending := unsynced(t, st, sync.TypeItem)
	if len(pending) != 2 || !strings.Contains(strings.Join(pending, ","), "ATTBASE10") || !strings.Contains(strings.Join(pending, ","), "ATTBASE11") {
		t.Fatalf("pending = %v", pending)
	}

	clearPlan, err := st.PlanClearBaseAttachmentPath()
	if err != nil || len(clearPlan.ToAbsolute) != 2 {
		t.Fatalf("clear plan = %+v %v", clearPlan, err)
	}
	if _, err := st.ClearBaseAttachmentPath(); err != nil {
		t.Fatal(err)
	}
	if got := st.Pref(BaseAttachmentPathPref, ""); got != "" {
		t.Fatalf("pref after clear = %q", got)
	}
	if got := st.Pref(SaveRelativeAttachmentPathPref, ""); got != "false" {
		t.Fatalf("saveRelativeAttachmentPath after clear = %q", got)
	}
	if got := attachmentStoredPath(t, st, first); got != inside1 {
		t.Fatalf("first path after clear = %q, want %q", got, inside1)
	}
	if got := attachmentStoredPath(t, st, second); got != inside2 {
		t.Fatalf("second path after clear = %q, want %q", got, inside2)
	}
	if got := attachmentStoredPath(t, st, kept); got != outsideFile {
		t.Fatalf("outside path after clear = %q", got)
	}

	if _, err := st.ApplyBaseAttachmentPathChange(base); err != nil {
		t.Fatal(err)
	}
	if got := attachmentStoredPath(t, st, first); got != "attachments:"+filepath.Join("papeles", "uno.pdf") {
		t.Fatalf("round trip path = %q", got)
	}
}

func TestBaseAttachmentPathChangeRollsBack(t *testing.T) {
	st, _ := libStore(t)
	base := t.TempDir()
	first := basePathFile(t, base, "uno.pdf")
	second := basePathFile(t, base, "dos.pdf")
	one := baseLinkedAttachment(t, st, "ATTBASE30", first)
	two := baseLinkedAttachment(t, st, "ATTBASE31", second)

	if err := st.Exec(`CREATE TRIGGER bloquea BEFORE UPDATE OF path ON attachments WHEN NEW.item=` + strconv.FormatInt(two, 10) + ` BEGIN SELECT RAISE(ABORT, 'fallo'); END`); err != nil {
		t.Fatal(err)
	}

	if _, err := st.ApplyBaseAttachmentPathChange(base); err == nil {
		t.Fatal("apply succeeded despite the failing trigger")
	}
	if got := attachmentStoredPath(t, st, one); got != first {
		t.Fatalf("rolled back path = %q, want %q", got, first)
	}
	if got := attachmentStoredPath(t, st, two); got != second {
		t.Fatalf("second path = %q", got)
	}
	if got := st.Pref(BaseAttachmentPathPref, ""); got != "" {
		t.Fatalf("pref written despite the rollback: %q", got)
	}
	if pending := unsynced(t, st, sync.TypeItem); len(pending) != 0 {
		t.Fatalf("pending after rollback = %v", pending)
	}
}
