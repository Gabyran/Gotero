//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
	"gotero/internal/reader"
)

var errExportPDFMissing = errors.New("文件缺失")

var exportPDFCommentTags = regexp.MustCompile(`</?(i|b|sub|sup)>`)

type exportPDFTarget struct {
	id   int64
	key  string
	name string
	path string
	err  error
}

type exportPDFResult struct {
	written int
	skipped int
	annots  int
	failed  []string
}

func (r exportPDFResult) status() string {
	parts := []string{"已导出 " + itoa(r.written) + " 个 PDF"}
	if r.annots > 0 {
		parts = append(parts, itoa(r.annots)+" 条批注")
	}
	if r.skipped > 0 {
		parts = append(parts, "跳过 "+itoa(r.skipped)+" 个缺失文件")
	}
	if len(r.failed) > 0 {
		parts = append(parts, itoa(len(r.failed))+" 个失败："+r.failed[0])
	}
	return strings.Join(parts, "，")
}

func (a *App) exportPDFSelection() {
	targets := a.pdfExportTargets(context.Background(), a.chosenIDs())
	if len(targets) == 0 {
		a.setStatus("没有可导出的 PDF")
		return
	}
	if len(targets) == 1 {
		a.exportPDFOne(targets[0])
		return
	}
	a.bg(func() {
		dirs, err := a.openDialog(mygo.OpenDialogOptions{Title: "导出 PDF", Directory: true})
		if err != nil || len(dirs) == 0 || dirs[0] == "" {
			return
		}
		a.setStatus("正在导出 PDF…")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		a.setStatus(a.exportPDFBatch(ctx, targets, dirs[0]).status())
	})
}

func (a *App) exportPDFOne(t exportPDFTarget) {
	a.exportPDFWithTitle(t, "导出 PDF")
}

func (a *App) exportPDFWithTitle(t exportPDFTarget, title string) {
	if t.path == "" && t.err != nil {
		a.setStatus(t.err.Error())
		return
	}
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: t.name,
			Filters:     []mygo.FileFilter{{Name: "PDF", Extensions: []string{"pdf"}}},
		})
		if err != nil || path == "" {
			return
		}
		a.setStatus("正在导出 PDF…")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		n, err := a.exportPDFToPath(ctx, t, path)
		if err != nil {
			a.logf("export pdf: %v", err)
			a.setStatus("导出 PDF 失败：" + err.Error())
			return
		}
		msg := "已导出 " + filepath.Base(path)
		if n > 0 {
			msg += "（" + itoa(n) + " 条批注）"
		}
		a.setStatus(msg)
	})
}

func (a *App) exportPDFBatch(ctx context.Context, targets []exportPDFTarget, dir string) exportPDFResult {
	var res exportPDFResult
	used := map[string]bool{}
	for _, t := range targets {
		if err := ctx.Err(); err != nil {
			res.failed = append(res.failed, err.Error())
			break
		}
		if t.path == "" {
			res.skipped++
			continue
		}
		path := exportPDFUniqueName(dir, t.name, used)
		n, err := a.exportPDFToPath(ctx, t, path)
		switch {
		case errors.Is(err, errExportPDFMissing):
			res.skipped++
		case err != nil:
			res.failed = append(res.failed, t.name+"："+err.Error())
		default:
			res.written++
			res.annots += n
		}
	}
	return res
}

func (a *App) exportPDFToPath(ctx context.Context, t exportPDFTarget, path string) (int, error) {
	if t.path == "" {
		return 0, errExportPDFMissing
	}
	if path == "" {
		return 0, errors.New("没有选择保存位置")
	}
	if exportPDFSamePath(t.path, path) {
		return 0, errors.New("不能覆盖原文件，请选择别的文件名")
	}
	raw, err := os.ReadFile(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, errExportPDFMissing
		}
		return 0, err
	}
	data, n, err := a.exportPDFData(ctx, t, raw)
	if err != nil {
		return 0, err
	}
	if err := writeExportPDFFile(path, data); err != nil {
		return 0, err
	}
	return n, nil
}

