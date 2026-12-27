//go:build darwin

package wordint

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	ErrAutomationDenied = errors.New("wordint: permission to automate Word was denied")
	ErrArchMismatch     = errors.New("wordint: Word architecture mismatch")

	errClosed    = errors.New("wordint: document or field is closed")
	errFieldType = errors.New("wordint: field belongs to another implementation")
)

type dylibFuncs struct {
	getError                    func() *byte
	clearError                  func()
	freeData                    func(unsafe.Pointer)
	getDocument                 func(int32, *byte, *byte, *unsafe.Pointer) uint16
	freeDocument                func(unsafe.Pointer)
	activate                    func(unsafe.Pointer) uint16
	displayAlert                func(unsafe.Pointer, *byte, uint16, uint16, *uint16) uint16
	canInsertField              func(unsafe.Pointer, *byte, *byte) uint16
	cursorInField               func(unsafe.Pointer, *byte, *unsafe.Pointer) uint16
	getDocumentData             func(unsafe.Pointer, **byte) uint16
	setDocumentData             func(unsafe.Pointer, *byte) uint16
	insertField                 func(unsafe.Pointer, *byte, uint16, *unsafe.Pointer) uint16
	getFields                   func(unsafe.Pointer, *byte, *unsafe.Pointer) uint16
	setBibliographyStyle        func(unsafe.Pointer, int64, int64, uint64, uint64, *int64, uint64) uint16
	exportDocument              func(unsafe.Pointer, *byte, *byte) uint16
	importDocument              func(unsafe.Pointer, *byte, *byte) uint16
	insertText                  func(unsafe.Pointer, *byte) uint16
	convertPlaceholdersToFields func(unsafe.Pointer, *unsafe.Pointer, uint64, uint16, *byte, *unsafe.Pointer) uint16
	convert                     func(unsafe.Pointer, *unsafe.Pointer, uint64, *byte, *uint16) uint16
	cleanup                     func(unsafe.Pointer) uint16
	complete                    func(unsafe.Pointer) uint16
	deleteField                 func(unsafe.Pointer) uint16
	removeCode                  func(unsafe.Pointer) uint16
	selectField                 func(unsafe.Pointer) uint16
	setText                     func(unsafe.Pointer, *byte, byte) uint16
	getText                     func(unsafe.Pointer, **byte) uint16
	setCode                     func(unsafe.Pointer, *byte) uint16
	getCode                     func(unsafe.Pointer, **byte) uint16
	getNoteIndex                func(unsafe.Pointer, *uint64) uint16
	isAdjacentToNextField       func(unsafe.Pointer, *byte) uint16
	equals                      func(unsafe.Pointer, unsafe.Pointer, *byte) uint16
	freeField                   func(unsafe.Pointer)
}

func loadDylibFuncs(lib uintptr) (f *dylibFuncs, err error) {
	defer func() {
		if r := recover(); r != nil {
			f, err = nil, fmt.Errorf("wordint: resolve symbol: %v", r)
		}
	}()
	f = &dylibFuncs{}
	purego.RegisterLibFunc(&f.getError, lib, "getError")
	purego.RegisterLibFunc(&f.clearError, lib, "clearError")
	purego.RegisterLibFunc(&f.freeData, lib, "freeData")
	purego.RegisterLibFunc(&f.getDocument, lib, "getDocument")
	purego.RegisterLibFunc(&f.freeDocument, lib, "freeDocument")
	purego.RegisterLibFunc(&f.activate, lib, "activate")
	purego.RegisterLibFunc(&f.displayAlert, lib, "displayAlert")
	purego.RegisterLibFunc(&f.canInsertField, lib, "canInsertField")
	purego.RegisterLibFunc(&f.cursorInField, lib, "cursorInField")
	purego.RegisterLibFunc(&f.getDocumentData, lib, "getDocumentData")
	purego.RegisterLibFunc(&f.setDocumentData, lib, "setDocumentData")
	purego.RegisterLibFunc(&f.insertField, lib, "insertField")
	purego.RegisterLibFunc(&f.getFields, lib, "getFields")
	purego.RegisterLibFunc(&f.setBibliographyStyle, lib, "setBibliographyStyle")
	purego.RegisterLibFunc(&f.exportDocument, lib, "exportDocument")
	purego.RegisterLibFunc(&f.importDocument, lib, "importDocument")
	purego.RegisterLibFunc(&f.insertText, lib, "insertText")
	purego.RegisterLibFunc(&f.convertPlaceholdersToFields, lib, "convertPlaceholdersToFields")
	purego.RegisterLibFunc(&f.convert, lib, "convert")
	purego.RegisterLibFunc(&f.cleanup, lib, "cleanup")
	purego.RegisterLibFunc(&f.complete, lib, "complete")
	purego.RegisterLibFunc(&f.deleteField, lib, "deleteField")
	purego.RegisterLibFunc(&f.removeCode, lib, "removeCode")
	purego.RegisterLibFunc(&f.selectField, lib, "selectField")
	purego.RegisterLibFunc(&f.setText, lib, "setText")
	purego.RegisterLibFunc(&f.getText, lib, "getText")
	purego.RegisterLibFunc(&f.setCode, lib, "setCode")
	purego.RegisterLibFunc(&f.getCode, lib, "getCode")
	purego.RegisterLibFunc(&f.getNoteIndex, lib, "getNoteIndex")
	purego.RegisterLibFunc(&f.isAdjacentToNextField, lib, "isAdjacentToNextField")
	purego.RegisterLibFunc(&f.equals, lib, "equals")
	purego.RegisterLibFunc(&f.freeField, lib, "freeField")
	return f, nil
}

