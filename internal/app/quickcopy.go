package app

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

func tryCurrentUI() (c *ui.Context) {
	defer func() {
		if recover() != nil {
			c = nil
		}
	}()
	return ui.Current()
}

func (a *App) currentClipContext() *ui.Context {
	if c := tryCurrentUI(); c != nil {
		return c
	}
	return a.expMD.clipCtx
}

func (a *App) wp2bQuickCopyFormat(ctx context.Context) quickCopyFormat {
	f := a.quickCopyFormat(ctx)
	if f.locale != "" || f.style != "" || f.translator != "" {
		return f
	}
	if a.st == nil {
		return f
	}
	f.locale = a.st.Pref(prefQuickCopyLang, "zh-CN")
	if raw := a.st.Pref(prefQuickCopy, ""); raw != "" {
		if p, err := cite.ParseQuickCopyFormat(raw); err == nil {
			switch p.Mode {
			case "bibliography":
				f.style, f.html = p.ID, p.ContentType == "html"
			case "export":
				f.translator = p.ID
			}
		}
	}
	if f.translator != "" {
		return f
	}
	if f.style == "" {
		f.style = a.st.Pref("cite.style", "")
	}
	if f.style == "" {
		if styles, err := cite.NewStyleManager(a.st).List(ctx); err == nil && len(styles) > 0 {
			f.style = styles[0].ID
		}
	}
	return f
}

func (a *App) quickCopy(citation bool) {
	ids := a.quickCopyIDs()
	if len(ids) == 0 {
		a.setStatus("先选一条条目")
		return
	}
	f := a.wp2bQuickCopyFormat(context.Background())
	if f.translator != "" && citation {
		a.setStatus("当前格式是导出格式，不能复制引注")
		return
	}
	uiCtx := a.currentClipContext()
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
		if a.imp.clip == nil && uiCtx != nil {
			data := clipboardTransferData(*content)
			uiCtx.Post(func() { uiCtx.Clipboard().SetData(data) })
		} else if err := a.writeClipboard(*content); err != nil {
			a.setStatus("剪贴板出错：" + err.Error())
			return
		}
		label := "已复制参考文献表："
		if citation {
			label = "已复制引注："
		} else if f.translator != "" {
			label = "已复制导出文本："
		}
		a.setStatus(label + wp2bTruncate(content.Text, 80))
	})
}

func (a *App) quickCopyIDs() []int64 {
	if a.wp2bChosenLen() > 0 {
		if ids := a.wp2bTopIDs(a.wp2bChosenIDs()); len(ids) > 0 {
			return ids
		}
	}
	if d := a.sig().detail.Peek(); d != nil && d.ID != 0 {
		return []int64{d.ID}
	}
	return nil
}

func (a *App) copyContent(ctx context.Context, ids []int64, citation bool) (*cite.Content, error) {
	if f := a.wp2bQuickCopyFormat(ctx); f.translator != "" {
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
	loaded, err := a.st.ItemsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(loaded))
	for _, item := range loaded {
		switch item.Data.ItemType {
		case "note", "attachment":
			continue
		}
		data, err := a.wp2bItemJSON(ctx, item.Library.ID, item)
		if err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"key": item.Key, "data": map[string]any(data)})
	}
	return items, nil
}

func (a *App) quickCopyContent(ctx context.Context, svc *cite.Service, items []map[string]any, citation bool) (*cite.Content, error) {
	f := a.wp2bQuickCopyFormat(ctx)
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

func clipboardTransferData(c cite.Content) transfer.Data {
	reps := []transfer.Representation{transfer.Bytes(transfer.Text, []byte(c.Text))}
	if c.HTML != "" {
		reps = append(reps, transfer.Bytes(transfer.HTML, []byte(c.HTML)))
	}
	return transfer.New(transfer.NewItem(reps...))
}

func (a *App) writeClipboard(c cite.Content) error {
	if a.imp.clip != nil {
		return a.imp.clip(c)
	}
	data := clipboardTransferData(c)
	if ctx := tryCurrentUI(); ctx != nil {
		ctx.Clipboard().SetData(data)
		return nil
	}
	if u := a.expMD.clipCtx; u != nil {
		u.Post(func() { u.Clipboard().SetData(data) })
		return nil
	}
	a.onUI(func() {
		if ctx := tryCurrentUI(); ctx != nil {
			ctx.Clipboard().SetData(data)
		}
	})
	return nil
}
