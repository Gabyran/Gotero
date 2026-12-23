package app

import (
	"context"
	"sort"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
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
	edits   map[string]*ui.Signal[string]
	base    map[string]string
	refs    map[string]xpiInfoRef
	saving  map[string]bool
	focus   string
	rev     *ui.Signal[int]
}

func (st *xpiInfoState) ready() {
	if st.rows == nil {
		st.rows = map[int64][]xpi.InfoRow{}
	}
	if st.loading == nil {
		st.loading = map[int64]bool{}
	}
	if st.gen == nil {
		st.gen = map[int64]int{}
	}
	if st.edits == nil {
		st.edits = map[string]*ui.Signal[string]{}
	}
	if st.base == nil {
		st.base = map[string]string{}
	}
	if st.refs == nil {
		st.refs = map[string]xpiInfoRef{}
	}
	if st.saving == nil {
		st.saving = map[string]bool{}
	}
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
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

func (a *App) pluginInfoRows(_ *ui.Theme) {
	if a.xpi == nil {
		return
	}
	a.xpiInfo.ready()
	st := &a.xpiInfo
	ui.Dynamic(func() {
		st.rev.Get()
		d := a.sig().detail.Get()
		if d == nil || d.ID == 0 {
			return
		}
		itemID := d.ID
		rows, ok := st.rows[itemID]
		if !ok {
			a.fetchPluginInfo(itemID)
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
		if len(list) == 0 {
			return
		}
		ui.Box().Style(
			s.Columns(s.Tracks(s.Fixed(infoLabelColWidth()), s.Fr(1))),
			s.GapX(spaceGroup), s.GapY(spaceTight), s.Margin(spaceTight, 0, 0, 0),
		).Children(func() {
			for _, v := range list {
				label := v.row.Label
				if label == "" {
					label = v.row.RowID
				}
				ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.JustifySelf(s.End))
				if !v.edit {
					tx := ui.Text(v.row.Value).Selectable().Style(s.FontSize(12.5))
					if !v.row.Multiline {
						tx.Style(s.SingleLine(true))
					}
					continue
				}
				a.pluginInfoInput(v.key, v.row, label)
			}
		})
	})
}

func (a *App) pluginInfoInput(key string, row xpi.InfoRow, label string) {
	st := &a.xpiInfo
	sig := st.edits[key]
	if sig == nil {
		sig = ui.NewSignal(row.Value)
		st.edits[key] = sig
		st.base[key] = row.Value
	}
	st.refs[key] = xpiInfoRef{itemID: st.refs[key].itemID, row: row}
	var in ui.Element
	if row.Multiline {
		in = ui.TextAreaBase(sig).Lines(1, 14).Element
	} else {
		in = ui.TextInputBase(sig).OnSubmit(func() {
			a.pluginInfoCommit(key)
		}).Element
	}
	in.Style(
		s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Padding(spaceHair, spaceTight), s.Radius(4),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Accent),
		s.FontSize(12.5),
	).Label(label).OnFocus(func(focused bool) {
		if focused {
			st.focus = key
			return
		}
		if st.focus == key && !st.saving[key] {
			a.pluginInfoCommit(key)
		}
	})
}

func (a *App) syncPluginInfoDrafts(itemID int64, rows []xpi.InfoRow) {
	st := &a.xpiInfo
	for _, r := range rows {
		if !r.Editable {
			continue
		}
		key := xpiInfoKey(r.PluginID, r.RowID, itemID)
		st.refs[key] = xpiInfoRef{itemID: itemID, row: r}
		sig := st.edits[key]
		if sig == nil {
			sig = ui.NewSignal(r.Value)
			st.edits[key] = sig
			st.base[key] = r.Value
			continue
		}
		if st.focus == key || st.saving[key] {
			continue
		}
		if sig.Peek() == st.base[key] && sig.Peek() != r.Value {
			sig.Set(r.Value)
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
	sig := st.edits[key]
	if !ok || sig == nil {
		return
	}
	if st.focus == key {
		st.focus = ""
	}
	val := sig.Peek()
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
					cur.Set(base)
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
			a.syncPluginInfoDrafts(itemID, rows)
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
	a.xpiInfo.ready()
	bumpRev(a.xpiInfo.rev)
}
