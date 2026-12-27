package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
	"gotero/internal/reader"
	"gotero/internal/store"
)

type pdfAnnotImportState struct {
	mu   sync.Mutex
	busy map[int64]bool
}

type pdfAnnotationImport struct {
	imported int
	deleted  int
}

func (a *App) startPDFAnnotationImport(att int64) {
	if a.st == nil || att == 0 {
		return
	}
	if _, ct, err := a.st.AttachmentPath(att); err != nil || ct != "application/pdf" {
		return
	}
	a.bg(func() {
		key, err := a.st.ItemKey(att)
		if err != nil {
			return
		}
		res, err := a.importPDFAnnotations(context.Background(), att, key)
		if err != nil {
			a.logf("import pdf annotations: %v", err)
			return
		}
		if res.imported == 0 && res.deleted == 0 {
			return
		}
		a.onUI(func() { a.reloadPDFAnnotations(att, key) })
	})
}

func (a *App) wp3bFilePathOf(att int64) (string, error) {
	if p, err := a.filePathOf(att); err != nil || p != "" {
		return p, err
	}
	return a.st.AttachmentStoragePath(att)
}

func (a *App) importPDFAnnotations(ctx context.Context, att int64, key string) (pdfAnnotationImport, error) {
	var res pdfAnnotationImport
	if a.st == nil || key == "" {
		return res, nil
	}
	if !a.beginPDFAnnotationImport(att) {
		return res, nil
	}
	defer a.endPDFAnnotationImport(att)
	path, err := a.wp3bFilePathOf(att)
	if err != nil {
		return res, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return res, nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return res, nil
	}
	mtime := info.ModTime().UnixMilli()
	marker := store.ImportedAnnotationsMarker(key)
	last, marked := a.pdfAnnotMarker(marker)
	if marked && last/1000 >= mtime/1000 {
		return res, nil
	}
	stored, err := a.st.Annotations(ctx, key)
	if err != nil {
		return res, err
	}
	if !marked && hasExternalPDFAnnotations(stored) {
		return res, a.st.SetPref(marker, strconv.FormatInt(mtime, 10))
	}
	doc, err := pdf.Open(f, info.Size(), pdf.Options{})
	if err != nil {
		return res, err
	}
	current, _, err := zotero.ImportAnnotations(ctx, doc, nil)
	pages := doc.NumPages()
	doc.Close()
	if err != nil {
		return res, err
	}
	if len(current) == 0 && hasExternalPDFAnnotations(stored) && pages < 1 {
		return res, errors.New("PDF 没有可读的页面，跳过批注同步")
	}
	save, del := matchPDFAnnotations(current, stored)
	for i := range save {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if err := a.st.SaveAnnotation(ctx, externalAnnotationFromPDF(&save[i], key)); err != nil {
			return res, err
		}
		res.imported++
	}
	for _, k := range del {
		if err := a.st.DeleteAnnotation(ctx, k); err != nil {
			return res, err
		}
		res.deleted++
	}
	if err := a.st.SetPref(marker, strconv.FormatInt(mtime, 10)); err != nil {
		return res, err
	}
	return res, nil
}

