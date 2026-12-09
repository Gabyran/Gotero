package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/i18n"
	"gotero/internal/sync"
)

func TestSyncOnDemandUIPreferenceAndEnglishLocale(t *testing.T) {
	a := newWebDAVSyncTestApp(t, nil)
	const nutstoreURL = "https://dav.jianguoyun.com/dav/Gotero/"
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, nutstoreURL)
	_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
	a.webdavMarkFirstSyncDone(nutstoreURL)

	tt := webdavSettingsTester(t, a, 880, 960)

	for _, want := range []string{"附件下载方式", "同步时下载全部", "清理已同步附件缓存"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in sync settings UI: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("附件下载方式"); err != nil {
		t.Fatalf("open download mode selector: %v", err)
	}
	if err := tt.Click("打开时按需下载"); err != nil {
		t.Fatalf("select 打开时按需下载: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefWebDAVDownloadMode, ""); got != "onDemand" {
		t.Fatalf("pref %s = %q, want %q", prefWebDAVDownloadMode, got, "onDemand")
	}
	if !a.webdavDownloadOnDemand() {
		t.Fatal("expected webdavDownloadOnDemand() == true")
	}

	if err := tt.Click("附件下载方式"); err != nil {
		t.Fatalf("reopen download mode selector: %v", err)
	}
	if err := tt.Click("同步时下载全部"); err != nil {
		t.Fatalf("select 同步时下载全部: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefWebDAVDownloadMode, ""); got != "atSync" {
		t.Fatalf("pref %s = %q, want %q", prefWebDAVDownloadMode, got, "atSync")
	}
	if a.webdavDownloadOnDemand() {
		t.Fatal("expected webdavDownloadOnDemand() == false")
	}

	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	ttEn := webdavSettingsTester(t, a, 880, 960)
	for _, want := range []string{"Attachment Download Mode", "Download All at Sync", "Clean Synced Attachment Cache"} {
		if !ttEn.HasText(want) {
			t.Fatalf("en-US sync settings UI missing %q: %v", want, ttEn.Texts())
		}
	}
}

func TestSyncOnDemandEvictCacheProtectsUnsyncedLinkedAndOpenFiles(t *testing.T) {
	dav := newTestMockDAVServer(t, "", "")
	a := newWebDAVSyncTestApp(t, dav)
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, dav.rootURL())
	_ = a.st.SetPref(prefWebDAVUsername, "")
	a.webdavMarkFirstSyncDone(dav.rootURL())

	parent, err := a.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}

	syncedFile := filepath.Join(t.TempDir(), "synced-cached.pdf")
	if err := os.WriteFile(syncedFile, []byte("%PDF-1.7\nsynced-cached"), 0o644); err != nil {
		t.Fatal(err)
	}
	attSynced, err := a.st.AddAttachment(parent, syncedFile, false)
	if err != nil {
		t.Fatal(err)
	}
	keySynced, _ := a.st.ItemKey(attSynced)

	openFile := filepath.Join(t.TempDir(), "open-cached.pdf")
	if err := os.WriteFile(openFile, []byte("%PDF-1.7\nopen-cached"), 0o644); err != nil {
		t.Fatal(err)
	}
	attOpen, err := a.st.AddAttachment(parent, openFile, false)
	if err != nil {
		t.Fatal(err)
	}
	keyOpen, _ := a.st.ItemKey(attOpen)

	a.webdavSyncNow()
	webdavWaitIdle(t, a, nil)

	unsyncedFile := filepath.Join(t.TempDir(), "unsynced-local.pdf")
	if err := os.WriteFile(unsyncedFile, []byte("%PDF-1.7\nunsynced-local"), 0o644); err != nil {
		t.Fatal(err)
	}
	attUnsynced, err := a.st.AddAttachment(parent, unsyncedFile, false)
	if err != nil {
		t.Fatal(err)
	}
	keyUnsynced, _ := a.st.ItemKey(attUnsynced)

	linkedFile := filepath.Join(t.TempDir(), "external-linked.pdf")
	if err := os.WriteFile(linkedFile, []byte("%PDF-1.7\nlinked"), 0o644); err != nil {
		t.Fatal(err)
	}
	attLinked, err := a.st.AddAttachment(parent, linkedFile, true)
	if err != nil {
		t.Fatal(err)
	}
	_ = attLinked

	a.tabs().list = append(a.tabs().list, &readerTab{att: attOpen, key: keyOpen, title: "open-cached.pdf"})

	tt := webdavSettingsTester(t, a, 880, 960)
	if err := tt.Click("清理已同步附件缓存"); err != nil {
		t.Fatalf("click 清理已同步附件缓存: %v", err)
	}
	settleApp(a)
	tt.Frame()

	ctx := context.Background()
	stSynced, err := a.st.Stat(ctx, keySynced)
	if err != nil {
		t.Fatal(err)
	}
	if stSynced.Exists {
		t.Fatalf("expected synced unused cache %s to be evicted", keySynced)
	}

	stOpen, err := a.st.Stat(ctx, keyOpen)
	if err != nil || !stOpen.Exists {
		t.Fatalf("expected open attachment %s to be protected from eviction, exists=%v err=%v", keyOpen, stOpen.Exists, err)
	}

	stUnsynced, err := a.st.Stat(ctx, keyUnsynced)
	if err != nil || !stUnsynced.Exists {
		t.Fatalf("expected unsynced attachment %s to be protected from eviction, exists=%v err=%v", keyUnsynced, stUnsynced.Exists, err)
	}

	if _, err := os.Stat(linkedFile); err != nil {
		t.Fatalf("expected linked external file %s to remain untouched: %v", linkedFile, err)
	}
}

