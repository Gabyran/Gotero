package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"gotero/internal/cite"
)

func (a *App) quickCopy(citation bool) {
	ids := a.quickCopyIDs()
	if len(ids) == 0 {
		a.setStatus("先选一条条目")
		return
	}
	f := a.quickCopyFormat(context.Background())
	if f.translator != "" && citation {
		a.setStatus("当前格式是导出格式，不能复制引注")
		return
	}
	a.setStatus("正在复制…")
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		content, err := a.copyContent(ctx, ids, citation)
		if err != nil {
			if f.translator != "" {
				a.logf("export: %v", err)
				a.setStatus("导出出错：" + err.Error())
				return
			}
			a.logf("cite: %v", err)
			a.setStatus("引文出错：" + err.Error())
			return
		}
		if err := a.writeClipboard(*content); err != nil {
			a.setStatus("剪贴板出错：" + err.Error())
			return
		}
		label := "已复制参考文献表："
		if citation {
			label = "已复制引注："
		} else if f.translator != "" {
			label = "已复制导出文本："
		}
		a.setStatus(label + truncate(content.Text, 80))
	})
}

func (a *App) quickCopyIDs() []int64 {
	if a.lib.chosen.Len() > 0 {
		if ids := a.topIDs(a.chosenIDs()); len(ids) > 0 {
			return ids
		}
	}
	if a.detail != nil && a.detail.ID != 0 {
		return []int64{a.detail.ID}
	}
	return nil
}

func (a *App) copyContent(ctx context.Context, ids []int64, citation bool) (*cite.Content, error) {
	if f := a.quickCopyFormat(ctx); f.translator != "" {
		if citation {
			return nil, errors.New("当前格式是导出格式，不能复制引注")
		}
		return a.quickCopyExportContent(ctx, ids, f.translator)
	}
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("没有可复制的文献")
	}
	if a.imp.quote != nil {
		return a.imp.quote(ctx, items, citation)
	}
	svc, err := a.citeRuntime()
	if err != nil {
		return nil, err
	}
	return a.quickCopyContent(ctx, svc, items, citation)
}

func (a *App) copyItems(ctx context.Context, ids []int64) ([]map[string]any, error) {
	items := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		lib, key, err := a.st.ItemLibrary(id)
		if err != nil {
			return nil, err
		}
		item, err := a.st.Item(ctx, lib, key)
		if err != nil {
			return nil, err
		}
		switch item.Data.ItemType {
		case "note", "attachment":
			continue
		}
		data, err := a.itemJSON(ctx, lib, item)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"key": key, "data": map[string]any(data)})
	}
	return items, nil
}

func (a *App) quickCopyContent(ctx context.Context, svc *cite.Service, items []map[string]any, citation bool) (*cite.Content, error) {
	f := a.quickCopyFormat(ctx)
	styleID := f.style
	if styleID == "" {
		var err error
		styleID, err = a.pickStyle(ctx)
		if err != nil {
			return nil, err
		}
	}
	conv, err := cite.NewConverter(f.locale)
	if err != nil {
		return nil, err
	}
	qc := cite.NewQuickCopy(svc, conv)
	qc.DefaultLocale = f.locale
	setting := "bibliography=" + styleID
	if f.html {
		setting = "bibliography/html=" + styleID
	}
	content, err := qc.Content(ctx, setting, items, citation)
	if err != nil {
		return nil, err
	}
	if content.Text == "" && content.HTML == "" {
		return nil, errors.New("样式没有输出")
	}
	return content, nil
}

func (a *App) writeClipboard(c cite.Content) error {
	if a.imp.clip != nil {
		return a.imp.clip(c)
	}
	reps := []transfer.Representation{transfer.Bytes(transfer.Text, []byte(c.Text))}
	if c.HTML != "" {
		reps = append(reps, transfer.Bytes(transfer.HTML, []byte(c.HTML)))
	}
	return mygo.Clipboard.Write(transfer.New(transfer.NewItem(reps...)))
}
