//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
)

func (r *nativeReader) noteEditor(c *ui.Context, key, html string) {
	readOnly := func() {
		doc := richtext.NewDocument(note.Parse(html).Text)
		richtext.Editor(c, doc, richtext.EditorOptions{Label: "笔记", Placeholder: "未命名笔记", ReadOnly: true}).Grow(1)
	}
	id := int64(0)
	if r.opts.NoteDB != nil {
		if v, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, key); err == nil {
			id = v
		}
	}
	if id == 0 {
		readOnly()
		return
	}
	if r.ned == nil || r.ned.id != id {
		r.flushReaderNote()
		r.ned = loadNoteEditor(r.opts.NoteDB, r.opts.NoteHub, id)
		r.ned.cites = r.noteCitationActions()
	}
	r.ned.tick(c, r.opts.NoteDB, r.opts.NoteHub, r.saveReaderNote)
	noteBody(c, c.Theme(), r.ned)
}

func (r *nativeReader) saveReaderNote() {
	if r.ned == nil || r.opts.NoteDB == nil {
		return
	}
	if err := r.ned.save(r.opts.NoteDB, r.opts.NoteHub); err != nil {
		r.status = "笔记保存失败：" + err.Error()
		return
	}
	if r.opts.OnNoteSaved != nil {
		r.opts.OnNoteSaved(r.ned.id, r.ned.saved)
	}
}

func (r *nativeReader) flushReaderNote() bool {
	e := r.ned
	if e == nil || !e.dirty || r.opts.NoteDB == nil || r.opts.NoteHub == nil {
		return true
	}
	if err := e.save(r.opts.NoteDB, r.opts.NoteHub); err != nil {
		r.status = "笔记保存失败：" + err.Error()
		return false
	}
	if r.opts.OnNoteSaved != nil {
		r.opts.OnNoteSaved(e.id, e.saved)
	}
	return true
}

func (r *nativeReader) insertNoteParagraphs(paras string, item string) bool {
	e := r.ned
	if e == nil || e.note.ReadOnly || r.opts.NoteDB == nil {
		return true
	}
	n := note.Parse(newNoteHTML(paras, nil))
	if n.ReadOnly {
		return false
	}
	doc := e.doc
	doc.Edit(func(ed *richtext.Edit) {
		a, z := ed.Selection()
		runes := []rune(ed.Text().String())
		at := a
		if a > 0 && runes[a-1] != '\n' {
			ed.ReplaceString(a, a, "\n", richtext.Attributes{})
			at = a + 1
		}
		ed.Replace(at, z, n.Text)
		end := at + n.Text.Len()
		now := []rune(ed.Text().String())
		if end < len(now) && now[end] != '\n' {
			ed.ReplaceString(end, end, "\n", richtext.Attributes{})
		}
		ed.Select(end, end)
	})
	if item != "" {
		e.note.AddCitationItem(item)
	}
	return true
}
