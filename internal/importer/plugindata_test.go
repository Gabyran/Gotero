package importer

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

const llmPluginID = "zotero-llm@github.com.yilewang"

func execSQL(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{BusyTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Execute(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func queryInt(t *testing.T, path, q string) int64 {
	t.Helper()
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	r, err := db.Query(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	n, _ := r.Values[0][0].(int64)
	return n
}

func addLLMPluginData(t *testing.T, zoteroDir, profileDir string) {
	t.Helper()
	execSQL(t, filepath.Join(zoteroDir, "zotero.sqlite"),
		`CREATE TABLE llm_for_zotero_paper_conversations (conversation_key INTEGER PRIMARY KEY, paper_item_id INTEGER NOT NULL, title TEXT)`,
		`CREATE TABLE llm_for_zotero_chat_messages (id INTEGER PRIMARY KEY AUTOINCREMENT, conversation_key INTEGER NOT NULL, text TEXT NOT NULL)`,
		`CREATE INDEX llm_for_zotero_chat_messages_conv_idx ON llm_for_zotero_chat_messages(conversation_key)`,
		`CREATE TRIGGER llm_for_zotero_chat_messages_guard BEFORE INSERT ON llm_for_zotero_chat_messages WHEN NEW.text = '' BEGIN SELECT RAISE(ABORT, 'empty'); END`,
		`INSERT INTO llm_for_zotero_paper_conversations VALUES (1, 1, 'uno'), (2, 1, 'dos')`,
		`INSERT INTO llm_for_zotero_chat_messages(conversation_key, text) VALUES (1, 'hola'), (1, 'qué tal'), (2, 'adiós')`,
	)
	skills := filepath.Join(zoteroDir, "llm-for-zotero", "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skills, "resumen.md"), []byte("# resumen"), 0o644); err != nil {
		t.Fatal(err)
	}
	execSQL(t, filepath.Join(zoteroDir, "llm-for-zotero-index.sqlite"), `CREATE TABLE chunks (id INTEGER)`)
	writeTestXPI(t, filepath.Join(profileDir, "extensions", llmPluginID+".xpi"), map[string]string{
		"manifest.json": `{"name":"LLM for Zotero","version":"3.9.16","applications":{"zotero":{"id":"` + llmPluginID + `"}}}`,
	})
}

func TestMigrateCarriesLLMForZoteroData(t *testing.T) {
	zoteroDir := fakeZotero(t)
	profileDir := makeFakeZoteroProfile(t)
	addLLMPluginData(t, zoteroDir, profileDir)
	beforeZotero := snapshotDir(t, zoteroDir)

	dst := filepath.Join(t.TempDir(), "gotero")
	res, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir:    zoteroDir,
		DataDir:      dst,
		Replace:      true,
		ProfileDir:   profileDir,
		RelayProfile: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshotUnchanged(t, "zoteroDir", beforeZotero, snapshotDir(t, zoteroDir))

	pluginDB := filepath.Join(dst, "extensions", "data", url.PathEscape(llmPluginID), "zotero.sqlite")
	if n := queryInt(t, pluginDB, `SELECT count(*) FROM llm_for_zotero_chat_messages`); n != 3 {
		t.Fatalf("chat messages = %d", n)
	}
	if n := queryInt(t, pluginDB, `SELECT count(*) FROM sqlite_master WHERE type IN ('index','trigger')`); n != 2 {
		t.Fatalf("index+trigger = %d", n)
	}
	if n := queryInt(t, pluginDB, `SELECT seq FROM sqlite_sequence WHERE name = 'llm_for_zotero_chat_messages'`); n != 3 {
		t.Fatalf("autoincrement seq = %d", n)
	}
	if n := queryInt(t, pluginDB, `SELECT count(*) FROM sqlite_master WHERE name = 'items'`); n != 0 {
		t.Fatal("不该把 Zotero 自己的表搬进插件库")
	}
	if _, err := os.Stat(filepath.Join(dst, "llm-for-zotero", "skills", "resumen.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "llm-for-zotero-index.sqlite")); err != nil {
		t.Fatal(err)
	}

	var got *PluginReceipt
	for i := range res.Receipts {
		if res.Receipts[i].ID == llmPluginID {
			got = &res.Receipts[i]
		}
	}
	if got == nil {
		t.Fatal("没有 LLM for Zotero 的回执")
	}
	joined := strings.Join(got.Carried, "\n")
	for _, want := range []string{"AI 对话记录 2 段", "自定义技能", "文库全文检索索引"} {
		if !strings.Contains(joined, want) {
			t.Errorf("回执缺 %q：%v", want, got.Carried)
		}
	}

	execSQL(t, pluginDB, `INSERT INTO llm_for_zotero_chat_messages(conversation_key, text) VALUES (2, 'nuevo en Gotero')`)
	if err := os.WriteFile(filepath.Join(dst, "llm-for-zotero", "skills", "gotero.md"), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir:    zoteroDir,
		DataDir:      dst,
		Replace:      true,
		ProfileDir:   profileDir,
		RelayProfile: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := queryInt(t, pluginDB, `SELECT count(*) FROM llm_for_zotero_chat_messages`); n != 4 {
		t.Fatalf("再迁一次后 Gotero 里新写的对话丢了或重复了：%d", n)
	}
	if _, err := os.Stat(filepath.Join(dst, "llm-for-zotero", "skills", "gotero.md")); err != nil {
		t.Fatal("再迁一次把 Gotero 里新加的技能弄丢了")
	}
	for _, r := range res2.Receipts {
		if r.ID == llmPluginID && strings.Contains(strings.Join(r.Carried, ""), "AI 对话记录") {
			t.Fatalf("已有数据时不该再报搬了对话：%v", r.Carried)
		}
	}
}

func TestMigrateSkipsPluginDataWhenNotSelected(t *testing.T) {
	zoteroDir := fakeZotero(t)
	profileDir := makeFakeZoteroProfile(t)
	addLLMPluginData(t, zoteroDir, profileDir)
	dst := filepath.Join(t.TempDir(), "gotero")
	if _, err := Migrate(context.Background(), MigrateOptions{
		ZoteroDir:         zoteroDir,
		DataDir:           dst,
		Replace:           true,
		ProfileDir:        profileDir,
		RelayProfile:      true,
		RelayExtensionIDs: []string{"shortdoi@test.example"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "extensions", "data", url.PathEscape(llmPluginID))); !os.IsNotExist(err) {
		t.Fatal("没勾选的插件不该搬数据")
	}
	if _, err := os.Stat(filepath.Join(dst, "llm-for-zotero")); !os.IsNotExist(err) {
		t.Fatal("没勾选的插件不该搬技能目录")
	}
}
