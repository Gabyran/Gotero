//go:build windows

package wordint

import (
	"errors"
	"strings"
)

type comField struct {
	doc *comDocument

	field    *comObject
	bookmark *comObject

	codeRange    *comObject
	contentRange *comObject

	footnote *comObject
	endnote  *comObject

	code     string
	name     string
	noteType int

	textLocation int32
	noteLocation int32

	adjacent bool
	closed   bool
}

func (d *comDocument) newFieldField(obj *comObject, noteType int, ignoreCode bool) (*comField, bool) {
	codeRange, err := obj.child("Code")
	if err != nil {
		return nil, false
	}
	code := ""
	if !ignoreCode {
		raw, err := codeRange.text("Text")
		if err != nil {
			codeRange.release()
			return nil, false
		}
		stripped, ok := winStripFieldCode(raw)
		if !ok {
			codeRange.release()
			return nil, false
		}
		code = stripped
	}
	content, err := obj.child("Result")
	if err != nil {
		codeRange.release()
		return nil, false
	}
	f := &comField{doc: d, field: obj, codeRange: codeRange, contentRange: content, code: code, noteType: noteType}
	if err := f.locate(); err != nil {
		f.releaseRanges()
		return nil, false
	}
	return f, true
}

func (d *comDocument) newBookmarkField(obj *comObject, noteType int, ignoreCode bool) (*comField, bool) {
	name, err := obj.text("Name")
	if err != nil || name == "" {
		return nil, false
	}
	code := ""
	if !ignoreCode {
		raw, ok := d.bookmarkCode(name)
		if !ok {
			return nil, false
		}
		code, ok = winStripBookmarkCode(raw)
		if !ok {
			return nil, false
		}
	}
	content, err := obj.child("Range")
	if err != nil {
		return nil, false
	}
	f := &comField{
		doc:          d,
		bookmark:     obj,
		codeRange:    content,
		contentRange: content,
		code:         code,
		name:         name,
		noteType:     noteType,
	}
	if err := f.locate(); err != nil {
		f.releaseRanges()
		return nil, false
	}
	return f, true
}

func (d *comDocument) bookmarkCode(name string) (string, bool) {
	if d.props == nil {
		return "", false
	}
	raw, ok := (&comPropStore{props: d.props}).Get(name)
	if !ok || raw == "" {
		return "", false
	}
	return raw, true
}

func (f *comField) locate() error {
	if f.noteType < 0 {
		f.noteType = NoteNone
		story, err := f.codeRange.number("StoryType")
		if err != nil {
			return err
		}
		f.noteType = winNoteTypeFromStory(story)
	}
	switch f.noteType {
	case NoteFootnote:
		f.footnote = f.noteObject("Footnotes")
		if f.footnote != nil {
			if ref, err := f.footnote.child("Reference"); err == nil {
				f.textLocation, _ = ref.number("Start")
				ref.release()
			}
		}
		f.noteLocation, _ = f.codeRange.number("Start")
	case NoteEndnote:
		f.endnote = f.noteObject("Endnotes")
		if f.endnote != nil {
			if ref, err := f.endnote.child("Reference"); err == nil {
				f.textLocation, _ = ref.number("Start")
				ref.release()
			}
		}
		f.noteLocation, _ = f.codeRange.number("Start")
	default:
		f.textLocation, _ = f.codeRange.number("Start")
		f.noteLocation = f.textLocation
	}
	return nil
}

func (f *comField) noteObject(collection string) *comObject {
	notes, err := f.contentRange.child(collection)
	if err != nil {
		return nil
	}
	defer notes.release()
	note, err := notes.item(1)
	if err != nil {
		return nil
	}
	return note
}

func (f *comField) call(fn func() error) error {
	return f.doc.call(func() error {
		if f.closed {
			return errClosed
		}
		return fn()
	})
}

func (f *comField) span() (int32, int32, int32, error) {
	if f.closed {
		return 0, 0, 0, errClosed
	}
	story, err := f.contentRange.number("StoryType")
	if err != nil {
		return 0, 0, 0, err
	}
	if f.bookmark != nil {
		start, err := f.contentRange.number("Start")
		if err != nil {
			return 0, 0, 0, err
		}
		end, err := f.contentRange.number("End")
		if err != nil {
			return 0, 0, 0, err
		}
		return story, start, end, nil
	}
	start, err := f.codeRange.number("Start")
	if err != nil {
		return 0, 0, 0, err
	}
	end, err := f.contentRange.number("End")
	if err != nil {
		return 0, 0, 0, err
	}
	return story, start - 1, end + 1, nil
}

