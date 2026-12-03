package sync

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func makeAttachment(filename, hash string, mtime int64) map[string]any {
	it := makeItem("attachment", filename)
	it["linkMode"] = "imported_file"
	it["contentType"] = "application/pdf"
	it["filename"] = filename
	if hash != "" {
		it["md5"] = hash
	}
	if mtime != 0 {
		it["mtime"] = mtime
	}
	it["parentItem"] = false
	return it
}

func md5hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func TestFileSyncDownloadAndSkip(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	data := []byte("PDF CONTENT")
	mtime := int64(1700000000000)
	m.addObject(lib, TypeItem, "ATT00001", makeAttachment("paper.pdf", md5hex(data), mtime))
	m.addFile(lib, "ATT00001", data, mtime, "paper.pdf")

	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	syncer := &FileSyncer{Client: m.client(), Store: store, Files: files}
	report, err := syncer.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("file sync: %v", err)
	}
	if report.Downloaded != 1 {
		t.Fatalf("downloaded = %d", report.Downloaded)
	}
	got, ok := files.Get("ATT00001")
	if !ok || string(got) != string(data) {
		t.Fatalf("file content = %q ok=%v", got, ok)
	}
	stat, _ := files.Stat(ctx, "ATT00001")
	if stat.ModTime != mtime {
		t.Fatalf("mtime = %d, want %d", stat.ModTime, mtime)
	}
	before := m.pathCount("/download/ATT00001")
	report, err = syncer.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("second file sync: %v", err)
	}
	if report.Skipped != 1 || report.Downloaded != 0 {
		t.Fatalf("second sync = %#v", report)
	}
	if after := m.pathCount("/download/ATT00001"); after != before {
		t.Fatalf("file downloaded again")
	}
}

func TestFileSyncUpload(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	oldData := []byte("OLD")
	newData := []byte("NEW CONTENT")
	oldMTime := int64(1700000000000)
	newMTime := int64(1700000005000)
	m.addObject(lib, TypeItem, "ATT00002", makeAttachment("doc.pdf", md5hex(oldData), oldMTime))
	m.addFile(lib, "ATT00002", oldData, oldMTime, "doc.pdf")
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	files.Put("ATT00002", newData, newMTime)
	item, _, _ := store.GetObject(ctx, lib, TypeItem, "ATT00002")
	item.Synced = false
	store.PutObject(ctx, lib, TypeItem, item)

	syncer := &FileSyncer{Client: m.client(), Store: store, Files: files}
	report, err := syncer.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("file sync: %v", err)
	}
	if report.Uploaded != 1 {
		t.Fatalf("uploaded = %d", report.Uploaded)
	}
	remote := m.getFile(lib, "ATT00002")
	if remote == nil || string(remote.data) != string(newData) {
		t.Fatalf("remote file = %#v", remote)
	}
	if remote.md5 != md5hex(newData) {
		t.Fatalf("remote md5 = %s", remote.md5)
	}
	item, _, _ = store.GetObject(ctx, lib, TypeItem, "ATT00002")
	if stringField(item.Data, "md5") != md5hex(newData) || intField(item.Data, "mtime") != newMTime {
		t.Fatalf("item metadata = %#v", item.Data)
	}
	if !item.Synced {
		t.Fatalf("item not marked synced")
	}
	serverItem := m.lib(lib).objects[TypeItem]["ATT00002"]
	if item.Version != serverItem.version {
		t.Fatalf("item version = %d, want %d", item.Version, serverItem.version)
	}
}

func TestFileSyncUploadConflict(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	oldData := []byte("OLD")
	otherData := []byte("OTHER")
	m.addObject(lib, TypeItem, "ATT00003", makeAttachment("doc.pdf", md5hex(oldData), 1000))
	m.addFile(lib, "ATT00003", otherData, 2000, "doc.pdf")
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	files.Put("ATT00003", []byte("LOCAL"), 3000)
	item, _, _ := store.GetObject(ctx, lib, TypeItem, "ATT00003")
	item.Synced = false
	item.Data["md5"] = md5hex(oldData)
	store.PutObject(ctx, lib, TypeItem, item)

	syncer := &FileSyncer{Client: m.client(), Store: store, Files: files}
	_, err := syncer.Sync(ctx, lib)
	if !errors.Is(err, ErrFileConflict) {
		t.Fatalf("err = %v, want ErrFileConflict", err)
	}
}

