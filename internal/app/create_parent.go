package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

type createParentSignals struct {
	open *ui.Signal[bool]
	text *ui.Signal[string]
	msg  *ui.Signal[string]
	busy *ui.Signal[bool]
}

type createParentState struct {
	once sync.Once
	s    *createParentSignals

	open bool
	id   int64
	text string
	msg  string
	busy bool
}

func (d *createParentState) sig() *createParentSignals {
	d.once.Do(func() {
		d.s = &createParentSignals{
			open: ui.NewSignal(d.open),
			text: ui.NewSignal(d.text),
			msg:  ui.NewSignal(d.msg),
			busy: ui.NewSignal(d.busy),
		}
	})
	return d.s
}

func (d *createParentState) syncSignals() {
	ps := d.sig()
	ps.open.Set(d.open)
	ps.text.Set(d.text)
	ps.msg.Set(d.msg)
	ps.busy.Set(d.busy)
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
	items := a.sig().items.Peek()
	for _, id := range ids {
		if _, kid := a.kid[id]; kid {
			return false
		}
		i, ok := a.index[id]
		if !ok || i >= len(items) || items[i].Type != "attachment" {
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
	a.syncUI(func() { d.syncSignals() })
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

func (a *App) createParentDialog() {
	d := &a.parent
	ps := d.sig()
	ui.Watch(ps.open.Get, func(on, _ bool) {
		d.open = on
	})
	marginModal(ps.open, func() {
		ui.Column().Style(s.Width(460), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("创建上级条目")).Style(s.FontWeight(s.Bold))
			ui.Text(tr("输入一个 DOI, ISBN, PMID, arXiv ID, 或 ADS Bibcode 来识别这个文件：")).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(ps.text).
				OnChange(func() { d.text = ps.text.Peek() }).
				OnSubmit(func() {
					if !ps.busy.Peek() {
						a.createParentByID(ps.text.Peek())
					}
				}).
				AutoFocus().Label(tr("标识符")).Disabled(ps.busy).Style(s.Grow(1))
			ui.Text(func() string {
				msg := ps.msg.Get()
				if msg == "" {
					return " "
				}
				return msg
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("手动录入")).Disabled(ps.busy).OnClick(a.createParentManual)
				ui.Button(tr("取消")).OnClick(func() {
					d.open = false
					ps.open.Set(false)
				})
				ui.PrimaryButton(tr("创建上级条目")).Label(tr("确定")).
					Disabled(func() bool { return ps.busy.Get() || strings.TrimSpace(ps.text.Get()) == "" }).
					OnClick(func() { a.createParentByID(ps.text.Peek()) })
			})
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
		d.msg = tr("先填一个标识符")
		d.sig().msg.Set(d.msg)
		return
	}
	id := d.id
	d.busy, d.msg = true, tr("查询中…")
	d.syncSignals()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, pid, err := a.lookupParentItem(ctx, id, ident)
		if err != nil {
			a.onUI(func() {
				d.busy, d.msg = false, err.Error()
				d.syncSignals()
			})
			return
		}
		a.onUI(func() {
			d.open, d.busy = false, false
			d.syncSignals()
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
	d.busy, d.msg = true, tr("创建中…")
	d.syncSignals()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		it, ok := a.createParentTarget(id)
		if !ok {
			a.onUI(func() {
				d.busy, d.msg = false, tr("只能给顶层附件创建上级条目")
				d.syncSignals()
			})
			return
		}
		parent, pid, err := a.newParentItem(ctx, it)
		if err != nil {
			a.onUI(func() {
				d.busy, d.msg = false, err.Error()
				d.syncSignals()
			})
			return
		}
		title := parent.Data.Title
		a.onUI(func() {
			d.open, d.busy = false, false
			d.syncSignals()
			a.refreshLibrary(pid)
			a.syncEdit()
			a.beginEdit("head", title)
		})
	})
}

func (a *App) lookupParentItem(ctx context.Context, id int64, ident string) (connector.Item, int64, error) {
	it, ok := a.createParentTarget(id)
	if !ok {
		return connector.Item{}, 0, errors.New(tr("只能给顶层附件创建上级条目"))
	}
	lib, _, err := a.st.ItemLibrary(id)
	if err != nil {
		return connector.Item{}, 0, err
	}
	trSvc, release, err := a.translator(ctx)
	if err != nil {
		return connector.Item{}, 0, err
	}
	defer release()
	res, err := trSvc.Lookup(ctx, ident)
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
		return connector.Item{}, 0, errors.New(tr("未找到匹配的参考文献"))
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
		return connector.Item{}, 0, errors.New(tr("未找到匹配的参考文献"))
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
		title = tr("未命名")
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
		return errors.New(tr("新条目没有 key"))
	}
	data := it.Data.Clone()
	data.ParentItem = parentKey
	data.Collections = nil
	_, err := a.st.UpdateItem(ctx, lib, data)
	if err != nil {
		return errors.New(trf("挪动条目失败：%s", err.Error()))
	}
	return nil
}
