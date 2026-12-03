//go:build windows

package wordint

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

const (
	winParagraphUnit = 4
	winTempFileName  = "gotero-*.tmp"
)

var winProgIDs = []string{"Word.Application", "KWPS.Application", "wps.Application"}

type comOpener struct {
	w *comThread
}

func NewDylibOpener(string) (Opener, error) {
	w, err := newCOMThread()
	if err != nil {
		return nil, err
	}
	return &comOpener{w: w}, nil
}

func (o *comOpener) Open(agent, documentName string) (Document, error) {
	if winMacrosBlocked() && !winTemplateInstalled() {
		return nil, ErrMacrosDisabled
	}
	var doc *comDocument
	err := o.w.do(func() error {
		d, err := openCOMDocument(o, documentName)
		if err != nil {
			return err
		}
		doc = d
		return nil
	})
	if err != nil {
		return nil, err
	}
	return doc, nil
}

type comDocument struct {
	o    *comOpener
	name string

	app   *comObject
	doc   *comObject
	win   *comObject
	sel   *comObject
	view  *comObject
	props *comObject
	undo  *comObject

	wordVersion int32

	screenUpdating bool
	trackChanges   bool
	showRevisions  bool
	revisionsView  int32
	markup         int32
	haveMarkup     bool
	haveRevisions  bool
	undoStarted    bool
	closed         bool

	tempFiles []string
}

func openCOMDocument(o *comOpener, name string) (*comDocument, error) {
	app, err := comAttachAny(winProgIDs)
	if err != nil {
		return nil, comOpenError(err)
	}
	d := &comDocument{o: o, name: name, app: app}
	if err := d.attach(); err != nil {
		d.releaseAll()
		return nil, err
	}
	return d, nil
}

func (d *comDocument) attach() error {
	doc, err := comFindDocument(d.app, d.name)
	if err != nil {
		return err
	}
	d.doc = doc
	if ro, err := doc.boolean("ReadOnly"); err == nil && ro {
		return ErrDocumentReadOnly
	}
	if prot, err := doc.number("ProtectionType"); err == nil && prot != winNoProtection {
		return ErrDocumentProtected
	}
	if v, err := d.app.text("Version"); err == nil {
		d.wordVersion = winParseVersion(v)
	}
	win, err := doc.child("ActiveWindow")
	if err != nil {
		return err
	}
	d.win = win
	if sel, err := win.child("Selection"); err == nil {
		d.sel = sel
	}
	if props, err := doc.child("CustomDocumentProperties"); err == nil {
		d.props = props
	}
	if su, err := d.app.boolean("ScreenUpdating"); err == nil {
		d.screenUpdating = su
	}
	d.app.put("ScreenUpdating", vBool(false))
	if tr, err := doc.boolean("TrackRevisions"); err == nil {
		d.trackChanges = tr
	}
	doc.put("TrackRevisions", vBool(false))
	if sr, err := doc.boolean("ShowRevisions"); err == nil {
		d.showRevisions = sr
	}
	doc.put("ShowRevisions", vBool(false))
	if view, err := win.child("View"); err == nil {
		d.view = view
		if rev, err := view.number("RevisionsView"); err == nil && rev != winRevisionsFinal {
			d.revisionsView = rev
			d.haveRevisions = true
			view.put("RevisionsView", vInt(winRevisionsFinal))
		}
		if d.wordVersion >= 15 {
			if filter, err := view.child("RevisionsFilter"); err == nil {
				if m, err := filter.number("Markup"); err == nil {
					d.markup = m
					d.haveMarkup = true
					filter.put("Markup", vInt(0))
				}
				filter.release()
			}
		}
	}
	if d.wordVersion >= winVersionUndoRec {
		if ur, err := d.app.child("UndoRecord"); err == nil {
			if _, err := ur.call("StartCustomRecord", vString(winUndoRecordName)); err == nil {
				d.undo = ur
				d.undoStarted = true
			} else {
				ur.release()
			}
		}
	}
	_ = doc.call0("Activate")
	return nil
}

func comFindDocument(app *comObject, name string) (*comObject, error) {
	if strings.TrimSpace(name) != "" {
		if docs, err := app.child("Documents"); err == nil {
			if n, err := docs.count(); err == nil {
				for i := int32(1); i <= n; i++ {
					doc, err := docs.item(int(i))
					if err != nil {
						continue
					}
					full, err := doc.text("FullName")
					if err != nil || !winDocNameMatches(full, name) {
						doc.release()
						continue
					}
					docs.release()
					return doc, nil
				}
			}
			docs.release()
		}
	}
	doc, err := app.child("ActiveDocument")
	if err != nil {
		return nil, errNoActiveDocument
	}
	return doc, nil
}

