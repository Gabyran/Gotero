package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func (a *App) bindColorTagShortcuts(tbl ui.Element) {
	tbl.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods != 0 || ev.Key < ui.Key1 || ev.Key > ui.Key9 {
			return false
		}
		if !a.canHandleColorTagShortcut(tbl) {
			return false
		}
		return a.applyColorTagShortcut(int(ev.Key - ui.Key1))
	})
}

func (a *App) canHandleColorTagShortcut(tbl ui.Element) bool {
	if a == nil || a.st == nil || !tbl.Valid() || !tbl.FocusWithin() {
		return false
	}
	if ui.Current().FocusTakesText() {
		return false
	}
	if a.ess.remID != 0 || a.ed.key != "" {
		return false
	}
	if a.ed.sigs != nil && a.ed.sigs.key.Peek() != "" {
		return false
	}
	if a.srch.tp.qt.open {
		return false
	}
	lv := a.lv()
	if lv.editing.Peek() || lv.asking.Peek() || lv.vgEdit.Peek() {
		return false
	}
	if ts := a.srch.tagOp.sigs; ts != nil {
		if ts.coloring.Peek() || ts.renaming.Peek() || ts.splitting.Peek() || ts.deleting.Peek() || ts.autoAsk.Peek() || ts.maxWarning.Peek() {
			return false
		}
	}
	return true
}

func (a *App) applyColorTagShortcut(slot int) bool {
	if slot < 0 || slot >= 9 || slot >= len(a.srch.colors) {
		return false
	}
	ids := a.chosenIDs()
	if len(ids) == 0 {
		return false
	}
	tag := a.srch.colors[slot].Name
	added, err := a.st.ToggleTag(ids, tag)
	if err != nil {
		a.setStatus(err.Error())
		return true
	}
	a.noteTagUse(tag)
	if tags, err := a.st.ListTags(); err == nil {
		a.sig().tags.Set(tags)
	}
	a.tagsSorted = nil
	a.loadItemTags()
	a.refreshTags()
	a.refreshRows()
	if curD := a.sig().detail.Peek(); curD != nil {
		if d, err := a.st.Detail(curD.ID); err == nil {
			a.sig().detail.Set(d)
		}
	}
	if len(a.srch.tags) > 0 {
		a.runFilter()
	}
	msg := colorTagStatusText(tag, len(ids), added)
	a.setStatus(msg)
	a.sig().status.Set(msg)
	return true
}

func colorTagStatusText(tag string, count int, added bool) string {
	if i18n.Current() == i18n.EnUS {
		if added {
			if count == 1 {
				return fmt.Sprintf("Added tag %q", tag)
			}
			return fmt.Sprintf("Added tag %q to %d items", tag, count)
		}
		if count == 1 {
			return fmt.Sprintf("Removed tag %q", tag)
		}
		return fmt.Sprintf("Removed tag %q from %d items", tag, count)
	}
	if added {
		if count == 1 {
			return "已添加标签“" + tag + "”"
		}
		return fmt.Sprintf("已为 %d 个条目添加标签“%s”", count, tag)
	}
	if count == 1 {
		return "已移除标签“" + tag + "”"
	}
	return fmt.Sprintf("已从 %d 个条目移除标签“%s”", count, tag)
}
