package store

import (
	"path/filepath"
	"testing"
)

func seedPDFProgress(t *testing.T, st *Store, key, state string, pages int) int64 {
	t.Helper()
	id := libItem(t, st, key, "attachment", key, 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/pdf','storage:x.pdf')`, id); err != nil {
		t.Fatal(err)
	}
	if state != "" {
		if err := st.Exec(`INSERT INTO view_state(item, state) VALUES(?,?)`, id, state); err != nil {
			t.Fatal(err)
		}
	}
	if pages > 0 {
		if err := st.Exec(`INSERT INTO fulltext_doc(item, version, total_pages) VALUES(?,1,?)`, id, pages); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestSaveReadProgressKeepsFurthest(t *testing.T) {
	st, _ := libStore(t)
	id := seedPDFProgress(t, st, "ATTPDF001", "", 0)

	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 200, 400); !ok {
		t.Fatal("first save rejected")
	}
	got, ok := st.ReadProgressItem(id)
	if !ok || got.Pos != 200 || got.Total != 400 || got.Pct != 50 {
		t.Fatalf("progress %+v", got)
	}
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 50, 400); !ok {
		t.Fatal("second save rejected")
	}
	got, _ = st.ReadProgressItem(id)
	if got.Pos != 200 || got.Pct != 50 {
		t.Fatalf("progress went back: %+v", got)
	}
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 400, 400); !ok {
		t.Fatal("third save rejected")
	}
	got, _ = st.ReadProgressItem(id)
	if got.Pos != 400 || got.Pct != 100 {
		t.Fatalf("progress did not grow: %+v", got)
	}
}

func TestSaveReadProgressIgnoresUnknownAttachment(t *testing.T) {
	st, _ := libStore(t)
	if _, ok := st.SaveReadProgress("NOPE0000", ReadKindPDF, 3, 10); ok {
		t.Fatal("saved progress for a missing item")
	}
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 0, 10); ok {
		t.Fatal("saved zero progress")
	}
}

