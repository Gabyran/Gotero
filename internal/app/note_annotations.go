package app

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gotero/internal/cite"
	"gotero/internal/note"
	"gotero/internal/reader"
	"gotero/internal/store"
)

const annotationsNoteTime = "2006/1/2 15:04:05"

func annotationsHeading(t time.Time) string {
	return "<h1>批注<br>(" + t.Format(annotationsNoteTime) + ")</h1>"
}

func setStructField(dst any, name string, val any) {
	v := reflect.ValueOf(dst).Elem()
	f := v.FieldByName(name)
	if f.IsValid() && f.CanSet() {
		f.Set(reflect.ValueOf(val))
	}
}

func noteAnnotationOf(a reader.Annotation) noteAnnotation {
	var out noteAnnotation
	setStructField(&out, "Key", a.Data.Key)
	setStructField(&out, "Type", a.Data.AnnotationType)
	setStructField(&out, "Text", a.Data.AnnotationText)
	setStructField(&out, "Comment", a.Data.AnnotationComment)
	setStructField(&out, "Color", a.Data.AnnotationColor)
	setStructField(&out, "PageLabel", a.Data.AnnotationPageLabel)
	setStructField(&out, "Position", a.Data.AnnotationPosition)
	return out
}

func itemCitation(ctx context.Context, items noteStore, lib int, parentKey, attKey, base string) (*noteCitation, error) {
	parent, err := items.Item(ctx, lib, parentKey)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(parent.Data)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	conv, err := cite.NewConverter("en-US")
	if err != nil {
		return nil, err
	}
	csl, err := conv.ItemToCSL(data)
	if err != nil {
		return nil, err
	}
	out := &noteCitation{
		AttachmentURI: base + "/items/" + attKey,
	}
	setStructField(out, "ParentURI", base+"/items/"+parentKey)
	setStructField(out, "ItemData", csl)
	return out, nil
}

func buildAnnotationsNoteHTML(st *store.Store, attachments []string, citOf func(string) (*noteCitation, error), now time.Time) (string, int, error) {
	var paras []string
	item := ""
	for _, key := range attachments {
		cit, err := citOf(key)
		if err != nil {
			return "", 0, err
		}
		if cit != nil && item == "" {
			item = citationItemJSON(*cit)
		}
		list, err := st.Annotations(context.Background(), key)
		if err != nil {
			return "", 0, err
		}
		merges, err := st.AnnotationMerges(context.Background(), key)
		if err != nil {
			merges = map[string]string{}
		}
		for _, grp := range groupedReaderAnnotations(list, merges) {
			if p := annotationParagraph(noteAnnotationGroup(grp), cit); p != "" {
				paras = append(paras, p)
			}
		}
	}
	if len(paras) == 0 {
		return "", 0, nil
	}
	n := note.Parse(newNoteHTML(annotationsHeading(now)+strings.Join(paras, "\n"), nil))
	if n.ReadOnly {
		return "", 0, fmt.Errorf("这些批注含暂不支持的内容")
	}
	if item != "" {
		n.AddCitationItem(item)
	}
	return n.HTML(n.Text), len(paras), nil
}

func (a *App) hasAnnotations(id int64) bool {
	if a.st == nil {
		return false
	}
	n, err := a.st.CountAnnotations(id)
	return err == nil && n > 0
}

func (a *App) citationForItem(id int64) (func(string) (*noteCitation, error), error) {
	if id == 0 {
		return func(string) (*noteCitation, error) { return nil, nil }, nil
	}
	lib, key, err := a.st.ItemLibrary(id)
	if err != nil {
		return nil, err
	}
	libType := "user"
	if libs, err := a.st.Libraries(context.Background()); err == nil {
		for _, l := range libs {
			if l.ID == lib {
				libType = string(l.Type)
			}
		}
	}
	base := a.libraryURI(libType, lib)
	return func(attKey string) (*noteCitation, error) {
		return itemCitation(context.Background(), a.st, lib, key, attKey, base)
	}, nil
}

