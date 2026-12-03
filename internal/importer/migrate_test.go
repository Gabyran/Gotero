package importer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"gotero/internal/store"
)

func zoteroDDL() []string {
	return []string{
		`CREATE TABLE version(schema TEXT PRIMARY KEY, version INT NOT NULL)`,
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
	}
}

func zoteroRows() []string {
	return []string{
		`INSERT INTO version(schema, version) VALUES('userdata', 130)`,
		`INSERT INTO libraries(libraryID, type, version) VALUES(1, 'user', 10)`,
		`INSERT INTO itemTypesCombined(itemTypeID, typeName) VALUES(1, 'attachment'), (2, 'book'), (3, 'note'), (4, 'annotation')`,
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified) VALUES
			(1, 2, 1, 'BOOKAAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00'),
			(2, 1, 1, 'ATTAAAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00'),
			(3, 3, 1, 'NOTEAAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00'),
			(4, 4, 1, 'ANNOTAAA', 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00')`,
		`INSERT INTO fieldsCombined(fieldID, fieldName) VALUES(1, 'title'), (2, 'date')`,
		`INSERT INTO itemDataValues(valueID, value) VALUES(1, 'Libro de prueba'), (2, '1999-01-01')`,
		`INSERT INTO itemData(itemID, fieldID, valueID) VALUES(1, 1, 1), (1, 2, 2)`,
		`INSERT INTO creators(creatorID, lastName, firstName, fieldMode) VALUES(1, 'Autora', 'Gabi', 0)`,
		`INSERT INTO creatorTypes(creatorTypeID, creatorType) VALUES(1, 'author')`,
		`INSERT INTO itemCreators(itemID, creatorID, creatorTypeID, orderIndex) VALUES(1, 1, 1, 0)`,
		`INSERT INTO tags(tagID, name) VALUES(1, 'etiqueta')`,
		`INSERT INTO itemTags(itemID, tagID, type) VALUES(1, 1, 0)`,
		`INSERT INTO itemNotes(itemID, parentItemID, title, note) VALUES(3, 1, '', '<p>Una nota</p>')`,
		`INSERT INTO itemAnnotations(itemID, parentItemID, type, authorName, text, comment, color, pageLabel, sortIndex, position, isExternal)
			VALUES(4, 2, 1, '', 'texto', 'comentario', '#ffd400', '1', '00001', '{"rects":[]}', 0)`,
		`INSERT INTO itemAttachments(itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime)
			VALUES(2, 1, 0, 'application/pdf', 'storage:paper.pdf', 0, '', 0)`,
		`INSERT INTO collections(collectionID, collectionName, parentCollectionID, libraryID, key, version, synced)
			VALUES(1, 'Poesía', 0, 1, 'COLLAAAA', 10, 1)`,
		`INSERT INTO collectionItems(collectionID, itemID) VALUES(1, 1)`,
		`INSERT INTO deletedItems(itemID, dateDeleted) VALUES(1, '2024-02-01 09:00:00')`,
	}
}

func writeZoteroDB(t *testing.T, path string, schema int) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range zoteroDDL() {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("ddl %q: %v", stmt, err)
		}
	}
	for _, stmt := range zoteroRows() {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("row %q: %v", stmt, err)
		}
	}
	if schema != 130 {
		if _, err := db.Execute(context.Background(), `UPDATE version SET version=? WHERE schema='userdata'`, schema); err != nil {
			t.Fatal(err)
		}
	}
}

const testFTCache = "texto completo del articulo"

