//go:build mygo_v0_pending

package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/xpi"
)

func xcolsDefs() []xpi.ColumnInfo {
	return []xpi.ColumnInfo{
		{PluginID: "score@test", PluginName: "打分", DataKey: "score", Label: "分数", Width: 88},
		{PluginID: "other@test", PluginName: "别的", DataKey: "extra", Label: "", Width: 0},
	}
}

func xcolsPluginID(d xpi.ColumnInfo) string {
	return xcolsColumnID(d.PluginID, d.DataKey)
}

type xcolsFetcher struct {
	mu   sync.Mutex
	cols []string
	bat  [][]int64
	err  error
}

func (f *xcolsFetcher) value(id int64) string {
	return fmt.Sprintf("V%d", id)
}

func (f *xcolsFetcher) get(ctx context.Context, pluginID, dataKey string, ids []int64) (map[int64]string, error) {
	f.mu.Lock()
	f.cols = append(f.cols, xcolsColumnID(pluginID, dataKey))
	f.bat = append(f.bat, append([]int64(nil), ids...))
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = f.value(id)
	}
	return out, nil
}

func (f *xcolsFetcher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bat)
}

func (f *xcolsFetcher) batch(i int) []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.bat) {
		return nil
	}
	return append([]int64(nil), f.bat[i]...)
}

func (f *xcolsFetcher) column(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i < 0 || i >= len(f.cols) {
		return ""
	}
	return f.cols[i]
}

func xcolsPrefIDs(t *testing.T, a *App) []string {
	t.Helper()
	raw := strings.TrimSpace(a.st.Pref(colsPref, ""))
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

func TestXPIColumnDefs(t *testing.T) {
	a := &App{}
	a.xpiCols.defs = xcolsDefs()
	all := a.allColumnDefs()
	if len(all) != len(libColumnDefs)+2 {
		t.Fatalf("defs = %d, want %d", len(all), len(libColumnDefs)+2)
	}
	if all[0].ID != libColumnDefs[0].ID {
		t.Fatalf("builtin column moved: %+v", all[0])
	}
	c := all[len(libColumnDefs)]
	if c.ID != "xpi:score@test:score" {
		t.Errorf("id = %q", c.ID)
	}
	if c.Title != "分数" || c.Label != "分数" || c.Field != "score" {
		t.Errorf("labels = %+v", c)
	}
	if c.Width != 88 || c.MinWidth != 50 {
		t.Errorf("width = %v min %v", c.Width, c.MinWidth)
	}
	if c.Sortable || c.Kind != "plugin" || c.Fixed {
		t.Errorf("traits = %+v", c)
	}
	d := all[len(libColumnDefs)+1]
	if d.Title != "extra" || d.Label != "extra" {
		t.Errorf("empty label = %+v", d)
	}
	if d.Width != 120 {
		t.Errorf("default width = %v", d.Width)
	}
	if got, ok := a.columnByID("xpi:score@test:score"); !ok || got.ID != c.ID {
		t.Errorf("columnByID = %+v %v", got, ok)
	}
	if _, ok := columnByID("xpi:score@test:score"); ok {
		t.Error("package columnByID must stay builtin only")
	}
}

func TestXPIColumnDefaultHidden(t *testing.T) {
	f := newLibFixture(t)
	f.a.xpiCols.defs = xcolsDefs()
	f.a.tblCols = f.a.visibleColumns()
	for _, c := range f.a.tblCols {
		if c.Kind == "plugin" {
			t.Fatalf("plugin column shown by default: %+v", c)
		}
	}
	f.a.saveColumns()
	for _, id := range xcolsPrefIDs(t, f.a) {
		if strings.HasPrefix(id, xcolsPrefix) {
			t.Fatalf("plugin column saved while hidden: %q", id)
		}
	}
	f.a.toggleColumn(xcolsPluginID(xcolsDefs()[0]))
	f.a.tblCols = f.a.visibleColumns()
	if f.a.tblCols[len(f.a.tblCols)-1].ID != "xpi:score@test:score" {
		t.Fatalf("column not enabled: %+v", f.a.tblCols)
	}
}

func TestXPISaveColumnsKeepsUnloaded(t *testing.T) {
	f := newLibFixture(t)
	f.a.colOn["xpi:gone@test:field"] = true
	f.a.saveColumns()
	if !xcolsHasID(xcolsPrefIDs(t, f.a), "xpi:gone@test:field") {
		t.Fatalf("pref dropped unloaded plugin column: %v", xcolsPrefIDs(t, f.a))
	}
	f.a.toggleColumn("date")
	f.a.saveColumns()
	if !xcolsHasID(xcolsPrefIDs(t, f.a), "xpi:gone@test:field") {
		t.Fatalf("pref dropped plugin column after toggle: %v", xcolsPrefIDs(t, f.a))
	}
	f.a.loadColumns()
	if !f.a.columnVisible("xpi:gone@test:field") {
		t.Fatal("plugin column not restored from prefs")
	}
	f.a.xpiCols.defs = []xpi.ColumnInfo{{PluginID: "gone@test", PluginName: "回来", DataKey: "field", Label: "字段"}}
	f.a.tblCols = f.a.visibleColumns()
	if !slices.ContainsFunc(f.a.tblCols, func(c libColumn) bool { return c.ID == "xpi:gone@test:field" }) {
		t.Fatalf("restored column not shown: %+v", f.a.tblCols)
	}
}

func xcolsHasID(ids []string, want string) bool {
	for _, id := range ids {
		if strings.TrimSpace(id) == want {
			return true
		}
	}
	return false
}

func xcolsWriteXPI(t *testing.T, path, id, name, bootstrap string) {
	t.Helper()
	mf := map[string]any{
		"name":    name,
		"version": "1.0",
		"applications": map[string]any{
			"zotero": map[string]any{"id": id, "version": "1.0"},
		},
	}
	raw, err := json.Marshal(mf)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create xpi: %v", err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range []struct{ name, body string }{
		{"manifest.json", string(raw)},
		{"bootstrap.js", bootstrap},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", entry.name, err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatalf("zip write %s: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

type xcolsLibrary struct{}

func (xcolsLibrary) Item(int64) (*xpi.ItemData, bool) { return nil, false }
func (xcolsLibrary) ItemIDs() []int64                 { return nil }
func (xcolsLibrary) SaveItem(*xpi.ItemData) error     { return nil }
func xcolsXPIDeadline() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}
func TestXPIPendingFetchOnlyQueued(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	col := "xpi:score@test:score"
	a.xpiCols.defs = xcolsDefs()
	a.xpiCols.vals = map[string]map[int64]string{col: {7: "旧值"}}
	fet := &xcolsFetcher{}
	a.xpiCols.fetch = fet.get
	a.xcolsQueue(col, 3)
	a.xcolsQueue(col, 4)
	a.xcolsQueue(col, 4)
	a.xcolsQueue(col, 7)
	a.settle()
	if fet.count() != 1 {
		t.Fatalf("fetches = %d, want 1", fet.count())
	}
	if got := fet.batch(0); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("fetched ids = %v, want [3 4]", got)
	}
	if fet.column(0) != col {
		t.Errorf("fetched column = %q", fet.column(0))
	}
	if v, ok := a.xcolsValue(col, 3); !ok || v != "V3" {
		t.Errorf("value 3 = %q %v", v, ok)
	}
	if v, ok := a.xcolsValue(col, 7); !ok || v != "旧值" {
		t.Errorf("cached value overwritten: %q %v", v, ok)
	}
}

