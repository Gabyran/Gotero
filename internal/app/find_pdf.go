//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gotero/internal/attachname"
	"gotero/internal/findpdf"
)

type findPDFState struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
}

func (a *App) findPDFTargets(ids []int64) []int64 {
	var out []int64
	for _, id := range ids {
		if a.canFindPDF(id) {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) showFindPDF(ids []int64) bool {
	if len(ids) == 1 {
		return a.canFindPDF(ids[0])
	}
	return slices.ContainsFunc(ids, a.isRegular)
}

func (a *App) canFindPDF(id int64) bool {
	if !a.isRegular(id) {
		return false
	}
	switch a.best[id] {
	case "application/pdf", "application/epub+zip":
		return false
	}
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return false
	}
	item, err := a.st.Item(context.Background(), lib, key)
	if err != nil {
		return false
	}
	return strings.TrimSpace(item.Data.Field("DOI")) != "" || strings.TrimSpace(item.Data.URL) != ""
}

func (a *App) cancelFindPDF() {
	a.findPDF.mu.Lock()
	cancel := a.findPDF.cancel
	a.findPDF.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) findAvailableFiles(ids []int64) {
	targets := a.findPDFTargets(ids)
	if len(targets) == 0 {
		a.setStatus("未找到文件")
		return
	}
	a.findPDF.mu.Lock()
	if a.findPDF.running {
		a.findPDF.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.findPDF.running = true
	a.findPDF.cancel = cancel
	a.findPDF.mu.Unlock()

	a.setStatus("搜索可用文件…")
	a.bg(func() {
		defer func() {
			cancel()
			a.findPDF.mu.Lock()
			a.findPDF.running = false
			a.findPDF.cancel = nil
			a.findPDF.mu.Unlock()
		}()
		n := 0
		for _, id := range targets {
			if ctx.Err() != nil {
				return
			}
			if a.findPDFItem(ctx, id) {
				n++
			}
		}
		if n > 0 {
			a.setStatus(fmt.Sprintf("已添加 %d 个文件", n))
			a.onUI(func() { a.refreshLibrary(a.selID) })
			return
		}
		a.setStatus("未找到文件")
	})
}

func (a *App) findPDFItem(ctx context.Context, id int64) bool {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return false
	}
	item, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return false
	}
	dir, err := os.MkdirTemp("", "gotero-findpdf-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(dir)

	lookup := a.findPDFFn
	if lookup == nil {
		lookup = findpdf.Find
	}
	in := findpdf.Input{DOI: item.Data.Field("DOI"), URL: item.Data.URL}
	res, err := lookup(ctx, in, findpdf.Options{TempDir: dir})
	if err != nil {
		return false
	}
	src := res.Path
	if src == "" && len(res.Data) > 0 {
		src = filepath.Join(dir, "download.pdf")
		if err := os.WriteFile(src, res.Data, 0o644); err != nil {
			return false
		}
	}
	if src == "" {
		return false
	}
	name := attachname.RenameWith(a.renameTemplate(), item.Data, "download.pdf")
	path := filepath.Join(dir, name)
	if src != path {
		if err := os.Rename(src, path); err != nil {
			return false
		}
	}
	att, err := a.st.AddAttachment(id, path, false)
	if err != nil {
		return false
	}
	if err := a.st.SetField(att, "title", findPDFTitle(res.Version)); err != nil {
		return false
	}
	a.queueFullText(att)
	return true
}

func findPDFTitle(version string) string {
	switch version {
	case "acceptedVersion", "accepted":
		return "已接受版本"
	case "submittedVersion", "submitted":
		return "已提交版本"
	}
	return "全文"
}