type worker struct{ ch chan func() }

func newWorker() *worker {
	w := &worker{ch: make(chan func())}
	go func() {
		runtime.LockOSThread()
		for fn := range w.ch {
			fn()
		}
	}()
	return w
}

func (w *worker) do(fn func() error) (err error) {
	done := make(chan error, 1)
	w.ch <- func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("wordint: %v", r)
			}
		}()
		done <- fn()
	}
	return <-done
}

func cstr(s string) (*byte, func()) {
	if s == "" {
		return nil, func() {}
	}
	b := append([]byte(s), 0)
	return &b[0], func() { runtime.KeepAlive(b) }
}

func goString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}

type dylibOpener struct {
	lib uintptr
	f   *dylibFuncs
	w   *worker
}

func NewDylibOpener(libPath string) (Opener, error) {
	lib, err := purego.Dlopen(libPath, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("wordint: load %s: %w", libPath, err)
	}
	f, err := loadDylibFuncs(lib)
	if err != nil {
		purego.Dlclose(lib)
		return nil, err
	}
	return &dylibOpener{lib: lib, f: f, w: newWorker()}, nil
}

func (o *dylibOpener) check(code uint16) error {
	if code == 0 {
		return nil
	}
	switch code {
	case 3:
		o.f.clearError()
		return ErrAutomationDenied
	case 4, 5:
		o.f.clearError()
		return ErrArchMismatch
	}
	msg := goString(o.f.getError())
	o.f.clearError()
	if msg == "" {
		return fmt.Errorf("wordint: Word integration error %d", code)
	}
	return errors.New(msg)
}

func (o *dylibOpener) Open(agent, documentName string) (Document, error) {
	name, keep := cstr(documentName)
	var ptr unsafe.Pointer
	err := o.w.do(func() error {
		defer keep()
		return o.check(o.f.getDocument(16, nil, name, &ptr))
	})
	if err != nil {
		return nil, err
	}
	if ptr == nil {
		return nil, errors.New("wordint: getDocument returned no document")
	}
	return &dylibDocument{o: o, ptr: ptr}, nil
}

type listNode struct {
	value unsafe.Pointer
	next  unsafe.Pointer
}

type dylibDocument struct {
	o   *dylibOpener
	ptr unsafe.Pointer
}

func (d *dylibDocument) handle() (unsafe.Pointer, bool) {
	if d.ptr == nil {
		return nil, false
	}
	return d.ptr, true
}

func (d *dylibDocument) call(fn func(unsafe.Pointer) error) error {
	return d.o.w.do(func() error {
		p, ok := d.handle()
		if !ok {
			return errClosed
		}
		return fn(p)
	})
}

func (d *dylibDocument) status(fn func(unsafe.Pointer) uint16) error {
	return d.call(func(p unsafe.Pointer) error { return d.o.check(fn(p)) })
}

func (d *dylibDocument) newField(ptr unsafe.Pointer) *dylibField {
	return &dylibField{o: d.o, doc: d, ptr: ptr}
}

func (d *dylibDocument) fieldList(head unsafe.Pointer) []Field {
	fields := make([]Field, 0, 8)
	for p := head; p != nil; {
		n := (*listNode)(p)
		fields = append(fields, d.newField(n.value))
		p = n.next
	}
	return fields
}

func (d *dylibDocument) Activate() error {
	return d.status(d.o.f.activate)
}

func (d *dylibDocument) DisplayAlert(text string, icon, buttons int) (int, error) {
	t, keep := cstr(text)
	var rv uint16
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.displayAlert(p, t, uint16(icon), uint16(buttons), &rv))
	})
	return int(rv), err
}

func (d *dylibDocument) CanInsertField(fieldType string) (bool, error) {
	ft, keep := cstr(fieldType)
	var rv byte
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.canInsertField(p, ft, &rv))
	})
	return rv != 0, err
}

