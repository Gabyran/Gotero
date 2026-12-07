//go:build mygo_v0_pending

package app

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

const (
	xpiInfoFetchTimeout = 3 * time.Second
	xpiInfoSaveTimeout  = 10 * time.Second
)

type xpiInfoRef struct {
	itemID int64
	row    xpi.InfoRow
}

type xpiInfoState struct {
	rows    map[int64][]xpi.InfoRow
	loading map[int64]bool
	gen     map[int64]int
	edits   map[string]*string
	base    map[string]string
	refs    map[string]xpiInfoRef
	saving  map[string]bool
	focus   string
}

func (s *xpiInfoState) ready() {
	if s.rows == nil {
		s.rows = map[int64][]xpi.InfoRow{}
	}
	if s.loading == nil {
		s.loading = map[int64]bool{}
	}
	if s.gen == nil {
		s.gen = map[int64]int{}
	}
	if s.edits == nil {
		s.edits = map[string]*string{}
	}
	if s.base == nil {
		s.base = map[string]string{}
	}
	if s.refs == nil {
		s.refs = map[string]xpiInfoRef{}
	}
	if s.saving == nil {
		s.saving = map[string]bool{}
	}
}

func xpiInfoKey(pluginID, rowID string, itemID int64) string {
	return pluginID + "\x00" + rowID + "\x00" + strconv.FormatInt(itemID, 10)
}

func xpiInfoSorted(rows []xpi.InfoRow) []xpi.InfoRow {
	out := append([]xpi.InfoRow(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out
}

type xpiInfoView struct {
	row  xpi.InfoRow
	key  string
	edit bool
}

func (a *App) pluginInfoRows(c *ui.Context, t *ui.Theme) {
	if a.xpi == nil || a.detail == nil || a.detail.ID == 0 {
		return
	}
	a.xpiInfo.ready()
	itemID := a.detail.ID
	rows, ok := a.xpiInfo.rows[itemID]
	if !ok {
		a.fetchPluginInfo(itemID)
		a.flushPluginInfoFocus(nil)
		return
	}
	rows = xpiInfoSorted(rows)
	editable := a.canEdit()
	var list []xpiInfoView
	for _, r := range rows {
		edit := r.Editable && editable
		if !edit && r.Value == "" {
			continue
		}
		list = append(list, xpiInfoView{row: r, key: xpiInfoKey(r.PluginID, r.RowID, itemID), edit: edit})
	}
	a.syncPluginInfoDrafts(itemID, rows)
	seen := make(map[string]bool, len(list))
	if len(list) > 0 {
		ui.Grid(c).ColumnTracks(ui.Fixed(infoLabelColWidth()), ui.Fr(1)).GapX(10).GapY(5).Margin(5, 0, 0, 0).Children(func() {
			for _, v := range list {
				label := v.row.Label
				if label == "" {
					label = v.row.RowID
				}
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
				if !v.edit {
					tx := ui.Text(c, v.row.Value).FontSize(12.5).Selectable()
					if !v.row.Multiline {
						tx.SingleLine()
					}
					continue
				}
				a.pluginInfoInput(c, t, v.key, v.row, label, seen)
			}
		})
	}
	a.flushPluginInfoFocus(seen)
}

func (a *App) flushPluginInfoFocus(seen map[string]bool) {
	st := &a.xpiInfo
	if st.focus == "" || seen[st.focus] {
		return
	}
	a.pluginInfoCommit(st.focus)
}

func (a *App) pluginInfoInput(c *ui.Context, t *ui.Theme, key string, row xpi.InfoRow, label string, seen map[string]bool) {
	st := &a.xpiInfo
	p := st.edits[key]
	if p == nil {
		v := row.Value
		p = &v
		st.edits[key] = p
		st.base[key] = row.Value
	}
	var in ui.Element
	if row.Multiline {
		in = ui.TextAreaBase(c.Key("xpirow:"+key), p).Lines(1, 14)
	} else {
		in = ui.TextInputBase(c.Key("xpirow:"+key), p)
	}
	in.Grow(1).Shrink(1).MinWidth(0).Padding(2, 5).Radius(4).Background(t.Background).Border(1, t.Accent).
		FontSize(12.5).Label(label)
	if in.Focused() {
		st.focus = key
		seen[key] = true
		return
	}
	if in.Submitted() {
		a.pluginInfoCommit(key)
		return
	}
	if st.focus == key && !st.saving[key] {
		a.pluginInfoCommit(key)
	}
}

func (a *App) syncPluginInfoDrafts(itemID int64, rows []xpi.InfoRow) {
	st := &a.xpiInfo
	for _, r := range rows {
		if !r.Editable {
			continue
		}
		key := xpiInfoKey(r.PluginID, r.RowID, itemID)
		st.refs[key] = xpiInfoRef{itemID: itemID, row: r}
		p := st.edits[key]
		if p == nil || st.focus == key || st.saving[key] {
			continue
		}
		if *p == st.base[key] && *p != r.Value {
			*p = r.Value
			st.base[key] = r.Value
		}
	}
}

func (a *App) pluginInfoCommit(key string) {
	st := &a.xpiInfo
	if st.saving[key] {
		return
	}
	ref, ok := st.refs[key]
	p := st.edits[key]
	if !ok || p == nil {
		return
	}
	if st.focus == key {
		st.focus = ""
	}
	val := *p
	base := st.base[key]
	if val == base {
		return
	}
	m := a.xpi
	if m == nil {
		return
	}
	st.saving[key] = true
	itemID, row := ref.itemID, ref.row
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiInfoSaveTimeout)
		err := m.SetInfoRow(ctx, row.PluginID, row.RowID, itemID, val)
		cancel()
		a.onUI(func() {
			delete(st.saving, key)
			if err != nil {
				if cur := st.edits[key]; cur != nil {
					*cur = base
				}
				st.base[key] = base
				a.setStatus("插件保存失败：" + err.Error())
				a.repaintPluginInfo()
				return
			}
			delete(st.edits, key)
			delete(st.base, key)
			delete(st.refs, key)
			a.invalidatePluginInfo([]int64{itemID})
		})
	})
}