func fakeZotero(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Zotero")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeZoteroDB(t, filepath.Join(dir, "zotero.sqlite"), 130)
	att := filepath.Join(dir, "storage", "ATTAAAAA")
	if err := os.MkdirAll(att, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(att, "paper.pdf"), []byte("%PDF-1.4 prueba"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(att, ".zotero-ft-cache"), []byte(testFTCache), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := filepath.Join(dir, "translators")
	os.MkdirAll(tr, 0o755)
	os.WriteFile(filepath.Join(tr, "Prueba.js"), []byte(`{"translatorID":"abc","label":"Prueba"}`+"\n"), 0o644)
	st := filepath.Join(dir, "styles")
	os.MkdirAll(st, 0o755)
	os.WriteFile(filepath.Join(st, "apa.csl"), []byte("<style/>"), 0o644)
	old := time.Date(2024, 3, 4, 5, 6, 7, 0, time.UTC)
	os.Chtimes(filepath.Join(dir, "zotero.sqlite"), old, old)
	return dir
}

func treeDigest(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "dir"
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = fmt.Sprintf("%x", sha256.Sum256(raw))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writePrefs(t *testing.T, path string, useDataDir bool, dataDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	line := `user_pref("extensions.zotero.useDataDir", false);` + "\n"
	if useDataDir {
		line = `user_pref("extensions.zotero.useDataDir", true);` + "\n" +
			`user_pref("extensions.zotero.dataDir", "` + dataDir + `");` + "\n"
	}
	if err := os.WriteFile(path, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestProbeRejectsMissingColumns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Zotero")
	os.MkdirAll(dir, 0o755)
	dbPath := filepath.Join(dir, "zotero.sqlite")
	writeZoteroDB(t, dbPath, 130)

	db, err := sqlite.Open(context.Background(), dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`ALTER TABLE itemAnnotations RENAME TO itemAnnotationsOld`,
		`CREATE TABLE itemAnnotations(itemID INT, parentItemID INT, type INT, text TEXT, comment TEXT, color TEXT, pageLabel TEXT, sortIndex TEXT, position TEXT)`,
	} {
		if _, err := db.Execute(context.Background(), stmt); err != nil {
			t.Fatalf("%q: %v", stmt, err)
		}
	}
	db.Close()

	_, err = Probe(dir)
	if !errors.Is(err, ErrZoteroTooOld) {
		t.Fatalf("err = %v", err)
	}
	if got := err.Error(); got != "这个 Zotero 数据库版本太旧，请先用 Zotero 7 打开一次完成升级，再来迁移" {
		t.Fatalf("文案 = %q", got)
	}
}

func addZoteroAttachment(t *testing.T, dir, key, name, content string, itemID int) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, "zotero.sqlite"), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Execute(context.Background(),
		`INSERT INTO items(itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified)
		 VALUES(?, 1, 1, ?, 10, 1, '2024-01-01 10:00:00', '2024-01-02 10:00:00')`, itemID, key); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(context.Background(),
		`INSERT INTO itemAttachments(itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime)
		 VALUES(?, 1, 0, 'application/pdf', ?, 0, '', 0)`, itemID, "storage:"+name); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "storage", key, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateCancelDuringCopy(t *testing.T) {
	src := fakeZotero(t)
	addZoteroAttachment(t, src, "SEGUNDO2", "dos.pdf", "%PDF dos", 5)
	base := t.TempDir()
	dst := filepath.Join(base, "Gotero")
	os.MkdirAll(dst, 0o755)
	if err := os.WriteFile(filepath.Join(dst, "gotero.db"), []byte("vieja"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := treeDigest(t, dst)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := Migrate(ctx, MigrateOptions{
		ZoteroDir: src,
		DataDir:   dst,
		Replace:   true,
		Progress: func(p Progress) {
			if p.Stage == "复制附件" && p.Done == 1 {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	after := treeDigest(t, dst)
	if len(before) != len(after) {
		t.Fatalf("目标目录变了：%v -> %v", before, after)
	}
	for name, sum := range before {
		if after[name] != sum {
			t.Fatalf("目标文件 %s 被改了", name)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(base, ".gotero-migrate-*")); len(leftovers) != 0 {
		t.Fatalf("临时目录没清：%v", leftovers)
	}
	if backups, _ := filepath.Glob(dst + ".before-migration-*"); len(backups) != 0 {
		t.Fatalf("取消后还有备份：%v", backups)
	}
}

func TestMigrateDiskFull(t *testing.T) {
	src := fakeZotero(t)
	old := cloneFunc
	cloneFunc = func(context.Context, string, string) error { return syscall.ENOSPC }
	t.Cleanup(func() { cloneFunc = old })

	base := t.TempDir()
	dst := filepath.Join(base, "Gotero")
	_, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst})
	if !errors.Is(err, ErrDiskFull) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("盘满后还是建了目标目录")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(base, ".gotero-migrate-*")); len(leftovers) != 0 {
		t.Fatalf("临时目录没清：%v", leftovers)
	}
}

func TestMigrateSnapshotResources(t *testing.T) {
	src := fakeZotero(t)
	addZoteroAttachment(t, src, "SNAP0001", "snapshot.html", "<html></html>", 7)
	resDir := filepath.Join(src, "storage", "SNAP0001", "snapshot_files")
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "image.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(resDir, "style.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "storage", "SNAP0001", ".zotero-ft-cache"), []byte("cache"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "Gotero")

	res, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cloned != 4 || res.CloneFailed != 0 {
		t.Fatalf("result %+v", res)
	}
	for _, name := range []string{"snapshot.html", "snapshot_files/image.png", "snapshot_files/style.css"} {
		if _, err := os.Stat(filepath.Join(dst, "storage", "SNAP0001", name)); err != nil {
			t.Fatalf("%s 没到目标库：%v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "storage", "SNAP0001", ".zotero-ft-cache")); err == nil {
		t.Fatal(".zotero-ft-cache 被复制了")
	}
	if _, err := os.Stat(filepath.Join(dst, "storage", "ATTAAAAA", ".zotero-ft-cache")); err == nil {
		t.Fatal(".zotero-ft-cache 被复制了")
	}
}

func TestMigrateBuildsLibrary(t *testing.T) {
	src := fakeZotero(t)
	before := treeDigest(t, src)
	base := t.TempDir()
	dst := filepath.Join(base, "Gotero")

	var stages []string
	res, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir: src,
		DataDir:   dst,
		Progress: func(p Progress) {
			if len(stages) == 0 || stages[len(stages)-1] != p.Stage {
				stages = append(stages, p.Stage)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Items != 4 || res.Cloned != 1 {
		t.Fatalf("result %+v", res)
	}
	want := []string{"读取", "写库", "全文", "复制附件", "完成"}
	if strings.Join(stages, ",") != strings.Join(want, ",") {
		t.Fatalf("阶段 = %v，想要 %v", stages, want)
	}

	st, err := store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r, err := st.Query(`SELECT count(*) AS n FROM items`)
	if err != nil || !r.Next() || r.Int("n") != 4 {
		t.Fatalf("items %v", err)
	}
	r, err = st.Query(`SELECT id FROM items WHERE key='ATTAAAAA'`)
	if err != nil || !r.Next() {
		t.Fatalf("attachment id %v", err)
	}
	attID := r.Int("id")
	if ok, err := st.HasFullText(attID); err != nil || !ok {
		t.Fatalf("全文没进来 %v %v", ok, err)
	}

	raw, err := os.ReadFile(filepath.Join(dst, "storage", "ATTAAAAA", "paper.pdf"))
	if err != nil || string(raw) != "%PDF-1.4 prueba" {
		t.Fatalf("附件 %q %v", raw, err)
	}
	for _, p := range []string{"translators/Prueba.js", "styles/apa.csl"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(p))); err != nil {
			t.Fatalf("%s 没复制: %v", p, err)
		}
	}

	after := treeDigest(t, src)
	if len(before) != len(after) {
		t.Fatalf("源目录文件数变了 %d -> %d", len(before), len(after))
	}
	for name, sum := range before {
		if after[name] != sum {
			t.Fatalf("源文件 %s 被改了", name)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(base, ".gotero-migrate-*"))
	if len(leftovers) != 0 {
		t.Fatalf("临时目录没清：%v", leftovers)
	}
}

func TestMigrateRefusesExistingLibrary(t *testing.T) {
	src := fakeZotero(t)
	dst := filepath.Join(t.TempDir(), "Gotero")
	os.MkdirAll(dst, 0o755)
	old := filepath.Join(dst, "gotero.db")
	if err := os.WriteFile(old, []byte("vieja"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst})
	if !errors.Is(err, ErrLibraryExists) {
		t.Fatalf("err = %v", err)
	}
	if raw := mustRead(t, old); string(raw) != "vieja" {
		t.Fatalf("旧库被动了：%q", raw)
	}
}

func TestMigrateReplaceKeepsBackup(t *testing.T) {
	src := fakeZotero(t)
	base := t.TempDir()
	dst := filepath.Join(base, "Gotero")
	os.MkdirAll(dst, 0o755)
	if err := os.WriteFile(filepath.Join(dst, "gotero.db"), []byte("vieja"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if raw := mustRead(t, filepath.Join(dst, "gotero.db")); string(raw) == "vieja" {
		t.Fatal("新库没生效")
	}
	backups, _ := filepath.Glob(dst + ".before-migration-*")
	if len(backups) != 1 {
		t.Fatalf("备份 %v", backups)
	}
	if raw := mustRead(t, filepath.Join(backups[0], "gotero.db")); string(raw) != "vieja" {
		t.Fatalf("备份内容 %q", raw)
	}
	st, err := store.Open(filepath.Join(dst, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if r, err := st.Query(`SELECT count(*) AS n FROM items`); err != nil || !r.Next() || r.Int("n") != 4 {
		t.Fatalf("新库 items %v", err)
	}
}

func TestMigrateRejectsBadSource(t *testing.T) {
	src := filepath.Join(t.TempDir(), "vacio")
	os.MkdirAll(src, 0o755)
	base := t.TempDir()
	dst := filepath.Join(base, "Gotero")
	if _, err := Migrate(context.Background(), MigrateOptions{ZoteroDir: src, DataDir: dst}); err == nil {
		t.Fatal("坏源目录没有报错")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("失败后留下了目标目录")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(base, ".gotero-migrate-*")); len(leftovers) != 0 {
		t.Fatalf("临时目录没清：%v", leftovers)
	}
}
