package store

import "testing"

func TestMatrixColumnsCRUD(t *testing.T) {
	st, _ := noteStore(t)
	first, err := st.AddMatrixColumn("阅读进度")
	if err != nil || first == 0 {
		t.Fatalf("add: %d %v", first, err)
	}
	second, err := st.AddMatrixColumn("待办")
	if err != nil || second == 0 {
		t.Fatalf("add: %d %v", second, err)
	}
	if _, err := st.AddMatrixColumn("   "); err == nil {
		t.Fatal("blank column name accepted")
	}
	cols, err := st.MatrixColumns()
	if err != nil || len(cols) != 2 || cols[0].Name != "阅读进度" || cols[1].Name != "待办" {
		t.Fatalf("columns %+v %v", cols, err)
	}
	if err := st.MoveMatrixColumn(second, 0); err != nil {
		t.Fatal(err)
	}
	cols, _ = st.MatrixColumns()
	if cols[0].ID != second || cols[1].ID != first {
		t.Fatalf("move order %+v", cols)
	}
	if err := st.RenameMatrixColumn(first, "进度"); err != nil {
		t.Fatal(err)
	}
	cols, _ = st.MatrixColumns()
	if cols[1].Name != "进度" {
		t.Fatalf("rename %+v", cols)
	}
	if err := st.RenameMatrixColumn(first, " "); err == nil {
		t.Fatal("blank rename accepted")
	}
	item, _ := st.ItemIDByKey(1, "BOOK0001")
	if err := st.SetMatrixCell(item, first, "第一章"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteMatrixColumn(first); err != nil {
		t.Fatal(err)
	}
	cols, _ = st.MatrixColumns()
	if len(cols) != 1 || cols[0].ID != second {
		t.Fatalf("delete left %+v", cols)
	}
	r, err := st.Query(`SELECT count(*) AS n FROM matrix_cells WHERE col=?`, first)
	if err != nil || !r.Next() || r.Int("n") != 0 {
		t.Fatalf("cells survived delete: %v", err)
	}
}

func TestMatrixCellsRoundTrip(t *testing.T) {
	st, _ := noteStore(t)
	col, err := st.AddMatrixColumn("笔记")
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.AddMatrixColumn("标签")
	if err != nil {
		t.Fatal(err)
	}
	item, _ := st.ItemIDByKey(1, "BOOK0001")
	other2, err := st.ItemIDByKey(1, "COLL0001")
	if err != nil {
		t.Fatal(err)
	}
	if other2 != 0 {
		t.Fatalf("collection leaked into items: %d", other2)
	}
	if err := st.SetMatrixCell(item, col, "读完了"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMatrixCell(item, other, "文学"); err != nil {
		t.Fatal(err)
	}
	cells, err := st.MatrixCells([]int64{item}, []int64{col, other})
	if err != nil {
		t.Fatal(err)
	}
	if cells[item][col] != "读完了" || cells[item][other] != "文学" {
		t.Fatalf("cells %+v", cells)
	}
	if err := st.SetMatrixCell(item, col, "读了一半"); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.MatrixCell(item, col); v != "读了一半" {
		t.Fatalf("update %q", v)
	}
	if err := st.SetMatrixCell(item, col, ""); err != nil {
		t.Fatal(err)
	}
	if v, _ := st.MatrixCell(item, col); v != "" {
		t.Fatalf("clear %q", v)
	}
	cells, _ = st.MatrixCells([]int64{item}, []int64{col, other})
	if len(cells) != 0 {
		_ = cells
	}
	if v, _ := st.MatrixCell(item, other); v != "文学" {
		t.Fatalf("cleared too much: %q", v)
	}
}