func TestReadProgressBatchGroupsChildren(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	first := libItem(t, st, "ATTPDF001", "attachment", "a.pdf", parent, 1)
	second := libItem(t, st, "ATTEPB001", "attachment", "b.epub", parent, 1)
	for _, row := range [][2]any{{first, "a.pdf"}, {second, "b.epub"}} {
		if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,?,0,'application/pdf','storage:x')`, row[0], parent); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 10, 100); !ok {
		t.Fatal("save failed")
	}
	if _, ok := st.SaveReadProgress("ATTEPB001", ReadKindFlow, 800, 1000); !ok {
		t.Fatal("save failed")
	}
	rows, err := st.ReadProgressBatch([]int64{parent})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	best := 0
	for _, r := range rows {
		if r.Parent != parent {
			t.Fatalf("parent %d", r.Parent)
		}
		if r.Pct > best {
			best = r.Pct
		}
	}
	if best != 80 {
		t.Fatalf("best %d", best)
	}
}

func TestMarkAndClearReadProgress(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	other := libItem(t, st, "ITEMBOOK2", "book", "另一本", 0, 1)
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 10, 100); ok {
		t.Fatal("saved progress for a missing attachment")
	}
	att1 := libItem(t, st, "ATTPDF001", "attachment", "a.pdf", parent, 1)
	att2 := libItem(t, st, "ATTPDF002", "attachment", "b.pdf", other, 1)
	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 10, 100); !ok {
		t.Fatal("save failed")
	}
	n, err := st.MarkReadProgress([]int64{parent, other})
	if err != nil || n != 2 {
		t.Fatalf("mark %d %v", n, err)
	}
	for _, id := range []int64{att1, att2} {
		p, ok := st.ReadProgressItem(id)
		if !ok || p.Pct != 100 {
			t.Fatalf("item %d progress %+v", id, p)
		}
	}
	if p, _ := st.ReadProgressItem(att1); p.Pos != 100 || p.Total != 100 {
		t.Fatalf("pos %d total %d", p.Pos, p.Total)
	}
	n, err = st.ClearReadProgress([]int64{parent})
	if err != nil || n != 1 {
		t.Fatalf("clear %d %v", n, err)
	}
	if _, ok := st.ReadProgressItem(att1); ok {
		t.Fatal("progress left after clear")
	}
	if _, ok := st.ReadProgressItem(att2); !ok {
		t.Fatal("cleared progress of another item")
	}
}

func TestBackfillReadProgress(t *testing.T) {
	st, _ := libStore(t)
	known := seedPDFProgress(t, st, "ATTPDF001", `{"pageIndex":41,"scale":1}`, 412)
	unknown := seedPDFProgress(t, st, "ATTPDF002", `{"pageIndex":3,"scale":1}`, 0)
	flow := libItem(t, st, "ATTEPB001", "attachment", "b.epub", 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/epub+zip','storage:b.epub')`, flow); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO view_state(item, state) VALUES(?,'{"chapter":3,"block":1,"offset":0}')`, flow); err != nil {
		t.Fatal(err)
	}
	flowPct := libItem(t, st, "ATTEPB002", "attachment", "c.epub", 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/epub+zip','storage:c.epub')`, flowPct); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO view_state(item, state) VALUES(?,'{"chapter":1,"block":0,"offset":0,"pct":50}')`, flowPct); err != nil {
		t.Fatal(err)
	}
	snapPct := libItem(t, st, "ATTSNAP2", "attachment", "d.html", 0, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'text/html','storage:d.html')`, snapPct); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO view_state(item, state) VALUES(?,'{"block":2,"pct":25}')`, snapPct); err != nil {
		t.Fatal(err)
	}

	n, err := st.BackfillReadProgress()
	if err != nil || n != 3 {
		t.Fatalf("backfill %d %v", n, err)
	}
	got, ok := st.ReadProgressItem(known)
	if !ok || got.Pos != 42 || got.Total != 412 {
		t.Fatalf("backfilled %+v", got)
	}
	if got.Pct != 10 {
		t.Fatalf("pct %d", got.Pct)
	}
	if _, ok := st.ReadProgressItem(unknown); ok {
		t.Fatal("backfilled without a page count")
	}
	if _, ok := st.ReadProgressItem(flow); ok {
		t.Fatal("backfilled an epub without progress info")
	}
	if got, _ := st.ReadProgressItem(flowPct); got.Pct != 50 || got.Kind != ReadKindFlow || got.Total != readProgressTotal {
		t.Fatalf("epub backfill %+v", got)
	}
	if got, _ := st.ReadProgressItem(snapPct); got.Pct != 25 || got.Kind != ReadKindFlow {
		t.Fatalf("snapshot backfill %+v", got)
	}

	if _, ok := st.SaveReadProgress("ATTPDF001", ReadKindPDF, 200, 412); !ok {
		t.Fatal("save failed")
	}
	if _, err := st.BackfillReadProgress(); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ReadProgressItem(known); got.Pos != 200 {
		t.Fatalf("backfill overwrote progress: %+v", got)
	}
}

func BenchmarkReadProgressBatch10000(b *testing.B) {
	path := filepath.Join(b.TempDir(), "gotero.db")
	st, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		b.Fatal(err)
	}
	const n = 10000
	stmts := make([]Stmt, 0, n*4)
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		itemKey := "ITEM" + pad4(i)
		attKey := "ATT0" + pad4(i)
		id := int64(i + 1)
		ids = append(ids, id)
		stmts = append(stmts,
			Stmt{SQL: `INSERT INTO items(id, key, library, type, parent, version, synced, deleted, added, modified, title, creators_sort, date, listable)
				VALUES(?,?,1,'book',0,1,1,0,'2024-01-01 00:00:00','2024-01-01 00:00:00','书','','',1)`, Args: []any{id, itemKey}},
			Stmt{SQL: `INSERT INTO items(id, key, library, type, parent, version, synced, deleted, added, modified, title, creators_sort, date, listable)
				VALUES(?,?,1,'attachment',?,1,1,0,'2024-01-01 00:00:00','2024-01-01 00:00:00','a.pdf','','',0)`, Args: []any{id + n, attKey, id}},
			Stmt{SQL: `INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,?,0,'application/pdf','storage:x.pdf')`, Args: []any{id + n, id}},
			Stmt{SQL: `INSERT INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,'pdf',?,?,400,0)`, Args: []any{id + n, i % 100, (i % 100) * 4}},
		)
	}
	if err := st.Batch(stmts); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := st.ReadProgressBatch(ids)
		if err != nil {
			b.Fatal(err)
		}
		if len(rows) != n {
			b.Fatalf("rows %d", len(rows))
		}
	}
}

func pad4(i int) string {
	s := []byte{'0', '0', '0', '0'}
	for k := 3; k >= 0 && i > 0; k-- {
		s[k] = byte('0' + i%10)
		i /= 10
	}
	return string(s)
}

func TestEmptyTrashClearsReadProgress(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK9", "book", "要删的书", 0, 1)
	child := libItem(t, st, "ATTPDF009", "attachment", "a.pdf", parent, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,?,0,'application/pdf','storage:a.pdf')`, child, parent); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.SaveReadProgress("ATTPDF009", ReadKindPDF, 10, 100); !ok {
		t.Fatal("save failed")
	}
	if err := st.Exec(`UPDATE items SET deleted=1 WHERE id=?`, parent); err != nil {
		t.Fatal(err)
	}
	if err := st.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	r, err := st.Query(`SELECT count(*) AS n FROM read_progress WHERE item IN (?,?)`, parent, child)
	if err != nil {
		t.Fatal(err)
	}
	if r.Next() && r.Int("n") != 0 {
		t.Fatalf("read_progress rows left = %d", r.Int("n"))
	}
}