func (f *comField) overallRange() (*comObject, error) {
	if f.bookmark != nil {
		return f.contentRange.child("Duplicate")
	}
	rng, err := f.codeRange.child("Duplicate")
	if err != nil {
		return nil, err
	}
	if _, err := rng.call("MoveStart", vInt(winCharacterUnit), vInt(-1)); err != nil {
		rng.release()
		return nil, err
	}
	end, err := f.contentRange.number("End")
	if err != nil {
		rng.release()
		return nil, err
	}
	if err := rng.put("End", vInt(end+1)); err != nil {
		rng.release()
		return nil, err
	}
	return rng, nil
}

func (f *comField) noteRange() (*comObject, error) {
	note := f.footnote
	if f.noteType == NoteEndnote {
		note = f.endnote
	}
	if note == nil {
		return nil, nil
	}
	return note.child("Range")
}

func (f *comField) wholeNote() (bool, error) {
	if f.noteType == NoteNone {
		return false, nil
	}
	note, err := f.noteRange()
	if err != nil || note == nil {
		return false, err
	}
	defer note.release()
	story, start, end, err := f.span()
	if err != nil {
		return false, err
	}
	noteStory, err := note.number("StoryType")
	if err != nil {
		return false, err
	}
	noteStart, err := note.number("Start")
	if err != nil {
		return false, err
	}
	noteEnd, err := note.number("End")
	if err != nil {
		return false, err
	}
	return noteStory == story && winFieldsAdjacent(noteStart, start) && winFieldsAdjacent(end, noteEnd), nil
}

func (f *comField) Delete() error {
	return f.call(f.deleteLocked)
}

func (f *comField) deleteLocked() error {
	whole, err := f.wholeNote()
	if err != nil {
		return err
	}
	if whole {
		note := f.footnote
		if f.noteType == NoteEndnote {
			note = f.endnote
		}
		if note != nil {
			return note.call0("Delete")
		}
	}
	if f.bookmark != nil {
		return f.contentRange.put("Text", vString(""))
	}
	return f.field.call0("Delete")
}

func (f *comField) RemoveCode() error {
	return f.call(f.removeCodeLocked)
}

func (f *comField) removeCodeLocked() error {
	if f.bookmark != nil {
		if err := f.bookmark.call0("Delete"); err != nil {
			return err
		}
		if f.doc.props != nil {
			_ = (&comPropStore{props: f.doc.props}).Delete(f.name)
		}
		return nil
	}
	return f.field.call0("Unlink")
}

func (f *comField) Select() error {
	return f.call(func() error {
		return f.contentRange.call0("Select")
	})
}

func (f *comField) Text() (string, error) {
	var text string
	err := f.call(func() error {
		out, err := f.contentRange.text("Text")
		if err != nil {
			return err
		}
		text = out
		return nil
	})
	return text, err
}

func (f *comField) SetText(text string, isRich bool) error {
	return f.call(func() error {
		if isRich {
			return f.setTextRich(text)
		}
		return f.setTextPlain(text)
	})
}

func (f *comField) setTextPlain(text string) error {
	font, err := f.contentRange.child("Font")
	var fontSize float64
	var fontName string
	if err == nil {
		fontSize, _ = font.real("Size")
		fontName, _ = font.text("Name")
		defer font.release()
		_ = font.call0("Reset")
	}
	if err := f.contentRange.put("Text", vString(text)); err != nil {
		return err
	}
	if f.bookmark != nil {
		if err := f.recreateBookmark(); err != nil {
			return err
		}
	}
	if font != nil && fontName != "" {
		if restore, err := f.contentRange.child("Font"); err == nil {
			_ = restore.put("Name", vString(fontName))
			if fontSize > 0 {
				_ = restore.put("Size", vFloat(fontSize))
			}
			restore.release()
		}
	}
	return nil
}

func (f *comField) setTextRich(text string) error {
	font, err := f.contentRange.child("Font")
	var fontSize float64
	var fontName string
	if err == nil {
		fontSize, _ = font.real("Size")
		fontName, _ = font.text("Name")
		font.release()
	}
	path, err := f.doc.writeTempFile(text)
	if err != nil {
		return err
	}
	if err := f.contentRange.put("Text", vString("")); err != nil {
		return err
	}
	if err := rangeInsertFile(f.contentRange, path); err != nil {
		return err
	}
	if err := f.refreshContentRange(); err != nil {
		return err
	}
	if fontName != "" {
		if restore, err := f.contentRange.child("Font"); err == nil {
			_ = restore.put("Name", vString(fontName))
			if fontSize > 0 {
				_ = restore.put("Size", vFloat(fontSize))
			}
			restore.release()
		}
	}
	if strings.HasPrefix(f.code, codecBibliographyPrefix) {
		f.doc.setRangeStyle(f.contentRange, winNoteStyleEnum, winNoteStyleName)
	}
	return nil
}

