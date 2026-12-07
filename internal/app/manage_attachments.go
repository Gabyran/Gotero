//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"gotero/internal/connector"
)

func (a *App) manageAttachmentsItems() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{Label: tr("将链接附件转为文库内附件…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.confirmConvertLinkedFiles() }},
	}
}

func (a *App) linkedFileIDs() []int64 {
	ctx := context.Background()
	var out []int64
	seen := map[int64]bool{}
	add := func(id int64, data connector.ItemData) {
		if data.ItemType != "attachment" || data.LinkMode != "linked_file" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range a.chosenIDs() {
		lib, key, err := a.st.ItemLibrary(id)
		if err != nil {
			continue
		}
		item, err := a.st.Item(ctx, lib, key)
		if err != nil {
			continue
		}
		if item.Data.ItemType == "attachment" {
			add(id, item.Data)
			continue
		}
		kids, err := a.st.Children(ctx, lib, key)
		if err != nil {
			continue
		}
		for _, k := range kids {
			kid, err := a.st.ItemIDByKey(lib, k.Key)
			if err != nil || kid == 0 {
				continue
			}
			add(kid, k.Data)
		}
	}
	return out
}

func (a *App) confirmConvertLinkedFiles() {
	ids := a.linkedFileIDs()
	if len(ids) == 0 {
		a.setStatus(tr("没有可转换的链接附件"))
		return
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:          mygo.MessageQuestion,
		Title:         "转为文库内附件",
		Message:       fmt.Sprintf("%d 个链接附件将转换为文库内附件。", len(ids)),
		Detail:        "文件会复制到 gotero 的数据目录，原文件默认保留。",
		Buttons:       []string{"取消", "转换"},
		DefaultButton: 1,
		CancelButton:  0,
		CheckboxLabel: "转入文库后删除原文件",
	})
	if err != nil || res.Button != 1 {
		return
	}
	a.bg(func() {
		converted, skipped := a.convertLinkedFiles(ids, res.CheckboxChecked)
		a.onUI(func() {
			a.refreshLibrary(a.selID)
		})
		a.setStatus(fmt.Sprintf("已转换 %d 个附件，跳过 %d 个", converted, skipped))
	})
}

func (a *App) convertLinkedFiles(ids []int64, deleteOriginals bool) (int, int) {
	converted, skipped := 0, 0
	for _, id := range ids {
		src, dst, err := a.st.ConvertLinkedAttachment(id)
		if err != nil {
			a.logf("convert %d: %v", id, err)
			skipped++
			continue
		}
		converted++
		if deleteOriginals {
			a.removeConvertedSource(src, dst)
		}
	}
	return converted, skipped
}

func (a *App) removeConvertedSource(src, dst string) {
	absSrc, err := filepath.Abs(src)
	if err != nil || absSrc == "" {
		return
	}
	absDst, err := filepath.Abs(dst)
	if err == nil && absSrc == absDst {
		return
	}
	if _, err := os.Stat(absSrc); err != nil {
		return
	}
	if err := os.Remove(absSrc); err != nil {
		a.logf("convert: remove %s: %v", absSrc, err)
	}
}