type webdavMock struct {
	mu    sync.Mutex
	files map[string][]byte
	dirs  map[string]bool
	srv   *httptest.Server
}

func newWebDAVMock(t *testing.T) *webdavMock {
	w := &webdavMock{files: make(map[string][]byte), dirs: make(map[string]bool)}
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		switch r.Method {
		case "MKCOL":
			w.dirs[r.URL.Path] = true
			rw.WriteHeader(http.StatusCreated)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			w.files[r.URL.Path] = body
			rw.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := w.files[r.URL.Path]
			if !ok {
				rw.WriteHeader(http.StatusNotFound)
				return
			}
			rw.Write(data)
		case http.MethodDelete:
			delete(w.files, r.URL.Path)
			rw.WriteHeader(http.StatusNoContent)
		default:
			rw.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(w.srv.Close)
	return w
}

func TestFileSyncWebDAV(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	data := []byte("WEBDAV PDF")
	m.addObject(lib, TypeItem, "ATT00004", makeAttachment("w.pdf", "", 0))
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	mtime := int64(1700000010000)
	files.Put("ATT00004", data, mtime)
	item, _, _ := store.GetObject(ctx, lib, TypeItem, "ATT00004")
	item.Synced = false
	store.PutObject(ctx, lib, TypeItem, item)

	dav := newWebDAVMock(t)
	fs := &FileSyncer{
		Client: m.client(),
		Store:  store,
		Files:  files,
		Mode:   FileModeWebDAV,
		WebDAV: &WebDAVClient{RootURL: dav.srv.URL + "/zotero/", Username: "u", Password: "p"},
	}
	report, err := fs.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("webdav upload: %v", err)
	}
	if report.Uploaded != 1 {
		t.Fatalf("uploaded = %d", report.Uploaded)
	}
	dav.mu.Lock()
	rootCreated := dav.dirs["/zotero/"]
	_, hasZip := dav.files["/zotero/ATT00004.zip"]
	_, hasProp := dav.files["/zotero/ATT00004.prop"]
	dav.mu.Unlock()
	if !rootCreated || !hasZip || !hasProp {
		t.Fatalf("root=%v zip=%v prop=%v", rootCreated, hasZip, hasProp)
	}
	item, _, _ = store.GetObject(ctx, lib, TypeItem, "ATT00004")
	if stringField(item.Data, "md5") != md5hex(data) {
		t.Fatalf("item md5 = %v", item.Data["md5"])
	}

	store2 := NewMemoryStore()
	store2.PutObject(ctx, lib, TypeItem, item)
	files2 := NewMemoryFiles()
	fs2 := &FileSyncer{
		Client: m.client(),
		Store:  store2,
		Files:  files2,
		Mode:   FileModeWebDAV,
		WebDAV: &WebDAVClient{RootURL: dav.srv.URL + "/zotero/"},
	}
	report, err = fs2.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("webdav download: %v", err)
	}
	if report.Downloaded != 1 {
		t.Fatalf("downloaded = %d", report.Downloaded)
	}
	got, ok := files2.Get("ATT00004")
	if !ok || string(got) != string(data) {
		t.Fatalf("downloaded content = %q", got)
	}
	stat, _ := files2.Stat(ctx, "ATT00004")
	if stat.ModTime != mtime {
		t.Fatalf("mtime = %d, want %d", stat.ModTime, mtime)
	}
}

func TestFileDownloadMD5MismatchRetriesThenFails(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	good := []byte("GOOD")
	m.addObject(lib, TypeItem, "ATT00005", makeAttachment("x.pdf", md5hex(good), 5000))
	m.addFile(lib, "ATT00005", []byte("CORRUPT"), 5000, "x.pdf")
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	m.mu.Lock()
	m.fileMD5Override = map[string]string{"ATT00005": md5hex(good)}
	m.mu.Unlock()
	fs := &FileSyncer{Client: m.client(), Store: store, Files: files}
	report, err := fs.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("file sync: %v", err)
	}
	if report.Failed != 1 {
		t.Fatalf("failed = %d, want 1", report.Failed)
	}
	if _, ok := files.Get("ATT00005"); ok {
		t.Fatalf("corrupt file should not be kept")
	}
}