func TestXPIFetchBatchLimit(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	col := "xpi:score@test:score"
	a.xpiCols.defs = xcolsDefs()
	fet := &xcolsFetcher{}
	a.xpiCols.fetch = fet.get
	for i := 1; i <= 205; i++ {
		a.xcolsQueue(col, int64(i))
	}
	a.settle()
	if fet.count() != 2 {
		t.Fatalf("fetches = %d, want 2", fet.count())
	}
	total := 0
	for i := 0; i < fet.count(); i++ {
		batch := fet.batch(i)
		if len(batch) > xcolsBatch {
			t.Fatalf("batch too big: %d", len(batch))
		}
		total += len(batch)
	}
	if total != 205 {
		t.Fatalf("fetched %d ids, want 205", total)
	}
}

func TestXPIPluginCellCaches(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	defs := xcolsDefs()
	a.xpiCols.defs = defs
	col := xcolsPluginID(defs[0])
	a.colOn = map[string]bool{col: true}
	a.tblCols = a.visibleColumns()
	fet := &xcolsFetcher{}
	a.xpiCols.fetch = fet.get
	f.tt.Frame()
	a.settle()
	f.tt.Frame()
	id := a.items[0].ID
	want := fet.value(id)
	if !f.tt.HasText(want) {
		t.Fatalf("plugin value %q not drawn: %v", want, f.tt.Texts())
	}
	n := fet.count()
	f.tt.Frame()
	a.settle()
	f.tt.Frame()
	if fet.count() != n {
		t.Fatalf("cached cell fetched again: %d -> %d", n, fet.count())
	}
	a.invalidatePluginValues([]int64{id})
	f.tt.Frame()
	a.settle()
	f.tt.Frame()
	if fet.count() <= n {
		t.Fatalf("invalidate did not refetch: %d", fet.count())
	}
	if !f.tt.HasText(want) {
		t.Fatalf("value %q missing after invalidate: %v", want, f.tt.Texts())
	}
	a.invalidatePluginValues(nil)
	if _, ok := a.xcolsValue(col, id); ok {
		t.Fatal("invalidate all kept values")
	}
}

