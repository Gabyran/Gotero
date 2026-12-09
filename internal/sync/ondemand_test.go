package sync_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotero/internal/sync"
)

func TestWebDAVSyncDownloadOnDemandSkipsRemoteFilesAndUploadsLocal(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devB.syncer.DownloadOnDemand = true
	ctx := context.Background()

	itemA, err := devA.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetField(itemA, "title", "On-Demand Paper A"); err != nil {
		t.Fatal(err)
	}
	if err := devA.st.SetTags(itemA, []string{"sync-tag"}); err != nil {
		t.Fatal(err)
	}
	pdfPathA := filepath.Join(t.TempDir(), "paperA.pdf")
	pdfBytesA := []byte("%PDF-1.7\nremote-ondemand-paper-a")
	if err := os.WriteFile(pdfPathA, pdfBytesA, 0o644); err != nil {
		t.Fatal(err)
	}
	attA, err := devA.st.AddAttachment(itemA, pdfPathA, false)
	if err != nil {
		t.Fatal(err)
	}
	attKeyA, err := devA.st.ItemKey(attA)
	if err != nil {
		t.Fatal(err)
	}
	devA.sync(t)

	itemB, err := devB.st.CreateItem("book", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := devB.st.SetField(itemB, "title", "Local Book B"); err != nil {
		t.Fatal(err)
	}
	pdfPathB := filepath.Join(t.TempDir(), "bookB.pdf")
	pdfBytesB := []byte("%PDF-1.7\nlocal-book-b")
	if err := os.WriteFile(pdfPathB, pdfBytesB, 0o644); err != nil {
		t.Fatal(err)
	}
	attB, err := devB.st.AddAttachment(itemB, pdfPathB, false)
	if err != nil {
		t.Fatal(err)
	}
	attKeyB, err := devB.st.ItemKey(attB)
	if err != nil {
		t.Fatal(err)
	}

	reqStart := dav.reqCount()
	repB := devB.sync(t)

	for _, req := range dav.requestsSince(reqStart) {
		if req.method == http.MethodGet && strings.Contains(req.path, attKeyA+".zip") {
			t.Fatalf("DownloadOnDemand sync downloaded remote zip %s", req.path)
		}
	}

	if repB.SkippedOnDemand < 1 {
		t.Fatalf("SkippedOnDemand = %d, want >= 1", repB.SkippedOnDemand)
	}

	statA, err := devB.st.Stat(ctx, attKeyA)
	if err != nil {
		t.Fatal(err)
	}
	if statA.Exists {
		t.Fatalf("expected remote attachment %s not to be downloaded on disk in DownloadOnDemand mode", attKeyA)
	}

	objA, ok, err := devB.st.GetObject(ctx, userLib, sync.TypeItem, attKeyA)
	if err != nil || !ok || objA == nil {
		t.Fatalf("expected attachment metadata %s to be synced, ok=%v err=%v", attKeyA, ok, err)
	}

	dav.mu.Lock()
	_, uploadedZip := dav.files["/dav/zotero/"+attKeyB+".zip"]
	dav.mu.Unlock()
	if !uploadedZip {
		t.Fatalf("expected local attachment %s to be uploaded in DownloadOnDemand mode", attKeyB)
	}

	if err := devB.syncer.FetchAttachmentOnDemand(ctx, userLib, attKeyA); err != nil {
		t.Fatalf("FetchAttachmentOnDemand(%s): %v", attKeyA, err)
	}
	r, err := devB.st.Open(ctx, attKeyA)
	if err != nil {
		t.Fatalf("open fetched attachment %s: %v", attKeyA, err)
	}
	gotBytes, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, pdfBytesA) {
		t.Fatalf("fetched bytes = %q, want %q", gotBytes, pdfBytesA)
	}
	fetchedObj, ok, err := devB.st.GetObject(ctx, userLib, sync.TypeItem, attKeyA)
	if err != nil || !ok || !fetchedObj.Synced {
		t.Fatalf("expected %s to be marked synced after FetchAttachmentOnDemand, ok=%v synced=%v err=%v", attKeyA, ok, fetchedObj != nil && fetchedObj.Synced, err)
	}
}

func TestFetchAttachmentOnDemandAtomicOnCorruptOrMissingZip(t *testing.T) {
	dav := newMockDAVServer(t)
	dev := newTestDevice(t, "A", dav)
	ctx := context.Background()

	if err := dev.st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{
		Key:    "BADZIP01",
		Synced: true,
		Data: map[string]any{
			"key":         "BADZIP01",
			"itemType":    "attachment",
			"linkMode":    "imported_file",
			"contentType": "application/pdf",
			"filename":    "bad.pdf",
			"title":       "bad.pdf",
			"md5":         "deadbeef",
		},
	}); err != nil {
		t.Fatal(err)
	}

	dav.mu.Lock()
	dav.dirs["/dav/zotero/"] = true
	dav.files["/dav/zotero/BADZIP01.zip"] = davEntry{data: []byte("not-a-valid-zip"), etag: `"bad1"`, modTime: time.Now()}
	dav.mu.Unlock()

	if err := dev.syncer.FetchAttachmentOnDemand(ctx, userLib, "BADZIP01"); err == nil {
		t.Fatal("expected error for corrupt remote zip")
	}
	stat, err := dev.st.Stat(ctx, "BADZIP01")
	if err != nil {
		t.Fatal(err)
	}
	if stat.Exists {
		t.Fatal("corrupt zip must not leave partial file on disk")
	}
	if err := dev.syncer.FetchAttachmentOnDemand(ctx, userLib, "MISS0001"); err == nil {
		t.Fatal("expected error for missing remote attachment")
	}
}