func (a *App) exportPDFData(ctx context.Context, t exportPDFTarget, raw []byte) ([]byte, int, error) {
	list, err := a.st.Annotations(ctx, t.key)
	if err != nil {
		return nil, 0, err
	}
	anns := exportPDFAnnotations(list)
	if len(anns) == 0 {
		return raw, 0, nil
	}
	doc, err := pdf.OpenBytes(raw, pdf.Options{})
	if err != nil {
		if errors.Is(err, pdf.ErrPassword) {
			return nil, 0, errors.New("这个 PDF 有密码，无法写入批注")
		}
		return nil, 0, errors.New("这个 PDF 无法读取，可能已损坏")
	}
	defer doc.Close()
	out, err := zotero.WriteAnnotations(ctx, doc, anns)
	if err != nil {
		return nil, 0, errors.New("写入批注失败：" + err.Error())
	}
	return out, len(anns), nil
}

func exportPDFAnnotations(list []reader.Annotation) []zotero.Annotation {
	out := make([]zotero.Annotation, 0, len(list))
	for _, a := range list {
		d := a.Data
		if d.AnnotationIsExternal {
			continue
		}
		var pos zotero.Position
		if json.Unmarshal([]byte(d.AnnotationPosition), &pos) != nil {
			continue
		}
		tags := make([]string, 0, len(d.Tags))
		for _, t := range d.Tags {
			tags = append(tags, t.Tag)
		}
		out = append(out, zotero.Annotation{
			ID:           a.Key,
			Type:         d.AnnotationType,
			Position:     pos,
			DateModified: d.DateModified,
			AuthorName:   d.AnnotationAuthorName,
			Comment:      exportPDFCommentTags.ReplaceAllString(d.AnnotationComment, ""),
			Color:        d.AnnotationColor,
			Tags:         tags,
			PageLabel:    d.AnnotationPageLabel,
			Text:         d.AnnotationText,
			SortIndex:    d.AnnotationSortIndex,
		})
	}
	return out
}

func (a *App) pdfExportTargets(ctx context.Context, ids []int64) []exportPDFTarget {
	var out []exportPDFTarget
	seen := map[int64]bool{}
	add := func(id int64) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		if t, ok := a.pdfExportTarget(id); ok {
			out = append(out, t)
		}
	}
	for _, id := range ids {
		lib, key, err := a.st.ItemLibrary(id)
		if err != nil {
			continue
		}
		item, err := a.st.Item(ctx, lib, key)
		if err != nil {
			continue
		}
		switch item.Data.ItemType {
		case "attachment":
			if item.Data.ContentType == "application/pdf" {
				add(id)
			}
		case "note", "annotation":
		default:
			kids, err := a.st.Children(ctx, lib, key)
			if err != nil {
				continue
			}
			for _, k := range kids {
				if k.Data.ItemType != "attachment" || k.Data.ContentType != "application/pdf" {
					continue
				}
				if kid, err := a.st.ItemIDByKey(lib, k.Key); err == nil {
					add(kid)
				}
			}
		}
	}
	return out
}

func (a *App) pdfExportTarget(id int64) (exportPDFTarget, bool) {
	key, err := a.st.ItemKey(id)
	if err != nil {
		return exportPDFTarget{}, false
	}
	raw, _, err := a.st.AttachmentPath(id)
	if err != nil {
		return exportPDFTarget{}, false
	}
	name := attachmentBaseName(raw)
	if name == "" || name == "." {
		name = key + ".pdf"
	}
	path, pathErr := a.filePathOf(id)
	if pathErr != nil {
		path = ""
	}
	return exportPDFTarget{id: id, key: key, name: name, path: path, err: pathErr}, true
}

func exportPDFUniqueName(dir, name string, used map[string]bool) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; n++ {
		if !used[name] {
			if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
				used[name] = true
				return filepath.Join(dir, name)
			}
		}
		name = stem + "-" + itoa(n) + ext
	}
}

func exportPDFSamePath(src, dst string) bool {
	if exportPDFCanonical(src) == exportPDFCanonical(dst) {
		return true
	}
	s, err1 := os.Stat(src)
	d, err2 := os.Stat(dst)
	return err1 == nil && err2 == nil && os.SameFile(s, d)
}

func exportPDFCanonical(path string) string {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	if p, err := filepath.Abs(path); err == nil {
		path = p
	}
	return filepath.Clean(path)
}

func writeExportPDFFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".gotero-export-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