func (f *comField) refreshContentRange() error {
	var next *comObject
	var err error
	if f.bookmark != nil {
		return f.recreateBookmark()
	}
	next, err = f.field.child("Result")
	if err != nil {
		return err
	}
	f.contentRange.release()
	f.contentRange = next
	return nil
}

func (f *comField) recreateBookmark() error {
	bookmarks, err := f.doc.doc.child("Bookmarks")
	if err != nil {
		return err
	}
	defer bookmarks.release()
	bookmark, err := bookmarks.callObj("Add", vString(f.name), vObject(f.contentRange))
	if err != nil {
		return err
	}
	rng, err := bookmark.child("Range")
	if err != nil {
		bookmark.release()
		return err
	}
	if f.bookmark != nil && f.bookmark != f.contentRange {
		f.bookmark.release()
	}
	if f.contentRange != nil {
		f.contentRange.release()
	}
	f.bookmark = bookmark
	f.contentRange = rng
	f.codeRange = rng
	return nil
}

func (f *comField) SetCode(code string) error {
	return f.call(func() error { return f.setCodeLocked(code) })
}

func (f *comField) setCodeLocked(code string) error {
	if f.bookmark != nil {
		if f.doc.props == nil {
			return errors.New("wordint: 这个文档没有自定义属性，存不了书签里的引文")
		}
		if err := (&comPropStore{props: f.doc.props}).Set(f.name, winFormatBookmarkCode(code)); err != nil {
			return err
		}
		f.code = code
		return nil
	}
	if err := f.codeRange.put("Text", vString(winFormatFieldCode(code))); err != nil {
		return err
	}
	f.code = code
	return nil
}

func (f *comField) Code() (string, error) {
	var code string
	err := f.call(func() error {
		if f.bookmark != nil {
			raw, ok := f.doc.bookmarkCode(f.name)
			if !ok {
				code = ""
				return nil
			}
			stripped, ok := winStripBookmarkCode(raw)
			if !ok {
				code = ""
				return nil
			}
			f.code = stripped
			code = stripped
			return nil
		}
		raw, err := f.codeRange.text("Text")
		if err != nil {
			return err
		}
		stripped, ok := winStripFieldCode(raw)
		if !ok {
			f.code = ""
			code = ""
			return nil
		}
		f.code = stripped
		code = stripped
		return nil
	})
	return code, err
}

func (f *comField) NoteIndex() (int, error) {
	var index int
	err := f.call(func() error {
		note := f.footnote
		if f.noteType == NoteEndnote {
			note = f.endnote
		}
		if note == nil {
			index = 0
			return nil
		}
		n, err := note.number("Index")
		if err != nil {
			return err
		}
		index = int(n)
		return nil
	})
	return index, err
}

func (f *comField) IsAdjacentToNext() (bool, error) {
	return f.adjacent, nil
}

func (f *comField) Equals(other Field) (bool, error) {
	o, ok := other.(*comField)
	if !ok {
		return false, errFieldType
	}
	var same bool
	err := f.call(func() error {
		aStory, aStart, aEnd, err := f.span()
		if err != nil {
			return err
		}
		bStory, bStart, bEnd, err := o.span()
		if err != nil {
			return err
		}
		same = aStory == bStory && aStart == bStart && aEnd == bEnd
		return nil
	})
	return same, err
}

func (f *comField) releaseRanges() {
	for _, o := range []*comObject{f.contentRange, f.codeRange, f.footnote, f.endnote} {
		if o != nil {
			o.release()
		}
	}
	f.contentRange, f.codeRange, f.footnote, f.endnote = nil, nil, nil, nil
}

func (f *comField) release() {
	f.releaseRanges()
	for _, o := range []*comObject{f.bookmark, f.field} {
		if o != nil {
			o.release()
		}
	}
	f.bookmark, f.field = nil, nil
	f.closed = true
}

func (f *comField) Close() {
	if f.doc == nil || f.doc.o == nil {
		return
	}
	_ = f.doc.o.w.do(func() error {
		if f.closed {
			return nil
		}
		f.release()
		return nil
	})
}

func (d *comDocument) setRangeStyle(rng *comObject, enum int32, name string) {
	if d.wordVersion >= 12 {
		if err := rng.put("Style", vInt(enum)); err == nil {
			return
		}
	}
	_ = rng.put("Style", vString(name))
}
