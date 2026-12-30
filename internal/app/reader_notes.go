package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/nreader"
	"gotero/internal/store"
)

type noteStore interface {
	Item(ctx context.Context, libraryID int, key string) (connector.Item, error)
	Children(ctx context.Context, libraryID int, parentKey string) ([]connector.Item, error)
	SaveItems(ctx context.Context, libraryID int, datas []connector.ItemData) ([]connector.Item, error)
}

type annotDrag struct{ key string }

type notesPane struct {
	open    bool
	loaded  bool
	parent  string
	notes   []connector.Item
	all     []store.NoteRow
	query   string
	applied string
	due     time.Time
	dirty   bool
	shown   int
	folded  map[string]bool
	current string
	err     string
}

func (r *nativeReader) toggleNotes() {
	np := r.notesPtr()
	switch {
	case !np.open:
		np.open = true
		r.setContextTab(paneNotes)
		r.loadNotes()
	case r.contextTab() == paneNotes:
		np.open = false
	default:
		r.setContextTab(paneNotes)
	}
	r.rememberContext()
	r.wp3bBumpNotes()
	r.wp3bBump()
}

func (r *nativeReader) loadNotes() {
	r.loadNotesFromStore()
	r.wp3bBumpNotes()
}

func (r *nativeReader) loadNotesFromStore() {
	np := r.notesPtr()
	np.loaded = true
	np.err = ""
	if r.opts.NoteDB != nil {
		all, err := r.opts.NoteDB.ListNotes(r.opts.LibraryID, np.applied, 0)
		if err != nil {
			np.err = err.Error()
			return
		}
		np.all = all
		if np.shown == 0 {
			np.shown = notesPageSize
		}
	}
	st := r.opts.Notes
	if st == nil {
		return
	}
	ctx := context.Background()
	att, err := st.Item(ctx, r.opts.LibraryID, r.opts.Key)
	if err != nil {
		np.err = err.Error()
		return
	}
	np.parent = att.Data.ParentItem
	np.notes = nil
	if np.parent == "" {
		return
	}
	kids, err := st.Children(ctx, r.opts.LibraryID, np.parent)
	if err != nil {
		np.err = err.Error()
		return
	}
	for _, k := range kids {
		if k.Data.ItemType == "note" {
			np.notes = append(np.notes, k)
		}
	}
	sort.SliceStable(np.notes, func(i, j int) bool {
		return np.notes[i].Data.DateModified > np.notes[j].Data.DateModified
	})
}

func (r *nativeReader) noteByKey(key string) (connector.Item, bool) {
	for _, n := range r.notesPtr().notes {
		if n.Key == key {
			return n, true
		}
	}
	return connector.Item{}, false
}

var (
	noteBreak = regexp.MustCompile(`(?i)</(p|h[1-6]|div|li|blockquote|pre)>|<br\s*/?>`)
	noteTag   = regexp.MustCompile(`<[^>]*>`)
)

func noteHeading(html string) string {
	s := noteBreak.ReplaceAllString(html, "\n")
	s = noteTag.ReplaceAllString(s, "")
	s = strings.NewReplacer("&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#039;", "'", "&#39;", "'", "&amp;", "&").Replace(s)
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return wp3bClipText(line, 80)
		}
	}
	return ""
}

func noteSnippet(html string) string {
	s := noteBreak.ReplaceAllString(html, "\n")
	s = noteTag.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	var rest []string
	seen := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !seen {
			seen = true
			continue
		}
		rest = append(rest, line)
	}
	return wp3bClipText(strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(strings.Join(rest, " ")), 120)
}

func (r *nativeReader) newNote() (string, bool) {
	if r.opts.Notes == nil || r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return "", false
	}
	np := r.notesPtr()
	if !np.loaded {
		r.loadNotes()
	}
	if np.parent == "" {
		r.status = "没有上级条目"
		r.wp3bBump()
		return "", false
	}
	saved, err := r.opts.Notes.SaveItems(context.Background(), r.opts.LibraryID, []connector.ItemData{{
		ItemType:   "note",
		ParentItem: np.parent,
		Note:       newNoteHTML("", nil),
	}})
	if err != nil || len(saved) == 0 {
		r.status = fmt.Sprint("新建笔记失败：", err)
		r.wp3bBump()
		return "", false
	}
	r.loadNotes()
	np.current = saved[0].Key
	r.wp3bBumpNotes()
	r.wp3bBump()
	return saved[0].Key, true
}

func (r *nativeReader) libraryURI() string {
	if r.opts.LibraryURI != "" {
		return strings.TrimSuffix(r.opts.LibraryURI, "/")
	}
	if r.opts.LibraryType == string(connector.LibraryTypeGroup) {
		return fmt.Sprintf("http://zotero.org/groups/%d", r.opts.LibraryID)
	}
	return "http://zotero.org/users/local/gotero"
}

func wp3bItemCitation(ctx context.Context, items noteStore, lib int, parentKey, attKey, base string) (*noteCitation, error) {
	if len(hubScopeOptions) > 0 {
		return itemCitation(ctx, items, lib, parentKey, attKey, base)
	}
	if items == nil {
		return nil, nil
	}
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
	return &noteCitation{
		AttachmentURI: base + "/items/" + attKey,
		ParentURI:     base + "/items/" + parentKey,
		ItemData:      csl,
	}, nil
}

