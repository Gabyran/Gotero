package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/caj"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/platform"
)

func (a *App) attachmentFilePath(key string) (string, error) {
	ctx := context.Background()
	att, err := a.st.Attachment(ctx, key)
	if err != nil {
		return "", err
	}
	id, err := a.st.ItemIDByKey(att.LibraryID, key)
	if err != nil {
		return "", err
	}
	if id == 0 {
		return "", errors.New("找不到这个附件")
	}
	path, err := a.st.AttachmentLocalPath(id)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", errors.New("这个附件没有本地文件")
	}
	return path, nil
}

func replaceAttachmentFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gotero-pages-*.pdf")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if info, err := os.Stat(path); err == nil {
		_ = os.Chmod(tmp, info.Mode().Perm())
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (r *nativeReader) rewritePageFile(edit func(ctx context.Context, ed pdfapi.Editor) ([]byte, error)) error {
	app := r.opts.App
	if app == nil {
		return errors.New("阅读器不可用")
	}
	path, err := app.attachmentFilePath(r.opts.Key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if caj.IsCAJData(data) || caj.IsCAJExt(path) {
		return errors.New("CAJ 原文件不支持原地修改页面或目录，请先右键「转换为 PDF」")
	}
	ctx := context.Background()
	doc, err := app.nativeEngine().Open(ctx, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	editor, ok := doc.(pdfapi.Editor)
	if !ok {
		doc.Close()
		return pdfapi.ErrUnsupported
	}
	out, err := edit(ctx, editor)
	doc.Close()
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return errors.New("修改后的文件为空")
	}
	if platform.Normalize(runtime.GOOS) != platform.Windows {
		return replaceAttachmentFile(path, out)
	}
	released := app.releaseReaderDocsForPath(path, r)
	err = replaceAttachmentFile(path, out)
	for _, other := range released {
		if rerr := other.reopenDocument(); rerr != nil {
			other.status = "重新打开失败：" + rerr.Error()
		}
	}
	return err
}

func (r *nativeReader) releaseDocument() {
	if r.fillStop != nil {
		r.fillStop()
		r.fillStop = nil
	}
	r.fillWG.Wait()
	r.imgThumbs.setClosed(true)
	r.imgThumbs.wait()
	r.sched.Stop()
	r.tl.Close()
	if r.doc != nil {
		_ = r.doc.Close()
		r.doc = nil
	}
	if r.dispose != nil {
		r.dispose()
		r.dispose = nil
	}
	r.aiInvalidatePages()
}

func (a *App) releaseReaderDocsForPath(path string, self *nativeReader) []*nativeReader {
	var out []*nativeReader
	done := map[*nativeReader]bool{}
	for _, tab := range a.allTabs() {
		if tab == nil || tab.r == nil || done[tab.r] {
			continue
		}
		rd := tab.r
		done[rd] = true
		p, err := a.attachmentFilePath(rd.opts.Key)
		if err != nil || p != path {
			continue
		}
		rd.releaseDocument()
		if rd != self {
			out = append(out, rd)
		}
	}
	if self != nil && !done[self] {
		self.releaseDocument()
	}
	return out
}

func (r *nativeReader) reopenDocument() error {
	app := r.opts.App
	if app == nil {
		return errors.New("阅读器不可用")
	}
	if r.fillStop != nil {
		r.fillStop()
		r.fillStop = nil
	}
	r.fillWG.Wait()
	r.imgThumbs.setClosed(true)
	r.imgThumbs.wait()
	doc, dispose, err := app.openNativeDocument(r.opts.Key)
	if err != nil {
		if r.doc != nil {
			r.imgThumbs.setClosed(false)
		}
		return err
	}
	r.sched.Stop()
	old, release := r.doc, r.dispose
	r.doc, r.dispose = doc, dispose
	r.imgThumbs.setClosed(false)
	r.tl.Close()
	if old != nil {
		_ = old.Close()
	}
	if release != nil {
		release()
	}
	r.tl = nreader.NewTextLayer(doc)
	r.aiInvalidatePages()
	r.cache.Clear()
	for k := range r.bmps {
		r.dropBitmap(k)
	}
	r.sched = nreader.NewScheduler(doc, r.pool, r.cache, readerRenderWorkers())
	r.sched.Notify = r.tilesNotify(r.rawWake)
	r.sched.Start()
	r.pages = doc.PageCount()
	r.labels = make([]string, r.pages)
	for i := range r.labels {
		if l, err := doc.Label(i); err == nil {
			r.labels[i] = l
		} else {
			r.labels[i] = fmt.Sprint(i + 1)
		}
	}
	r.outline, _ = doc.Outline(context.Background())
	for _, p := range r.panes {
		p.layout = nil
		p.applied = 0
		p.layW = 0
		p.hist = readerHistory{}
		p.scroll, p.scrollX = 0, 0
		p.openPage = 0
	}
	r.links = linkCache{}
	r.sel = nreader.Selection{}
	r.hits = nil
	r.hitIdx = 0
	r.clearAnnotSelection()
	r.thumbSel.Clear()
	r.textEditKey = ""
	r.pageEditing = false
	return nil
}

func (r *nativeReader) thumbClick(page int, mods ui.Modifiers) {
	switch {
	case mods&ui.Shift != 0:
		lo, hi := r.thumbAnchor, page
		if lo > hi {
			lo, hi = hi, lo
		}
		for p := lo; p <= hi; p++ {
			if p >= 0 && p < r.pages {
				r.thumbSel.Add(p)
			}
		}
		r.thumbAnchor = page
	case mods&ui.Cmd != 0:
		if r.thumbSel.Has(page) {
			r.thumbSel.Remove(page)
		} else {
			r.thumbSel.Add(page)
		}
		r.thumbAnchor = page
	default:
		r.thumbSel.Clear()
		r.thumbSel.Add(page)
		r.thumbAnchor = page
		r.jumpToRecorded(page)
	}
}

func (r *nativeReader) focusThumbPage(page int) {
	if r.thumbSel.Has(page) {
		return
	}
	r.thumbSel.Clear()
	if page >= 0 && page < r.pages {
		r.thumbSel.Add(page)
	}
	r.thumbAnchor = page
}

func (r *nativeReader) thumbMenuPages(page int) []int {
	if r.thumbSel.Has(page) {
		return r.thumbPages(page)
	}
	if page >= 0 && page < r.pages {
		return []int{page}
	}
	return nil
}

func (r *nativeReader) thumbPageMenu(m *ui.Menu, page int) {
	pages := r.thumbMenuPages(page)
	off := r.opts.ReadOnly || r.opts.App == nil || len(pages) == 0
	m.Item("逆时针旋转").Disabled(off).OnClick(r.do(func() {
		r.focusThumbPage(page)
		r.rotateThumbPages(pages, 270)
	}))
	m.Item("顺时针旋转").Disabled(off).OnClick(r.do(func() {
		r.focusThumbPage(page)
		r.rotateThumbPages(pages, 90)
	}))
	m.Separator()
	m.Item("删除").Disabled(off).OnClick(r.do(func() {
		r.focusThumbPage(page)
		r.pageDelAsk = true
		r.pageDelPages = pages
	}))
}

func (r *nativeReader) thumbPages(page int) []int {
	out := make([]int, 0, r.thumbSel.Len())
	for i := range r.thumbSel {
		if i >= 0 && i < r.pages {
			out = append(out, i)
		}
	}
	if len(out) == 0 && page >= 0 && page < r.pages {
		out = append(out, page)
	}
	sort.Ints(out)
	return out
}

func (r *nativeReader) pageDeleteConfirm() {
	marginAlertWith(bind(r, &r.pageDelAsk), func() string { return "删除页面" }, func() string {
		return fmt.Sprintf("确定要从 PDF 文件中删除 %d 个页面吗？", len(r.pageDelPages))
	},
		ui.AlertButton{Label: "取消", OnClick: r.do(func() {
			r.pageDelAsk = false
			r.pageDelPages = nil
		})},
		ui.AlertButton{Label: "删除", OnClick: r.do(func() {
			pages := r.pageDelPages
			r.pageDelAsk = false
			r.pageDelPages = nil
			r.deleteThumbPages(pages)
		})},
	)
}

func (r *nativeReader) rotateThumbPages(pages []int, deg int) {
	if len(pages) == 0 {
		return
	}
	if r.opts.ReadOnly {
		r.status = "文档只读"
		return
	}
	sizes := r.pageSizes(pages)
	err := r.rewritePageFile(func(ctx context.Context, ed pdfapi.Editor) ([]byte, error) {
		return ed.RotatePages(ctx, pages, deg)
	})
	if err != nil {
		r.status = "旋转页面失败：" + err.Error()
		return
	}
	if err := r.reopenDocument(); err != nil {
		r.status = "旋转后重新打开失败：" + err.Error()
		return
	}
	r.rotateAnnotPositions(pages, sizes, deg)
	r.reopenAttachmentTabs()
	if len(pages) == 1 {
		r.status = "已旋转第 " + r.pageLabelAt(pages[0]) + " 页"
	} else {
		r.status = fmt.Sprintf("已旋转 %d 个页面", len(pages))
	}
	r.openPage = pages[0]
}

func (r *nativeReader) deleteThumbPages(pages []int) {
	if len(pages) == 0 {
		return
	}
	if r.opts.ReadOnly {
		r.status = "文档只读"
		return
	}
	if len(pages) >= r.pages {
		r.status = "至少要保留一页"
		return
	}
	oldPages := r.pages
	err := r.rewritePageFile(func(ctx context.Context, ed pdfapi.Editor) ([]byte, error) {
		return ed.DeletePages(ctx, pages)
	})
	if err != nil {
		r.status = "删除页面失败：" + err.Error()
		return
	}
	if err := r.reopenDocument(); err != nil {
		r.status = "删除后重新打开失败：" + err.Error()
		return
	}
	r.reindexAnnotsAfterDelete(pages, oldPages)
	r.reopenAttachmentTabs()
	target := pages[0]
	if target >= r.pages {
		target = r.pages - 1
	}
	r.openPage = target
	if len(pages) == 1 {
		r.status = fmt.Sprintf("已删除 1 个页面，共 %d 页", r.pages)
	} else {
		r.status = fmt.Sprintf("已删除 %d 个页面，共 %d 页", len(pages), r.pages)
	}
}

func (r *nativeReader) pageLabelAt(page int) string {
	if page >= 0 && page < len(r.labels) {
		return r.labels[page]
	}
	return strconv.Itoa(page + 1)
}

func (r *nativeReader) pageSizes(pages []int) map[int]pdfapi.Size {
	out := make(map[int]pdfapi.Size, len(pages))
	for _, p := range pages {
		if sz, err := r.doc.Size(p); err == nil {
			out[p] = sz
		}
	}
	return out
}

func (r *nativeReader) rotateAnnotPositions(pages []int, sizes map[int]pdfapi.Size, deg int) {
	if len(r.annots) == 0 {
		return
	}
	set := make(map[int]bool, len(pages))
	for _, p := range pages {
		set[p] = true
	}
	for i := range r.annots {
		a := &r.annots[i]
		if !set[a.Page] {
			continue
		}
		size := sizes[a.Page]
		if size.W <= 0 || size.H <= 0 {
			continue
		}
		for j := range a.Rects {
			a.Rects[j] = nreader.RotatePageRect(size, deg, a.Rects[j])
		}
		for j := range a.Paths {
			for k := range a.Paths[j] {
				x, y := nreader.RotatePagePoint(size, deg, a.Paths[j][k].X, a.Paths[j][k].Y)
				a.Paths[j][k] = nreader.Point{X: x, Y: y}
			}
		}
		a.SortIndex = nreader.SortIndex(a.Page, sortOffset(a.SortIndex), a.Rects)
		r.writeAnnotPosition(a)
	}
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
}

func (r *nativeReader) reindexAnnotsAfterDelete(deleted []int, oldPages int) {
	gone := make(map[int]bool, len(deleted))
	for _, p := range deleted {
		gone[p] = true
	}
	shift := make([]int, oldPages)
	next := 0
	for p := 0; p < oldPages; p++ {
		if gone[p] {
			shift[p] = -1
			continue
		}
		shift[p] = next
		next++
	}
	out := r.annots[:0]
	for _, a := range r.annots {
		if a.Page >= 0 && a.Page < len(shift) && shift[a.Page] < 0 {
			if r.opts.Store != nil {
				if err := r.opts.Store.DeleteAnnotation(context.Background(), a.Key); err != nil {
					r.status = "删除页面上的批注失败：" + err.Error()
				}
			}
			continue
		}
		if a.Page >= 0 && a.Page < len(shift) {
			a.Page = shift[a.Page]
			if a.Page < len(r.labels) {
				a.PageLabel = r.labels[a.Page]
			}
			a.SortIndex = nreader.SortIndex(a.Page, sortOffset(a.SortIndex), a.Rects)
			r.writeAnnotPosition(&a)
		}
		out = append(out, a)
	}
	r.annots = out
	r.pruneAnnotSel()
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
}

func (r *nativeReader) writeAnnotPosition(a *nreader.Annotation) {
	h := r.pageH(a.Page)
	switch {
	case a.Type == nreader.TypeText && len(a.Rects) > 0:
		a.Position = string(nreader.TextPositionJSON(a.Page, a.Rects, h, a.FontSize, a.Rotation))
	case len(a.Paths) > 0:
		a.Position = string(nreader.InkPositionJSON(a.Page, a.Paths, h))
	case len(a.Rects) > 0:
		a.Position = string(nreader.PositionJSON(a.Page, a.Rects, h))
	default:
		a.Position = fmt.Sprintf(`{"pageIndex":%d,"rects":[]}`, a.Page)
	}
	if r.opts.Store == nil {
		return
	}
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
		r.status = "保存批注位置失败：" + err.Error()
	}
}

func sortOffset(sortIndex string) int {
	parts := strings.Split(sortIndex, "|")
	if len(parts) < 2 {
		return 0
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0
	}
	return n
}
