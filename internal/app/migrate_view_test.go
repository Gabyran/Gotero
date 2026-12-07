package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/importer"
)

func writeFakeZotero(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Zotero")
	if err := os.MkdirAll(filepath.Join(dir, "storage", "ATTAAAAA"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "zotero.sqlite")
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`CREATE TABLE version(schema INT)`,
		`CREATE TABLE libraries(libraryID INT PRIMARY KEY, type TEXT, version INT)`,
		`CREATE TABLE items(itemID INT PRIMARY KEY, itemTypeID INT, libraryID INT, key TEXT, version INT, synced INT, dateAdded TEXT, dateModified TEXT)`,
		`CREATE TABLE itemTypesCombined(itemTypeID INT, typeName TEXT)`,
		`CREATE TABLE itemData(itemID INT, fieldID INT, valueID INT)`,
		`CREATE TABLE fieldsCombined(fieldID INT, fieldName TEXT)`,
		`CREATE TABLE itemDataValues(valueID INT, value TEXT)`,
		`CREATE TABLE itemCreators(itemID INT, creatorID INT, creatorTypeID INT, orderIndex INT)`,
		`CREATE TABLE creators(creatorID INT, lastName TEXT, firstName TEXT, fieldMode INT)`,
		`CREATE TABLE creatorTypes(creatorTypeID INT, creatorType TEXT)`,
		`CREATE TABLE itemTags(itemID INT, tagID INT, type INT)`,
		`CREATE TABLE tags(tagID INT, name TEXT)`,
		`CREATE TABLE itemNotes(itemID INT, parentItemID INT, title TEXT, note TEXT)`,
		`CREATE TABLE itemAnnotations(itemID INT, parentItemID INT, type INT, authorName TEXT, text TEXT, comment TEXT, color TEXT, pageLabel TEXT, sortIndex TEXT, position TEXT, isExternal INT)`,
		`CREATE TABLE itemAttachments(itemID INT, parentItemID INT, linkMode INT, contentType TEXT, path TEXT, syncState INT, storageHash TEXT, storageModTime INT)`,
		`CREATE TABLE collections(collectionID INT, collectionName TEXT, parentCollectionID INT, libraryID INT, key TEXT, version INT, synced INT)`,
		`CREATE TABLE collectionItems(collectionID INT, itemID INT)`,
		`CREATE TABLE itemRelations(itemID INT, predicateID INT, object TEXT)`,
		`CREATE TABLE relationPredicates(predicateID INT, predicate TEXT)`,
		`CREATE TABLE savedSearches(savedSearchID INT, savedSearchName TEXT, libraryID INT, key TEXT, version INT, synced INT)`,
		`CREATE TABLE savedSearchConditions(savedSearchID INT, condition TEXT, operator TEXT, value TEXT, searchConditionID INT)`,
		`CREATE TABLE syncedSettings(setting TEXT, libraryID INT, value TEXT, version INT, synced INT)`,
		`CREATE TABLE deletedItems(itemID INT, dateDeleted TEXT)`,
		`INSERT INTO version(schema) VALUES(120)`,
		`INSERT INTO libraries(libraryID, type, version) VALUES(1, 'user', 10)`,
		`INSERT INTO itemTypesCombined(itemTypeID, typeName) VALUES(1, 'attachment'), (2, 'book')`,
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified) VALUES
			(1, 2, 1, 'LIBROAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00'),
			(2, 1, 1, 'ATTAAAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00')`,
		`INSERT INTO fieldsCombined(fieldID, fieldName) VALUES(1, 'title')`,
		`INSERT INTO itemDataValues(valueID, value) VALUES(1, 'Libro migrado')`,
		`INSERT INTO itemData(itemID, fieldID, valueID) VALUES(1, 1, 1)`,
		`INSERT INTO itemAttachments(itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime)
			VALUES(2, 1, 0, 'application/pdf', 'storage:paper.pdf', 0, '', 0)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("%q: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "storage", "ATTAAAAA", "paper.pdf"), []byte("%PDF-1.4 migrado"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func migrationApp(t *testing.T) *App {
	t.Helper()
	oldDetect := migrateDetect
	oldDetectProfile := migrateDetectProfile
	migrateDetect = func() []string { return nil }
	migrateDetectProfile = func(string) string { return "" }
	a, _ := freshApp(t)
	t.Cleanup(func() {
		migrateDetect = oldDetect
		migrateDetectProfile = oldDetectProfile
		if a.st != nil {
			a.st.Close()
		}
	})
	return a
}

func TestMigrateNonEmptyNeedsConfirmation(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro existente", "Autora", "1999")
	a.mig.dirs = nil
	a.mig.sel = "/tmp/fake-zotero"
	a.mig.probe = importer.Summary{Items: 2}
	a.mig.step = migStepPreview
	a.migBegin()
	if a.mig.step != migStepConfirm {
		t.Fatalf("step %d, want confirm", a.mig.step)
	}
	if a.mig.busy {
		t.Fatal("migration started before confirmation")
	}
	tt := newV1Tester(t, a.migrateView, 560, 420)
	tt.Frame()
	if !tt.HasText("当前文库有 1 个条目，会被整体替换。") {
		t.Fatalf("confirmation text missing: %v", tt.Texts())
	}
	if !tt.Focused("取消") {
		t.Errorf("cancel is not the default focus: %v", tt.Texts())
	}
}

func TestMigrateCancelKeepsLibrary(t *testing.T) {
	a := migrationApp(t)
	book := addBook(t, a, "Libro intacto", "Autora", "1999")
	old := migrateRun
	migrateRun = func(ctx context.Context, opts importer.MigrateOptions) (*importer.Result, error) {
		opts.Progress(importer.Progress{Stage: "读取", Done: 1, Total: 4})
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { migrateRun = old })
	a.mig.sel = "/tmp/fake-zotero"
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	a.migCancel()
	waitMigration(t, a)
	if a.mig.step != migStepDone || !strings.Contains(a.mig.errMsg, "context canceled") {
		t.Fatalf("step %d err %q", a.mig.step, a.mig.errMsg)
	}
	if a.st == nil {
		t.Fatal("store was not reopened")
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, it := range items {
		if it.Data.Title == "Libro intacto" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("library changed: %+v", items)
	}
	if book.Key == "" {
		t.Fatal("fixture book has no key")
	}
	a.reload()
	if len(a.sig().items.Peek()) != 1 {
		t.Fatalf("view rows %d", len(a.sig().items.Peek()))
	}
}

func waitMigration(t *testing.T, a *App) {
	t.Helper()
	select {
	case <-a.mig.wait:
		drainV1UI(a)
	case <-time.After(30 * time.Second):
		t.Fatal("migration did not finish")
	}
}

func TestMigrateSuccessReplacesLibrary(t *testing.T) {
	a := migrationApp(t)
	src := writeFakeZotero(t)
	a.mig.sel = src
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = 0
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("migration failed: %s", a.mig.errMsg)
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	migrated := false
	for _, it := range items {
		if it.Data.Title == "Libro migrado" {
			migrated = true
		}
	}
	if !migrated {
		t.Fatalf("items %+v", items)
	}
	if a.mig.result == nil || a.mig.result.Items < 1 {
		t.Fatalf("result %+v", a.mig.result)
	}
	if a.mig.result.Backup != "" {
		if _, err := os.Stat(a.mig.result.Backup); !os.IsNotExist(err) {
			t.Fatalf("empty library backup kept at %s", a.mig.result.Backup)
		}
	}
	a.reload()
	rows := a.sig().items.Peek()
	if len(rows) != 1 || rows[0].Title != "Libro migrado" {
		t.Fatalf("view rows %+v", rows)
	}
	a.refreshLibrary(0)
	if a.mig.totalItems < 1 {
		t.Fatalf("item count %d", a.mig.totalItems)
	}
}

func TestMigrateFailureKeepsLibrary(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro intacto", "Autora", "1999")
	old := migrateRun
	migrateRun = func(ctx context.Context, opts importer.MigrateOptions) (*importer.Result, error) {
		if opts.BeforeSwap != nil {
			if err := opts.BeforeSwap(); err != nil {
				return nil, err
			}
		}
		return nil, errors.New("boom")
	}
	t.Cleanup(func() { migrateRun = old })
	a.mig.sel = "/tmp/fake-zotero"
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "boom" {
		t.Fatalf("error %q", a.mig.errMsg)
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, it := range items {
		if it.Data.Title == "Libro intacto" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("old data lost: %+v", items)
	}
	a.reload()
	if len(a.sig().items.Peek()) != 1 {
		t.Fatalf("view rows %d", len(a.sig().items.Peek()))
	}
}

func TestMigrateKeepsBackupForNonEmptyLibrary(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro viejo", "Autora", "1990")
	src := writeFakeZotero(t)
	a.mig.sel = src
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("migration failed: %s", a.mig.errMsg)
	}
	if a.mig.result == nil || a.mig.result.Backup == "" {
		t.Fatal("no backup recorded")
	}
	if _, err := os.Stat(filepath.Join(a.mig.result.Backup, "gotero.db")); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
}

func TestMigrateConfirmShowsPreservationAndProfileRelayUI(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro existente", "Autora", "1999")
	a.mig.sel = "/tmp/fake-zotero"
	a.mig.probe = importer.Summary{Items: 2}
	a.mig.setProfileSummary(importer.ProfileSummary{
		ProfileDir: "/tmp/fake-profile",
		MappedPrefs: []importer.RelayedPref{
			{SourceKey: "extensions.zotero.ZoteroPDFTranslate.secret", TargetKey: "langtr.key.deepl.key", Value: "secret-must-not-appear", Label: "DeepL 翻译密钥", Secret: true},
			{SourceKey: "extensions.zotero.greener.easyscholarKey", TargetKey: "jrank.easyscholarKey", Value: "es-secret-hidden", Label: "期刊分区（easyScholar）密钥", Secret: true},
			{SourceKey: "extensions.zotero.attachmentRenameFormatString", TargetKey: "attachmentRenameTemplate", Value: "{{ title }}", Label: "附件重命名模板"},
		},
		Extensions: []importer.ProfileExtension{
			{ID: "zotero-reading-list@test.example", Name: "阅读列表", FilePath: "/tmp/rl.xpi", PrefCount: 2},
			{ID: "zotmoov@test.example", Name: "ZotMoov", FilePath: "/tmp/zm.xpi", PrefCount: 1},
			{ID: "better-bibtex@test.example", Name: "Better BibTeX for Zotero", FilePath: "/tmp/bbt.xpi", Builtin: true, BuiltinReason: "已内置"},
		},
	})
	a.mig.step = migStepPreview
	a.migBegin()
	if a.mig.step != migStepConfirm {
		t.Fatalf("step %d, want confirm", a.mig.step)
	}

	tt := newV1Tester(t, a.migrateView, 580, 480)
	tt.Frame()
	if !tt.HasText("若当前文库已有设置与插件，迁移时会自动保留（旧文库也会留一份备份）。") {
		t.Fatalf("missing preservation guarantee text: %v", tt.Texts())
	}
	if !tt.HasText("同时接力本机 Zotero 插件与偏好设置") {
		t.Fatalf("missing profile relay checkbox: %v", tt.Texts())
	}
	if !tt.HasText("DeepL 翻译密钥") {
		t.Fatalf("missing mapped pref label: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "secret-must-not-appear") || strings.Contains(txt, "es-secret-hidden") {
			t.Fatalf("raw secret leaked into UI text: %q", txt)
		}
	}
	if !tt.HasText("阅读列表（含 2 项插件偏好）") || !tt.HasText("ZotMoov（含 1 项插件偏好）") {
		t.Fatalf("missing relayable plugin checkboxes: %v", tt.Texts())
	}
	if !tt.HasText("Gotero 已内置，数据直接迁过来，不用再装这些插件：Better BibTeX for Zotero") {
		t.Fatalf("missing builtin plugin summary: %v", tt.Texts())
	}

	// Uncheck ZotMoov plugin via tester click.
	if err := tt.Click("ZotMoov（含 1 项插件偏好）"); err != nil {
		t.Fatalf("failed to click ZotMoov checkbox: %v", err)
	}
	tt.Frame()
	selected := a.mig.selectedRelayExtensionIDs()
	if len(selected) != 1 || selected[0] != "zotero-reading-list@test.example" {
		t.Fatalf("selected relay extension IDs = %v, want [zotero-reading-list@test.example]", selected)
	}

	// Toggle master relay checkbox off then back on.
	if err := tt.Click("同时接力本机 Zotero 插件与偏好设置"); err != nil {
		t.Fatalf("failed to toggle relay profile off: %v", err)
	}
	tt.Frame()
	if a.mig.relayProfile {
		t.Fatal("expected relayProfile == false after unchecking")
	}
	if err := tt.Click("同时接力本机 Zotero 插件与偏好设置"); err != nil {
		t.Fatalf("failed to toggle relay profile back on: %v", err)
	}
	tt.Frame()
	if !a.mig.relayProfile {
		t.Fatal("expected relayProfile == true after re-checking")
	}

	// Confirm migration and verify MigrateOptions passed to migrateRun.
	var gotOpts importer.MigrateOptions
	oldRun := migrateRun
	migrateRun = func(ctx context.Context, opts importer.MigrateOptions) (*importer.Result, error) {
		gotOpts = opts
		return &importer.Result{Items: 2, PreservedPrefs: 3, PreservedExtensions: 1, RelayedPrefs: 3, RelayedExtensions: 1}, nil
	}
	t.Cleanup(func() { migrateRun = oldRun })

	if err := tt.Click("确认并开始迁移"); err != nil {
		t.Fatalf("failed to click 确认并开始迁移: %v", err)
	}
	waitMigration(t, a)
	if !gotOpts.RelayProfile || gotOpts.ProfileDir != "/tmp/fake-profile" {
		t.Fatalf("unexpected relay opts: %+v", gotOpts)
	}
	if gotOpts.PreserveLocalState == nil || !*gotOpts.PreserveLocalState {
		t.Fatalf("expected PreserveLocalState=true, got %v", gotOpts.PreserveLocalState)
	}
	if len(gotOpts.RelayExtensionIDs) != 1 || gotOpts.RelayExtensionIDs[0] != "zotero-reading-list@test.example" {
		t.Fatalf("RelayExtensionIDs = %v", gotOpts.RelayExtensionIDs)
	}

	tt.Frame()
	if !tt.HasText("迁移完成") || !tt.HasText("已保留当前文库原有设置与插件") || !tt.HasText("已接力 Zotero 偏好与插件") {
		t.Fatalf("done view missing expected summary: %v", tt.Texts())
	}
}

func TestMigrateReplacesLibraryPreservingLocalPrefsAndExtensions(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro viejo", "Autora", "1990")
	if err := a.st.SetPref("langtr.key.deepl.key", "deepl-app-test-key"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefJRankKey, "es-app-test-key"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefWebDAVURL, "https://dav.example.com/lib/"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(a.dir, "extensions", "prefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dir, "extensions", "demo.xpi"), []byte("demo-xpi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dir, "extensions", "state.json"), []byte(`{"disabled":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.dir, "extensions", "prefs", "demo.json"), []byte(`{"k":1}`), 0o644); err != nil {
		t.Fatal(err)
	}

	src := writeFakeZotero(t)
	a.mig.sel = src
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("migration failed: %s", a.mig.errMsg)
	}
	if got := a.st.Pref("langtr.key.deepl.key", ""); got != "deepl-app-test-key" {
		t.Errorf("deepl key lost after migration: %q", got)
	}
	if got := a.st.Pref(prefJRankKey, ""); got != "es-app-test-key" {
		t.Errorf("easyscholar key lost after migration: %q", got)
	}
	if got := a.st.Pref(prefWebDAVURL, ""); got != "https://dav.example.com/lib/" {
		t.Errorf("webdav url lost after migration: %q", got)
	}
	for _, rel := range []string{
		filepath.Join("extensions", "demo.xpi"),
		filepath.Join("extensions", "state.json"),
		filepath.Join("extensions", "prefs", "demo.json"),
	} {
		if _, err := os.Stat(filepath.Join(a.dir, rel)); err != nil {
			t.Errorf("new library missing %s: %v", rel, err)
		}
		if _, err := os.Stat(filepath.Join(a.mig.result.Backup, rel)); err != nil {
			t.Errorf("backup missing %s: %v", rel, err)
		}
	}
}

func TestMigrateEarlyFailureDoesNotReopenOrLeakStore(t *testing.T) {
	a := migrationApp(t)
	addBook(t, a, "Libro intacto", "Autora", "1999")
	origStore := a.st

	old := migrateRun
	migrateRun = func(ctx context.Context, opts importer.MigrateOptions) (*importer.Result, error) {
		return nil, errors.New("early read error")
	}
	t.Cleanup(func() { migrateRun = old })

	a.mig.sel = "/tmp/fake-zotero"
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = a.libraryItemCount()
	a.migStart()
	waitMigration(t, a)

	if a.mig.errMsg != "early read error" {
		t.Fatalf("errMsg = %q, want early read error", a.mig.errMsg)
	}
	if a.st != origStore {
		t.Fatal("early failure before BeforeSwap reopened and leaked the original store")
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil || len(items) != 1 {
		t.Fatalf("original store unusable after early failure: items=%d err=%v", len(items), err)
	}
}

func TestMigrateDetachAndReopenRestartsBackgroundServices(t *testing.T) {
	a := migrationApp(t)
	a.startJournalRank()
	a.startCitationCounts()
	a.startAutoBib()
	a.startWebDAVSync()
	t.Cleanup(func() {
		a.stopWebDAVSync()
		a.stopAutoBib()
		a.stopJournalRank()
		a.stopCitationCounts()
	})
	oldJRank := a.jrank
	oldCited := a.cited
	oldAutoBib := a.autobib

	src := writeFakeZotero(t)
	a.mig.sel = src
	a.mig.probe = importer.Summary{Items: 1}
	a.mig.totalItems = 0
	a.migStart()
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("migration failed: %s", a.mig.errMsg)
	}
	if a.jrank == nil || a.jrank == oldJRank {
		t.Fatal("jrank service was not detached and recreated for new store")
	}
	if a.cited == nil || a.cited == oldCited {
		t.Fatal("citation service was not detached and recreated for new store")
	}
	if a.autobib == nil || a.autobib == oldAutoBib {
		t.Fatal("autobib runner was not detached and recreated for new store")
	}
	a.webdavSync.schedMu.Lock()
	webdavRunning := a.webdavSync.schedStop != nil
	a.webdavSync.schedMu.Unlock()
	if !webdavRunning {
		t.Fatal("webdav sync scheduler was not restarted after migration")
	}
}

func TestMigrateToCustomTargetDirPersistsAndSwitches(t *testing.T) {
	a := migrationApp(t)
	origDir := a.dir
	src := writeFakeZotero(t)
	customTarget := filepath.Join(t.TempDir(), "DDriveGotero")

	var saved []string
	a.set.saveDataDir = func(dir string) error {
		saved = append(saved, dir)
		return nil
	}
	a.mig.pickTargetDir = func() (string, error) { return customTarget, nil }
	a.mig.sel = src
	a.mig.probe = importer.Summary{Items: 1, Attachments: 1, StorageSize: 4096}
	a.mig.step = migStepPreview

	tt := newV1Tester(t, a.migrateView, 580, 480)
	tt.Frame()
	if !tt.HasText("Gotero 存储位置") {
		t.Fatalf("migration preview missing storage location section: %v", tt.Texts())
	}
	if err := tt.Click("更改…"); err != nil {
		t.Fatalf("click 更改…: %v", err)
	}
	tt.Frame()
	if a.migTargetDir() != customTarget {
		t.Fatalf("migTargetDir = %q, want %q", a.migTargetDir(), customTarget)
	}
	if err := tt.Click("开始迁移"); err != nil {
		t.Fatalf("click 开始迁移: %v", err)
	}
	waitMigration(t, a)
	if a.mig.errMsg != "" {
		t.Fatalf("migration to custom target failed: %s", a.mig.errMsg)
	}
	if len(saved) != 1 || saved[0] != customTarget {
		t.Fatalf("saveDataDir called with %v, want [%s]", saved, customTarget)
	}
	if a.dir != customTarget {
		t.Fatalf("a.dir = %q, want %q", a.dir, customTarget)
	}
	if _, err := os.Stat(filepath.Join(customTarget, "gotero.db")); err != nil {
		t.Fatalf("new library db missing at custom target: %v", err)
	}
	if _, err := os.Stat(filepath.Join(origDir, "gotero.db")); err != nil {
		t.Fatalf("original dir should not be deleted: %v", err)
	}
}

func TestMigrateTargetDirRejectsNonEmptyNonLibraryAndNestedSource(t *testing.T) {
	a := migrationApp(t)
	src := writeFakeZotero(t)
	a.mig.sel = src

	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "user.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.migSetTargetDir(other)
	if a.mig.targetDir != "" {
		t.Fatalf("non-empty non-library dir should be rejected, got %q", a.mig.targetDir)
	}
	if a.mig.targetErr == "" {
		t.Fatal("expected targetErr for non-empty non-library dir")
	}

	nested := filepath.Join(src, "inside")
	a.migSetTargetDir(nested)
	if a.mig.targetDir != "" {
		t.Fatalf("target nested in Zotero dir should be rejected, got %q", a.mig.targetDir)
	}
	if a.mig.targetErr == "" {
		t.Fatal("expected targetErr for target nested in Zotero dir")
	}
}