func (d *comDocument) releaseAll() {
	for _, o := range []*comObject{d.undo, d.props, d.view, d.sel, d.win, d.doc, d.app} {
		if o != nil {
			o.release()
		}
	}
	d.undo, d.props, d.view, d.sel, d.win, d.doc, d.app = nil, nil, nil, nil, nil, nil, nil
	d.closed = true
}

func (d *comDocument) call(fn func() error) error {
	if d.o == nil {
		return errClosed
	}
	return d.o.w.do(func() error {
		if d.closed {
			return errClosed
		}
		return fn()
	})
}

func (d *comDocument) Activate() error {
	return d.call(func() error {
		return d.doc.call0("Activate")
	})
}

func (d *comDocument) DisplayAlert(text string, icon, buttons int) (int, error) {
	_ = d.Activate()
	return comAlert(text, icon, buttons)
}

func (d *comDocument) CanInsertField(fieldType string) (bool, error) {
	var ok bool
	err := d.call(func() error {
		if d.sel == nil {
			return errNoActiveDocument
		}
		story, err := d.sel.number("StoryType")
		if err != nil {
			return err
		}
		if fieldType == FieldTypeBookmark {
			ok = story == winMainTextStory
			return nil
		}
		ok = story == winMainTextStory || story == winFootnoteStory || story == winEndnoteStory
		return nil
	})
	return ok, err
}

