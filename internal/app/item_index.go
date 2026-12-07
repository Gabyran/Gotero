//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
)

func (a *App) addChildNoteTo(id int64) {
	a.choose(id)
	a.addNote(true)
}

func (a *App) attachmentIndexable(id int64) bool {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return false
	}
	item, err := a.st.Item(context.Background(), lib, key)
	if err != nil || item.Data.ItemType != "attachment" {
		return false
	}
	if item.Data.LinkMode == "linked_url" {
		return false
	}
	ct := item.Data.ContentType
	return ct == "application/pdf" || ct == "application/caj" || ct == "application/epub+zip" || strings.HasPrefix(ct, "text/")
}

func (a *App) attachmentsIndexable(ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if !a.attachmentIndexable(id) {
			return false
		}
	}
	return true
}

func (a *App) reindexAttachments(ids []int64) {
	a.setStatus("正在重建索引…")
	a.bg(func() {
		for _, id := range ids {
			if err := a.st.ReindexFulltextItem(id); err != nil {
				a.setStatus("重建索引失败：" + err.Error())
				return
			}
		}
		a.setStatus("已重建条目索引")
	})
}