func TestFileDownloadCompressed(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	original := []byte("ORIGINAL PDF BYTES")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("paper.pdf")
	w.Write(original)
	zw.Close()
	zipped := buf.Bytes()
	m.addObject(lib, TypeItem, "ATT00007", makeAttachment("paper.pdf", md5hex(original), 9000))
	m.addFile(lib, "ATT00007", zipped, 9000, "paper.pdf")
	m.mu.Lock()
	if m.fileCompressed == nil {
		m.fileCompressed = map[string]bool{}
	}
	m.fileCompressed["ATT00007"] = true
	m.fileMD5Override = map[string]string{"ATT00007": md5hex(original)}
	m.mu.Unlock()

	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("data sync: %v", err)
	}
	files := NewMemoryFiles()
	fs := &FileSyncer{Client: m.client(), Store: store, Files: files}
	if _, err := fs.Sync(ctx, lib); err != nil {
		t.Fatalf("file sync: %v", err)
	}
	got, ok := files.Get("ATT00007")
	if !ok || string(got) != string(original) {
		t.Fatalf("content = %q", got)
	}
}

func TestWebDAVClientRateLimitRetryAndBackoff(t *testing.T) {
	var attempts atomic.Int32
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		body, _ := io.ReadAll(r.Body)
		switch n {
		case 1:
			rw.Header().Set("Retry-After", "2")
			rw.WriteHeader(http.StatusTooManyRequests)
		case 2:
			rw.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			rw.WriteHeader(http.StatusTooManyRequests)
		default:
			gotBody = string(body)
			rw.WriteHeader(http.StatusCreated)
		}
	}))
	defer srv.Close()

	var sleeps []time.Duration
	client := &WebDAVClient{
		RootURL:    srv.URL + "/dav/",
		MaxRetries: 4,
		RetryBase:  5 * time.Millisecond,
		RetryMax:   50 * time.Millisecond,
		Sleep: func(ctx context.Context, d time.Duration) error {
			sleeps = append(sleeps, d)
			return nil
		},
	}

	payload := []byte("hello-webdav-retry")
	if err := client.Put(context.Background(), "gotero-sync/devA/manifest.json", bytes.NewReader(payload), "application/json"); err != nil {
		t.Fatalf("Put after retries: %v", err)
	}
	if gotBody != string(payload) {
		t.Fatalf("replayed body = %q, want %q", gotBody, string(payload))
	}
	if len(sleeps) != 3 {
		t.Fatalf("sleeps = %v, want 3 delays", sleeps)
	}
	// Attempt 0: Retry-After: 2 -> capped by RetryMax (50ms)
	if sleeps[0] != 50*time.Millisecond {
		t.Fatalf("sleeps[0] = %v, want 50ms (capped Retry-After)", sleeps[0])
	}
	// Attempt 1: exponential backoff 5ms << 1 = 10ms
	if sleeps[1] != 10*time.Millisecond {
		t.Fatalf("sleeps[1] = %v, want 10ms", sleeps[1])
	}
	// Attempt 2: exponential backoff 5ms << 2 = 20ms
	if sleeps[2] != 20*time.Millisecond {
		t.Fatalf("sleeps[2] = %v, want 20ms", sleeps[2])
	}

	// Exhausted retries returns *APIError with status 429.
	srv429 := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv429.Close()
	failClient := &WebDAVClient{
		RootURL:    srv429.URL + "/dav/",
		MaxRetries: 2,
		RetryBase:  time.Millisecond,
		RetryMax:   2 * time.Millisecond,
	}
	err := failClient.PutBytes(context.Background(), "a.txt", []byte("x"), "text/plain")
	if !IsStatus(err, http.StatusTooManyRequests) {
		t.Fatalf("expected 429 APIError, got %v", err)
	}
}

