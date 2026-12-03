package xpi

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

const dbTestID = "db@test"

type dbOutcome struct {
	ok    bool
	value string
	err   string
}

func dbTestPlugin(t *testing.T, dir string) *Plugin {
	t.Helper()
	path := filepath.Join(dir, "p.xpi")
	writeXPI(t, path, dbTestID, "DB", loopBootstrap)
	p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs", "p.json"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("Startup: %v", err)
	}
	return p
}

func dbTestDir(dir string) string {
	return filepath.Join(dir, "data", url.PathEscape(dbTestID))
}

func dbTry(t *testing.T, p *Plugin, expr string) dbOutcome {
	t.Helper()
	code := `globalThis.__db = { state: "run", value: "", error: "" };
	(function () {
		function fail(e) {
			globalThis.__db.state = "err";
			globalThis.__db.error = String(e && e.message !== undefined ? e.message : e);
		}
		try {
			Promise.resolve((` + expr + `)).then(function (v) {
				globalThis.__db.state = "ok";
				globalThis.__db.value = String(v);
			}, fail);
		}
		catch (e) { fail(e); }
	})();
	"started"`
	if got := evalString(t, p, code); got != "started" {
		t.Fatalf("eval start: %q", got)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		state := evalString(t, p, `String(globalThis.__db.state)`)
		switch state {
		case "ok":
			return dbOutcome{ok: true, value: evalString(t, p, `String(globalThis.__db.value)`)}
		case "err":
			return dbOutcome{err: evalString(t, p, `String(globalThis.__db.error)`)}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", expr)
	return dbOutcome{}
}

func dbRun(t *testing.T, p *Plugin, expr string) string {
	t.Helper()
	r := dbTry(t, p, expr)
	if !r.ok {
		t.Fatalf("%s: %s", expr, r.err)
	}
	return r.value
}

func dbExpect(t *testing.T, p *Plugin, expr, want string) {
	t.Helper()
	if got := dbRun(t, p, expr); got != want {
		t.Fatalf("%s = %q, want %q", expr, got, want)
	}
}

func TestDBQueryBasics(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		var out = [];
		out.push("create=" + (await db.queryAsync("CREATE TABLE IF NOT EXISTS items (a INTEGER, b TEXT)")));
		out.push("ins1=" + (await db.queryAsync("INSERT INTO items (a, b) VALUES (?, ?)", [1, "x"])));
		out.push("ins2=" + (await db.queryAsync("INSERT INTO items (a, b) VALUES (2, 'y')")));
		out.push("upd=" + (await db.queryAsync("UPDATE items SET b = ? WHERE a > ?", ["z", 0])));
		var rows = await db.queryAsync("SELECT a, b FROM items ORDER BY a");
		out.push("rows=" + JSON.stringify(rows));
		out.push("name=" + rows[1].getResultByName("b"));
		out.push("idx=" + rows[1].getResultByIndex(0));
		out.push("keys=" + Object.keys(rows[0]).join("|"));
		out.push("method=" + typeof rows[0].getResultByName);
		out.push("del=" + (await db.queryAsync("DELETE FROM items WHERE a = ?", [2])));
		out.push("left=" + (await db.valueQueryAsync("SELECT COUNT(*) FROM items")));
		out.push("other=" + (await new Zotero.DBConnection("zotero").valueQueryAsync("SELECT COUNT(*) FROM items")));
		return out.join(";");
	})()`, "create=true;ins1=1;ins2=2;upd=2;rows=[{\"a\":1,\"b\":\"z\"},{\"a\":2,\"b\":\"z\"}];name=z;idx=2;keys=a|b;method=function;del=1;left=1;other=1")
}

func TestDBParams(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE p (id INTEGER PRIMARY KEY, v)");
		var out = [];
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", true));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", false));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", null));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", { int: 42 }));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", { string: "s" }));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", 7));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", "str"));
		out.push(await db.queryAsync("INSERT INTO p (v) VALUES (?)", new Uint8Array([1, 2, 3])));
		await db.queryAsync("INSERT INTO p (id) VALUES (9)");
		var vals = await db.columnQueryAsync("SELECT v FROM p ORDER BY id");
		out.push(vals.map(function (v) {
			if (v instanceof Uint8Array) return "blob:" + Array.from(v).join(",");
			return String(v) + ":" + typeof v;
		}).join("|"));
		var row = await db.rowQueryAsync("SELECT v FROM p WHERE id = ?", [3]);
		out.push("null=" + (row.v === null));
		return out.join(";");
	})()`, "1;2;3;4;5;6;7;8;1:number|0:number|null:object|42:number|s:string|7:number|str:string|blob:1,2,3|null:object;null=true")

	r := dbTry(t, p, `Zotero.DB.queryAsync("SELECT ?", [undefined])`)
	if r.ok || !strings.Contains(r.err, "undefined") {
		t.Fatalf("undefined param: %+v", r)
	}

	r = dbTry(t, p, `Zotero.DB.queryAsync("SELECT ?", [new Date(0)])`)
	if r.ok || !strings.Contains(r.err, "不支持") {
		t.Fatalf("unsupported param: %+v", r)
	}
}

