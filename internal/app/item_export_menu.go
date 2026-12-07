package app

func (a *App) exportMenuItem(ids []int64) (string, bool, bool) {
	if len(ids) == 0 {
		return "", false, false
	}
	items := a.sig().items.Peek()
	notes, atts := 0, 0
	for _, id := range ids {
		i, ok := a.index[id]
		if !ok || i < 0 || i >= len(items) {
			return "导出条目…", true, true
		}
		switch items[i].Type {
		case "note":
			notes++
		case "attachment":
			atts++
		}
	}
	if notes+atts < len(ids) {
		return "导出条目…", true, true
	}
	if notes == 0 {
		return "", false, false
	}
	return "导出笔记…", true, true
}