func (r *nativeReader) noteCitation() (*noteCitation, error) {
	np := r.notesPtr()
	if np.parent == "" {
		return nil, nil
	}
	return wp3bItemCitation(context.Background(), r.opts.Notes, r.opts.LibraryID, np.parent, r.opts.Key, r.libraryURI())
}

func (r *nativeReader) noteAnnotation(a nreader.Annotation) noteAnnotation {
	text := a.Text
	if text == "" {
		text = r.filledText(a.Key)
	}
	if text == "" && r.tl != nil && len(a.Rects) > 0 && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
		if p, err := r.tl.Page(context.Background(), a.Page); err == nil {
			text = p.TextIn(a.Rects)
		}
	}
	return noteAnnotation{
		Key:       a.Key,
		Type:      a.Type,
		Text:      text,
		Comment:   a.Comment,
		Color:     nreader.ColorHex(a.Color),
		PageLabel: a.PageLabel,
		Position:  r.toReader(a).Data.AnnotationPosition,
	}
}

func (r *nativeReader) noteGroupParagraph(g annotGroup, cit *noteCitation) string {
	lead, ok := r.annotationByKey(g.key)
	if !ok || lead.External {
		return ""
	}
	na := r.noteAnnotation(lead)
	if g.merged {
		na.Text = r.groupText(g)
		na.PageLabel = g.pageLabel()
	}
	return annotationParagraph(na, cit)
}

func (r *nativeReader) addToNote(keys ...string) bool {
	if r.opts.Notes == nil || r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	np := r.notesPtr()
	if !np.loaded || np.parent == "" {
		r.loadNotes()
	}
	if np.parent == "" {
		r.status = "没有上级条目"
		r.wp3bBump()
		return false
	}
	cit, err := r.noteCitation()
	if err != nil {
		r.status = "添加至笔记失败：" + err.Error()
		r.wp3bBump()
		return false
	}
	r.ensureGroups()
	var paras strings.Builder
	added := 0
	seen := map[string]bool{}
	for _, key := range keys {
		g, ok := r.groupFor(key)
		if ok {
			if seen[g.key] {
				continue
			}
			seen[g.key] = true
			if p := r.noteGroupParagraph(g, cit); p != "" {
				paras.WriteString(p + "\n")
				added++
			}
			continue
		}
		a, ok := r.annotationByKey(key)
		if !ok || a.External {
			continue
		}
		if p := annotationParagraph(r.noteAnnotation(a), cit); p != "" {
			paras.WriteString(p + "\n")
			added++
		}
	}
	if added == 0 {
		r.status = "这条批注没有可加入笔记的内容"
		r.wp3bBump()
		return false
	}
	item, uri := "", ""
	if cit != nil {
		item, uri = citationItemJSON(*cit), cit.ParentURI
	}
	nedP := r.nedPtr()
	ned := *nedP
	if ned != nil && ned.note != nil && !ned.note.ReadOnly {
		if !r.insertNoteParagraphs(strings.TrimSuffix(paras.String(), "\n"), item) {
			r.status = "无法插入到当前笔记"
			r.wp3bBump()
			return false
		}
		r.saveReaderNote()
		r.loadNotes()
		np.open = true
		r.setContextTab(paneNotes)
		r.status = fmt.Sprintf("已添加 %d 条批注到笔记", added)
		r.wp3bBumpNotes()
		r.wp3bBump()
		return true
	}
	if ned != nil && r.opts.NoteDB != nil && np.current != "" {
		if id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, np.current); err == nil && id == ned.id && ned.dirty {
			if !r.flushReaderNote() {
				return false
			}
			r.loadNotes()
		}
	}
	var data connector.ItemData
	if n, ok := r.noteByKey(np.current); ok {
		data = n.Data.Clone()
		data.Note = appendNoteHTML(data.Note, paras.String(), item, uri)
	} else {
		var items []string
		if item != "" {
			items = []string{item}
		}
		data = connector.ItemData{ItemType: "note", ParentItem: np.parent, Note: newNoteHTML(paras.String(), items)}
	}
	saved, err := r.opts.Notes.SaveItems(context.Background(), r.opts.LibraryID, []connector.ItemData{data})
	if err != nil || len(saved) == 0 {
		r.status = fmt.Sprint("添加至笔记失败：", err)
		r.wp3bBump()
		return false
	}
	*nedP = nil
	np.open = true
	r.setContextTab(paneNotes)
	np.current = saved[0].Key
	r.loadNotes()
	if r.opts.NoteHub != nil && r.opts.NoteDB != nil {
		if id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, saved[0].Key); err == nil && id != 0 {
			r.opts.NoteHub.saved(id, saved[0].Data.Note, nil)
		}
	}
	r.status = fmt.Sprintf("已添加 %d 条批注到笔记", added)
	r.wp3bBumpNotes()
	r.wp3bBump()
	return true
}

func (r *nativeReader) notesView() {
	sg := r.wp3bSigs()
	np := r.notesPtr()
	if !np.loaded {
		r.loadNotesFromStore()
	}
	ui.DynamicOn(func() string {
		sg.notesRev.Get()
		if np.current == "" {
			return ""
		}
		if _, _, ok := r.noteEntry(np.current); !ok {
			return ""
		}
		return np.current
	}, func(cur string) {
		if cur == "" {
			np.current = ""
			r.notesList()
			return
		}
		title, html, ok := r.noteEntry(cur)
		if !ok {
			np.current = ""
			r.notesList()
			return
		}
		r.openNoteView(cur, title, html)
	})
}

func shortDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
