package app

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type columnView struct {
	Name    string             `json:"name"`
	Columns []string           `json:"columns,omitempty"`
	Order   []string           `json:"order,omitempty"`
	Widths  map[string]float32 `json:"widths,omitempty"`
}

type viewGroupsSaved struct {
	Views   []columnView `json:"views,omitempty"`
	Current string       `json:"current,omitempty"`
}

func (a *App) loadViewGroups() {
	if a.st == nil {
		return
	}
	raw := strings.TrimSpace(a.st.Pref(prefViewGroups, ""))
	if raw == "" {
		return
	}
	var saved viewGroupsSaved
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return
	}
	known := map[string]bool{}
	for _, c := range a.columnDefs() {
		known[c.ID] = true
	}
	views := make([]columnView, 0, len(saved.Views))
	for _, v := range saved.Views {
		v.Name = strings.TrimSpace(v.Name)
		if v.Name == "" {
			continue
		}
		cols := make([]string, 0, len(v.Columns))
		for _, id := range v.Columns {
			if known[id] {
				cols = append(cols, id)
			}
		}
		v.Columns = cols
		views = append(views, v)
	}
	a.ess.vgs = views
	a.ess.vgCur = saved.Current
	if a.viewGroupByName(saved.Current) == nil {
		a.ess.vgCur = ""
	}
}

func (a *App) saveViewGroups() {
	if a.st == nil {
		return
	}
	saved := viewGroupsSaved{Views: a.ess.vgs, Current: a.ess.vgCur}
	raw, err := json.Marshal(saved)
	if err != nil {
		return
	}
	if err := a.st.SetPref(prefViewGroups, string(raw)); err != nil {
		a.logf("view groups: %v", err)
	}
}

func (a *App) viewGroupByName(name string) *columnView {
	for i := range a.ess.vgs {
		if a.ess.vgs[i].Name == name {
			return &a.ess.vgs[i]
		}
	}
	return nil
}

func (a *App) captureViewGroup(name string) columnView {
	v := columnView{Name: name}
	for _, c := range a.columnDefs() {
		if a.columnVisible(c.ID) {
			v.Columns = append(v.Columns, c.ID)
		}
	}
	v.Order = append([]string(nil), a.effectiveColumnOrder()...)
	if cur := a.colLayout().Widths; len(cur) > 0 {
		v.Widths = make(map[string]float32, len(cur))
		for id, w := range cur {
			v.Widths[id] = w
		}
	}
	return v
}

func (a *App) applyViewGroup(name string) {
	v := a.viewGroupByName(name)
	if v == nil {
		return
	}
	cols := make(map[string]bool, len(v.Columns)+1)
	for _, id := range v.Columns {
		cols[id] = true
	}
	cols["title"] = true
	a.colOn = cols
	widths := map[string]float32{}
	for id, w := range v.Widths {
		widths[id] = w
	}
	a.setColLayout(append([]string(nil), v.Order...), widths)
	a.saveColumns()
	a.saveTableLayout()
	a.dropHiddenSubSort()
	a.tblCols = a.visibleColumns()
	a.loadRowExtras(a.sig().items.Peek())
	a.ess.vgCur = name
	a.saveViewGroups()
	a.columnsChanged()
	bumpRev(a.lv().vgRev)
	a.viewMenuChanged()
	a.setStatus(trf("已切换到视图组“%s”", name))
}

func (a *App) deleteViewGroup(name string) {
	out := make([]columnView, 0, len(a.ess.vgs))
	gone := false
	for _, v := range a.ess.vgs {
		if v.Name == name {
			gone = true
			continue
		}
		out = append(out, v)
	}
	if !gone {
		return
	}
	a.ess.vgs = out
	if a.ess.vgCur == name {
		a.ess.vgCur = ""
	}
	a.saveViewGroups()
	a.setStatus(trf("已删除视图组“%s”", name))
	bumpRev(a.lv().vgRev)
	a.viewMenuChanged()
}

func (a *App) openViewGroupDialog(mode, target string) {
	lv := a.lv()
	a.ess.vgMode = mode
	a.ess.vgTarget = target
	if mode == "rename" {
		lv.vgName.Set(target)
	} else {
		lv.vgName.Set(tr("新视图"))
	}
	lv.vgEdit.Set(true)
}

