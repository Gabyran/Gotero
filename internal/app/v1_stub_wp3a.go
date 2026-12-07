// WP-3a 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-3a 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"encoding/json/jsontext"
	"github.com/egoist/mygo"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/store"
	"sync"
)

const gestureSlopPx = 4
const paneInfo = "info"
const paneNotes = "notes"
const prefReaderDarkTheme = "reader.darkTheme"
const prefReaderLightTheme = "reader.lightTheme"
const scaleAuto = "auto"
const scalePageFit = "page-fit"
const scalePageWidth = "page-width"
const splitHorizontal = 2
const splitNone = 0
const splitVertical = 1
const toolEraser = 2
const toolHighlight = 4
const toolInk = 1
const toolNote = 6
const toolSelect = 0
const toolText = 7
const toolUnderline = 5

type annotHistory struct{}

type annotStore interface {
	Annotations(context.Context, string) ([]reader.Annotation, error)
	DeleteAnnotation(context.Context, string) error
	SaveAnnotation(context.Context, reader.Annotation) error
}

type bitmapEntry struct{}

type cajConvertCache struct{}

type nativeBudget struct{}

type nativeOptions struct {
	Key         string
	Author      string
	Store       annotStore
	LibraryID   int
	LibraryType string
	ReadOnly    bool
	Notes       noteStore
	NoteDB      *store.Store
	NoteHub     *noteHub
	OnNoteSaved func(int64, string)
	OnShowItem  func(int64)
	App         *App
	LibraryURI  string
	Wake        func()
	ThemePref   func(string, string) string
	ThemeSet    func(string, string) error
	Pref        func(string, string) string
	PrefSet     func(string, string) error
	EditColors  func()
	Translate   trFunc
	Pool        *nreader.Pool
}

type nativeReader struct {
	doc             pdfapi.Document
	opts            nativeOptions
	tl              *nreader.TextLayer
	pool            *nreader.Pool
	cache           *nreader.Cache
	sched           *nreader.Scheduler
	readerPane      *readerPane
	splitType       int
	panes           [2]*readerPane
	pages           int
	labels          []string
	status          string
	onResult        func()
	bmps            map[nreader.TileKey]*bitmapEntry
	bitmapBytes     int64
	wants           []nreader.Request
	outline         []pdfapi.OutlineItem
	annots          []nreader.Annotation
	sel             nreader.Selection
	selView         int
	drag            bool
	pen             string
	active          string
	query           string
	hits            []nreader.Hit
	hitIdx          int
	sideOpen        bool
	sideTab         int
	thumbKeys       []nreader.TileKey
	annotQ          string
	annotSelColors  []string
	annotSelTags    []string
	annotSelAuthors []string
	hand            bool
	pageDraft       string
	annotMenu       annotMenuState
	annotSel        annotSelection
	textEditKey     string
	textEditDraft   string
	textEditFocus   bool
	textEditShown   bool
	textDrag        textDragState
	ptrX            float32
	ptrY            float32
	ptrSet          bool
	tool            int
	sizes           readerToolSizes
	erase           inkEraser
	eraser          eraserCursor
	noteDrag        noteDrag
	imgResize       imageResize
	imgThumbs       imageThumbs
	groups          []annotGroup
	groupIdx        map[string]int
	merges          map[string]string
	fillMu          sync.Mutex
	filled          map[string]string
	fillStarted     bool
	fillStop        context.CancelFunc
	fillWG          sync.WaitGroup
	closed          bool
	dispose         func()
	tr              trCard
	openPage        int
}

type pendingView struct {
	page int
	top  *float32
	left *float32
}

type readerAttachItem struct{}

type readerPane struct {
	layout  *nreader.Layout
	scroll  float32
	scrollX float32
	viewW   float32
	viewH   float32
	canvasX float32
	canvasY float32
}

type readerSidebarUIState struct {
	commentFocusKey string
	popupW          float32
	popupH          float32
}

type readerThemeDef struct {
	label string
	fg    [3]uint8
}

type savedView struct {
	PageIndex int
}

type viewStateStore interface {
	SaveViewState(context.Context, string, jsontext.Value) error
	ViewState(context.Context, string) (jsontext.Value, error)
}

var readerThemeDefs []readerThemeDef

func clampF(_p0 float32, _p1 float32, _p2 float32) (_r0 float32) { return }

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

func clipText(_p0 string, _p1 int) (_r0 string) { return }

func customThemeDef(_p0 reader.CustomTheme) (_r0 readerThemeDef) { return }

func flatIcon(_p1 string, _p2 string) (_r0 ui.Element) { return }

func iconButton(_p1 string, _p2 string) (_r0 ui.Element) { return }

func isoNow() (_r0 string) { return }

func lumaColor(_p0 st.Color) (_r0 float32) { return }

func newNativeReader(_p0 pdfapi.Document, _p1 nativeOptions) (_r0 *nativeReader) { return }

func paneRect(_p0 *nreader.Layout, _p1 nreader.PageBox, _p2 ui.Rect, _p3 pdfapi.Rect) (_r0 ui.Rect) {
	return
}