func (d *comDocument) CursorInField(fieldType string) (Field, error) {
	var out *comField
	err := d.call(func() error {
		if d.sel == nil {
			return errNoActiveDocument
		}
		if fieldType == FieldTypeBookmark {
			bookmarks, err := d.sel.child("Bookmarks")
			if err != nil {
				return nil
			}
			defer bookmarks.release()
			if n, err := bookmarks.count(); err == nil {
				for i := int32(1); i <= n; i++ {
					bm, err := bookmarks.item(int(i))
					if err != nil {
						continue
					}
					if f, ok := d.newBookmarkField(bm, -1, false); ok {
						out = f
						return nil
					}
					bm.release()
				}
			}
			return nil
		}
		if fields, err := d.sel.child("Fields"); err == nil {
			defer fields.release()
			if n, err := fields.count(); err == nil {
				for i := int32(1); i <= n; i++ {
					f, err := fields.item(int(i))
					if err != nil {
						continue
					}
					if cf, ok := d.newFieldField(f, -1, false); ok {
						out = cf
						return nil
					}
					f.release()
				}
			}
		}
		return d.cursorInFieldSlow(&out)
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		return nil, nil
	}
	return out, nil
}

func (d *comDocument) cursorInFieldSlow(out **comField) error {
	selStart, err := d.sel.number("Start")
	if err != nil {
		return err
	}
	selEnd, err := d.sel.number("End")
	if err != nil {
		return err
	}
	selStory, err := d.sel.number("StoryType")
	if err != nil {
		return err
	}
	fields, err := d.collectFields(FieldTypeField)
	if err != nil {
		return err
	}
	for _, f := range fields {
		story, start, end, err := f.span()
		if err == nil && story == selStory && start <= selEnd && end >= selStart {
			*out = f
			return nil
		}
	}
	return nil
}

func (d *comDocument) DocumentData() (string, error) {
	var data string
	err := d.call(func() error {
		if marker := d.exportMarker(); marker != "" {
			data = marker
			return nil
		}
		if d.props == nil {
			return nil
		}
		out, err := winPropRead(&comPropStore{props: d.props}, winPropPref)
		if err != nil {
			return err
		}
		data = out
		return nil
	})
	return data, err
}

func (d *comDocument) exportMarker() string {
	content, err := d.doc.child("Content")
	if err != nil {
		return ""
	}
	defer content.release()
	if _, err := content.call("Collapse", vInt(winCollapseStart)); err != nil {
		return ""
	}
	if _, err := content.call("MoveEnd", vInt(winParagraphUnit), vInt(1)); err != nil {
		return ""
	}
	text, err := content.text("Text")
	if err != nil {
		return ""
	}
	for _, marker := range winExportMarkers {
		if strings.HasPrefix(text, marker) {
			return marker
		}
	}
	return ""
}

func (d *comDocument) SetDocumentData(data string) error {
	return d.call(func() error {
		if d.props == nil {
			return errors.New("wordint: 这个文档没有自定义属性，存不了 Gotero 设置")
		}
		return winPropWrite(&comPropStore{props: d.props}, winPropPref, data)
	})
}

func (d *comDocument) collectFields(fieldType string) ([]*comField, error) {
	stories, err := d.doc.child("StoryRanges")
	if err != nil {
		return nil, err
	}
	defer stories.release()
	var out []*comField
	for i := winMainTextStory; i <= winEndnoteStory; i++ {
		story, err := stories.item(i)
		if err != nil {
			continue
		}
		noteType := winNoteTypeFromStory(int32(i))
		if fieldType == FieldTypeBookmark {
			out = append(out, d.collectStoryBookmarks(story, noteType)...)
		} else {
			out = append(out, d.collectStoryFields(story, noteType)...)
		}
		story.release()
	}
	sort.SliceStable(out, func(i, j int) bool {
		return winCompareFieldPos(out[i].textLocation, out[i].noteLocation, out[j].textLocation, out[j].noteLocation) < 0
	})
	for i := 0; i+1 < len(out); i++ {
		_, _, end, err := out[i].span()
		if err != nil {
			continue
		}
		_, start, _, err := out[i+1].span()
		if err != nil {
			continue
		}
		out[i].adjacent = winFieldsAdjacent(end, start)
	}
	return out, nil
}

func (d *comDocument) collectStoryFields(story *comObject, noteType int) []*comField {
	fields, err := story.child("Fields")
	if err != nil {
		return nil
	}
	defer fields.release()
	n, err := fields.count()
	if err != nil {
		return nil
	}
	var out []*comField
	for i := int32(1); i <= n; i++ {
		f, err := fields.item(int(i))
		if err != nil {
			continue
		}
		if cf, ok := d.newFieldField(f, noteType, false); ok {
			out = append(out, cf)
			continue
		}
		f.release()
	}
	return out
}

func (d *comDocument) collectStoryBookmarks(story *comObject, noteType int) []*comField {
	bookmarks, err := story.child("Bookmarks")
	if err != nil {
		return nil
	}
	defer bookmarks.release()
	n, err := bookmarks.count()
	if err != nil {
		return nil
	}
	var out []*comField
	for i := int32(1); i <= n; i++ {
		bm, err := bookmarks.item(int(i))
		if err != nil {
			continue
		}
		if cf, ok := d.newBookmarkField(bm, noteType, false); ok {
			out = append(out, cf)
			continue
		}
		bm.release()
	}
	return out
}

func (d *comDocument) Fields(fieldType string) ([]Field, error) {
	var out []Field
	err := d.call(func() error {
		fields, err := d.collectFields(fieldType)
		if err != nil {
			return err
		}
		out = make([]Field, 0, len(fields))
		for _, f := range fields {
			out = append(out, f)
		}
		return nil
	})
	return out, err
}

func (d *comDocument) InsertField(fieldType string, noteType int) (Field, error) {
	var out *comField
	err := d.call(func() error {
		if d.sel == nil {
			return errNoActiveDocument
		}
		rng, err := d.sel.child("Range")
		if err != nil {
			return err
		}
		insert := rng
		if noteType != NoteNone {
			if story, err := rng.number("StoryType"); err == nil && story == winMainTextStory {
				note, err := d.addNote(noteType, rng)
				if err != nil {
					rng.release()
					return err
				}
				insert = note
			}
		}
		f, err := d.insertRaw(fieldType, insert)
		if insert != rng {
			insert.release()
		}
		rng.release()
		if err != nil {
			return err
		}
		out = f
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (d *comDocument) addNote(noteType int, at *comObject) (*comObject, error) {
	collection := "Footnotes"
	if noteType == NoteEndnote {
		collection = "Endnotes"
	}
	notes, err := d.doc.child(collection)
	if err != nil {
		return nil, err
	}
	defer notes.release()
	note, err := notes.callObj("Add", vObject(at), vMissing(), vString(""))
	if err != nil {
		return nil, err
	}
	defer note.release()
	rng, err := note.child("Range")
	if err != nil {
		return nil, err
	}
	if ref, err := note.child("Reference"); err == nil {
		if dup, err := ref.child("Duplicate"); err == nil {
			if _, err := dup.call("Collapse", vInt(winCollapseEnd)); err == nil {
				_ = dup.call0("Select")
			}
			dup.release()
		}
		ref.release()
	}
	return rng, nil
}

func (d *comDocument) insertRaw(fieldType string, at *comObject) (*comField, error) {
	if fieldType == FieldTypeBookmark {
		if err := at.put("Text", vString(winFieldPlaceholder)); err != nil {
			return nil, err
		}
		bookmarks, err := d.doc.child("Bookmarks")
		if err != nil {
			return nil, err
		}
		defer bookmarks.release()
		name := winBookmarkRefBase + "_" + winRandomName(12)
		bm, err := bookmarks.callObj("Add", vString(name), vObject(at))
		if err != nil {
			return nil, err
		}
		cf, ok := d.newBookmarkField(bm, -1, true)
		if !ok {
			bm.release()
			return nil, errors.New("wordint: 书签没有建起来")
		}
		return cf, nil
	}
	fields, err := d.doc.child("Fields")
	if err != nil {
		return nil, err
	}
	defer fields.release()
	f, err := fields.callObj("Add", vObject(at), vShort(winFieldQuoteType), vString(winFieldPlaceholder), vBool(true))
	if err != nil {
		return nil, err
	}
	cf, ok := d.newFieldField(f, -1, true)
	if !ok {
		f.release()
		return nil, errors.New("wordint: 域没有建起来")
	}
	return cf, nil
}

func (d *comDocument) Convert(fields []Field, toFieldType string, noteTypes []int) error {
	return d.call(func() error {
		for i, one := range fields {
			f, ok := one.(*comField)
			if !ok {
				return errFieldType
			}
			noteType := NoteNone
			if i < len(noteTypes) {
				noteType = noteTypes[i]
			}
			if err := d.convertField(f, toFieldType, noteType); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *comDocument) convertField(f *comField, toFieldType string, noteType int) error {
	if f.closed {
		return errClosed
	}
	kind := FieldTypeField
	if f.bookmark != nil {
		kind = FieldTypeBookmark
	}
	if kind != toFieldType {
		code := f.code
		content := f.contentRange
		if err := f.removeCodeLocked(); err != nil {
			return err
		}
		insert, err := content.child("Duplicate")
		if err != nil {
			return err
		}
		newField, err := d.insertRaw(toFieldType, insert)
		insert.release()
		if err != nil {
			return err
		}
		if err := newField.setCodeLocked(code); err != nil {
			return err
		}
		f = newField
	}
	if f.noteType != noteType {
		if err := d.convertNoteType(f, noteType); err != nil {
			return err
		}
	}
	return nil
}

func (d *comDocument) convertNoteType(f *comField, toNoteType int) error {
	switch {
	case f.noteType == NoteFootnote && toNoteType == NoteEndnote:
		if f.footnote == nil {
			return nil
		}
		rng, err := f.footnote.child("Range")
		if err != nil {
			return err
		}
		defer rng.release()
		notes, err := rng.child("Footnotes")
		if err != nil {
			return err
		}
		defer notes.release()
		return notes.call0("Convert")
	case f.noteType == NoteEndnote && toNoteType == NoteFootnote:
		if f.endnote == nil {
			return nil
		}
		rng, err := f.endnote.child("Range")
		if err != nil {
			return err
		}
		defer rng.release()
		notes, err := rng.child("Endnotes")
		if err != nil {
			return err
		}
		defer notes.release()
		return notes.call0("Convert")
	case f.noteType != NoteNone && toNoteType == NoteNone:
		whole, err := f.wholeNote()
		if err != nil || !whole {
			return err
		}
		note := f.footnote
		if f.noteType == NoteEndnote {
			note = f.endnote
		}
		if note == nil {
			return nil
		}
		ref, err := note.child("Reference")
		if err != nil {
			return err
		}
		defer ref.release()
		noteRange, err := note.child("Range")
		if err != nil {
			return err
		}
		defer noteRange.release()
		dup, err := ref.child("Duplicate")
		if err != nil {
			return err
		}
		defer dup.release()
		if _, err := dup.call("Collapse", vInt(winCollapseEnd)); err != nil {
			return err
		}
		if err := dup.put("FormattedText", vObject(noteRange)); err != nil {
			return err
		}
		return ref.put("Text", vString(""))
	case f.noteType == NoteNone && toNoteType != NoteNone:
		at, err := f.contentRange.child("Duplicate")
		if err != nil {
			return err
		}
		defer at.release()
		if _, err := at.call("Collapse", vInt(winCollapseEnd)); err != nil {
			return err
		}
		if _, err := at.call("Move", vInt(winCharacterUnit), vInt(1)); err != nil {
			return err
		}
		span, err := f.overallRange()
		if err != nil {
			return err
		}
		defer span.release()
		note, err := d.addNote(toNoteType, at)
		if err != nil {
			return err
		}
		defer note.release()
		if err := note.put("FormattedText", vObject(span)); err != nil {
			return err
		}
		return f.deleteLocked()
	}
	return nil
}

func (d *comDocument) SetBibliographyStyle(style BibStyle) error {
	return d.call(func() error {
		styles, err := d.doc.child("Styles")
		if err != nil {
			return err
		}
		defer styles.release()
		var obj *comObject
		if d.wordVersion >= 12 {
			obj, _ = styles.callObj("Item", vInt(winNoteStyleEnum))
		}
		if obj == nil {
			obj, _ = styles.callObj("Item", vString(winNoteStyleName))
		}
		if obj == nil {
			obj, err = styles.callObj("Add", vString(winNoteStyleName), vShort(winStyleParagraph))
		}
		if err != nil && obj == nil {
			return err
		}
		defer obj.release()
		format, err := obj.child("ParagraphFormat")
		if err != nil {
			return err
		}
		defer format.release()
		if err := format.put("FirstLineIndent", vFloat(float64(style.FirstLineIndent)/20)); err != nil {
			return err
		}
		if err := format.put("LeftIndent", vFloat(float64(style.BodyIndent)/20)); err != nil {
			return err
		}
		if err := format.put("LineSpacing", vFloat(float64(style.LineSpacing)/20)); err != nil {
			return err
		}
		if err := format.put("SpaceAfter", vFloat(float64(style.EntrySpacing)/20)); err != nil {
			return err
		}
		tabs, err := format.child("TabStops")
		if err != nil {
			return nil
		}
		defer tabs.release()
		if _, err := tabs.call("ClearAll"); err != nil {
			return nil
		}
		for _, stop := range style.TabStops {
			if _, err := tabs.call("Add", vFloat(float64(stop)/20), vShort(winTabAlignLeft), vShort(winTabLeaderSpaces)); err != nil {
				return nil
			}
		}
		return nil
	})
}

func (d *comDocument) InsertText(html string) error {
	return d.call(func() error {
		if d.sel == nil {
			return errNoActiveDocument
		}
		path, err := d.writeTempFile(html)
		if err != nil {
			return err
		}
		rng, err := d.sel.child("Range")
		if err != nil {
			return err
		}
		defer rng.release()
		if err := rng.put("Text", vString("  ")); err != nil {
			return err
		}
		last, err := rng.child("Duplicate")
		if err != nil {
			return err
		}
		defer last.release()
		if _, err := last.call("Collapse", vInt(winCollapseEnd)); err != nil {
			return err
		}
		target, err := rng.child("Duplicate")
		if err != nil {
			return err
		}
		if _, err := target.call("MoveEnd", vInt(winCharacterUnit), vInt(-1)); err != nil {
			target.release()
			return err
		}
		err = rangeInsertFile(target, path)
		target.release()
		if err != nil {
			return err
		}
		if _, err := last.call("MoveStart", vInt(winCharacterUnit), vInt(-1)); err != nil {
			return err
		}
		if err := last.put("Text", vString("")); err != nil {
			return err
		}
		end, err := rng.number("End")
		if err != nil {
			return nil
		}
		d.sel.put("Start", vInt(end))
		d.sel.put("End", vInt(end))
		return nil
	})
}

func (d *comDocument) writeTempFile(text string) (string, error) {
	f, err := os.CreateTemp("", winTempFileName)
	if err != nil {
		return "", err
	}
	path := f.Name()
	d.tempFiles = append(d.tempFiles, path)
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return path, nil
}

func rangeInsertFile(rng *comObject, path string) error {
	_, err := rng.call("InsertFile", vString(path), vMissing(), vBool(false), vBool(false), vBool(false))
	return err
}

func (d *comDocument) ConvertPlaceholdersToFields(placeholders []string, noteType int, fieldType string) ([]Field, error) {
	var out []Field
	err := d.call(func() error {
		stories, err := d.doc.child("StoryRanges")
		if err != nil {
			return err
		}
		defer stories.release()
		for i := winMainTextStory; i <= winEndnoteStory; i++ {
			story, err := stories.item(i)
			if err != nil {
				continue
			}
			links, err := story.child("Hyperlinks")
			if err != nil {
				story.release()
				continue
			}
			n, err := links.count()
			if err != nil {
				n = 0
			}
			for j := n; j >= 1; j-- {
				link, err := links.item(int(j))
				if err != nil {
					continue
				}
				addr, err := link.text("Address")
				if err != nil || !winPlaceholderMatch(addr, placeholders) {
					link.release()
					continue
				}
				rng, err := link.child("Range")
				link.release()
				if err != nil {
					continue
				}
				insert := rng
				if noteType != NoteNone {
					if storyType, err := rng.number("StoryType"); err == nil && storyType == winMainTextStory {
						if err := rng.put("Text", vString("")); err == nil {
							if note, err := d.addNote(noteType, rng); err == nil {
								insert = note
							}
						}
					}
				}
				f, err := d.insertRaw(fieldType, insert)
				if insert != rng {
					insert.release()
				}
				rng.release()
				if err != nil {
					continue
				}
				if err := f.setCodeLocked("TEMP"); err == nil {
					out = append(out, f)
				}
			}
			links.release()
			story.release()
		}
		return nil
	})
	return out, err
}

func (d *comDocument) ExportDocument(fieldType, importInstructions string) error {
	return ErrNotImplemented
}

func (d *comDocument) ImportDocument(fieldType string) (bool, error) {
	return false, ErrNotImplemented
}

func (d *comDocument) Cleanup() error {
	return d.call(d.cleanupLocked)
}

func (d *comDocument) cleanupLocked() error {
	if d.view != nil {
		if d.haveRevisions {
			d.view.put("RevisionsView", vInt(d.revisionsView))
		}
		if d.haveMarkup {
			if filter, err := d.view.child("RevisionsFilter"); err == nil {
				filter.put("Markup", vInt(d.markup))
				filter.release()
			}
		}
	}
	if d.doc != nil {
		d.doc.put("ShowRevisions", vBool(d.showRevisions))
	}
	if d.app != nil {
		d.app.put("ScreenUpdating", vBool(d.screenUpdating))
	}
	for _, path := range d.tempFiles {
		os.Remove(path)
	}
	d.tempFiles = nil
	return nil
}

func (d *comDocument) Complete() error {
	return d.call(d.completeLocked)
}

func (d *comDocument) completeLocked() error {
	if d.undoStarted && d.undo != nil {
		_ = d.undo.call0("EndCustomRecord")
		d.undoStarted = false
	}
	if d.doc != nil {
		d.doc.put("TrackRevisions", vBool(d.trackChanges))
	}
	return nil
}

func (d *comDocument) Close() {
	if d.o == nil {
		return
	}
	_ = d.o.w.do(func() error {
		if d.closed {
			return nil
		}
		_ = d.completeLocked()
		_ = d.cleanupLocked()
		d.releaseAll()
		return nil
	})
}

type comPropStore struct {
	props *comObject
}

func (s *comPropStore) find(name string) (*comObject, error) {
	v, err := s.props.get("Item", vString(name))
	if err != nil {
		return nil, err
	}
	obj := v.object()
	if obj == nil {
		return nil, fmt.Errorf("wordint: 文档属性 %s 不是对象", name)
	}
	return obj, nil
}

func (s *comPropStore) Get(name string) (string, bool) {
	obj, err := s.find(name)
	if err != nil {
		return "", false
	}
	defer obj.release()
	v, err := obj.get("Value")
	if err != nil {
		return "", false
	}
	return v.text(), true
}

func (s *comPropStore) Set(name, value string) error {
	obj, err := s.find(name)
	if err == nil {
		defer obj.release()
		err = obj.put("Value", vString(value))
		return err
	}
	prop, err := s.props.callObj("Add", vString(name), vBool(false), vInt(winPropTypeString), vString(value))
	if err != nil {
		return err
	}
	prop.release()
	return nil
}

func (s *comPropStore) Delete(name string) error {
	obj, err := s.find(name)
	if err != nil {
		return nil
	}
	defer obj.release()
	_, err = obj.call("Delete")
	return err
}

func winRandomName(n int) string {
	return sessionRandomID(n)
}