func (a *App) commitViewGroupDialog() {
	lv := a.lv()
	name := strings.TrimSpace(lv.vgName.Peek())
	if name == "" {
		return
	}
	mode, target := a.ess.vgMode, a.ess.vgTarget
	lv.vgEdit.Set(false)
	if mode == "rename" {
		v := a.viewGroupByName(target)
		if v == nil {
			return
		}
		if name != target {
			if other := a.viewGroupByName(name); other != nil {
				a.setStatus(trf("已经有叫“%s”的视图组了", name))
				return
			}
			v.Name = name
			if a.ess.vgCur == target {
				a.ess.vgCur = name
			}
		}
		a.saveViewGroups()
		a.setStatus(trf("视图组已改名为“%s”", name))
	} else {
		v := a.captureViewGroup(name)
		replaced := false
		for i := range a.ess.vgs {
			if a.ess.vgs[i].Name == name {
				a.ess.vgs[i] = v
				replaced = true
				break
			}
		}
		if !replaced {
			a.ess.vgs = append(a.ess.vgs, v)
		}
		a.ess.vgCur = name
		a.saveViewGroups()
		a.setStatus(trf("已保存视图组“%s”", name))
	}
	bumpRev(lv.vgRev)
	a.viewMenuChanged()
}

func (a *App) viewGroupMenu(m *ui.Menu) {
	if len(a.ess.vgs) == 0 {
		m.Item(tr("还没有保存过视图组")).Disabled(true)
	}
	for _, v := range a.ess.vgs {
		name := v.Name
		m.Item(name).Radio(a.ess.vgCur == name).OnClick(func() { a.applyViewGroup(name) })
	}
	m.Separator()
	m.Item(tr("保存当前列布局为视图…")).OnClick(func() { a.openViewGroupDialog("save", "") })
	cur := a.ess.vgCur
	m.Item(tr("重命名当前视图…")).Disabled(cur == "").OnClick(func() { a.openViewGroupDialog("rename", cur) })
	if len(a.ess.vgs) > 0 {
		m.Submenu(tr("删除视图"), func(s *ui.Menu) {
			for _, v := range a.ess.vgs {
				name := v.Name
				s.Item(name).OnClick(func() { a.deleteViewGroup(name) })
			}
		})
	}
}

func (a *App) viewGroupDialog() {
	lv := a.lv()
	blank := func() bool { return strings.TrimSpace(lv.vgName.Get()) == "" }
	marginModal(lv.vgEdit, func() {
		ui.Column().Style(style.Width(320), style.Gap(spacePair)).Children(func() {
			ui.Text(func() string {
				lv.vgEdit.Get()
				if a.ess.vgMode == "rename" {
					return tr("重命名视图组")
				}
				return tr("保存视图组")
			}).Style(style.FontWeight(style.Bold))
			ui.TextInput(lv.vgName).OnSubmit(a.commitViewGroupDialog).AutoFocus().Label(tr("视图组名称"))
			ui.Text(tr("视图组会记住显示哪些列，以及列的顺序和宽度。")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(spaceGroup), style.Justify(style.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() { lv.vgEdit.Set(false) })
				ui.PrimaryButton(tr("确定")).Disabled(blank).OnClick(a.commitViewGroupDialog)
			})
		})
	})
}

var viewGroupLook = style.Of(style.Padding(spaceTight, spaceTight), style.Radius(5), style.Gap(spaceTight), style.Align(style.Center), hoverFade(style.Background(style.Palette.SurfaceHover)))

func (a *App) viewGroupButton() {
	lv := a.lv()
	cur := func() string {
		lv.vgRev.Get()
		return a.ess.vgCur
	}
	label := func() string {
		if name := cur(); name != "" {
			return tr("视图组：") + name
		}
		return tr("视图组")
	}
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("lib:viewgroups").Style(viewGroupLook).Label(label).Tooltip(tr("表格列布局预设：切换、保存、重命名或删除")).OnHover(hovered.Set)
	b.Children(func() {
		icons.Animated("layout-grid", icons.AnimOptions{
			Size:    16,
			Hovered: hovered.Get,
			ColorFunc: func() style.Color {
				if hovered.Get() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			},
		})
		ui.Show(func() bool { return cur() != "" }, func() {
			ui.Text(cur).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
		})
	})
	b.PopoverMenuButton(a.viewGroupMenu)
}
