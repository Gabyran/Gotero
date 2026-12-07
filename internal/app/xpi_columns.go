package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

const (
	xcolsPrefix       = "xpi:"
	xcolsBatch        = 200
	xcolsDefaultW     = 120
	xcolsMinW         = 50
	xcolsDebounce     = 50 * time.Millisecond
	xcolsFetchTimeout = 5 * time.Second
)

type xpiColumnState struct {
	defs     []xpi.ColumnInfo
	vals     map[string]map[int64]string
	pending  map[string]map[int64]bool
	inflight map[string]map[int64]bool
	waiting  bool
	fetch    func(context.Context, string, string, []int64) (map[int64]string, error)
	rev      *ui.Signal[int]
}

func (st *xpiColumnState) sig() *ui.Signal[int] {
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
	}
	return st.rev
}

func xcolsColumnID(pluginID, dataKey string) string {
	return xcolsPrefix + pluginID + ":" + dataKey
}

func xcolsSplit(id string) (string, string, bool) {
	rest, ok := strings.CutPrefix(id, xcolsPrefix)
	if !ok {
		return "", "", false
	}
	pluginID, dataKey, ok := strings.Cut(rest, ":")
	if !ok || pluginID == "" || dataKey == "" {
		return "", "", false
	}
	return pluginID, dataKey, true
}

func xcolsLibColumn(d xpi.ColumnInfo) libColumn {
	label := strings.TrimSpace(d.Label)
	if label == "" {
		label = strings.TrimSpace(d.DataKey)
	}
	w := float32(d.Width)
	if w <= 0 {
		w = xcolsDefaultW
	}
	return libColumn{ID: xcolsColumnID(d.PluginID, d.DataKey), Title: label, Label: label,
		Width: w, MinWidth: xcolsMinW, Fixed: d.FixedWidth, Kind: "plugin", Field: d.DataKey}
}

