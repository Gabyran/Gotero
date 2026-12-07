//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

type createParentState struct {
	open bool
	id   int64
	text string
	msg  string
	busy bool
}

func (a *App) createParentTarget(id int64) (connector.Item, bool) {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return connector.Item{}, false
	}
	it, err := a.st.Item(context.Background(), lib, key)
	if err != nil {
		return connector.Item{}, false
	}
	if it.Data.ParentItem != "" {
		return it, false
	}
	if it.Data.ItemType != "attachment" {
		return it, false
	}
	return it, true
}

func (a *App) canCreateParent(ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if _, kid := a.kid[id]; kid {
			return false
		}
		i, ok := a.index[id]
		if !ok || a.items[i].Type != "attachment" {
			return false
		}
	}
	return true
}

func (a *App) createParentItems(ids []int64) {
	if len(ids) == 0 {
		return
	}
	if len(ids) > 1 {
		targets := append([]int64{}, ids...)
		a.bg(func() { a.createManualParents(targets) })
		return
	}
	d := &a.parent
	d.open, d.id, d.text, d.msg, d.busy = true, ids[0], "", "", false
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) createManualParents(ids []int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	first := int64(0)
	for _, id := range ids {
		it, ok := a.createParentTarget(id)
		if !ok {
			continue
		}
		_, pid, err := a.newParentItem(ctx, it)
		if err != nil {
			a.setStatus(err.Error())
			continue
		}
		if first == 0 {
			first = pid
		}
	}
	if first != 0 {
		a.onUI(func() { a.refreshLibrary(first) })
	}
}

func (a *App) createParentDialog(c *ui.Context) {
	d := &a.parent
	marginModal(c, &d.open, func() {
		ui.Column(c).Width(460).Gap(10).Children(func() {
			ui.Text(c, "创建上级条目").Bold()
			ui.Text(c, "输入一个 DOI, ISBN, PMID, arXiv ID, 或 ADS Bibcode 来识别这个文件：").
				FontSize(12).TextColor(c.Theme().TextMuted)
			submit := ui.TextInput(c, &d.text).Grow(1).AutoFocus().Label("标识符").
				Disabled(d.busy).Submitted()
			msg := d.msg
			if msg == "" {
				msg = " "
			}
			ui.Text(c, msg).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "手动录入").Disabled(d.busy).Clicked() {
					a.createParentManual()
				}
				if ui.Button(c, "取消").Clicked() {
					d.open = false
				}
				if ui.PrimaryButton(c, "创建上级条目").Label("确定").Disabled(d.busy || strings.TrimSpace(d.text) == "").Clicked() {
					a.createParentByID(d.text)
				}
			})
			if submit && !d.busy {
				a.createParentByID(d.text)
			}
		})
	})
}

func (a *App) createParentByID(text string) {
	d := &a.parent
	if d.busy {
		return
	}
	ident := strings.TrimSpace(text)
	if ident == "" {
		d.msg = "先填一个标识符"
		return
	}
	id := d.id
	d.busy, d.msg = true, "查询中…"
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, pid, err := a.lookupParentItem(ctx, id, ident)
		if err != nil {
			a.onUI(func() {
				d.busy, d.msg = false, err.Error()
			})
			return
		}
		a.onUI(func() {
			d.open, d.busy = false, false
			a.refreshLibrary(pid)
		})
	})
}

func (a *App) createParentManual() {
	d := &a.parent
	if d.busy {
		return
	}
	id := d.id
	d.busy, d.msg = true, "创建中…"
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		it, ok := a.createParentTarget(id)
		if !ok {
			a.onUI(func() {
				d.busy, d.msg = false, "只能给顶层附件创建上级条目"
			})
			return
		}
		parent, pid, err := a.newParentItem(ctx, it)
		if err != nil {
			a.onUI(func() {
				d.busy, d.msg = false, err.Error()
			})
			return
		}
		title := parent.Data.Title
		a.onUI(func() {
			d.open, d.busy = false, false
			a.refreshLibrary(pid)
			a.syncEdit()
			a.beginEdit("head", title)
		})
	})
}

