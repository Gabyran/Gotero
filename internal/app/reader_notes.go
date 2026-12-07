//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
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
	switch {
	case !r.notes.open:
		r.notes.open = true
		r.setContextTab(paneNotes)
		r.loadNotes()
	case r.contextTab() == paneNotes:
		r.notes.open = false
	default:
		r.setContextTab(paneNotes)
	}
}

func (r *nativeReader) loadNotes() {
	r.notes.loaded = true
	r.notes.err = ""
	if r.opts.NoteDB != nil {
		all, err := r.opts.NoteDB.ListNotes(r.opts.LibraryID, r.notes.applied, 0)
		if err != nil {
			r.notes.err = err.Error()
			return
		}
		r.notes.all = all
		if r.notes.shown == 0 {
			r.notes.shown = notesPageSize
		}
	}
	st := r.opts.Notes
	if st == nil {
		return
	}
	ctx := context.Background()
	att, err := st.Item(ctx, r.opts.LibraryID, r.opts.Key)
	if err != nil {
		r.notes.err = err.Error()
		return
	}
	r.notes.parent = att.Data.ParentItem
	r.notes.notes = nil
	if r.notes.parent == "" {
		return
	}
	kids, err := st.Children(ctx, r.opts.LibraryID, r.notes.parent)
	if err != nil {
		r.notes.err = err.Error()
		return
	}
	for _, k := range kids {
		if k.Data.ItemType == "note" {
			r.notes.notes = append(r.notes.notes, k)
		}
	}
	sort.SliceStable(r.notes.notes, func(i, j int) bool {
		return r.notes.notes[i].Data.DateModified > r.notes.notes[j].Data.DateModified
	})
}

func (r *nativeReader) noteByKey(key string) (connector.Item, bool) {
	for _, n := range r.notes.notes {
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
			return clipText(line, 80)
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
	return clipText(strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">").Replace(strings.Join(rest, " ")), 120)
}

func (r *nativeReader) newNote() (string, bool) {
	if r.opts.Notes == nil || r.opts.ReadOnly {
		r.status = "文档只读"
		return "", false
	}
	if !r.notes.loaded {
		r.loadNotes()
	}
	if r.notes.parent == "" {
		r.status = "没有上级条目"
		return "", false
	}
	saved, err := r.opts.Notes.SaveItems(context.Background(), r.opts.LibraryID, []connector.ItemData{{
		ItemType:   "note",
		ParentItem: r.notes.parent,
		Note:       newNoteHTML("", nil),
	}})
	if err != nil || len(saved) == 0 {
		r.status = fmt.Sprint("新建笔记失败：", err)
		return "", false
	}
	r.loadNotes()
	r.notes.current = saved[0].Key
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

func (r *nativeReader) noteCitation() (*noteCitation, error) {
	if r.notes.parent == "" {
		return nil, nil
	}
	return itemCitation(context.Background(), r.opts.Notes, r.opts.LibraryID, r.notes.parent, r.opts.Key, r.libraryURI())
}

func (r *nativeReader) noteAnnotation(a nreader.Annotation) noteAnnotation {
	text := a.Text
	if text == "" {
		text = r.filledText(a.Key)
	}
	if text == "" && len(a.Rects) > 0 && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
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
		return false
	}
	if !r.notes.loaded || r.notes.parent == "" {
		r.loadNotes()
	}
	if r.notes.parent == "" {
		r.status = "没有上级条目"
		return false
	}
	cit, err := r.noteCitation()
	if err != nil {
		r.status = "添加至笔记失败：" + err.Error()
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
		return false
	}
	item, uri := "", ""
	if cit != nil {
		item, uri = citationItemJSON(*cit), cit.ParentURI
	}
	if r.ned != nil && !r.ned.note.ReadOnly {
		if !r.insertNoteParagraphs(strings.TrimSuffix(paras.String(), "\n"), item) {
			r.status = "无法插入到当前笔记"
			return false
		}
		r.notes.open = true
		r.setContextTab(paneNotes)
		r.status = fmt.Sprintf("已添加 %d 条批注到笔记", added)
		return true
	}
	if r.ned != nil && r.opts.NoteDB != nil && r.notes.current != "" {
		if id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, r.notes.current); err == nil && id == r.ned.id && r.ned.dirty {
			if !r.flushReaderNote() {
				return false
			}
			r.loadNotes()
		}
	}
	var data connector.ItemData
	if n, ok := r.noteByKey(r.notes.current); ok {
		data = n.Data.Clone()
		data.Note = appendNoteHTML(data.Note, paras.String(), item, uri)
	} else {
		var items []string
		if item != "" {
			items = []string{item}
		}
		data = connector.ItemData{ItemType: "note", ParentItem: r.notes.parent, Note: newNoteHTML(paras.String(), items)}
	}
	saved, err := r.opts.Notes.SaveItems(context.Background(), r.opts.LibraryID, []connector.ItemData{data})
	if err != nil || len(saved) == 0 {
		r.status = fmt.Sprint("添加至笔记失败：", err)
		return false
	}
	r.ned = nil
	r.notes.open = true
	r.setContextTab(paneNotes)
	r.notes.current = saved[0].Key
	r.loadNotes()
	if r.opts.NoteHub != nil && r.opts.NoteDB != nil {
		if id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, saved[0].Key); err == nil && id != 0 {
			r.opts.NoteHub.saved(id, saved[0].Data.Note, nil)
		}
	}
	r.status = fmt.Sprintf("已添加 %d 条批注到笔记", added)
	return true
}

func (r *nativeReader) notesView(c *ui.Context) {
	if !r.notes.loaded {
		r.loadNotes()
	}
	r.applyNoteQuery(c)
	if title, html, ok := r.noteEntry(r.notes.current); ok {
		r.openNoteView(c, r.notes.current, title, html)
		return
	}
	r.notes.current = ""
	r.notesList(c)
}

func shortDate(s string) string {
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}
