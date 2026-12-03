package importer

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/reader"
	"gotero/internal/store"
)

func TestImportEtherealReadingDataNotesDuplicatesDirtyTotalAndSyncSettings(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Seed two books with PDF attachments, plus Addon Item with duplicate notes & dirty page count,
	// plus legacy ZoteroStyle item, plus syncedSettings lastPageIndex_u_*.
	stmts := []store.Stmt{
		{SQL: `INSERT INTO items(id,key,library,type,parent,version,synced,deleted,added,modified,title,creators_sort,date,listable) VALUES
			(1,'BOOK0001',1,'book',0,1,1,0,'2026-01-01','2026-01-01','Cien años de soledad','','',1),
			(2,'PDF00001',1,'attachment',1,1,1,0,'2026-01-01','2026-01-01','book1.pdf','','',0),
			(3,'BOOK0002',1,'book',0,1,1,0,'2026-01-01','2026-01-01','Volverás a región','','',1),
			(4,'PDF00002',1,'attachment',3,1,1,0,'2026-01-01','2026-01-01','book2.pdf','','',0),
			(5,'BOOK0003',1,'book',0,1,1,0,'2026-01-01','2026-01-01','Legacy Paper','','',1),
			(6,'ZEC3EHV5',1,'computerProgram',0,1,1,0,'2026-01-01','2026-01-01','Addon Item','','',1),
			(7,'NOTE0001',1,'note',6,1,1,0,'2026-01-01','2026-01-01','BOOK0001','','',0),
			(8,'NOTE0002',1,'note',6,1,1,0,'2026-01-01','2026-01-01','BOOK0001','','',0),
			(9,'NOTE0003',1,'note',6,1,1,0,'2026-01-01','2026-01-01','BOOK0002','','',0),
			(10,'LEGACY01',1,'computerProgram',0,1,1,0,'2026-01-01','2026-01-01','ZoteroStyle','','',1),
			(11,'NOTE0004',1,'note',10,1,1,0,'2026-01-01','2026-01-01','BOOK0003','','',0)`},
		{SQL: `INSERT INTO attachments(item,parent,link_mode,content_type,path) VALUES
			(2,1,0,'application/pdf','storage:book1.pdf'),
			(4,3,0,'application/pdf','storage:book2.pdf')`},
		{SQL: `INSERT INTO notes(item,parent,title,html) VALUES
			(7,6,'BOOK0001','<div class="zotero-note znv1">BOOK0001
{"readingTime":{"page":448,"data":{"0":600,"85":550}}}</div>'),
			(8,6,'BOOK0001','<div class="zotero-note znv1">BOOK0001
{"readingTime":{"page":448,"data":{"0":10,"21":20}}}</div>'),
			(9,6,'BOOK0002','<div class="zotero-note znv1">BOOK0002
{"readingTime":{"page":4,"data":{"76":300}}}</div>'),
			(11,10,'BOOK0003','<div>{"itemKey":"BOOK0003","pageNum":15,"pageTime":{"0":120,"14":180}}</div>')`},
		{SQL: `INSERT INTO bodies(item,text) VALUES (6,'Addon Item json'), (7,'BOOK0001 readingTime')`},
		{SQL: `INSERT INTO search(rowid,title,creators,body) VALUES (6,'addon item','','json'), (7,'book0001','','readingtime')`},
		{SQL: `INSERT INTO sync_setting(lib,key,json,version,synced) VALUES
			('user:1','lastPageIndex_u_PDF00001','{"value":441,"version":1}',1,1),
			('user:1','lastPageIndex_u_PDF00002','{"value":57,"version":1}',1,1),
			('user:1','lastPageIndex_u_EPUB0001','{"value":"/6/56!/4/1:0","version":1}',1,1)`},
	}
	if err := db.Batch(stmts); err != nil {
		t.Fatal(err)
	}

	if got := CountPendingEtherealNotes(db); got != 4 {
		t.Fatalf("pending notes = %d, want 4", got)
	}

	rep, err := ImportEtherealReadingData(db, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.ReadTimeItems != 3 {
		t.Fatalf("ReadTimeItems = %d, want 3", rep.ReadTimeItems)
	}
	if rep.HiddenNotes != 4 {
		t.Fatalf("HiddenNotes = %d, want 4", rep.HiddenNotes)
	}
	if rep.ProgressItems != 3 {
		t.Fatalf("ProgressItems = %d, want 3", rep.ProgressItems)
	}

	// Verify duplicate notes merged (page 0 -> unit 1: 600 + 10 = 610; page 21 -> unit 22: 20; page 85 -> unit 86: 550)
	d1, ok := db.ReadTimeDetail(2)
	if !ok || d1.Secs != 1180 || d1.Total != 448 || d1.Top != 1 || d1.TopSecs != 610 {
		t.Fatalf("book1 merged read_time = %+v (ok=%v)", d1, ok)
	}

	// Verify dirty page count (page: 4 but unit 77 read) fixed to total=77
	d2, ok := db.ReadTimeDetail(4)
	if !ok || d2.Secs != 300 || d2.Total != 77 || d2.Top != 77 {
		t.Fatalf("book2 dirty total read_time = %+v (ok=%v)", d2, ok)
	}

	// Verify legacy ZoteroStyle note mapped to parent item when no PDF attachment exists
	d3, ok := db.ReadTimeDetail(5)
	if !ok || d3.Secs != 300 || d3.Total != 15 || d3.Top != 15 {
		t.Fatalf("book3 legacy read_time = %+v (ok=%v)", d3, ok)
	}

	// Verify Addon Item hidden from listable & search
	r, err := db.Query(`SELECT listable FROM items WHERE id=6`)
	if err != nil || !r.Next() || r.Int("listable") != 0 {
		t.Fatalf("Addon Item should have listable=0")
	}
	r, err = db.Query(`SELECT count(*) AS n FROM bodies WHERE item IN (6,7)`)
	if err != nil || !r.Next() || r.Int("n") != 0 {
		t.Fatalf("Addon Item bodies should be cleared")
	}

	// Verify lastPageIndex_u_PDF00001 -> view_state + read_progress (442/448 = 99%)
	p1, ok := db.ReadProgressItem(2)
	if !ok || p1.Pos != 442 || p1.Total != 448 || p1.Pct != 99 {
		t.Fatalf("book1 progress = %+v (ok=%v)", p1, ok)
	}
	vs, err := db.Query(`SELECT state FROM view_state WHERE item=2`)
	if err != nil || !vs.Next() || vs.Str("state") != `{"pageIndex":441}` {
		t.Fatalf("book1 view_state unexpected")
	}

	// Verify idempotency: running again must NOT double-count seconds!
	rep2, err := ImportEtherealReadingData(db, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if rep2.ReadTimeItems != 0 || rep2.ProgressItems != 0 {
		t.Fatalf("second run should be idempotent, got %+v", rep2)
	}
	d1Again, _ := db.ReadTimeDetail(2)
	if d1Again.Secs != 1180 {
		t.Fatalf("idempotency broken: secs = %d, want 1180", d1Again.Secs)
	}
}

func TestImportEtherealLocalStorageFileMode(t *testing.T) {
	zotDir := t.TempDir()
	profDir := t.TempDir()
	db, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Exec(`INSERT INTO items(id,key,library,type,parent,version,synced,deleted,added,modified,title,creators_sort,date,listable) VALUES
		(1,'BOOKFILE',1,'book',0,1,1,0,'2026-01-01','2026-01-01','Local JSON Book','','',1)`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(zotDir, "style-data.json"), []byte(`{
		"BOOKFILE": {"readingTime": {"page": 200, "data": {"0": 150, "49": 420}}}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(profDir, "prefs.js"), []byte(`
		user_pref("extensions.zotero.zoterostyle.storage.in", "file");
		user_pref("extensions.zotero.zoterostyle.storage.filename", "style-data");
	`), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := ImportEtherealReadingData(db, zotDir, profDir)
	if err != nil {
		t.Fatal(err)
	}
	if rep.ReadTimeItems != 1 {
		t.Fatalf("ReadTimeItems = %d, want 1", rep.ReadTimeItems)
	}
	d, ok := db.ReadTimeDetail(1)
	if !ok || d.Secs != 570 || d.Total != 200 || d.Top != 50 {
		t.Fatalf("file mode read_time = %+v (ok=%v)", d, ok)
	}
}

func TestProbeProfileRelaysEtherealStylePrefsAndPluginID(t *testing.T) {
	profDir := t.TempDir()
	extDir := filepath.Join(profDir, "extensions")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Build a minimal zoterostyle@polygon.org.xpi
	xpiPath := filepath.Join(extDir, "zoterostyle@polygon.org.xpi")
	zf, err := os.Create(xpiPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`{
		"name": "Ethereal Style",
		"version": "5.9.8",
		"applications": {"zotero": {"id": "zoterostyle@polygon.org"}}
	}`))
	_ = zw.Close()
	_ = zf.Close()

	prefs := `
user_pref("extensions.zotero.zoterostyle.titleColumn.color", "#62B6B7");
user_pref("extensions.zotero.zoterostyle.titleColumn.opacity", "0.65");
user_pref("extensions.zotero.zoterostyle.easyscholar.secretKey", "es_secret_xyz");
user_pref("extensions.zotero.zoterostyle.annotationColors", "[[\"标注\",\"#ffd400\"],[\"重点\",\"#e04097\"]]");
user_pref("extensions.zotero.zoterostyle.viewGroups", "[{\"name\":\"阅读记录\",\"dataKeys\":[\"title\",\"firstCreator\",\"zoterostyle-polygon-org-status\",\"zoterostyle-polygon-org-readTime\"],\"prefs\":{\"title\":{\"dataKey\":\"title\",\"width\":320}}}]");
`
	if err := os.WriteFile(filepath.Join(profDir, "prefs.js"), []byte(prefs), 0o644); err != nil {
		t.Fatal(err)
	}

	sum, err := ProbeProfile(profDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Extensions) != 1 || !sum.Extensions[0].Builtin {
		t.Fatalf("expected zoterostyle@polygon.org classified as builtin, got %+v", sum.Extensions)
	}

	byTarget := map[string]string{}
	for _, p := range sum.MappedPrefs {
		byTarget[p.TargetKey] = p.Value
	}
	if byTarget["reader.readTimeHeatColor"] != "#62b6b7" {
		t.Fatalf("heat color = %q", byTarget["reader.readTimeHeatColor"])
	}
	if byTarget["reader.readTimeHeatOpacity"] != "0.65" {
		t.Fatalf("heat opacity = %q", byTarget["reader.readTimeHeatOpacity"])
	}
	if byTarget["jrank.easyscholarKey"] != "es_secret_xyz" {
		t.Fatalf("easyscholar key = %q", byTarget["jrank.easyscholarKey"])
	}
	colors, err := reader.ParseAnnotColors(byTarget["reader.annotationColors"])
	if err != nil || len(colors) != 2 || colors[1].Name != "重点" || colors[1].Value != "#e04097" {
		t.Fatalf("annot colors = %+v err=%v", colors, err)
	}
	var vg struct {
		Views []struct {
			Name    string             `json:"name"`
			Columns []string           `json:"columns"`
			Widths  map[string]float32 `json:"widths"`
		} `json:"views"`
	}
	if err := json.Unmarshal([]byte(byTarget["table.viewGroups"]), &vg); err != nil || len(vg.Views) != 1 {
		t.Fatalf("view groups = %q err=%v", byTarget["table.viewGroups"], err)
	}
	if vg.Views[0].Name != "阅读记录" || len(vg.Views[0].Columns) != 4 || vg.Views[0].Columns[3] != "readTime" {
		t.Fatalf("mapped view group = %+v", vg.Views[0])
	}
}