func TestReaderOpensMissingRemoteAttachmentOnDemand(t *testing.T) {
	dav := newTestMockDAVServer(t, "", "")
	peerSt, _, peerSyncer := newPeerSyncDevice(t, dav, "", "")
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}

	peerItem, err := peerSt.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := peerSt.SetField(peerItem, "title", "Remote OnDemand Paper"); err != nil {
		t.Fatal(err)
	}
	pdfBytes := []byte("%PDF-1.7\nremote-ondemand-reader-payload")
	pdfSrc := filepath.Join(t.TempDir(), "remote-paper.pdf")
	if err := os.WriteFile(pdfSrc, pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	peerAtt, err := peerSt.AddAttachment(peerItem, pdfSrc, false)
	if err != nil {
		t.Fatal(err)
	}
	attKey, err := peerSt.ItemKey(peerAtt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := peerSyncer.Sync(ctx, lib); err != nil {
		t.Fatalf("peer sync: %v", err)
	}

	a := newWebDAVSyncTestApp(t, dav)
	_ = a.st.SetPref(prefWebDAVEnabled, "true")
	_ = a.st.SetPref(prefWebDAVURL, dav.rootURL())
	_ = a.st.SetPref(prefWebDAVDownloadMode, "onDemand")
	a.webdavMarkFirstSyncDone(dav.rootURL())

	a.webdavSyncNow()
	webdavWaitIdle(t, a, nil)

	stBefore, err := a.st.Stat(ctx, attKey)
	if err != nil {
		t.Fatal(err)
	}
	if stBefore.Exists {
		t.Fatalf("expected attachment %s not to exist locally before opening in onDemand mode", attKey)
	}

	var localAttID int64
	rows, err := a.st.Query(`SELECT id FROM items WHERE key=?`, attKey)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		localAttID = rows.Int("id")
	}
	if localAttID == 0 {
		t.Fatalf("expected synced attachment item %s in local store", attKey)
	}

	var openedID int64
	a.openNative = func(id int64) {
		openedID = id
	}

	a.openAttachment(localAttID, "application/pdf")
	settleApp(a)

	if openedID != localAttID {
		t.Fatalf("openedID = %d, want %d after on-demand fetch", openedID, localAttID)
	}
	localPath, err := a.st.AttachmentLocalPath(localAttID)
	if err != nil {
		t.Fatalf("AttachmentLocalPath after on-demand fetch: %v", err)
	}
	gotBytes, err := os.ReadFile(localPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, pdfBytes) {
		t.Fatalf("downloaded file bytes = %q, want %q", gotBytes, pdfBytes)
	}
	statusText := a.sig().status.Peek()
	if strings.TrimSpace(statusText) == "" {
		t.Fatal("expected non-empty UI status message after on-demand fetch")
	}
}