func (a *App) allColumnDefs() []libColumn {
	out := make([]libColumn, 0, len(libColumnDefs)+len(a.xpiCols.defs))
	for _, c := range libColumnDefs {
		if c.Title != "" {
			c.Title = trCtx("col", c.Title)
		}
		if c.Label != "" {
			c.Label = tr(c.Label)
		}
		c.Width = localizedColumnWidth(c.ID, c.Width)
		out = append(out, c)
	}
	seen := make(map[string]bool, len(a.xpiCols.defs))
	for _, d := range a.xpiCols.defs {
		if d.DataKey == "" {
			continue
		}
		c := xcolsLibColumn(d)
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out
}

func (a *App) xcolsReady() bool {
	return a.xpi != nil || a.xpiCols.fetch != nil
}

func (a *App) xcolsPluginName(colID string) string {
	pluginID, dataKey, ok := xcolsSplit(colID)
	if !ok {
		return ""
	}
	for _, d := range a.xpiCols.defs {
		if d.PluginID == pluginID && d.DataKey == dataKey {
			return d.PluginName
		}
	}
	return pluginID
}

func (a *App) refreshPluginColumns() {
	m := a.xpi
	if m == nil {
		a.xcolsDrop()
		return
	}
	a.bg(func() {
		defs := m.Columns()
		a.onUI(func() { a.xcolsSetDefs(defs) })
	})
}

func (a *App) xcolsDrop() {
	if len(a.xpiCols.defs) == 0 && len(a.xpiCols.vals) == 0 {
		return
	}
	a.xpiCols.defs, a.xpiCols.vals = nil, nil
	a.xpiCols.pending, a.xpiCols.inflight = nil, nil
	a.tblCols = a.visibleColumns()
	a.columnsChanged()
	bumpRev(a.xpiCols.sig())
	a.viewMenuChanged()
}

func (a *App) xcolsSetDefs(defs []xpi.ColumnInfo) {
	if xcolsSameDefs(defs, a.xpiCols.defs) {
		return
	}
	a.xpiCols.defs = defs
	live := make(map[string]bool, len(defs))
	for _, d := range defs {
		if d.DataKey != "" {
			live[xcolsColumnID(d.PluginID, d.DataKey)] = true
		}
	}
	for id := range a.xpiCols.vals {
		if !live[id] {
			delete(a.xpiCols.vals, id)
		}
	}
	a.tblCols = a.visibleColumns()
	a.columnsChanged()
	bumpRev(a.xpiCols.sig())
	a.viewMenuChanged()
}

func xcolsSameDefs(x, y []xpi.ColumnInfo) bool {
	return slices.EqualFunc(x, y, func(l, r xpi.ColumnInfo) bool {
		return l.PluginID == r.PluginID && l.PluginName == r.PluginName && l.DataKey == r.DataKey &&
			l.Label == r.Label && l.Width == r.Width && l.FixedWidth == r.FixedWidth &&
			l.NoSort == r.NoSort && slices.Equal(l.ZoteroPersist, r.ZoteroPersist)
	})
}

func (a *App) invalidatePluginValues(ids []int64) {
	if len(ids) == 0 {
		a.xpiCols.vals = nil
	} else {
		for _, m := range a.xpiCols.vals {
			for _, id := range ids {
				delete(m, id)
			}
		}
	}
	bumpRev(a.xpiCols.sig())
}

func (a *App) xcolsValue(colID string, id int64) (string, bool) {
	v, ok := a.xpiCols.vals[colID][id]
	return v, ok
}

func (a *App) pluginCell(_ *ui.Theme, id int64, col int, muted s.Color) {
	if col < 0 || col >= len(a.tblCols) || !a.xcolsReady() {
		return
	}
	colID := a.tblCols[col].ID
	rev := a.xpiCols.sig()
	ui.Text(func() string {
		rev.Get()
		v, ok := a.xcolsValue(colID, id)
		if !ok {
			a.xcolsQueue(colID, id)
			return ""
		}
		return v
	}).Style(s.TextColor(muted), s.SingleLine(true))
}

func (a *App) xcolsQueue(colID string, id int64) {
	if _, ok := a.xcolsValue(colID, id); ok {
		return
	}
	if a.xpiCols.inflight[colID][id] {
		return
	}
	if a.xpiCols.pending == nil {
		a.xpiCols.pending = map[string]map[int64]bool{}
	}
	if a.xpiCols.pending[colID] == nil {
		a.xpiCols.pending[colID] = map[int64]bool{}
	}
	a.xpiCols.pending[colID][id] = true
	a.xcolsLater()
}

func (a *App) xcolsLater() {
	if a.xpiCols.waiting {
		return
	}
	a.xpiCols.waiting = true
	a.bg(func() {
		time.Sleep(xcolsDebounce)
		a.onUI(func() {
			a.xpiCols.waiting = false
			a.xcolsFlush()
		})
	})
}

type xcolsJob struct {
	colID  string
	plugin string
	key    string
	ids    []int64
	fetch  func(context.Context, string, string, []int64) (map[int64]string, error)
}

func (a *App) xcolsFlush() {
	if !a.xcolsReady() {
		a.xpiCols.pending = nil
		return
	}
	var jobs []xcolsJob
	left := map[string]map[int64]bool{}
	for colID, set := range a.xpiCols.pending {
		pluginID, dataKey, ok := xcolsSplit(colID)
		if !ok || len(set) == 0 {
			continue
		}
		ids := make([]int64, 0, len(set))
		for id := range set {
			if !a.xpiCols.inflight[colID][id] {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		if len(ids) > xcolsBatch {
			rest := map[int64]bool{}
			for _, id := range ids[xcolsBatch:] {
				rest[id] = true
			}
			left[colID] = rest
			ids = ids[:xcolsBatch]
		}
		if len(ids) == 0 {
			continue
		}
		if a.xpiCols.inflight == nil {
			a.xpiCols.inflight = map[string]map[int64]bool{}
		}
		if a.xpiCols.inflight[colID] == nil {
			a.xpiCols.inflight[colID] = map[int64]bool{}
		}
		for _, id := range ids {
			a.xpiCols.inflight[colID][id] = true
		}
		jobs = append(jobs, xcolsJob{colID: colID, plugin: pluginID, key: dataKey, ids: ids, fetch: a.xpiCols.fetch})
	}
	a.xpiCols.pending = nil
	if len(left) > 0 {
		a.xpiCols.pending = left
		a.xcolsLater()
	}
	for _, j := range jobs {
		j := j
		a.bg(func() { a.xcolsFetch(j) })
	}
}

func (a *App) xcolsFetch(j xcolsJob) {
	ctx, cancel := context.WithTimeout(context.Background(), xcolsFetchTimeout)
	defer cancel()
	var vals map[int64]string
	var err error
	switch {
	case j.fetch != nil:
		vals, err = j.fetch(ctx, j.plugin, j.key, j.ids)
	case a.xpi != nil:
		vals, err = a.xpi.ColumnValues(ctx, j.plugin, j.key, j.ids)
	default:
		err = errors.New("xpi: 插件未运行")
	}
	if err != nil {
		a.logf("读取插件列 %s 失败：%v", j.colID, err)
	}
	a.onUI(func() { a.xcolsStore(j.colID, j.ids, vals) })
}

func (a *App) xcolsStore(colID string, ids []int64, vals map[int64]string) {
	if a.xpiCols.vals == nil {
		a.xpiCols.vals = map[string]map[int64]string{}
	}
	m := a.xpiCols.vals[colID]
	if m == nil {
		m = map[int64]string{}
		a.xpiCols.vals[colID] = m
	}
	for _, id := range ids {
		m[id] = vals[id]
		if a.xpiCols.inflight[colID] != nil {
			delete(a.xpiCols.inflight[colID], id)
		}
	}
	bumpRev(a.xpiCols.sig())
}
