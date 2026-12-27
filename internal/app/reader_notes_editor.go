package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
)

const wp3bNoteSaveDelay = time.Second

func (r *nativeReader) noteEditor(key, html string) {
	c := ui.Current()
	readOnly := func() {
		parsed := note.Parse(html)
		dressReadOnlyNoteAtoms(parsed.Text)
		doc := richtext.NewDocument(parsed.Text)
		richtext.Editor(doc, richtext.EditorOptions{
			Label:       "笔记",
			Placeholder: "未命名笔记",
			ReadOnly:    true,
		}).Style(s.Grow(1))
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
	nedP := r.nedPtr()
	if *nedP == nil || (*nedP).id != id {
		r.flushReaderNote()
		e := loadNoteEditor(r.opts.NoteDB, r.opts.NoteHub, id)
		if e == nil && r.opts.NoteDB != nil {

			n, err := r.opts.NoteDB.Note(id)
			var parsed *note.Note
			var saved string
			if err != nil {
				parsed = note.Parse("")
				parsed.ReadOnly = true
			} else {
				saved = n.HTML
				parsed = note.Parse(n.HTML)
			}
			doc := richtext.NewDocument(parsed.Text)
			doc.SetSelection(0, 0)
			e = &noteEditor{
				id:    id,
				note:  parsed,
				doc:   doc,
				saved: saved,
			}
		}
		if e != nil {
			e.cites = r.noteCitationActions()
			e.saveFn = r.saveReaderNote
		}
		*nedP = e
	}
	ned := *nedP
	if ned == nil {
		readOnly()
		return
	}
	if len(hubScopeOptions) > 0 {
		noteBody(themeSnap(c), ned)
		if r.opts.App != nil && ned.el.Valid() && !(ned.note != nil && ned.note.ReadOnly) {
			r.opts.App.trackReaderTextInput(ned.el)
		}
		return
	}

	var saveTimer func()
	ui.OnCleanup(func() {
		if saveTimer != nil {
			saveTimer()
		}
	})
	ed := richtext.Editor(ned.doc, richtext.EditorOptions{
		Label:       "笔记",
		Placeholder: "输入笔记内容…",
		ReadOnly:    ned.note != nil && ned.note.ReadOnly,
		OnChange: func() {
			if ned.note != nil && ned.note.ReadOnly {
				return
			}
			ned.convertTypedMath()
			ned.dirty = true
			if saveTimer != nil {
				saveTimer()
			}
			saveTimer = c.After(wp3bNoteSaveDelay, func() {
				r.saveReaderNote()
			})
		},
	})
	if ned.focus {
		ned.focus = false
		ed.AutoFocus()
	}
	ed.Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceGroup, spacePair))
	if r.opts.App != nil && !(ned.note != nil && ned.note.ReadOnly) {
		r.opts.App.trackReaderTextInput(ed)
	}
}

func (r *nativeReader) saveReaderNote() {
	ned := *r.nedPtr()
	if ned == nil || r.opts.NoteDB == nil {
		return
	}
	if len(hubScopeOptions) > 0 {
		if err := ned.save(r.opts.NoteDB, r.opts.NoteHub); err != nil {
			r.status = "笔记保存失败：" + err.Error()
			r.wp3bBump()
			return
		}
	} else {
		ned.dirty = false
		if ned.note != nil && !ned.note.ReadOnly && ned.doc != nil {
			html := ned.note.HTML(ned.doc.Text())
			if html != ned.saved {
				if err := r.opts.NoteDB.SaveNote(ned.id, html); err != nil {
					r.status = "笔记保存失败：" + err.Error()
					r.wp3bBump()
					return
				}
				ned.saved = html
				if r.opts.NoteHub != nil {
					r.opts.NoteHub.saved(ned.id, html, ned)
				}
			}
		}
	}
	if r.opts.OnNoteSaved != nil {
		r.opts.OnNoteSaved(ned.id, ned.saved)
	}
}

func (r *nativeReader) flushReaderNote() bool {
	e := *r.nedPtr()
	if e == nil || !e.dirty || r.opts.NoteDB == nil {
		return true
	}
	if len(hubScopeOptions) > 0 {
		if r.opts.NoteHub == nil {
			return true
		}
		if err := e.save(r.opts.NoteDB, r.opts.NoteHub); err != nil {
			r.status = "笔记保存失败：" + err.Error()
			r.wp3bBump()
			return false
		}
	} else {
		e.dirty = false
		if e.note != nil && !e.note.ReadOnly && e.doc != nil {
			html := e.note.HTML(e.doc.Text())
			if html != e.saved {
				if err := r.opts.NoteDB.SaveNote(e.id, html); err != nil {
					r.status = "笔记保存失败：" + err.Error()
					r.wp3bBump()
					return false
				}
				e.saved = html
				if r.opts.NoteHub != nil {
					r.opts.NoteHub.saved(e.id, html, e)
				}
			}
		}
	}
	if r.opts.OnNoteSaved != nil {
		r.opts.OnNoteSaved(e.id, e.saved)
	}
	return true
}

func (r *nativeReader) insertNoteParagraphs(paras string, item string) bool {
	e := *r.nedPtr()
	if e == nil || e.note == nil || e.note.ReadOnly || r.opts.NoteDB == nil {
		return true
	}
	n := note.Parse(newNoteHTML(paras, nil))
	if n.ReadOnly {
		return false
	}
	doc := e.doc
	if doc == nil {
		return false
	}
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
	e.dirty = true
	return true
}
