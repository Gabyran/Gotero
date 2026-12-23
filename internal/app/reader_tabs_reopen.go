package app

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func (r *nativeReader) reopenAttachmentTabs() {
	app := r.opts.App
	if app == nil || r.opts.Key == "" {
		return
	}
	path, _ := app.attachmentFilePath(r.opts.Key)
	for _, tab := range app.tabs().list {
		if tab == nil || tab.r == nil || tab.r == r {
			continue
		}
		other := tab.r
		if other.opts.Key != r.opts.Key {
			if path == "" {
				continue
			}
			otherPath, err := app.attachmentFilePath(other.opts.Key)
			if err != nil || otherPath != path {
				continue
			}
		}
		page := other.currentPage()
		if err := other.reopenDocument(); err != nil {
			other.status = "重新打开失败：" + err.Error()
			other.wp3bBump()
			continue
		}
		other.loadAnnotations()
		other.openPage = clampInt(page, 0, max(0, other.pages-1))
		other.wp3bBump()
	}
}

func wp3aActive() bool {
	return len(readerThemeDefs) > 0
}

func wp3bClampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func wp3bClipText(str string, maxRunes int) string {
	if wp3aActive() {
		if got := clipText(str, maxRunes); got != "" || str == "" {
			return got
		}
	}
	rs := []rune(str)
	if maxRunes <= 0 || len(rs) <= maxRunes {
		return str
	}
	return string(rs[:maxRunes]) + "…"
}

