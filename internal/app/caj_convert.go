//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/caj"
	"gotero/internal/connector"
)

func (a *App) isCAJAttachmentID(id int64) bool {
	if a.st == nil || id == 0 {
		return false
	}
	if p, ct, err := a.st.AttachmentPath(id); err == nil {
		name := strings.TrimPrefix(p, "storage:")
		return caj.IsCAJAttachment(ct, name)
	}
	return false
}

func (a *App) cajAttachmentTargets(ids []int64) []int64 {
	if a.st == nil || len(ids) == 0 {
		return nil
	}
	var out []int64
	seen := make(map[int64]bool, len(ids))
	add := func(id int64) {
		if id == 0 || seen[id] {
			return
		}
		if a.isCAJAttachmentID(id) {
			seen[id] = true
			out = append(out, id)
		}
	}

	for _, id := range ids {
		if a.isCAJAttachmentID(id) {
			add(id)
			continue
		}
		if _, _, err := a.st.AttachmentPath(id); err == nil {
			continue
		}
		if kids := a.kids[id]; len(kids) > 0 {
			for _, kid := range kids {
				c := a.kid[kid]
				if !c.Note && a.isCAJAttachmentID(kid) {
					add(kid)
				}
			}
			continue
		}
		if d, err := a.st.Detail(id); err == nil {
			for _, att := range d.Attachments {
				if a.isCAJAttachmentID(att.ID) {
					add(att.ID)
				}
			}
		}
	}
	return out
}

func (a *App) showConvertCAJ(ids []int64) bool {
	if a.inTrash() {
		return false
	}
	return len(a.cajAttachmentTargets(ids)) > 0
}

func cajConvertedPDFName(origFilename, origTitle string) (filename, title string) {
	base := strings.TrimSpace(origFilename)
	if base != "" {
		base = filepath.Base(strings.TrimPrefix(base, "storage:"))
		ext := filepath.Ext(base)
		if caj.IsCAJExt(base) {
			base = strings.TrimSuffix(base, ext)
		}
	}
	if base == "" {
		base = strings.TrimSpace(origTitle)
		if caj.IsCAJExt(base) {
			base = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}
	if base == "" || base == "." {
		base = "document"
	}
	filename = base + ".pdf"

	title = strings.TrimSpace(origTitle)
	if title == "" || strings.EqualFold(title, "CAJ") {
		title = "PDF"
	} else if caj.IsCAJExt(title) {
		title = strings.TrimSuffix(title, filepath.Ext(title)) + ".pdf"
	}
	return filename, title
}

func (a *App) convertCAJAttachment(ctx context.Context, attID int64) (connector.Item, error) {
	if a.st == nil {
		return connector.Item{}, errors.New("没有打开的文库")
	}
	lib, key, err := a.st.ItemLibrary(attID)
	if err != nil {
		return connector.Item{}, err
	}
	item, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return connector.Item{}, err
	}
	if item.Data.ItemType != "attachment" {
		return connector.Item{}, errors.New("目标不是附件")
	}

	rc, err := a.st.OpenAttachment(ctx, key)
	if err != nil {
		return connector.Item{}, err
	}
	raw, readErr := io.ReadAll(rc)
	rc.Close()
	if readErr != nil {
		return connector.Item{}, readErr
	}

	pdfBytes, err := caj.ConvertToPDF(ctx, raw)
	if err != nil {
		return connector.Item{}, err
	}

	origName := item.Data.Filename
	if strings.TrimSpace(origName) == "" {
		if rawPath, _, perr := a.st.AttachmentPath(attID); perr == nil && rawPath != "" {
			origName = strings.TrimPrefix(strings.TrimPrefix(rawPath, "attachments:"), "storage:")
		}
	}
	filename, title := cajConvertedPDFName(origName, item.Data.Title)
	if item.Data.ParentItem != "" && title == "PDF" {
		title = a.childTitle(ctx, dropTarget{lib: lib, parent: item.Data.ParentItem}, "application/pdf", filename)
	}

	data := connector.ItemData{
		ItemType:    "attachment",
		ParentItem:  item.Data.ParentItem,
		Title:       title,
		ContentType: "application/pdf",
		LinkMode:    "imported_file",
		Filename:    filename,
	}
	if item.Data.ParentItem == "" && len(item.Data.Collections) > 0 {
		data.Collections = append([]string(nil), item.Data.Collections...)
	}

	saved, err := a.st.SaveItems(ctx, lib, []connector.ItemData{data})
	if err != nil {
		return connector.Item{}, err
	}
	if err := a.st.SaveFile(ctx, saved[0].Key, connector.File{
		Data:        pdfBytes,
		ContentType: "application/pdf",
		Filename:    filename,
	}); err != nil {
		return saved[0], err
	}
	a.queueFullTextKey(saved[0].Key)
	return saved[0], nil
}

func (a *App) convertCAJToPDF(ids []int64) {
	targets := a.cajAttachmentTargets(ids)
	if len(targets) == 0 {
		return
	}
	a.setStatus(trf("正在将 %d 个 CAJ 转换为 PDF…", len(targets)))
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		okCount := 0
		var firstErr error
		var lastKey string
		for _, attID := range targets {
			saved, err := a.convertCAJAttachment(ctx, attID)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			okCount++
			lastKey = saved.Key
		}
		a.onUI(func() {
			if okCount > 0 {
				a.reload()
				if lastKey != "" {
					a.selectByKey(lastKey)
				}
			}
			switch {
			case okCount > 0 && firstErr == nil:
				a.setStatus(trf("已将 %d 个 CAJ 转换为 PDF（原文件已保留）", okCount))
			case okCount > 0 && firstErr != nil:
				a.setStatus(trf("已转换 %d/%d 个 CAJ（原文件已保留），部分失败：%s", okCount, len(targets), firstErr.Error()))
			case firstErr != nil:
				a.setStatus(trf("CAJ 转换失败：%s", firstErr.Error()))
			}
		})
	})
}

func (a *App) selectByKey(key string) {
	if a.st == nil || key == "" {
		return
	}
	libs, err := a.st.Libraries(context.Background())
	if err != nil {
		return
	}
	for _, lib := range libs {
		if id, err := a.st.ItemIDByKey(lib.ID, key); err == nil && id != 0 {
			a.showItemInLibrary(id)
			return
		}
	}
}