func TestDBSQLWord(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		var rows = await db.queryAsync("  -- leading comment\n /* block */ select 1 AS one");
		var created = await db.queryAsync("\n\tCREATE TABLE z (a)");
		var ins = await db.queryAsync("/* x */ INSERT INTO z (a) VALUES (1)");
		return JSON.stringify(rows) + ";" + created + ";" + ins;
	})()`, `[{"one":1}];true;1`)
}

func TestDBValueRowColumn(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (a INTEGER, b TEXT)");
		var out = [];
		out.push("emptyValue=" + (await db.valueQueryAsync("SELECT a FROM t")));
		out.push("emptyRow=" + (await db.rowQueryAsync("SELECT a FROM t")));
		out.push("emptyCol=" + JSON.stringify(await db.columnQueryAsync("SELECT a FROM t")));
		await db.queryAsync("INSERT INTO t (a, b) VALUES (1, 'x'), (2, 'y'), (3, 'z')");
		out.push("value=" + (await db.valueQueryAsync("SELECT b FROM t WHERE a = ?", 2)));
		out.push("col=" + (await db.columnQueryAsync("SELECT a FROM t ORDER BY a")).join(","));
		var row = await db.rowQueryAsync("SELECT a, b FROM t WHERE a = ?", [3]);
		out.push("row=" + row.a + row.b);
		out.push("pragma=" + (await db.queryAsync("PRAGMA table_info(t)")).length);
		return out.join(";");
	})()`, "emptyValue=false;emptyRow=false;emptyCol=[];value=y;col=1,2,3;row=3z;pragma=2")
}

func TestDBTableAndColumnExists(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (a INTEGER, b TEXT)");
		var out = [];
		out.push("t=" + (await db.tableExists("t")));
		out.push("no=" + (await db.tableExists("nope")));
		out.push("col=" + (await db.columnExists("t", "b")));
		out.push("nocol=" + (await db.columnExists("t", "zz")));
		out.push("notable=" + (await db.columnExists("nope", "zz")));
		return out.join(";");
	})()`, "t=true;no=false;col=true;nocol=false;notable=false")
}

func TestDBTransactionCommits(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (v TEXT)");
		var out = [];
		out.push("before=" + db.inTransaction());
		var got = await db.executeTransaction(async function () {
			out.push("inside=" + db.inTransaction());
			out.push("ts=" + (db.transactionTimestamp > 0));
			out.push("date=" + (db.transactionDate instanceof Date));
			out.push("dt=" + /^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/.test(db.transactionDateTime));
			out.push("id=" + (typeof db.requireTransaction() === "string"));
			await db.queryAsync("INSERT INTO t (v) VALUES ('a')");
			return db.valueQueryAsync("SELECT COUNT(*) FROM t");
		});
		out.push("ret=" + got);
		out.push("after=" + db.inTransaction());
		out.push("count=" + (await db.valueQueryAsync("SELECT COUNT(*) FROM t")));
		out.push("qtx=" + (await db.queryTx("INSERT INTO t (v) VALUES ('b')")));
		out.push("count2=" + (await db.valueQueryAsync("SELECT COUNT(*) FROM t")));
		return out.join(";");
	})()`, "before=false;inside=true;ts=true;date=true;dt=true;id=true;ret=1;after=false;count=1;qtx=2;count2=2")
}

