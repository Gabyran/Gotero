//go:build mygo_v0_pending

package app

import (
	"encoding/json"
	"strings"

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
	for _, c := range a.allColumnDefs() {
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
	for _, c := range a.allColumnDefs() {
		if a.columnVisible(c.ID) {
			v.Columns = append(v.Columns, c.ID)
		}
	}
	v.Order = append([]string(nil), a.effectiveColumnOrder()...)
	if len(a.rows.List.Columns.Widths) > 0 {
		v.Widths = make(map[string]float32, len(a.rows.List.Columns.Widths))
		for id, w := range a.rows.List.Columns.Widths {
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
	a.rows.List.Columns.Order = append([]string(nil), v.Order...)
	widths := map[string]float32{}
	for id, w := range v.Widths {
		widths[id] = w
	}
	a.rows.List.Columns.Widths = widths
	a.saveColumns()
	a.saveTableLayout()
	a.dropHiddenSubSort()
	a.tblCols = a.visibleColumns()
	a.loadRowExtras(a.items)
	a.ess.vgCur = name
	a.saveViewGroups()
	if a.win != nil {
		a.win.Update(func() {})
	}
	a.viewMenuChanged()
	a.setStatus("已切换到视图组“" + name + "”")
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
	a.setStatus("已删除视图组“" + name + "”")
	if a.win != nil {
		a.win.Update(func() {})
	}
	a.viewMenuChanged()
}

func (a *App) openViewGroupDialog(mode, target string) {
	a.ess.vgEdit = true
	a.ess.vgMode = mode
	a.ess.vgTarget = target
	if mode == "rename" {
		a.ess.vgName = target
	} else {
		a.ess.vgName = "新视图"
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) commitViewGroupDialog() {
	name := strings.TrimSpace(a.ess.vgName)
	if name == "" {
		return
	}
	mode, target := a.ess.vgMode, a.ess.vgTarget
	a.ess.vgEdit = false
	if mode == "rename" {
		v := a.viewGroupByName(target)
		if v == nil {
			return
		}
		if name != target {
			if other := a.viewGroupByName(name); other != nil {
				a.setStatus("已经有叫“" + name + "”的视图组了")
				return
			}
			v.Name = name
			if a.ess.vgCur == target {
				a.ess.vgCur = name
			}
		}
		a.saveViewGroups()
		a.setStatus("视图组已改名为“" + name + "”")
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
		a.setStatus("已保存视图组“" + name + "”")
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
	a.viewMenuChanged()
}

func (a *App) viewGroupMenu(m *ui.Menu) {
	if len(a.ess.vgs) == 0 {
		m.Item("还没有保存过视图组").Disabled(true)
	}
	for _, v := range a.ess.vgs {
		name := v.Name
		if m.Item(name).Radio(a.ess.vgCur == name).Chosen() {
			a.applyViewGroup(name)
		}
	}
	m.Separator()
	if m.Item("保存当前列布局为视图…").Chosen() {
		a.afterBuild(func() { a.openViewGroupDialog("save", "") })
	}
	if m.Item("重命名当前视图…").Disabled(a.ess.vgCur == "").Chosen() {
		cur := a.ess.vgCur
		a.afterBuild(func() { a.openViewGroupDialog("rename", cur) })
	}
	if len(a.ess.vgs) > 0 {
		m.Submenu("删除视图", func(s *ui.Menu) {
			for _, v := range a.ess.vgs {
				name := v.Name
				if s.Item(name).Chosen() {
					a.afterBuild(func() { a.deleteViewGroup(name) })
				}
			}
		})
	}
}

func (a *App) viewGroupDialog(c *ui.Context) {
	marginModal(c, &a.ess.vgEdit, func() {
		title := "保存视图组"
		if a.ess.vgMode == "rename" {
			title = "重命名视图组"
		}
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Text(c, title).Bold()
			ok := ui.TextInput(c, &a.ess.vgName).AutoFocus().Label("视图组名称").Submitted()
			ui.Text(c, "视图组会记住显示哪些列，以及列的顺序和宽度。").FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.ess.vgEdit = false
				}
				if ui.PrimaryButton(c, "确定").Disabled(strings.TrimSpace(a.ess.vgName) == "").Clicked() {
					ok = true
				}
			})
			if ok && strings.TrimSpace(a.ess.vgName) != "" {
				a.commitViewGroupDialog()
			}
		})
	})
}

func (a *App) viewGroupButton(c *ui.Context, t *ui.Theme) {
	label := tr("视图组")
	if a.ess.vgCur != "" {
		label = tr("视图组：") + a.ess.vgCur
	}
	b := ui.ButtonBase(c.Key("lib:viewgroups")).Padding(3, 5).Radius(5).Gap(4).AlignItems(ui.Center).Label(label).Tooltip(tr("切换、保存、重命名或删除视图组"))
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get("layout-grid")).FontSize(16).TextColor(t.TextMuted)
		if a.ess.vgCur != "" {
			ui.Text(c, a.ess.vgCur).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
	b.PopoverMenuButton(func(m *ui.Menu) { a.viewGroupMenu(m) })
}