func (a *App) fetchPluginInfo(itemID int64) {
	st := &a.xpiInfo
	m := a.xpi
	if m == nil || st.loading[itemID] {
		return
	}
	st.loading[itemID] = true
	st.gen[itemID]++
	g := st.gen[itemID]
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiInfoFetchTimeout)
		rows := m.InfoRows(ctx, itemID)
		cancel()
		a.onUI(func() {
			if st.gen[itemID] != g {
				return
			}
			delete(st.loading, itemID)
			st.rows[itemID] = rows
			a.repaintPluginInfo()
		})
	})
}

func (a *App) invalidatePluginInfo(ids []int64) {
	a.xpiInfo.ready()
	st := &a.xpiInfo
	if len(ids) == 0 {
		for id := range st.loading {
			st.gen[id]++
		}
		for id := range st.rows {
			st.gen[id]++
		}
		st.rows = map[int64][]xpi.InfoRow{}
		st.loading = map[int64]bool{}
		a.dropPluginInfoEdits(0, true)
		a.repaintPluginInfo()
		return
	}
	for _, id := range ids {
		delete(st.rows, id)
		delete(st.loading, id)
		st.gen[id]++
		a.dropPluginInfoEdits(id, false)
	}
	a.repaintPluginInfo()
}

func (a *App) dropPluginInfoEdits(itemID int64, all bool) {
	st := &a.xpiInfo
	for key, ref := range st.refs {
		if !all && ref.itemID != itemID {
			continue
		}
		if st.focus == key || st.saving[key] {
			continue
		}
		delete(st.refs, key)
		delete(st.edits, key)
		delete(st.base, key)
	}
}

func (a *App) repaintPluginInfo() {
	if a.win != nil {
		a.win.Update(func() {})
	}
}