func (d *dylibDocument) CursorInField(fieldType string) (Field, error) {
	ft, keep := cstr(fieldType)
	var ptr unsafe.Pointer
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.cursorInField(p, ft, &ptr))
	})
	if err != nil {
		return nil, err
	}
	if ptr == nil {
		return nil, nil
	}
	return d.newField(ptr), nil
}

func (d *dylibDocument) InsertField(fieldType string, noteType int) (Field, error) {
	ft, keep := cstr(fieldType)
	var ptr unsafe.Pointer
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.insertField(p, ft, uint16(noteType), &ptr))
	})
	if err != nil {
		return nil, err
	}
	if ptr == nil {
		return nil, errors.New("wordint: insertField returned no field")
	}
	return d.newField(ptr), nil
}

func (d *dylibDocument) DocumentData() (string, error) {
	var data string
	err := d.call(func(p unsafe.Pointer) error {
		var ptr *byte
		if st := d.o.f.getDocumentData(p, &ptr); st != 0 {
			return d.o.check(st)
		}
		data = goString(ptr)
		if ptr != nil {
			d.o.f.freeData(unsafe.Pointer(ptr))
		}
		return nil
	})
	return data, err
}

func (d *dylibDocument) SetDocumentData(data string) error {
	s, keep := cstr(data)
	return d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.setDocumentData(p, s))
	})
}

func (d *dylibDocument) Fields(fieldType string) ([]Field, error) {
	ft, keep := cstr(fieldType)
	var fields []Field
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		var head unsafe.Pointer
		if st := d.o.f.getFields(p, ft, &head); st != 0 {
			return d.o.check(st)
		}
		fields = d.fieldList(head)
		return nil
	})
	return fields, err
}

func (d *dylibDocument) Convert(fields []Field, toFieldType string, noteTypes []int) error {
	ft, keep := cstr(toFieldType)
	return d.o.w.do(func() error {
		defer keep()
		p, ok := d.handle()
		if !ok {
			return errClosed
		}
		ptrs := make([]unsafe.Pointer, len(fields))
		for i, f := range fields {
			df, ok := f.(*dylibField)
			if !ok {
				return errFieldType
			}
			fp, ok := df.handle()
			if !ok {
				return errClosed
			}
			ptrs[i] = fp
		}
		notes := make([]uint16, len(noteTypes))
		for i, n := range noteTypes {
			notes[i] = uint16(n)
		}
		var pFields *unsafe.Pointer
		if len(ptrs) > 0 {
			pFields = &ptrs[0]
		}
		var pNotes *uint16
		if len(notes) > 0 {
			pNotes = &notes[0]
		}
		st := d.o.f.convert(p, pFields, uint64(len(ptrs)), ft, pNotes)
		runtime.KeepAlive(ptrs)
		runtime.KeepAlive(notes)
		return d.o.check(st)
	})
}

func (d *dylibDocument) SetBibliographyStyle(style BibStyle) error {
	tabs := make([]int64, len(style.TabStops))
	for i, t := range style.TabStops {
		tabs[i] = int64(t)
	}
	return d.call(func(p unsafe.Pointer) error {
		var pTabs *int64
		if len(tabs) > 0 {
			pTabs = &tabs[0]
		}
		st := d.o.f.setBibliographyStyle(p, int64(style.FirstLineIndent), int64(style.BodyIndent),
			uint64(style.LineSpacing), uint64(style.EntrySpacing), pTabs, uint64(len(tabs)))
		runtime.KeepAlive(tabs)
		return d.o.check(st)
	})
}

func (d *dylibDocument) InsertText(html string) error {
	h, keep := cstr(html)
	return d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.insertText(p, h))
	})
}

func (d *dylibDocument) ConvertPlaceholdersToFields(placeholders []string, noteType int, fieldType string) ([]Field, error) {
	ft, keepFT := cstr(fieldType)
	ptrs := make([]unsafe.Pointer, len(placeholders))
	keeps := make([]func(), len(placeholders))
	for i, s := range placeholders {
		c, keep := cstr(s)
		ptrs[i] = unsafe.Pointer(c)
		keeps[i] = keep
	}
	var fields []Field
	err := d.call(func(p unsafe.Pointer) error {
		defer keepFT()
		for _, keep := range keeps {
			defer keep()
		}
		var pPtrs *unsafe.Pointer
		if len(ptrs) > 0 {
			pPtrs = &ptrs[0]
		}
		var head unsafe.Pointer
		st := d.o.f.convertPlaceholdersToFields(p, pPtrs, uint64(len(ptrs)), uint16(noteType), ft, &head)
		runtime.KeepAlive(ptrs)
		if st != 0 {
			return d.o.check(st)
		}
		fields = d.fieldList(head)
		return nil
	})
	return fields, err
}