func TestDBTransactionRollsBack(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (v TEXT)");
		await db.queryAsync("INSERT INTO t (v) VALUES ('old')");
		var out = [];
		var commits = 0, rollbacks = 0;
		globalThis.__ids = [];
		db.addCallback("commit", function (id) { commits++; globalThis.__ids.push(id); });
		db.addCallback("rollback", function (id) { rollbacks++; globalThis.__ids.push(id); });
		try {
			await db.executeTransaction(async function () {
				await db.queryAsync("UPDATE t SET v = 'new'");
				await db.queryAsync("INSERT INTO t (v) VALUES ('extra')");
				throw new Error("boom");
			});
		}
		catch (e) { out.push("err=" + e.message); }
		try {
			await db.executeTransaction(function () { throw new Error("sync-boom"); });
		}
		catch (e) { out.push("sync=" + e.message); }
		var rows = await db.columnQueryAsync("SELECT v FROM t");
		out.push("rows=" + rows.join(","));
		out.push("commits=" + commits);
		out.push("rollbacks=" + rollbacks);
		out.push("inTx=" + db.inTransaction());
		var threw = false;
		try { db.requireTransaction(); } catch (e) { threw = e.message === "Not in transaction"; }
		out.push("require=" + threw);
		await db.executeTransaction(async function () {
			await db.queryAsync("INSERT INTO t (v) VALUES ('c')");
		});
		out.push("commits2=" + commits);
		out.push("ids=" + globalThis.__ids.map(function (id) { return /^tx-\d+$/.test(id); }).join(","));
		return out.join(";");
	})()`, "err=boom;sync=sync-boom;rows=old;commits=0;rollbacks=2;inTx=false;require=true;commits2=1;ids=true,true,true")
}

func TestDBTransactionQueue(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE q (v TEXT)");
		globalThis.__log = [];
		function delay(ms) { return new Promise(function (r) { setTimeout(r, ms); }); }
		var t1 = db.executeTransaction(async function () {
			globalThis.__log.push("a1");
			await db.queryAsync("INSERT INTO q VALUES ('a')");
			await delay(80);
			await db.queryAsync("INSERT INTO q VALUES ('a2')");
			globalThis.__log.push("a2");
		});
		var t2 = db.executeTransaction(async function () {
			globalThis.__log.push("b1");
			await db.queryAsync("INSERT INTO q VALUES ('b')");
			globalThis.__log.push("b2");
		});
		await Promise.all([t1, t2]);
		globalThis.__log.push("after=" + db.inTransaction());
		globalThis.__log.push("rows=" + (await db.columnQueryAsync("SELECT v FROM q")).join(","));
		return globalThis.__log.join(",");
	})()`, "a1,a2,b1,b2,after=false,rows=a,a2,b")

	r := dbTry(t, p, `(async function () {
		function delay(ms) { return new Promise(function (res) { setTimeout(res, ms); }); }
		var t1 = Zotero.DB.executeTransaction(async function () { await delay(400); });
		var r = await Zotero.DB.executeTransaction(async function () {}, { waitTimeout: 50 })
			.then(function () { return "ok"; }, function (e) { return "err:" + e.message; });
		await t1;
		return r;
	})()`)
	if r.ok && r.value != "err:xpi: 等待数据库事务超时" {
		t.Fatalf("timeout transaction: %+v", r)
	}
	if !r.ok {
		t.Fatalf("timeout transaction: %+v", r)
	}
}