func TestEvictAttachmentCacheLRUAndSafetyGuards(t *testing.T) {
	storageDir := filepath.Join(t.TempDir(), "storage")
	now := time.Now().Truncate(time.Second)

	writeCached := func(key string, size int, mod time.Time) string {
		t.Helper()
		dir := filepath.Join(storageDir, key)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "file.pdf")
		if err := os.WriteFile(p, bytes.Repeat([]byte("a"), size), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	dirOldSafe := writeCached("OLDSAFE1", 100, now.Add(-3*time.Hour))
	dirNewSafe := writeCached("NEWSAFE1", 100, now.Add(-10*time.Minute))
	dirUnsynced := writeCached("UNSYNC01", 200, now.Add(-5*time.Hour))
	dirOpen := writeCached("OPEN0001", 200, now.Add(-4*time.Hour))

	protected := map[string]bool{
		"UNSYNC01": true,
		"OPEN0001": true,
	}

	rep, err := sync.EvictAttachmentCache(storageDir, 500, func(attKey string) bool {
		return !protected[attKey]
	})
	if err != nil {
		t.Fatalf("EvictAttachmentCache: %v", err)
	}
	if rep.EvictedCount != 1 || rep.FreedBytes != 100 {
		t.Fatalf("unexpected evict report: %+v", rep)
	}
	if _, err := os.Stat(dirOldSafe); !os.IsNotExist(err) {
		t.Fatalf("expected oldest safe dir %s to be evicted, err=%v", dirOldSafe, err)
	}
	for _, keep := range []string{dirNewSafe, dirUnsynced, dirOpen} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected dir %s to remain, err=%v", keep, err)
		}
	}

	repAll, err := sync.EvictAttachmentCache(storageDir, 0, func(attKey string) bool {
		return !protected[attKey]
	})
	if err != nil {
		t.Fatalf("EvictAttachmentCache(0): %v", err)
	}
	if repAll.EvictedCount != 1 || repAll.FreedBytes != 100 {
		t.Fatalf("unexpected second evict report: %+v", repAll)
	}
	if _, err := os.Stat(dirNewSafe); !os.IsNotExist(err) {
		t.Fatalf("expected remaining safe dir %s to be evicted at maxBytes=0", dirNewSafe)
	}
	for _, keep := range []string{dirUnsynced, dirOpen} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("protected dir %s must NEVER be evicted, err=%v", keep, err)
		}
	}
}

func TestSyncOnDemandUpdatesExistingLocalFileWhenRemoteNewer(t *testing.T) {
	dav := newMockDAVServer(t)
	devA := newTestDevice(t, "A", dav)
	devB := newTestDevice(t, "B", dav)
	devB.syncer.DownloadOnDemand = true
	ctx := context.Background()

	itemA, err := devA.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	v1Bytes := []byte("%PDF-1.7\nversion-1-payload")
	pdfPath := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(pdfPath, v1Bytes, 0o644); err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	_ = os.Chtimes(pdfPath, t1, t1)
	attA, err := devA.st.AddAttachment(itemA, pdfPath, false)
	if err != nil {
		t.Fatal(err)
	}
	attKey, err := devA.st.ItemKey(attA)
	if err != nil {
		t.Fatal(err)
	}
	devA.sync(t)

	devB.sync(t)
	if err := devB.syncer.FetchAttachmentOnDemand(ctx, userLib, attKey); err != nil {
		t.Fatalf("FetchAttachmentOnDemand v1: %v", err)
	}
	statB, err := devB.st.Stat(ctx, attKey)
	if err != nil {
		t.Fatal(err)
	}

	v2Bytes := []byte("%PDF-1.7\nversion-2-updated-payload")
	v2Sum := md5.Sum(v2Bytes)
	v2MD5 := hex.EncodeToString(v2Sum[:])
	t2 := time.UnixMilli(statB.ModTime).UTC().Add(2 * time.Hour)
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create("paper.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(v2Bytes); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	dav.mu.Lock()
	dav.files["/dav/zotero/"+attKey+".zip"] = davEntry{data: zipBuf.Bytes(), etag: `"v2zip"`, modTime: t2}
	dav.files["/dav/zotero/"+attKey+".prop"] = davEntry{
		data:    []byte(fmt.Sprintf(`<properties version="1"><mtime>%d</mtime><hash>%s</hash></properties>`, t2.UnixMilli(), v2MD5)),
		etag:    `"v2prop"`,
		modTime: t2,
	}
	dav.mu.Unlock()

	devB.sync(t)

	r, err := devB.st.Open(ctx, attKey)
	if err != nil {
		t.Fatalf("open updated local attachment: %v", err)
	}
	got, err := io.ReadAll(r)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, v2Bytes) {
		t.Fatalf("existing local attachment not updated on Sync in onDemand mode: got %q, want %q", got, v2Bytes)
	}
}