func TestWebDAVClientPropfindAndEnsureDir(t *testing.T) {
	var mkcols []string
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "MKCOL":
			mkcols = append(mkcols, r.URL.Path)
			rw.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			if r.Header.Get("Depth") != "infinity" {
				t.Fatalf("unexpected Depth %q", r.Header.Get("Depth"))
			}
			rw.Header().Set("Content-Type", "application/xml")
			rw.WriteHeader(http.StatusMultiStatus)
			io.WriteString(rw, `<?xml version="1.0" encoding="utf-8"?>
<d:multistatus xmlns:d="DAV:">
  <d:response>
    <d:href>/dav/gotero-sync/</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
  <d:response>
    <d:href>/dav/gotero-sync/dev-1/</d:href>
    <d:propstat>
      <d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
  <d:response>
    <d:href>/dav/gotero-sync/dev-1/manifest.json</d:href>
    <d:propstat>
      <d:prop>
        <d:resourcetype/>
        <d:getetag>"etag-1"</d:getetag>
        <d:getlastmodified>Wed, 02 Dec 2026 08:00:00 GMT</d:getlastmodified>
        <d:getcontentlength>321</d:getcontentlength>
      </d:prop>
      <d:status>HTTP/1.1 200 OK</d:status>
    </d:propstat>
  </d:response>
</d:multistatus>`)
		default:
			rw.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	client := &WebDAVClient{RootURL: srv.URL + "/dav/"}
	if err := client.EnsureDir(context.Background(), "gotero-sync/dev-1"); err != nil {
		t.Fatalf("EnsureDir: %v", err)
	}
	wantMK := []string{"/dav/", "/dav/gotero-sync/", "/dav/gotero-sync/dev-1/"}
	if len(mkcols) != len(wantMK) {
		t.Fatalf("mkcols = %v, want %v", mkcols, wantMK)
	}
	for i := range wantMK {
		if mkcols[i] != wantMK[i] {
			t.Fatalf("mkcols[%d] = %q, want %q", i, mkcols[i], wantMK[i])
		}
	}

	res, err := client.Propfind(context.Background(), "gotero-sync/", "infinity")
	if err != nil {
		t.Fatalf("Propfind: %v", err)
	}
	if len(res) != 3 {
		t.Fatalf("Propfind len = %d, want 3", len(res))
	}
	if !res[0].IsDir || res[0].Path != "gotero-sync" {
		t.Fatalf("res[0] = %+v", res[0])
	}
	if !res[1].IsDir || res[1].Path != "gotero-sync/dev-1" {
		t.Fatalf("res[1] = %+v", res[1])
	}
	if res[2].IsDir || res[2].Path != "gotero-sync/dev-1/manifest.json" || res[2].ETag != `"etag-1"` || res[2].Size != 321 {
		t.Fatalf("res[2] = %+v", res[2])
	}
}

func TestFileSyncWebDAVWithoutAPIClientSkipsExisting(t *testing.T) {
	ctx := context.Background()
	lib := testLib()
	store := NewMemoryStore()
	files := NewMemoryFiles()
	data := []byte("EXISTING-PDF-BYTES")
	mtime := int64(1700000050000)
	hash := md5hex(data)

	// Pre-populate Zotero-format WebDAV storage (zotero/ATT00009.zip + .prop).
	dav := newWebDAVMock(t)
	var putCount atomic.Int32
	origHandler := dav.srv.Config.Handler
	dav.srv.Config.Handler = http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut || r.Method == "MKCOL" {
			putCount.Add(1)
		}
		origHandler.ServeHTTP(rw, r)
	})
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, _ := zw.Create("existing.pdf")
	fw.Write(data)
	zw.Close()
	dav.files["/zotero/ATT00009.zip"] = zipBuf.Bytes()
	dav.files["/zotero/ATT00009.prop"] = []byte(`<properties version="1"><mtime>1700000050000</mtime><hash>` + hash + `</hash></properties>`)

	// Local item & local file already match MD5 (even if mtime differs locally or item lacks md5/mtime).
	files.Put("ATT00009", data, mtime-1000)
	if err := store.PutObject(ctx, lib, TypeItem, &Object{
		Key:  "ATT00009",
		Data: makeAttachment("existing.pdf", "", 0),
	}); err != nil {
		t.Fatal(err)
	}

	fs := &FileSyncer{
		// Client intentionally nil in pure WebDAV mode.
		Store:  store,
		Files:  files,
		Mode:   FileModeWebDAV,
		WebDAV: &WebDAVClient{RootURL: dav.srv.URL + "/zotero/"},
	}
	report, err := fs.Sync(ctx, lib)
	if err != nil {
		t.Fatalf("FileSyncer.Sync: %v", err)
	}
	if report.Skipped != 1 || report.Uploaded != 0 || report.Downloaded != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
	if putCount.Load() != 0 {
		t.Fatalf("expected 0 PUT/MKCOL requests when matching existing WebDAV attachment, got %d", putCount.Load())
	}
	stat, _ := files.Stat(ctx, "ATT00009")
	if stat.ModTime != mtime {
		t.Fatalf("local mtime = %d, want %d", stat.ModTime, mtime)
	}
}

