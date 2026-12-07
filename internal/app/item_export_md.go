package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/mcpserver"
	"gotero/internal/mdexport"
	"gotero/internal/reader"
	"gotero/internal/store"
)

type exportMDPending struct {
	annotations int
	dir         string
	path        string
}

type exportMDState struct {
	pending *exportMDPending
	revSig  *ui.Signal[int]
	clipCtx *ui.Context
}

func (a *App) rememberClipContext() {
	c := ui.Current()
	a.expMD.clipCtx = c
	ui.OnCleanup(func() {
		if a.expMD.clipCtx == c {
			a.expMD.clipCtx = nil
		}
	})
}

func (s *exportMDState) rev() *ui.Signal[int] {
	if s.revSig == nil {
		s.revSig = ui.NewSignal(0)
	}
	return s.revSig
}

func (a *App) exportMDVisible(ids []int64) bool {
	items := a.sig().items.Peek()
	for _, id := range ids {
		if k, ok := a.kid[id]; ok {
			if exportMDPdfChild(k) {
				return true
			}
			continue
		}
		if i, ok := a.index[id]; ok && i >= 0 && i < len(items) && items[i].Type == "attachment" {
			if a.st != nil {
				if _, ct, err := a.st.AttachmentPath(id); err == nil && ct == "application/pdf" {
					return true
				}
			}
			continue
		}
		for _, kid := range a.kids[id] {
			if exportMDPdfChild(a.kid[kid]) {
				return true
			}
		}
	}
	return false
}

func exportMDPdfChild(k store.ChildRow) bool {
	return !k.Note && k.ContentType == "application/pdf"
}

func (a *App) exportMDTargets(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if k, ok := a.kid[id]; ok {
			if k.Note {
				continue
			}
			if k.Parent != 0 {
				id = k.Parent
			}
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func (a *App) exportMDAnnotations(ids []int64) {
	targets := a.exportMDTargets(ids)
	if len(targets) == 0 {
		a.setStatus("所选条目没有批注")
		return
	}
	dirs, err := a.wp2bOpenDialog(mygo.OpenDialogOptions{Title: "选择导出文件夹", Directory: true})
	if err != nil || len(dirs) == 0 || strings.TrimSpace(dirs[0]) == "" {
		return
	}
	dir := dirs[0]
	a.bg(func() {
		ctx := context.Background()
		used := map[string]bool{}
		total := 0
		first := ""
		for _, id := range targets {
			n, path, err := a.exportMDItem(ctx, id, dir, used)
			if err != nil {
				a.setStatus("导出批注出错：" + err.Error())
				return
			}
			if n == 0 {
				continue
			}
			total += n
			if first == "" {
				first = path
			}
		}
		if total == 0 {
			a.setStatus("所选条目没有批注")
			return
		}
		a.onUI(func() {
			a.expMD.pending = &exportMDPending{annotations: total, dir: dir, path: first}
			bumpRev(a.expMD.rev())
		})
	})
}

func (a *App) exportMDItem(ctx context.Context, id int64, dir string, used map[string]bool) (int, string, error) {
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return 0, "", err
	}
	detail, err := mcpserver.NewStoreBackend(a.st, lib).GetItem(ctx, key)
	if err != nil {
		return 0, "", err
	}
	meta := mdexport.Meta{
		Title:      detail.Title,
		Creators:   detail.Creators,
		Year:       exportMDYear(detail.Date),
		DOI:        detail.Fields["DOI"],
		URL:        detail.Fields["url"],
		ItemKey:    detail.Key,
		Tags:       detail.Tags,
		ColorNames: a.annotColorNames(),
	}
	var anns []reader.Annotation
	if detail.ItemType == "attachment" {
		meta = mdexport.Meta{Title: detail.Title, ItemKey: detail.Key, ColorNames: a.annotColorNames()}
		list, err := a.st.Annotations(ctx, detail.Key)
		if err != nil {
			return 0, "", err
		}
		anns = list
	} else {
		for _, att := range detail.Attachments {
			if att.ContentType != "application/pdf" {
				continue
			}
			list, err := a.st.Annotations(ctx, att.Key)
			if err != nil {
				return 0, "", err
			}
			anns = append(anns, list...)
		}
	}
	if len(anns) == 0 {
		return 0, "", nil
	}
	name := mdexport.FileName(meta)
	if used[strings.ToLower(name)] {
		meta.FileStem = name + " (" + detail.Key + ")"
	}
	used[strings.ToLower(mdexport.FileName(meta))] = true
	path, err := mdexport.Export(dir, meta, anns, func(k string) ([]byte, error) {
		return a.st.AnnotationImage(ctx, k)
	})
	if err != nil {
		return 0, "", err
	}
	return len(anns), path, nil
}

func (a *App) exportMDToast() {
	c := ui.Current()
	rev := a.expMD.rev()
	ui.Watch(rev.Get, func(int, int) {
		if a.expMD.pending == nil {
			return
		}
		c.After(0, func() {
			p := a.expMD.pending
			if p == nil {
				return
			}
			a.expMD.pending = nil
			c.ToastAction(fmt.Sprintf("已导出 %d 条批注到 %s", p.annotations, exportMDDirName(p.dir)), revealLabel(), func() {
				a.revealPathInFinder(p.path)
			})
		})
	})
}

func exportMDDirName(dir string) string {
	clean := filepath.Clean(dir)
	base := filepath.Base(clean)
	parent := filepath.Base(filepath.Dir(clean))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return base
	}
	return parent + "/" + base
}

func exportMDYear(date string) string {
	for i := 0; i+4 <= len(date); i++ {
		if exportMDYearDigits(date[i : i+4]) {
			return date[i : i+4]
		}
	}
	return ""
}

func exportMDYearDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