func (a *App) pdfAnnotMarker(marker string) (int64, bool) {
	v := a.st.Pref(marker, "")
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func (a *App) beginPDFAnnotationImport(att int64) bool {
	h := a.hostApp()
	h.annotImport.mu.Lock()
	defer h.annotImport.mu.Unlock()
	if h.annotImport.busy == nil {
		h.annotImport.busy = map[int64]bool{}
	}
	if h.annotImport.busy[att] {
		return false
	}
	h.annotImport.busy[att] = true
	return true
}

func (a *App) endPDFAnnotationImport(att int64) {
	h := a.hostApp()
	h.annotImport.mu.Lock()
	delete(h.annotImport.busy, att)
	h.annotImport.mu.Unlock()
}

func (a *App) reloadPDFAnnotations(att int64, key string) {
	for _, t := range a.allTabs() {
		if t != nil && t.att == att && t.r != nil {
			t.r.loadAnnotations()
			t.r.wp3bBump()
		}
	}
	a.eachWindow(func(w *App) {
		w.syncFileMenu()
		w.invalidate()
	})
}

func hasExternalPDFAnnotations(list []reader.Annotation) bool {
	for _, a := range list {
		if a.Data.AnnotationIsExternal {
			return true
		}
	}
	return false
}

func matchPDFAnnotations(current []zotero.Annotation, stored []reader.Annotation) ([]zotero.Annotation, []string) {
	used := make([]bool, len(current))
	byGeom := map[string][]int{}
	for i := range current {
		g := annotationGeometry(&current[i])
		byGeom[g] = append(byGeom[g], i)
	}
	matched := make([]bool, len(stored))
	geoms := make([]string, len(stored))
	valid := make([]bool, len(stored))
	for i, s := range stored {
		if !s.Data.AnnotationIsExternal {
			continue
		}
		if g, ok := storedAnnotationGeometry(s.Data.AnnotationPosition, s.Data.AnnotationType); ok {
			geoms[i] = g
			valid[i] = true
		} else {
			matched[i] = true
		}
	}
	for i, s := range stored {
		if !valid[i] {
			continue
		}
		for _, ci := range byGeom[geoms[i]] {
			if used[ci] || current[ci].Comment != s.Data.AnnotationComment {
				continue
			}
			used[ci] = true
			matched[i] = true
			break
		}
	}
	for i := range stored {
		if !valid[i] || matched[i] {
			continue
		}
		for _, ci := range byGeom[geoms[i]] {
			if used[ci] {
				continue
			}
			used[ci] = true
			matched[i] = true
			break
		}
	}
	var save []zotero.Annotation
	for i := range current {
		if !used[i] {
			save = append(save, current[i])
		}
	}
	var del []string
	for i, s := range stored {
		if s.Data.AnnotationIsExternal && !matched[i] {
			del = append(del, s.Key)
		}
	}
	return save, del
}

func annotationGeometry(a *zotero.Annotation) string {
	return pdfAnnotationGeometry(a.Type, a.Position.PageIndex, a.Position.Rects, a.Position.Paths, a.Position.Width)
}

func storedAnnotationGeometry(position, typ string) (string, bool) {
	var pos zotero.Position
	if json.Unmarshal([]byte(position), &pos) != nil {
		return "", false
	}
	return pdfAnnotationGeometry(typ, pos.PageIndex, pos.Rects, pos.Paths, pos.Width), true
}

func pdfAnnotationGeometry(typ string, page int, rects, paths [][]float64, width float64) string {
	var b strings.Builder
	b.WriteString(typ)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(page))
	b.WriteByte('|')
	writeRoundedLists(&b, rects)
	b.WriteByte('|')
	writeRoundedLists(&b, paths)
	b.WriteByte('|')
	b.WriteString(strconv.FormatInt(roundTenth(width), 10))
	return b.String()
}

func writeRoundedLists(b *strings.Builder, lists [][]float64) {
	b.WriteByte('[')
	for i, list := range lists {
		if i > 0 {
			b.WriteByte(';')
		}
		for j, v := range list {
			if j > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.FormatInt(roundTenth(v), 10))
		}
	}
	b.WriteByte(']')
}

func roundTenth(v float64) int64 {
	f := math.Round(v * 10)
	if f == 0 {
		return 0
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int64(f)
}

func externalAnnotationFromPDF(in *zotero.Annotation, parent string) reader.Annotation {
	pos, err := json.Marshal(in.Position)
	if err != nil {
		pos = []byte(`{"pageIndex":0,"rects":[]}`)
	}
	tags := make([]reader.Tag, 0, len(in.Tags))
	for _, t := range in.Tags {
		tags = append(tags, reader.Tag{Tag: t})
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if in.DateModified == "" {
		in.DateModified = now
	}
	key := reader.GenerateKey()
	return reader.Annotation{
		Key:     key,
		Version: 1,
		Data: reader.AnnotationData{
			Key:                  key,
			Version:              1,
			ItemType:             "annotation",
			ParentItem:           parent,
			AnnotationType:       in.Type,
			AnnotationText:       in.Text,
			AnnotationComment:    in.Comment,
			AnnotationColor:      in.Color,
			AnnotationPageLabel:  in.PageLabel,
			AnnotationSortIndex:  in.SortIndex,
			AnnotationPosition:   string(pos),
			AnnotationAuthorName: in.AuthorName,
			AnnotationIsExternal: true,
			Tags:                 tags,
			DateAdded:            now,
			DateModified:         in.DateModified,
		},
	}
}
