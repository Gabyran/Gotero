package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/attachname"
	"gotero/internal/connector"
	"gotero/internal/importer"
	"gotero/internal/recognize"
)

func recognizable(ct string) bool {
	return ct == "application/pdf" || ct == "application/epub+zip"
}

func renamable(d connector.ItemData) bool {
	return (d.LinkMode == "imported_file" || d.LinkMode == "imported_url") && recognizable(d.ContentType)
}

func (a *App) recognizeID(id int64) {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		a.recognize(ctx, lib, key)
	})
}

func (a *App) recognize(ctx context.Context, lib int, key string) (connector.Item, error) {
	parent, err := a.recognizeItem(ctx, lib, key)
	if err != nil {
		a.setStatus(err.Error())
		return parent, err
	}
	a.setStatus("元数据抓取完成：" + truncate(parent.Data.Title, 60))
	id, _ := a.st.ItemIDByKey(lib, parent.Key)
	a.onUI(func() { a.refreshLibrary(id) })
	return parent, nil
}

func (a *App) recognizeItem(ctx context.Context, lib int, key string) (connector.Item, error) {
	att, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return connector.Item{}, err
	}
	if att.Data.ItemType != "attachment" || att.Data.ParentItem != "" || !recognizable(att.Data.ContentType) {
		return connector.Item{}, errors.New("只能为独立的 PDF 或 EPUB 附件检索元数据")
	}
	id, _ := a.st.ItemIDByKey(lib, key)
	path, err := a.filePathOf(id)
	if err != nil {
		return connector.Item{}, errors.New("文件未找到")
	}
	a.setStatus("正在检索元数据…")
	var ident recognize.Identifier
	var found bool
	if att.Data.ContentType == "application/epub+zip" {
		ident, found, err = recognize.EPUB(path)
	} else {
		ident, found, err = recognize.PDF(ctx, path)
	}
	if err != nil {
		return connector.Item{}, errors.New("无法从文件中读取文本")
	}
	if !found {
		return connector.Item{}, errors.New("未找到匹配的参考文献")
	}
	tr, release, err := a.translator(ctx)
	if err != nil {
		return connector.Item{}, err
	}
	res, err := tr.Lookup(ctx, ident.String())
	release()
	if err != nil {
		a.logf("recognize %s: %v", ident, err)
		return connector.Item{}, errors.New("未找到匹配的参考文献")
	}
	datas, err := toConnectorItems(res.Items)
	if err != nil {
		return connector.Item{}, err
	}
	var meta *connector.ItemData
	for i := range datas {
		if datas[i].ParentItem == "" && datas[i].ItemType != "note" && datas[i].ItemType != "attachment" {
			meta = &datas[i]
			break
		}
	}
	if meta == nil {
		return connector.Item{}, errors.New("未找到匹配的参考文献")
	}
	for _, k := range []string{"attachments", "notes", "seeAlso"} {
		delete(meta.Extra, k)
	}
	meta.Key = ""
	meta.Collections = att.Data.Collections
	saved, err := a.st.SaveItems(ctx, lib, []connector.ItemData{*meta})
	if err != nil {
		return connector.Item{}, err
	}
	parent := saved[0]
	data := att.Data.Clone()
	data.ParentItem = parent.Key
	data.Collections = nil
	data.Title = map[string]string{"application/pdf": "PDF", "application/epub+zip": "EPUB"}[data.ContentType]
	if _, err := a.st.UpdateItem(ctx, lib, data); err != nil {
		return parent, err
	}
	if a.shouldAutoRename(data) {
		if _, err := a.renameItem(ctx, lib, key); err != nil {
			a.logf("rename %s: %v", key, err)
		}
	}
	return parent, nil
}

func (a *App) renameAttachment(ctx context.Context, lib int, key string) {
	name, err := a.renameItem(ctx, lib, key)
	switch {
	case err != nil:
		a.setStatus(err.Error())
	case name != "":
		a.setStatus("文件已重命名为 " + name)
	}
}

func (a *App) renameID(id int64) {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.bg(func() {
		a.renameAttachment(context.Background(), lib, key)
		a.onUI(func() { a.refreshLibrary(id) })
	})
}

func (a *App) renameItem(ctx context.Context, lib int, key string) (string, error) {
	id, _ := a.st.ItemIDByKey(lib, key)
	unlock := a.lockFullTextItem(id)
	defer unlock()
	att, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return "", err
	}
	if att.Data.ParentItem == "" {
		return "", errors.New("这个附件没有上级条目")
	}
	parent, err := a.st.Item(ctx, lib, att.Data.ParentItem)
	if err != nil {
		return "", err
	}
	data := att.Data.Clone()
	var old string
	switch data.LinkMode {
	case "imported_file", "imported_url":
		old = a.st.StoragePath(key, data.Filename)
	case "linked_file":
		old, _ = data.Extra["path"].(string)
	}
	if old == "" || !filepath.IsAbs(old) {
		return "", errors.New("这个附件没有文件")
	}
	if _, err := os.Stat(old); err != nil {
		return "", errors.New("文件未找到")
	}
	name := attachname.RenameWith(a.renameTemplate(), parent.Data, filepath.Base(old))
	if name == filepath.Base(old) {
		return "", nil
	}
	next := filepath.Join(filepath.Dir(old), name)
	if _, err := os.Stat(next); err == nil && !strings.EqualFold(next, old) {
		return "", fmt.Errorf("文件已存在：%s", name)
	}
	if err := importer.RenameWithRetry(old, next); err != nil {
		return "", err
	}
	if data.LinkMode == "linked_file" {
		data.Extra["path"] = next
	} else {
		data.Filename = name
		delete(data.Extra, "path")
	}
	if _, err := a.st.UpdateItem(ctx, lib, data); err != nil {
		_ = importer.RenameWithRetry(next, old)
		return "", err
	}
	return name, nil
}