func TestDBTransactionWithoutSQL(t *testing.T) {
	dir := t.TempDir()
	p := dbTestPlugin(t, dir)
	dbExpect(t, p, `Zotero.DB.executeTransaction(async function () { return "no-sql"; })`, "no-sql")
	if entries, err := os.ReadDir(dbTestDir(dir)); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".sqlite") {
				t.Fatalf("unexpected database file %s", e.Name())
			}
		}
	}
}

func TestDBOnRow(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (a INTEGER)");
		await db.queryAsync("INSERT INTO t (a) VALUES (1), (2), (3), (4)");
		var seen = [];
		var ret = await db.queryAsync("SELECT a FROM t ORDER BY a", [], {
			onRow: function (row, cancel) {
				seen.push(row.a);
				if (seen.length === 2) cancel();
			},
		});
		var all = [];
		var ret2 = await db.queryAsync("SELECT a FROM t ORDER BY a", [], {
			onRow: function (row) { all.push(row.a); },
		});
		return (ret === undefined) + "," + seen.join(",") + "," + (ret2 === undefined) + "," + all.join(",");
	})()`, "true,1,2,true,1,2,3,4")
}

func TestDBMissingTable(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	r := dbTry(t, p, `Zotero.DB.queryAsync("SELECT * FROM itemAttachments")`)
	if r.ok || !strings.Contains(r.err, "no such table: itemAttachments") {
		t.Fatalf("missing table: %+v", r)
	}
	found := false
	for _, name := range p.Missing() {
		if name == "Zotero.DB 表 itemAttachments" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing entry not recorded: %v", p.Missing())
	}
}

func TestDBPersistsAcrossPluginRestart(t *testing.T) {
	dir := t.TempDir()
	p := dbTestPlugin(t, dir)
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (v TEXT)");
		await db.queryAsync("INSERT INTO t (v) VALUES ('kept')");
		return await db.valueQueryAsync("SELECT v FROM t");
	})()`, "kept")
	reg := dbRegFor(p)
	p.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		reg.mu.Lock()
		handles := make([]*dbHandle, 0, len(reg.handles))
		for _, h := range reg.handles {
			handles = append(handles, h)
		}
		reg.mu.Unlock()
		open := 0
		for _, h := range handles {
			h.mu.Lock()
			if h.db != nil {
				open++
			}
			h.mu.Unlock()
		}
		if open == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("数据库句柄在插件停止后仍未关闭")
		}
		time.Sleep(5 * time.Millisecond)
	}

	p2 := dbTestPlugin(t, dir)
	dbExpect(t, p2, `Zotero.DB.valueQueryAsync("SELECT v FROM t")`, "kept")
	if _, err := os.Stat(filepath.Join(dbTestDir(dir), "zotero.sqlite")); err != nil {
		t.Fatalf("database file missing: %v", err)
	}
}