func readerThemeLookup(_p0 string) (_r0 readerThemeDef, _r1 bool) { return }

func replaceAttachmentFile(_p0 string, _p1 []byte) (_r0 error) { return }

func sidebarUI(_p0 *nativeReader) (_r0 *readerSidebarUIState) { return }

func (_r *App) attachmentFilePath(_p0 string) (_r0 string, _r1 error) { return }

func (_r *App) goMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *App) goReader(_p0 func(*nativeReader)) {}

func (_r *App) nativeEngine() (_r0 pdfapi.Engine) { return }

func (_r *App) openAttachment(_p0 int64, _p1 string) {}

func (_r *App) openAttachmentFind(_p0 int64, _p1 string, _p2 string) {}

func (_r *App) openNativeDocument(_p0 string) (_r0 pdfapi.Document, _r1 func(), _r2 error) { return }

func (_r *App) openNativeReader(_p0 int64) {}

func (_r *App) readerAttachments(_p0 string) (_r0 []readerAttachItem) { return }

func (_r *App) readerAuthor() (_r0 string) { return }

func (_r *App) releaseReaderDocsForPath(_p0 string, _p1 *nativeReader) (_r0 []*nativeReader) { return }

func (_r *App) switchTabAttachment(_p0 int64) {}

func (_r *nativeReader) aiEnabled() (_r0 bool) { return }

func (_r *nativeReader) annotBefore(_p0 ...string) (_r0 map[string]*nreader.Annotation) { return }

func (_r *nativeReader) annotRecord(_p0 map[string]*nreader.Annotation) {}

func (_r *nativeReader) annotRecordCreated(_p0 string) {}

func (_r *nativeReader) autoDisableToolFor(_p0 string) (_r0 bool) { return }

func (_r *nativeReader) beginPageLabelEdit(_p0 string) (_r0 bool) { return }

func (_r *nativeReader) chooseTheme(_p0 string, _p1 bool) {}

func (_r *nativeReader) clampScroll() {}

func (_r *nativeReader) close() {}

func (_r *nativeReader) contextTab() (_r0 string) { return }

func (_r *nativeReader) currentPage() (_r0 int) { return }

func (_r *nativeReader) detailItem() (_r0 int64, _r1 error) { return }

func (_r *nativeReader) dropBitmap(_p0 nreader.TileKey) {}

func (_r *nativeReader) editable(_p0 nreader.Annotation) (_r0 bool) { return }

func (_r *nativeReader) freeRetired() {}

func (_r *nativeReader) gestureSlopPt() (_r0 float32) { return }

func (_r *nativeReader) invalidatePage(_p0 int) {}

func (_r *nativeReader) itemDetail() (_r0 *store.Detail, _r1 error) { return }

func (_r *nativeReader) jumpTo(_p0 int) {}

func (_r *nativeReader) jumpToRecorded(_p0 int) {}

func (_r *nativeReader) pageLabelAt(_p0 int) (_r0 string) { return }

func (_r *nativeReader) pagePoint(_p0 float32, _p1 float32) (_r0 int, _r1 nreader.Point, _r2 bool) {
	return
}

func (_r *nativeReader) pageRequest(_p0 int) (_r0 nreader.Request) { return }

func (_r *nativeReader) quote(_p0 nreader.Annotation) (_r0 string) { return }

func (_r *nativeReader) recordPosition() {}

func (_r *nativeReader) relayout(_p0 float32) {}

func (_r *nativeReader) releaseDocument() {}

func (_r *nativeReader) reopenDocument() (_r0 error) { return }

func (_r *nativeReader) rewritePageFile(_p0 func(context.Context, pdfapi.Editor) ([]byte, error)) (_r0 error) {
	return
}

func (_r *nativeReader) rotateThumbPages(_p0 []int, _p1 int) {}

func (_r *nativeReader) runSearch() {}

func (_r *nativeReader) saveState() {}

func (_r *nativeReader) scaleMode() (_r0 string) { return }

func (_r *nativeReader) setContextTab(_p0 string) {}

func (_r *nativeReader) setHand(_p0 bool) {}

func (_r *nativeReader) setScale(_p0 string) {}

func (_r *nativeReader) setScroll(_p0 int) {}

func (_r *nativeReader) setSplitType(_p0 int) {}

func (_r *nativeReader) setTextSelectionAnnotationType(_p0 string) {}

func (_r *nativeReader) shortcuts() {}

func (_r *nativeReader) splitArea() {}

func (_r *nativeReader) startFind(_p0 string) {}

func (_r *nativeReader) textSelectionAnnotationType() (_r0 string) { return }

func (_r *nativeReader) uiRect(_p0 nreader.PageBox, _p1 ui.Rect, _p2 pdfapi.Rect) (_r0 ui.Rect) {
	return
}

func (_r *nativeReader) view() {}

func (_r *nativeReader) zoomBy(_p0 float32, _p1 float32, _p2 float32) {}

func (_r *nativeReader) zoomIn() {}

func (_r *nativeReader) zoomOut() {}

func (_r *nativeReader) zoomReset() {}

func (_r readerThemeDef) background() (_r0 st.Color) { return }
