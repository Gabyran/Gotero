//go:build mygo_v0_pending

package app

import "gotero/internal/connector"

func (a *App) withoutAssociatedFiles(datas []connector.ItemData) []connector.ItemData {
	if a.downloadAssociatedFiles() {
		return datas
	}
	out := make([]connector.ItemData, 0, len(datas))
	for _, d := range datas {
		if d.ItemType == "attachment" && d.ParentItem != "" {
			continue
		}
		out = append(out, d)
	}
	return out
}