func (a *App) lookupParentItem(ctx context.Context, id int64, ident string) (connector.Item, int64, error) {
	it, ok := a.createParentTarget(id)
	if !ok {
		return connector.Item{}, 0, errors.New("只能给顶层附件创建上级条目")
	}
	lib, _, err := a.st.ItemLibrary(id)
	if err != nil {
		return connector.Item{}, 0, err
	}
	tr, release, err := a.translator(ctx)
	if err != nil {
		return connector.Item{}, 0, err
	}
	defer release()
	res, err := tr.Lookup(ctx, ident)
	if err != nil {
		return connector.Item{}, 0, err
	}
	datas, err := toConnectorItems(res.Items)
	if err != nil {
		return connector.Item{}, 0, err
	}
	var meta *connector.ItemData
	for i := range datas {
		if datas[i].ParentItem == "" && datas[i].ItemType != "note" && datas[i].ItemType != "attachment" {
			meta = &datas[i]
			break
		}
	}
	if meta == nil {
		return connector.Item{}, 0, errors.New("未找到匹配的参考文献")
	}
	for _, k := range []string{"attachments", "notes", "seeAlso"} {
		delete(meta.Extra, k)
	}
	meta.Key = ""
	meta.Collections = it.Data.Collections
	saved, err := a.st.SaveItems(ctx, lib, []connector.ItemData{*meta})
	if err != nil {
		return connector.Item{}, 0, err
	}
	if len(saved) == 0 {
		return connector.Item{}, 0, errors.New("未找到匹配的参考文献")
	}
	if err := a.reparentItem(ctx, lib, it, saved[0].Key); err != nil {
		return connector.Item{}, 0, err
	}
	pid, err := a.st.ItemIDByKey(lib, saved[0].Key)
	if err != nil {
		return connector.Item{}, 0, err
	}
	return saved[0], pid, nil
}

func (a *App) newParentItem(ctx context.Context, it connector.Item) (connector.Item, int64, error) {
	typ := "document"
	if it.Data.LinkMode == "linked_url" {
		typ = "webpage"
	}
	pid, err := a.st.CreateItem(typ, 0)
	if err != nil {
		return connector.Item{}, 0, err
	}
	title := strings.TrimSpace(it.Data.Title)
	if it.Data.ItemType == "attachment" && title != "" && title == it.Data.Filename {
		title = strings.TrimSuffix(title, filepath.Ext(title))
	}
	if title == "" {
		title = "未命名"
	}
	if err := a.st.SetField(pid, "title", title); err != nil {
		return connector.Item{}, 0, err
	}
	if typ == "webpage" {
		for name, value := range map[string]string{"url": it.Data.URL, "accessDate": it.Data.AccessDate} {
			if strings.TrimSpace(value) == "" {
				continue
			}
			if err := a.st.SetField(pid, name, value); err != nil {
				return connector.Item{}, 0, err
			}
		}
	}
	lib, key, err := a.st.ItemLibrary(pid)
	if err != nil {
		return connector.Item{}, 0, err
	}
	if len(it.Data.Collections) > 0 {
		created, err := a.st.Item(ctx, lib, key)
		if err != nil {
			return connector.Item{}, 0, err
		}
		created.Data.Collections = it.Data.Collections
		if _, err := a.st.UpdateItem(ctx, lib, created.Data); err != nil {
			return connector.Item{}, 0, err
		}
	}
	if err := a.reparentItem(ctx, lib, it, key); err != nil {
		return connector.Item{}, 0, err
	}
	parent, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return connector.Item{}, 0, err
	}
	return parent, pid, nil
}

func (a *App) reparentItem(ctx context.Context, lib int, it connector.Item, parentKey string) error {
	if parentKey == "" {
		return errors.New("新条目没有 key")
	}
	data := it.Data.Clone()
	data.ParentItem = parentKey
	data.Collections = nil
	_, err := a.st.UpdateItem(ctx, lib, data)
	if err != nil {
		return fmt.Errorf("挪动条目失败：%w", err)
	}
	return nil
}
