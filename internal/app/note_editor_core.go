package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
	"gotero/internal/store"
)

type noteHubEntry struct {
	rev  uint64
	html string
	from *noteEditor
}

type noteHub struct {
	rev  uint64
	last map[int64]noteHubEntry
}

func (h *noteHub) saved(id int64, html string, from *noteEditor) {
	h.rev++
	if h.last == nil {
		h.last = make(map[int64]noteHubEntry)
	}
	h.last[id] = noteHubEntry{rev: h.rev, html: html, from: from}
}

func (h *noteHub) newer(id int64, since uint64, self *noteEditor) (string, uint64, bool) {
	e, ok := h.last[id]
	if !ok || e.rev <= since || e.from == self {
		return "", 0, false
	}
	return e.html, e.rev, true
}

func (a *App) noteHub() *noteHub {
	if a.nhub == nil {
		a.nhub = &noteHub{}
	}
	return a.nhub
}

func loadNoteEditor(st *store.Store, hub *noteHub, id int64) *noteEditor {
	e := &noteEditor{id: id, mathPos: -1}
	n, err := st.Note(id)
	if err != nil {
		e.failed = err.Error()
		e.note = note.Parse("")
		e.note.ReadOnly = true
	} else {
		e.parent, e.saved = n.Parent, n.HTML
		e.note = note.Parse(n.HTML)
	}
	e.doc = richtext.NewDocument(e.note.Text)
	e.doc.SetSelection(0, 0)
	e.seen = ui.Untrack(e.doc.Version)
	e.rev = hub.rev
	if st != nil {
		if lib, _, err := st.ItemLibrary(id); err == nil {
			e.lib = lib
		}
		if r, err := st.Query(`SELECT added, modified FROM items WHERE id=?`, id); err == nil && r.Next() {
			e.added = r.Str("added")
			e.modified = r.Str("modified")
		}
		if e.parent != 0 {
			if r, err := st.Query(`SELECT title FROM items WHERE id=?`, e.parent); err == nil && r.Next() {
				e.parentTitle = r.Str("title")
			}
			if n, err := st.CountAnnotations(e.parent); err == nil {
				e.parentAnnots = n
			}
			if r, err := st.Query(`SELECT count(*) AS n FROM attachments a JOIN items i ON i.id=a.item WHERE a.parent=? AND i.deleted=0`, e.parent); err == nil && r.Next() {
				e.parentAtts = int(r.Int("n"))
			}
		}
	}
	e.dressNoteAtoms(st)
	return e
}

func (e *noteEditor) save(st *store.Store, hub *noteHub) error {
	err := e.saveQuiet(st, hub)
	e.syncSignals()
	return err
}

func (e *noteEditor) saveQuiet(st *store.Store, hub *noteHub) error {
	e.dirty = false
	if e.note.ReadOnly || e.viewOnly {
		return nil
	}
	html := e.note.HTML(ui.Untrack(e.doc.Text))
	if html == e.saved {
		return nil
	}
	if err := st.SaveNote(e.id, html); err != nil {
		e.failed = err.Error()
		return err
	}
	e.saved, e.failed = html, ""
	e.modified = time.Now().UTC().Format("2006-01-02 15:04:05")
	hub.saved(e.id, html, e)
	e.rev = hub.rev
	return nil
}

func (e *noteEditor) tick(st *store.Store, hub *noteHub, save func()) {
	if v := e.doc.Version(); v != e.seen {
		e.seen = v
		if !e.note.ReadOnly && !e.viewOnly {
			e.dirty = true
			e.due = time.Now().Add(noteSaveDelay)
		}
	}
	if e.dirty && !e.due.IsZero() && !time.Now().Before(e.due) {
		save()
	}
	if e.dirty {
		return
	}
	html, rev, ok := hub.newer(e.id, e.rev, e)
	if !ok {
		return
	}
	e.note = note.Parse(html)
	e.dressNoteAtoms(st)
	e.doc.SetText(e.note.Text)
	e.saved = html
	e.seen = e.doc.Version()
	e.rev = rev
}

func annotationTagOnly(tag string) string {
	if _, _, ok := note.ParseAnnotationTag(tag); ok {
		return tag
	}
	return ""
}