func TestDBConnectionZoplicateSchemaVersion(t *testing.T) {
	dir := t.TempDir()
	p := dbTestPlugin(t, dir)
	dbExpect(t, p, `(async function () {
		var db = new Zotero.DBConnection("zoplicate");
		async function getSchemaVersion() {
			try {
				var rows = await db.queryAsync("SELECT version FROM schemaVersion LIMIT 1");
				return rows.length > 0 ? rows[0].version : 0;
			}
			catch (e) { return 0; }
		}
		async function setSchemaVersion(version) {
			await db.queryAsync("CREATE TABLE IF NOT EXISTS schemaVersion (version INTEGER NOT NULL)");
			var rows = await db.queryAsync("SELECT version FROM schemaVersion LIMIT 1");
			if (rows.length === 0) {
				await db.queryAsync("INSERT INTO schemaVersion (version) VALUES (?)", [version]);
			}
			else {
				await db.queryAsync("UPDATE schemaVersion SET version = ?", [version]);
			}
		}
		var out = [];
		out.push(await getSchemaVersion());
		await setSchemaVersion(2);
		out.push(await getSchemaVersion());
		await setSchemaVersion(3);
		out.push(await getSchemaVersion());
		await db.closeDatabase(false);
		out.push((await db.queryAsync("SELECT version FROM schemaVersion LIMIT 1"))[0].version);
		await db.closeDatabase(true);
		return out.join(",");
	})()`, "0,2,3,3")

	if _, err := os.Stat(filepath.Join(dbTestDir(dir), "zoplicate.sqlite")); err != nil {
		t.Fatalf("zoplicate database missing: %v", err)
	}

	r := dbTry(t, p, `new Zotero.DBConnection("zoplicate").queryAsync("SELECT version FROM schemaVersion")`)
	if r.ok || !strings.Contains(r.err, "永久关闭") {
		t.Fatalf("closed database should reject: %+v", r)
	}
}

func TestDBCloseReopens(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		await db.queryAsync("CREATE TABLE t (v TEXT)");
		await db.queryAsync("INSERT INTO t (v) VALUES ('a')");
		await db.closeDatabase(false);
		return await db.valueQueryAsync("SELECT v FROM t");
	})()`, "a")
}

func TestDBWaitForTransaction(t *testing.T) {
	p := dbTestPlugin(t, t.TempDir())
	dbExpect(t, p, `(async function () {
		var db = Zotero.DB;
		var tx = db.executeTransaction(async function () {
			await new Promise(function (r) { setTimeout(r, 50); });
			return 1;
		});
		while (!db.inTransaction()) {
			await new Promise(function (r) { setTimeout(r, 1); });
		}
		await db.waitForTransaction();
		await tx;
		return "waited:" + db.inTransaction();
	})()`, "waited:false")
}

func dbSeedFile(t *testing.T, path, value string) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatalf("seed open %s: %v", path, err)
	}
	if _, err := db.Execute(ctx, "CREATE TABLE t (v TEXT)"); err != nil {
		db.Close()
		t.Fatalf("seed create %s: %v", path, err)
	}
	if _, err := db.Execute(ctx, "INSERT INTO t (v) VALUES (?)", value); err != nil {
		db.Close()
		t.Fatalf("seed insert %s: %v", path, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("seed close %s: %v", path, err)
	}
}

func TestDBCrashRecoveryRestoresSnapshot(t *testing.T) {
	dir := t.TempDir()
	dataDir := dbTestDir(dir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dbPath := filepath.Join(dataDir, "zotero.sqlite")
	snapPath := dbPath + ".xpi-tx"
	dbSeedFile(t, dbPath, "A")
	dbSeedFile(t, snapPath, "B")

	p := dbTestPlugin(t, dir)
	dbExpect(t, p, `Zotero.DB.valueQueryAsync("SELECT v FROM t")`, "B")
	if _, err := os.Stat(snapPath); !os.IsNotExist(err) {
		t.Fatalf("事务快照未清理：%v", err)
	}
}

func TestDBCrashRecoveryEmptyMarker(t *testing.T) {
	dir := t.TempDir()
	dataDir := dbTestDir(dir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dbPath := filepath.Join(dataDir, "zotero.sqlite")
	marker := dbPath + ".xpi-tx"
	dbSeedFile(t, dbPath, "A")
	if err := os.WriteFile(marker, nil, 0o644); err != nil {
		t.Fatalf("marker: %v", err)
	}

	p := dbTestPlugin(t, dir)
	dbExpect(t, p, `Zotero.DB.tableExists("t")`, "false")
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("事务标记未清理：%v", err)
	}
	dbExpect(t, p, `Zotero.DB.valueQueryAsync("SELECT COUNT(*) FROM sqlite_master")`, "0")
}