func (a *App) addNoteFromAnnotations(id int64) {
	parent, atts, err := a.st.AnnotationSources(id)
	if err != nil {
		a.setStatus("从批注添加笔记失败：" + err.Error())
		return
	}
	if len(atts) == 0 {
		a.setStatus("这个条目没有 PDF 附件")
		return
	}
	citOf, err := a.citationForItem(parent)
	if err != nil {
		a.setStatus("从批注添加笔记失败：" + err.Error())
		return
	}
	html, added, err := buildAnnotationsNoteHTML(a.st, atts, citOf, time.Now())
	if err != nil {
		a.setStatus("从批注添加笔记失败：" + err.Error())
		return
	}
	if added == 0 {
		a.setStatus("这些附件没有批注")
		return
	}
	noteID, err := a.st.NewNote(parent, 0)
	if err != nil {
		a.setStatus("无法新建笔记：" + err.Error())
		return
	}
	if err := a.st.SaveNote(noteID, html); err != nil {
		a.setStatus("笔记保存失败：" + err.Error())
		return
	}
	a.noteSaved(noteID, html)
	if parent != 0 {
		a.loadChildren()
		a.expandItem(parent)
		if d := a.sig().detail.Peek(); d != nil && d.ID == parent {
			if reloaded, err := a.st.Detail(parent); err == nil {
				a.sig().detail.Set(reloaded)
			}
		}
	}
	a.selDirty = true
	a.setStatus(fmt.Sprintf("已从 %d 条批注新建笔记", added))
}

func (r *nativeReader) hasAnnotations() bool {
	if r.opts.NoteDB == nil || r.opts.Key == "" {
		return false
	}
	id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, r.opts.Key)
	if err != nil || id == 0 {
		return false
	}
	n, err := r.opts.NoteDB.CountAnnotations(id)
	return err == nil && n > 0
}

func readerNotesField(r *nativeReader, name string) (reflect.Value, bool) {
	v := reflect.ValueOf(r).Elem().FieldByName("notes")
	if !v.IsValid() {
		return reflect.Value{}, false
	}
	f := v.FieldByName(name)
	return f, f.IsValid()
}

func (r *nativeReader) addNoteFromAnnotations() {
	st := r.opts.NoteDB
	if st == nil || r.opts.Notes == nil {
		r.status = "文档只读"
		return
	}
	parent := int64(0)
	if pf, ok := readerNotesField(r, "parent"); ok && pf.String() != "" {
		if id, err := st.ItemIDByKey(r.opts.LibraryID, pf.String()); err == nil {
			parent = id
		}
	}
	cit, err := r.noteCitation()
	if err != nil {
		r.status = "从批注添加笔记失败：" + err.Error()
		return
	}
	citOf := func(key string) (*noteCitation, error) {
		if cit == nil {
			return nil, nil
		}
		c := *cit
		c.AttachmentURI = r.libraryURI() + "/items/" + key
		return &c, nil
	}
	html, added, err := buildAnnotationsNoteHTML(st, []string{r.opts.Key}, citOf, time.Now())
	if err != nil {
		r.status = "从批注添加笔记失败：" + err.Error()
		return
	}
	if added == 0 {
		r.status = "这条附件没有批注"
		return
	}
	noteID, err := st.NewNote(parent, 0)
	if err != nil {
		r.status = "无法新建笔记：" + err.Error()
		return
	}
	if err := st.SaveNote(noteID, html); err != nil {
		r.status = "笔记保存失败：" + err.Error()
		return
	}
	n, err := st.Note(noteID)
	if err != nil {
		r.status = "无法打开新笔记：" + err.Error()
		return
	}
	if of, ok := readerNotesField(r, "open"); ok && of.CanSet() {
		of.SetBool(true)
	}
	r.setContextTab(paneNotes)
	if cf, ok := readerNotesField(r, "current"); ok && cf.CanSet() {
		cf.SetString(n.Key)
	}
	r.loadNotes()
	if r.opts.NoteHub != nil {
		r.opts.NoteHub.saved(noteID, html, nil)
	}
	if r.opts.OnNoteSaved != nil {
		r.opts.OnNoteSaved(noteID, html)
	}
	r.status = fmt.Sprintf("已从 %d 条批注新建笔记", added)
}