func TestXPIHeaderMenuDuplicateLabel(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.xpiCols.defs = []xpi.ColumnInfo{
		{PluginID: "dup@test", PluginName: "插件甲", DataKey: "d", Label: "日期"},
		{PluginID: "dup@test", PluginName: "插件甲", DataKey: "u", Label: "独家"},
	}
	f.tt.Frame()
	if err := f.tt.RightClick("日期"); err != nil {
		t.Fatalf("right click header: %v", err)
	}
	menu := f.tt.Menu()
	first := "日期（插件甲）"
	at := slices.Index(menu, first)
	if at <= 0 || at >= len(menu) {
		t.Fatalf("menu = %v", menu)
	}
	if menu[at-1] != "-" {
		t.Fatalf("no separator before plugin columns: %v", menu)
	}
	if !slices.Contains(menu, "独家") {
		t.Fatalf("plugin column missing: %v", menu)
	}
	a.xpiCols.defs = nil
	f.tt.Frame()
	if err := f.tt.RightClick("日期"); err != nil {
		t.Fatalf("right click header: %v", err)
	}
	menu = f.tt.Menu()
	if slices.Contains(menu, first) || slices.Contains(menu, "独家") {
		t.Fatalf("plugin columns still listed: %v", menu)
	}
}

func TestXPIRefreshClearsWithoutManager(t *testing.T) {
	a := &App{colOn: map[string]bool{"xpi:score@test:score": true}}
	a.xpiCols.defs = xcolsDefs()
	a.xpiCols.vals = map[string]map[int64]string{"xpi:score@test:score": {1: "V1"}}
	a.tblCols = a.visibleColumns()
	if len(a.tblCols) != 2 {
		t.Fatalf("tblCols = %d, want 2", len(a.tblCols))
	}
	a.refreshPluginColumns()
	if len(a.xpiCols.defs) != 0 || a.xpiCols.vals != nil {
		t.Fatalf("state = %+v", a.xpiCols)
	}
	if len(a.tblCols) != 1 || a.tblCols[0].ID != "title" {
		t.Fatalf("tblCols = %+v", a.tblCols)
	}
}

func TestXPIRefreshWithPlugin(t *testing.T) {
	m, err := xpi.NewManager(t.TempDir(), xcolsLibrary{})
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := xcolsXPIDeadline()
		defer cancel()
		m.Close(ctx)
	})
	src := filepath.Join(t.TempDir(), "cols.xpi")
	xcolsWriteXPI(t, src, "cols@test", "列插件", `
function startup() {
  Zotero.ItemTreeManager.registerColumn({ dataKey: "score", label: "插件分数", width: 99,
    dataProvider: function (item) { return "S" + item.id; } });
}
`)
	ctx, cancel := xcolsXPIDeadline()
	defer cancel()
	if _, err := m.Install(ctx, src); err != nil {
		t.Fatalf("install: %v", err)
	}
	a := &App{xpi: m}
	a.refreshPluginColumns()
	a.settle()
	if len(a.xpiCols.defs) != 1 {
		t.Fatalf("defs = %+v", a.xpiCols.defs)
	}
	d := a.xpiCols.defs[0]
	if d.Label != "插件分数" || d.PluginName != "列插件" || d.DataKey != "score" || d.Width != 99 {
		t.Fatalf("def = %+v", d)
	}
	if _, ok := a.columnByID("xpi:cols@test:score"); !ok {
		t.Fatal("column not listed")
	}
	if err := m.Uninstall(ctx, "cols@test"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	a.refreshPluginColumns()
	a.settle()
	if len(a.xpiCols.defs) != 0 {
		t.Fatalf("defs after uninstall = %+v", a.xpiCols.defs)
	}
}

func TestXcolsTableLayoutKeepsPluginColumns(t *testing.T) {
	a := testApp(t)
	a.rows.List.Columns.Order = []string{"title", "xpi:p@x:k"}
	a.rows.List.Columns.Widths = map[string]float32{"xpi:p@x:k": 88}
	a.saveTableLayout()
	a.rows.List.Columns.Order = nil
	a.rows.List.Columns.Widths = nil
	a.loadTableLayout()
	if got := a.rows.List.Columns.Widths["xpi:p@x:k"]; got != 88 {
		t.Fatalf("width = %v", got)
	}
	if got := a.rows.List.Columns.Order; len(got) != 2 || got[1] != "xpi:p@x:k" {
		t.Fatalf("order = %v", got)
	}
}
