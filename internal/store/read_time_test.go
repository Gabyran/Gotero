package store

import "testing"

func seedReadTimeItem(t *testing.T, st *Store, key, typ string, parent int64) int64 {
	t.Helper()
	id := libItem(t, st, key, typ, key, parent, 1)
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(?,0,0,'application/pdf','storage:x.pdf')`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAddReadTimeSumsUnitsAndDays(t *testing.T) {
	st, _ := libStore(t)
	id := seedReadTimeItem(t, st, "ATTPDF001", "attachment", 0)

	add := func(day string, unit, secs int) {
		t.Helper()
		if err := st.AddReadTime(ReadTimeWrite{Item: id, Kind: ReadTimeKindPDF, Unit: unit, Total: 400, Day: day, Secs: secs}); err != nil {
			t.Fatal(err)
		}
	}
	add("2024-05-01", 10, 20)
	add("2024-05-01", 10, 15)
	add("2024-05-02", 10, 5)
	add("2024-05-01", 11, 60)

	d, ok := st.ReadTimeDetail(id)
	if !ok {
		t.Fatal("no detail")
	}
	if d.Secs != 100 || d.Top != 11 || d.TopSecs != 60 || d.Total != 400 || d.Kind != ReadTimeKindPDF {
		t.Fatalf("detail %+v", d)
	}
	if len(d.Units) != 2 || d.Units[0].Unit != 10 || d.Units[0].Secs != 40 || d.Units[1].Unit != 11 {
		t.Fatalf("units %+v", d.Units)
	}
	if d.Parent != 0 {
		t.Fatalf("parent %d", d.Parent)
	}
	if err := st.AddReadTime(ReadTimeWrite{Item: 0, Kind: ReadTimeKindPDF, Unit: 1, Secs: 30}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddReadTime(ReadTimeWrite{Item: id, Kind: ReadTimeKindPDF, Unit: 1, Secs: 0}); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.ReadTimeTotal(); n != 1 {
		t.Fatalf("items with time %d", n)
	}
}

func TestReadTimeDetailManyMergesAttachments(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	first := seedReadTimeItem(t, st, "ATTPDF001", "attachment", parent)
	second := seedReadTimeItem(t, st, "ATTEPB001", "attachment", parent)
	if err := st.AddReadTime(ReadTimeWrite{Item: first, Kind: ReadTimeKindPDF, Unit: 3, Total: 100, Day: "2024-05-01", Secs: 90}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddReadTime(ReadTimeWrite{Item: second, Kind: ReadTimeKindChapter, Unit: 2, Total: 12, Day: "2024-05-01", Secs: 30}); err != nil {
		t.Fatal(err)
	}
	d, ok := st.ReadTimeDetailMany([]int64{parent, first, second})
	if !ok {
		t.Fatal("no merged detail")
	}
	if d.Secs != 120 || d.Kind != ReadTimeKindPDF || d.Top != 3 || d.Total != 100 {
		t.Fatalf("merged %+v", d)
	}
	if _, ok := st.ReadTimeDetail(parent); ok {
		t.Fatal("the parent item has read time of its own")
	}
}

func TestReadTimeBatchBucketsByKind(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	pdf := seedReadTimeItem(t, st, "ATTPDF001", "attachment", parent)
	other := libItem(t, st, "ITEMBOOK2", "book", "另一本", 0, 1)
	quiet := seedReadTimeItem(t, st, "ATTPDF002", "attachment", other)
	for page := 1; page <= 40; page++ {
		secs := 1
		if page > 30 {
			secs = 10
		}
		if err := st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: page, Total: 40, Day: "2024-05-01", Secs: secs}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddReadTime(ReadTimeWrite{Item: quiet, Kind: ReadTimeKindPDF, Unit: 1, Total: 4, Day: "2024-05-01", Secs: 12}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.ReadTimeBatch([]int64{parent, other, pdf, quiet}, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	byItem := map[int64]ReadTimeHeat{}
	for _, r := range rows {
		byItem[r.Item] = r
	}
	got, ok := byItem[pdf]
	if !ok || got.Parent != parent || got.Units != 40 || got.Secs != 130 || got.Total != 40 || got.Span != 40 || got.Peak != 10 {
		t.Fatalf("pdf heat %+v", got)
	}
	if len(got.Buckets) != 4 || got.Buckets[0] != 1 {
		t.Fatalf("buckets %v", got.Buckets)
	}
	if got.Buckets[3] != 10 {
		t.Fatalf("last bucket %v", got.Buckets)
	}
	if small := byItem[quiet]; len(small.Buckets) != 4 || small.Buckets[0] != 12 || small.Buckets[3] != 0 {
		t.Fatalf("quiet buckets %v", small.Buckets)
	}
}

func TestReadTimeBatchUsesTotalSpanNotMaxUnit(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK9", "book", "长书", 0, 1)
	pdf := seedReadTimeItem(t, st, "ATTPDF009", "attachment", parent)
	for page := 1; page <= 77; page++ {
		if err := st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: page, Total: 324, Day: "2026-12-01", Secs: 60}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.ReadTimeBatch([]int64{parent, pdf}, 100)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	got := rows[0]
	if got.Span != 324 || len(got.Buckets) != 100 {
		t.Fatalf("span=%d buckets=%d", got.Span, len(got.Buckets))
	}
	// Front 24% should be populated; right 70% must remain completely empty.
	for i := 30; i < len(got.Buckets); i++ {
		if got.Buckets[i] != 0 {
			t.Fatalf("bucket[%d] = %d, want 0 for unread tail", i, got.Buckets[i])
		}
	}
}

func TestReadTimeBatchShortDocNoGaps(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMART15", "journalArticle", "短论文", 0, 1)
	pdf := seedReadTimeItem(t, st, "ATTPDF015", "attachment", parent)
	for page := 1; page <= 15; page++ {
		if err := st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: page, Total: 15, Day: "2026-12-01", Secs: 120}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.ReadTimeBatch([]int64{parent, pdf}, 120)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	got := rows[0]
	if len(got.Buckets) != 15 {
		t.Fatalf("want 15 buckets (1 per page), got %d", len(got.Buckets))
	}
	for i, secs := range got.Buckets {
		if secs != 120 {
			t.Fatalf("bucket[%d] = %d, want 120 (no artificial gaps)", i, secs)
		}
	}
}

func TestReadTimeBatchMultiDayPeakAndDirtyTotal(t *testing.T) {
	st, _ := libStore(t)
	pdf := seedReadTimeItem(t, st, "ATTPDF099", "attachment", 0)
	_ = st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: 5, Total: 4, Day: "2026-12-01", Secs: 100})
	_ = st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: 5, Total: 4, Day: "2026-12-02", Secs: 250})
	_ = st.AddReadTime(ReadTimeWrite{Item: pdf, Kind: ReadTimeKindPDF, Unit: 10, Total: 4, Day: "2026-12-02", Secs: 50})
	rows, err := st.ReadTimeBatch([]int64{pdf}, 120)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	got := rows[0]
	if got.Span != 10 || got.Peak != 350 || len(got.Buckets) != 10 || got.Buckets[4] != 350 || got.Buckets[9] != 50 {
		t.Fatalf("unexpected %+v", got)
	}
}

func TestClearReadTimeByItemAndAll(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	other := libItem(t, st, "ITEMBOOK2", "book", "另一本", 0, 1)
	att1 := seedReadTimeItem(t, st, "ATTPDF001", "attachment", parent)
	att2 := seedReadTimeItem(t, st, "ATTPDF002", "attachment", other)
	for _, id := range []int64{att1, att2} {
		if err := st.AddReadTime(ReadTimeWrite{Item: id, Kind: ReadTimeKindPDF, Unit: 1, Total: 10, Day: "2024-05-01", Secs: 30}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := st.ClearReadTime([]int64{parent})
	if err != nil || n != 1 {
		t.Fatalf("clear %d %v", n, err)
	}
	if _, ok := st.ReadTimeDetail(att1); ok {
		t.Fatal("the attachment kept its time")
	}
	if _, ok := st.ReadTimeDetail(att2); !ok {
		t.Fatal("cleared another item")
	}
	n, err = st.ClearAllReadTime()
	if err != nil || n != 1 {
		t.Fatalf("clear all %d %v", n, err)
	}
	if _, ok := st.ReadTimeDetail(att2); ok {
		t.Fatal("clear all left rows")
	}
}

func TestEmptyTrashDropsReadTime(t *testing.T) {
	st, _ := libStore(t)
	parent := libItem(t, st, "ITEMBOOK1", "book", "书", 0, 1)
	att := seedReadTimeItem(t, st, "ATTPDF001", "attachment", parent)
	if err := st.AddReadTime(ReadTimeWrite{Item: att, Kind: ReadTimeKindPDF, Unit: 7, Total: 20, Day: "2024-05-01", Secs: 45}); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`UPDATE items SET deleted=1 WHERE id IN (?,?)`, parent, att); err != nil {
		t.Fatal(err)
	}
	if err := st.EmptyTrash(); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.ReadTimeDetail(att); ok {
		t.Fatal("read time outlived the emptied trash")
	}
}