func (d *dylibDocument) ExportDocument(fieldType, importInstructions string) error {
	ft, keepFT := cstr(fieldType)
	ii, keepII := cstr(importInstructions)
	return d.call(func(p unsafe.Pointer) error {
		defer keepFT()
		defer keepII()
		return d.o.check(d.o.f.exportDocument(p, ft, ii))
	})
}

func (d *dylibDocument) ImportDocument(fieldType string) (bool, error) {
	ft, keep := cstr(fieldType)
	var rv byte
	err := d.call(func(p unsafe.Pointer) error {
		defer keep()
		return d.o.check(d.o.f.importDocument(p, ft, &rv))
	})
	return rv != 0, err
}

func (d *dylibDocument) Cleanup() error {
	return d.status(d.o.f.cleanup)
}

func (d *dylibDocument) Complete() error {
	return d.status(d.o.f.complete)
}

func (d *dylibDocument) Close() {
	_ = d.o.w.do(func() error {
		p := d.ptr
		if p == nil {
			return nil
		}
		d.ptr = nil
		d.o.f.freeDocument(p)
		return nil
	})
}

type dylibField struct {
	o   *dylibOpener
	doc *dylibDocument
	ptr unsafe.Pointer
}

func (f *dylibField) handle() (unsafe.Pointer, bool) {
	if f.ptr == nil || f.doc.ptr == nil {
		return nil, false
	}
	return f.ptr, true
}

func (f *dylibField) call(fn func(unsafe.Pointer) error) error {
	return f.o.w.do(func() error {
		p, ok := f.handle()
		if !ok {
			return errClosed
		}
		return fn(p)
	})
}

func (f *dylibField) status(fn func(unsafe.Pointer) uint16) error {
	return f.call(func(p unsafe.Pointer) error { return f.o.check(fn(p)) })
}

func (f *dylibField) Delete() error {
	return f.status(f.o.f.deleteField)
}

func (f *dylibField) RemoveCode() error {
	return f.status(f.o.f.removeCode)
}

func (f *dylibField) Select() error {
	return f.status(f.o.f.selectField)
}

func (f *dylibField) SetText(text string, isRich bool) error {
	empty := byte(0)
	if isRich {
		if text == "" {
			return f.call(func(p unsafe.Pointer) error {
				return f.o.check(f.o.f.setText(p, &empty, 0))
			})
		}
		t, keep := cstr(text)
		return f.call(func(p unsafe.Pointer) error {
			defer keep()
			if err := f.o.check(f.o.f.setText(p, &empty, 0)); err != nil {
				return err
			}
			return f.o.check(f.o.f.setText(p, t, 1))
		})
	}
	if text == "" {
		return f.call(func(p unsafe.Pointer) error {
			return f.o.check(f.o.f.setText(p, &empty, 0))
		})
	}
	t, keep := cstr(text)
	return f.call(func(p unsafe.Pointer) error {
		defer keep()
		return f.o.check(f.o.f.setText(p, t, 0))
	})
}

func (f *dylibField) Text() (string, error) {
	var text string
	err := f.call(func(p unsafe.Pointer) error {
		var ptr *byte
		if st := f.o.f.getText(p, &ptr); st != 0 {
			return f.o.check(st)
		}
		text = goString(ptr)
		return nil
	})
	return text, err
}

func (f *dylibField) SetCode(code string) error {
	c, keep := cstr(code)
	return f.call(func(p unsafe.Pointer) error {
		defer keep()
		return f.o.check(f.o.f.setCode(p, c))
	})
}

func (f *dylibField) Code() (string, error) {
	var code string
	err := f.call(func(p unsafe.Pointer) error {
		var ptr *byte
		if st := f.o.f.getCode(p, &ptr); st != 0 {
			return f.o.check(st)
		}
		code = goString(ptr)
		return nil
	})
	return code, err
}

func (f *dylibField) NoteIndex() (int, error) {
	var rv uint64
	err := f.call(func(p unsafe.Pointer) error {
		return f.o.check(f.o.f.getNoteIndex(p, &rv))
	})
	return int(rv), err
}

func (f *dylibField) IsAdjacentToNext() (bool, error) {
	var rv byte
	err := f.call(func(p unsafe.Pointer) error {
		return f.o.check(f.o.f.isAdjacentToNextField(p, &rv))
	})
	return rv != 0, err
}

func (f *dylibField) Equals(other Field) (bool, error) {
	of, ok := other.(*dylibField)
	if !ok {
		return false, errFieldType
	}
	var rv byte
	err := f.o.w.do(func() error {
		p, ok := f.handle()
		if !ok {
			return errClosed
		}
		op, ok := of.handle()
		if !ok {
			return errClosed
		}
		return f.o.check(f.o.f.equals(p, op, &rv))
	})
	return rv != 0, err
}

func (f *dylibField) Close() {
	_ = f.o.w.do(func() error {
		p := f.ptr
		if p == nil {
			return nil
		}
		f.ptr = nil
		return nil
	})
}