func wp3bIsoNow() string {
	if s := isoNow(); s != "" {
		return s
	}
	return time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func wp3bFlatIcon(icon, label string) ui.Element {
	if wp3aActive() {
		return flatIcon(icon, label)
	}
	return ui.ButtonBase().Style(
		s.Padding(spaceTight), s.Radius(5),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func wp3bPaneRect(l *nreader.Layout, box nreader.PageBox, dst ui.Rect, rr pdfapi.Rect) ui.Rect {
	if wp3aActive() {
		return paneRect(l, box, dst, rr)
	}
	if l == nil {
		return ui.Rect{}
	}
	dr := l.DisplayRect(box, rr)
	return ui.Rect{X: dst.X + dr.X0, Y: dst.Y + dr.Y0, W: dr.W(), H: dr.H()}
}

func (r *nativeReader) mainPane() *readerPane {
	if r == nil {
		return nil
	}
	if r.readerPane != nil {
		return r.readerPane
	}
	return r.panes[0]
}

func (r *nativeReader) wp3bUIRect(box nreader.PageBox, dst ui.Rect, rr pdfapi.Rect) ui.Rect {
	if wp3aActive() {
		return r.uiRect(box, dst, rr)
	}
	pane := r.mainPane()
	if pane == nil || pane.layout == nil {
		return ui.Rect{}
	}
	dr := pane.layout.DisplayRect(box, rr)
	return ui.Rect{X: dst.X + dr.X0, Y: dst.Y + dr.Y0, W: dr.W(), H: dr.H()}
}

func (r *nativeReader) wp3bEditable(a nreader.Annotation) bool {
	if wp3aActive() {
		return r.editable(a)
	}
	return !r.opts.ReadOnly && r.opts.Store != nil && !a.External
}

func (r *nativeReader) wp3bQuote(a nreader.Annotation) string {
	if wp3aActive() {
		return r.quote(a)
	}
	text := strings.TrimSpace(a.Text)
	if text == "" {
		text = strings.TrimSpace(r.filledText(a.Key))
	}
	if text == "" {
		return ""
	}
	author := r.opts.Author
	if author == "" {
		author = "gotero"
	}
	label := a.PageLabel
	if label == "" {
		label = "1"
	}
	return fmt.Sprintf("%s, %s: “%s”", author, label, wp3bClipText(text, 400))
}

func (r *nativeReader) wp3bAutoDisableTool(prefKey string) bool {
	if wp3aActive() {
		return r.autoDisableToolFor(prefKey)
	}
	if r.opts.Pref == nil {
		return false
	}
	return r.opts.Pref(prefKey, "false") == "true"
}

func (r *nativeReader) wp3bGestureSlopPt() float32 {
	if wp3aActive() {
		return r.gestureSlopPt()
	}
	pane := r.mainPane()
	if pane == nil || pane.layout == nil || pane.layout.Zoom <= 0 {
		return gestureSlopPx
	}
	return gestureSlopPx / pane.layout.Zoom
}

func (r *nativeReader) wp3bDetailItem() (int64, error) {
	if wp3aActive() {
		return r.detailItem()
	}
	st := r.opts.NoteDB
	if st == nil || r.opts.Key == "" {
		return 0, fmt.Errorf("没有条目信息")
	}
	id, err := st.ItemIDByKey(r.opts.LibraryID, r.opts.Key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("找不到这个附件")
	}
	if r.opts.Notes == nil {
		return id, nil
	}
	att, err := r.opts.Notes.Item(context.Background(), r.opts.LibraryID, r.opts.Key)
	if err != nil || att.Data.ParentItem == "" {
		return id, nil
	}
	parent, err := st.ItemIDByKey(r.opts.LibraryID, att.Data.ParentItem)
	if err != nil || parent == 0 {
		return id, nil
	}
	return parent, nil
}

func (r *nativeReader) wp3bItemDetail() (*store.Detail, error) {
	if wp3aActive() {
		return r.itemDetail()
	}
	id, err := r.wp3bDetailItem()
	if err != nil {
		return nil, err
	}
	return r.opts.NoteDB.Detail(id)
}

type wp3bReaderExtra struct {
	once           sync.Once
	rev            *ui.Signal[int]
	delAsk         *ui.Signal[bool]
	annotTextDraft *ui.Signal[string]
	textEditDraft  *ui.Signal[string]
	notesRev       *ui.Signal[int]
	notesQuery     *ui.Signal[string]
	thumbRev       *ui.Signal[int]

	embedded    bool
	focusCanvas bool
	suspended   bool
	notes       notesPane
	ned         *noteEditor
	ai          *aiPane
}

func (x *wp3bReaderExtra) initSigs(r *nativeReader) {
	x.once.Do(func() {
		x.rev = ui.NewSignal(0)
		x.delAsk = ui.NewSignal(r.annotMenu.delAsk)
		x.annotTextDraft = ui.NewSignal(r.annotMenu.textDraft)
		x.textEditDraft = ui.NewSignal(r.textEditDraft)
		x.notesRev = ui.NewSignal(0)
		x.notesQuery = ui.NewSignal(r.notesPtr().query)
		x.thumbRev = ui.NewSignal(0)
	})
}

var (
	wp3bExtraMu sync.Mutex
	wp3bExtras  = map[*nativeReader]*wp3bReaderExtra{}
)

func wp3bExtraFor(r *nativeReader) *wp3bReaderExtra {
	wp3bExtraMu.Lock()
	x := wp3bExtras[r]
	if x == nil {
		x = &wp3bReaderExtra{}
		wp3bExtras[r] = x
	}
	wp3bExtraMu.Unlock()
	return x
}

func wp3bDropExtra(r *nativeReader) {
	if r == nil {
		return
	}
	wp3bExtraMu.Lock()
	delete(wp3bExtras, r)
	wp3bExtraMu.Unlock()
}

func (r *nativeReader) wp3bSigs() *wp3bReaderExtra {
	x := wp3bExtraFor(r)
	x.initSigs(r)
	return x
}

func (r *nativeReader) wp3bBumpOnly() {
	if r == nil {
		return
	}
	wp3bExtraMu.Lock()
	x := wp3bExtras[r]
	wp3bExtraMu.Unlock()
	if x != nil && x.rev != nil {
		bumpRev(x.rev)
	}
}

func (r *nativeReader) wp3bBump() {
	if r == nil {
		return
	}
	r.wp3bBumpOnly()
	r.changed()
}

func (r *nativeReader) wp3bBumpNotes() {
	if r == nil {
		return
	}
	wp3bExtraMu.Lock()
	x := wp3bExtras[r]
	wp3bExtraMu.Unlock()
	if x != nil && x.notesRev != nil {
		bumpRev(x.notesRev)
	}
	r.changed()
}

func wp3bFieldPtr[T any](r *nativeReader, name string) (*T, bool) {
	if r == nil {
		return nil, false
	}
	rv := reflect.ValueOf(r)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil, false
	}
	f := rv.Elem().FieldByName(name)
	if !f.IsValid() || !f.CanAddr() || f.Type() != reflect.TypeFor[T]() {
		return nil, false
	}
	return (*T)(unsafe.Pointer(f.UnsafeAddr())), true
}

func setOptField(opts *nativeOptions, name string, val any) {
	rv := reflect.ValueOf(opts).Elem().FieldByName(name)
	if !rv.IsValid() || !rv.CanSet() {
		return
	}
	vv := reflect.ValueOf(val)
	if !vv.IsValid() {
		return
	}
	if vv.Type().AssignableTo(rv.Type()) {
		rv.Set(vv)
	}
}

func setOptBudget(opts *nativeOptions, st *store.Store, poolMB int) {
	if st == nil {
		return
	}
	rv := reflect.ValueOf(opts).Elem().FieldByName("Budget")
	if !rv.IsValid() || !rv.CanSet() || rv.Kind() != reflect.Struct {
		return
	}
	setInt := func(field string, v int) {
		f := rv.FieldByName(field)
		if f.IsValid() && f.CanSet() && f.Kind() == reflect.Int {
			f.SetInt(int64(v))
		}
	}
	setInt("CacheMB", st.PrefInt("reader.cacheMB", 32))
	setInt("PoolMB", poolMB)
	setInt("Bitmaps", st.PrefInt("reader.bitmapSlots", 14))
	setInt("BitmapsMB", st.PrefInt("reader.bitmapMB", 48))
	setInt("MemLimitMB", st.PrefInt("reader.memLimitMB", 96))
}

func (r *nativeReader) aiPtr() **aiPane {
	if p, ok := wp3bFieldPtr[*aiPane](r, "ai"); ok {
		return p
	}
	return &wp3bExtraFor(r).ai
}

func (r *nativeReader) notesPtr() *notesPane {
	if p, ok := wp3bFieldPtr[notesPane](r, "notes"); ok {
		return p
	}
	return &wp3bExtraFor(r).notes
}

func (r *nativeReader) nedPtr() **noteEditor {
	if p, ok := wp3bFieldPtr[*noteEditor](r, "ned"); ok {
		return p
	}
	return &wp3bExtraFor(r).ned
}

func (r *nativeReader) setEmbedded(v bool) {
	if p, ok := wp3bFieldPtr[bool](r, "embedded"); ok {
		*p = v
		return
	}
	wp3bExtraFor(r).embedded = v
}

func (r *nativeReader) setFocusCanvas(v bool) {
	if p, ok := wp3bFieldPtr[bool](r, "focusCanvas"); ok {
		*p = v
		r.changed()
		return
	}
	wp3bExtraFor(r).focusCanvas = v
}

func (r *nativeReader) setSuspended(v bool) {
	if p, ok := wp3bFieldPtr[bool](r, "suspended"); ok {
		*p = v
		return
	}
	wp3bExtraFor(r).suspended = v
}

func (r *nativeReader) resetAnnotHist() {
	if r == nil {
		return
	}
	rv := reflect.ValueOf(r).Elem().FieldByName("annotHist")
	if rv.IsValid() && rv.CanAddr() {
		reflect.NewAt(rv.Type(), unsafe.Pointer(rv.UnsafeAddr())).Elem().SetZero()
	}
}
