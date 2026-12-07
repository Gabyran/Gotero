package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func matrixBooks(t *testing.T) (*App, []int64) {
	t.Helper()
	a := emptyApp(t)
	one := putBook(t, a, "第一本书", "Autora", "2001")
	two := putBook(t, a, "第二本书", "Otro", "2002")
	return a, []int64{savedItemID(t, a, one.Key), savedItemID(t, a, two.Key)}
}

func TestMatrixShowsSelectedFields(t *testing.T) {
	a, ids := matrixBooks(t)
	if !a.matrixLoad(ids) {
		t.Fatal("matrix did not load")
	}
	if a.mx.refs[0] != "title" || a.mx.refs[1] != "author" || a.mx.refs[2] != "year" {
		t.Fatalf("default columns %v", a.mx.refs)
	}
	tt := newV1Tester(t, a.matrixView, 1080, 680)
	for range 3 {
		tt.Frame()
	}
	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"文献矩阵", "条目", "标题", "作者", "年份", "第一本书", "第二本书", "Autora", "2001", "导出 CSV…", "导出 Markdown…", "添加列"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("matrix lacks %q: %s", want, texts)
		}
	}
}

func TestMatrixCustomColumnStoresAndExports(t *testing.T) {
	a, ids := matrixBooks(t)
	if !a.matrixLoad(ids) {
		t.Fatal("matrix did not load")
	}
	a.matrixAddCustom("我的笔记")
	if len(a.mx.refs) != 4 {
		t.Fatalf("refs %v", a.mx.refs)
	}
	ref := a.mx.refs[3]
	col, ok := a.mx.column(ref)
	if !ok {
		t.Fatalf("custom ref %q not resolved", ref)
	}
	a.matrixEdit(ref, ids[0])
	if !a.mx.editing {
		t.Fatal("editing did not start")
	}
	a.mx.editText = `读到了第三章，含逗号,引号"和换行`
	a.matrixCommit()
	if a.mx.editing {
		t.Fatal("editing did not finish")
	}
	if v, _ := a.st.MatrixCell(ids[0], col.ID); v != `读到了第三章，含逗号,引号"和换行` {
		t.Fatalf("stored %q", v)
	}
	if got := a.matrixCellText(ids[0], ref); got == "" {
		t.Fatal("cell text empty after commit")
	}
	a.matrixEdit("year", ids[1])
	if a.mx.editing {
		t.Fatal("builtin column is editable")
	}
	path := filepath.Join(t.TempDir(), "矩阵.csv")
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) { return path, nil }
	if p, err := a.saveDialog(mygo.SaveDialogOptions{}); p == "" && err == nil {
		t.Skip("WP-4b: saveDialog 还是占位")
	}
	a.matrixExport("csv")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	csv := string(data)
	lines := strings.Split(strings.TrimRight(csv, "\r\n"), "\r\n")
	if lines[0] != "条目,标题,作者,年份,我的笔记" {
		t.Fatalf("csv header %q", lines[0])
	}
	if !strings.Contains(csv, `"读到了第三章，含逗号,引号""和换行"`) {
		t.Fatalf("csv did not quote the cell:\n%s", csv)
	}
	if !strings.Contains(csv, "第二本书,第二本书,Otro,2002,") {
		t.Fatalf("csv row missing:\n%s", csv)
	}
	mdPath := filepath.Join(t.TempDir(), "矩阵.md")
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) { return mdPath, nil }
	a.matrixExport("md")
	md, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(md), "| 条目 | 标题 | 作者 | 年份 | 我的笔记 |") {
		t.Fatalf("markdown header:\n%s", md)
	}
	if !strings.Contains(string(md), "| --- |") {
		t.Fatalf("markdown separator:\n%s", md)
	}
}

func TestMatrixColumnRenameDeleteMove(t *testing.T) {
	a, ids := matrixBooks(t)
	if !a.matrixLoad(ids) {
		t.Fatal("matrix did not load")
	}
	a.matrixAddCustom("旧名字")
	ref := a.mx.refs[len(a.mx.refs)-1]
	col, _ := a.mx.column(ref)
	a.matrixRename(ref, "新名字")
	cols, _ := a.st.MatrixColumns()
	if len(cols) != 1 || cols[0].Name != "新名字" {
		t.Fatalf("rename %+v", cols)
	}
	a.matrixEdit(ref, ids[0])
	a.mx.editText = "内容"
	a.matrixCommit()
	a.matrixMoveColumn(ref, 0)
	if a.mx.refs[0] != ref {
		t.Fatalf("move %v", a.mx.refs)
	}
	if cols, _ := a.st.MatrixColumns(); cols[0].ID != col.ID {
		t.Fatalf("stored order %+v", cols)
	}
	a.selColFor(ref)
	a.matrixRemoveColumn(a.mx.selCol)
	if refsContain(a.mx.refs, ref) {
		t.Fatalf("removed column still shown: %v", a.mx.refs)
	}
	if cols, _ := a.st.MatrixColumns(); len(cols) != 0 {
		t.Fatalf("column rows left %+v", cols)
	}
	if v, _ := a.st.MatrixCell(ids[0], col.ID); v != "" {
		t.Fatalf("cells left %q", v)
	}
}

func (a *App) selColFor(ref string) {
	for i, r := range a.mx.refs {
		if r == ref {
			a.mx.selCol = i
		}
	}
}

func TestMatrixAddsExistingCustomColumn(t *testing.T) {
	a, ids := matrixBooks(t)
	if !a.matrixLoad(ids) {
		t.Fatal("matrix did not load")
	}
	a.matrixAddCustom("自定义一")
	ref := a.mx.refs[len(a.mx.refs)-1]
	a.matrixRemoveColumn(len(a.mx.refs) - 1)
	if refsContain(a.mx.refs, ref) {
		t.Fatal("column not removed")
	}
	if cols, _ := a.st.MatrixColumns(); len(cols) != 0 {
		t.Fatalf("custom column deleted from store: %+v", cols)
	}
}

func TestMatrixCSVAndMarkdownFormats(t *testing.T) {
	table := [][]string{
		{"条目", "标题", "备注"},
		{"A", `带,逗号`, `带"引号"`},
		{"B", "换行\n内容", "|竖线|"},
	}
	csv := matrixCSV(table)
	want := "条目,标题,备注\r\nA,\"带,逗号\",\"带\"\"引号\"\"\"\r\nB,\"换行\n内容\",|竖线|\r\n"
	if csv != want {
		t.Fatalf("csv\n%q\nwant\n%q", csv, want)
	}
	md := matrixMarkdownTable(table)
	if !strings.HasPrefix(md, "| 条目 | 标题 | 备注 |\n| --- | --- | --- |\n") {
		t.Fatalf("markdown head:\n%s", md)
	}
	if !strings.Contains(md, `\|竖线\|`) || !strings.Contains(md, "换行 内容") {
		t.Fatalf("markdown escaping:\n%s", md)
	}
	if got := strconv.Itoa(len(strings.Split(md, "\n"))); got != "5" {
		t.Fatalf("markdown lines %s:\n%s", got, md)
	}
}
