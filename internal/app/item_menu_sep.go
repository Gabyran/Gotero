//go:build mygo_v0_pending

package app

import "github.com/egoist/mygo/ui"

type itemMenuBuild struct {
	m *ui.Menu
	g menuGroups
}

func (b *itemMenuBuild) Item(label string) *ui.MenuItem {
	if b.g.before() {
		b.m.Separator()
	}
	return b.m.Item(tr(label))
}

func (b *itemMenuBuild) Submenu(label string, build func(*ui.Menu)) *ui.MenuItem {
	if b.g.before() {
		b.m.Separator()
	}
	return b.m.Submenu(tr(label), build)
}

func (b *itemMenuBuild) Separator() { b.g.separator() }

type menuGroups struct {
	some bool
	sep  bool
}

func (g *menuGroups) separator() { g.sep = g.some }

func (g *menuGroups) before() bool {
	if !g.sep {
		g.some = true
		return false
	}
	g.sep = false
	g.some = true
	return true
}
