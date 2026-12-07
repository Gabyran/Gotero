// WP-3b 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-3b 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/aichat"
	"gotero/internal/connector"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"sync"
)

const aiPaneWidth = 440
const imageHandleHalf = 4
const paneAIChat = "ai"
const prefTabsCollapsed = "tabs.verticalCollapsed"
const prefTabsPlacement = "tabs.placement"
const textToolFontSize = 14

type aiMarkdown struct {
	size float32
	line float32
	gap  float32
}

type aiPane struct {
	input string
	run   *aiRun
}

type aiPickEnv struct{}

type aiRun struct {
	done bool
}

type annotDrag struct {
	key string
}

type annotGroup struct {
	key  string
	keys []string
}

type annotMenuState struct {
	textKey string
	delKeys []string
	delAsk  bool
}

type annotSelection struct {
	keys []string
}

type closedBatch struct{}

type eraserCursor struct {
	on   bool
	page int
	pt   nreader.Point
}

type imageResize struct {
	active bool
	key    string
	page   int
	rect   pdfapi.Rect
}

type imageThumbs struct {
	wg sync.WaitGroup
}

type imgHandle int

type inkEraser struct {
	active bool
	page   int
}

type noteAnnotation struct{}

type noteCitation struct {
	AttachmentURI string
}

type noteDrag struct {
	active bool
	key    string
	page   int
	rect   pdfapi.Rect
	moved  bool
}

type noteStore interface {
	Children(context.Context, int, string) ([]connector.Item, error)
	Item(context.Context, int, string) (connector.Item, error)
	SaveItems(context.Context, int, []connector.ItemData) ([]connector.Item, error)
}

type notesPane struct {
	open    bool
	parent  string
	current string
}

type pdfAnnotImportState struct{}

type readerTab struct {
	att        int64
	key        string
	title      string
	page       int
	find       string
	r          *nativeReader
	flow       *flowReader
	bi         *biDoc
	openedOnce bool
}

type readerTabs struct {
	list   []*readerTab
	closed []closedBatch
	cur    *readerTab
	load   func(*readerTab) (*nativeReader, error)
	pool   *nreader.Pool
}

type readerToolSizes struct{}

type tabMeta struct {
	path string
}

type textDragState struct {
	active   bool
	key      string
	page     int
	rotation float32
	font     float32
	rect     pdfapi.Rect
	moved    bool
}

type thumbKey struct{}

func aiContextTag(_p0 int) (_r0 string) { return }

func aiErrTitle(_p0 *aichat.Error) (_r0 string) { return }

func aiFavoritesIn(_p0 func(string, string) string) (_r0 map[string]bool) { return }

func aiGroupIcon(_p0 aichat.Provider) (_r0 string) { return }

func aiHint(_p0 *aichat.Error, _p1 string) (_r0 string) { return }

func aiPickerPanel(_p1 aiPickEnv, _p2 string, _p3 string) {}

func aiToggleFavoriteIn(_p0 func(string, string) string, _p1 func(string, string) error, _p2 string) {
}

func annotKeys(_p0 []nreader.Annotation) (_r0 []string) { return }

func annotationParagraph(_p0 noteAnnotation, _p1 *noteCitation) (_r0 string) { return }

func citationItemJSON(_p0 noteCitation) (_r0 string) { return }

func eraserRingFor(_p0 nreader.PageBox, _p1 nreader.Point, _p2 float32, _p3 float32) (_r0 ui.Rect, _r1 bool) {
	return
}

func groupedReaderAnnotations(_p0 []reader.Annotation, _p1 map[string]string) (_r0 [][]reader.Annotation) {
	return
}

func hasExternalPDFAnnotations(_p0 []reader.Annotation) (_r0 bool) { return }

func imageAt(_p0 []nreader.Annotation, _p1 int, _p2 nreader.Point) (_r0 nreader.Annotation, _r1 bool) {
	return
}

func imageHandlePoints(_p0 ui.Rect) (_r0 [8]nreader.Point) { return }

func inkStrokeWidth(_p0 nreader.Annotation, _p1 float32) (_r0 float32) { return }

func kindName(_p0 string) (_r0 string) { return }

func newNoteHTML(_p0 string, _p1 []string) (_r0 string) { return }

func noteAge(_p0 string) (_r0 string) { return }

func noteAnnotationGroup(_p0 []reader.Annotation) (_r0 noteAnnotation) { return }

func noteAt(_p0 []nreader.Annotation, _p1 int, _p2 nreader.Point) (_r0 nreader.Annotation, _r1 bool) {
	return
}

func parseAIMarkdown(_p0 string) (_r0 *html.Node) { return }

func shortDate(_p0 string) (_r0 string) { return }

func textFontSize(_p0 nreader.Annotation) (_r0 float32) { return }

func textFontSizeStep(_p0 float32, _p1 int) (_r0 float32) { return }

func thumbSig(_p0 []pdfapi.Rect) (_r0 string) { return }

func uriDecode(_p0 string) (_r0 string, _r1 bool) { return }

func (_r *App) activeReader() (_r0 *nativeReader) { return }

func (_r *App) closeActiveTab() {}

func (_r *App) closeAllTabs() {}

func (_r *App) closeTab(_p0 *readerTab) {}

func (_r *App) currentTabAtt() (_r0 int64) { return }

func (_r *App) formatTabMetaTitle(_p0 tabMeta) (_r0 string) { return }

func (_r *App) handToolOn() (_r0 bool) { return }

func (_r *App) invalidate() {}

func (_r *App) libraryURI(_p0 string, _p1 int) (_r0 string) { return }

func (_r *App) loadTab(_p0 *readerTab) (_r0 error) { return }

func (_r *App) menuCloseTab(_p0 *mygo.Window) {}

func (_r *App) openTab(_p0 int64) {}

func (_r *App) openTabFind(_p0 int64, _p1 string) {}

func (_r *App) openTabManager() {}

func (_r *App) openTabs(_p0 []int64) {}

func (_r *App) readerCmd(_p0 func(*nativeReader)) {}

func (_r *App) restoreTabSession() {}

func (_r *App) rootView() {}

func (_r *App) saveTabSession() {}

func (_r *App) selectTab(_p0 *readerTab) {}

func (_r *App) startPDFAnnotationImport(_p0 int64) {}

func (_r *App) syncHandMenuItem() {}

func (_r *App) tabChrome(_p1 func()) {}

func (_r *App) tabIndex(_p0 *readerTab) (_r0 int) { return }

func (_r *App) tabMetaByKeys(_p0 []string) (_r0 map[string]tabMeta) { return }

func (_r *App) tabTitle(_p0 int64, _p1 string) (_r0 string) { return }

func (a *App) tabs() *readerTabs { return &a.readerTabsState }

func (_r *App) tabsCollapsed() (_r0 bool) { return }

func (_r *App) tabsVertical() (_r0 bool) { return }

func (_r *App) undoCloseTab() {}

func (_r *App) viewMenu() (_r0 []*mygo.MenuItem) { return }

func (_r *aiMarkdown) render(_p1 *html.Node) {}

func (_r *annotSelection) has(_p0 string) (_r0 bool) { return }

func (_r *imageThumbs) semaphore() (_r0 chan struct{}) { return }

func (_r *imageThumbs) setClosed(_p0 bool) {}

func (_r *imageThumbs) wait() {}

func (_r *nativeReader) addAnnotation(_p0 string) {}

func (_r *nativeReader) addAnnotationComment(_p0 string, _p1 string) (_r0 bool) { return }

func (_r *nativeReader) addNoteAt(_p0 int, _p1 nreader.Point) {}

func (_r *nativeReader) addSelectionToNote() {}

func (_r *nativeReader) addTextAt(_p0 int, _p1 nreader.Point) (_r0 bool) { return }

func (_r *nativeReader) addToNote(_p0 ...string) (_r0 bool) { return }

func (_r *nativeReader) aiInvalidatePages() {}

func (_r *nativeReader) aiKeepLoaded() (_r0 bool) { return }

func (_r *nativeReader) aiSelection() (_r0 string, _r1 string) { return }

func (_r *nativeReader) aiState() (_r0 *aiPane) { return }

func (_r *nativeReader) aiStop() {}

func (_r *nativeReader) aiView() {}

func (_r *nativeReader) annotCardMenu(_p0 *ui.Menu, _p1 nreader.Annotation) {}

func (_r *nativeReader) annotDeleteConfirm() {}

func (_r *nativeReader) annotFilterBar() {}

func (_r *nativeReader) annotFilterCriteriaActive() (_r0 bool) { return }

func (_r *nativeReader) annotFiltering() (_r0 bool) { return }

func (_r *nativeReader) annotMenuTargets(_p0 string) (_r0 []nreader.Annotation) { return }

func (_r *nativeReader) annotTextEditor() {}

func (_r *nativeReader) annotWritable(_p0 []nreader.Annotation) (_r0 []nreader.Annotation) { return }

func (_r *nativeReader) annotateSelection(_p0 string) {}

func (_r *nativeReader) annotationByKey(_p0 string) (_r0 nreader.Annotation, _r1 bool) { return }

func (_r *nativeReader) applyAnnotMenu() {}

func (_r *nativeReader) beginAnnotTextEdit(_p0 string) (_r0 bool) { return }

func (_r *nativeReader) cancelImageResize() {}

func (_r *nativeReader) cancelNoteDrag() {}

func (_r *nativeReader) cancelTextDrag() {}

func (_r *nativeReader) deleteActiveAnnotation() (_r0 bool) { return }

func (_r *nativeReader) deleteAnnotation(_p0 string) (_r0 bool) { return }

func (_r *nativeReader) drain() {}

func (_r *nativeReader) drawTextAnnot(_p0 *ui.Painter, _p1 ui.Rect, _p2 nreader.PageBox, _p3 nreader.Annotation, _p4 pdfapi.Rect, _p5 st.Color) {
}

func (_r *nativeReader) drawTextHandles(_p0 *ui.Painter, _p1 ui.Rect, _p2 st.Color) {}

func (_r *nativeReader) drawTextRotateHandle(_p0 *ui.Painter, _p1 ui.Rect, _p2 st.Color) {}

func (_r *nativeReader) ensureGroups() {}

func (_r *nativeReader) eraserCancel() {}

func (_r *nativeReader) eraserCommit() {}

func (_r *nativeReader) eraserMove(_p0 int, _p1 nreader.Point) {}

func (_r *nativeReader) eraserRadius() (_r0 float32) { return }

func (_r *nativeReader) eraserStart(_p0 int, _p1 nreader.Point) {}

func (_r *nativeReader) fillTexts() {}

func (_r *nativeReader) finishTextEdit() {}

func (_r *nativeReader) flushReaderNote() (_r0 bool) { return }

func (_r *nativeReader) groupMatches(_p0 annotGroup) (_r0 bool) { return }

func (_r *nativeReader) groupPageText(_p0 annotGroup) (_r0 string) { return }

func (_r *nativeReader) groupText(_p0 annotGroup) (_r0 string) { return }

func (_r *nativeReader) groupWritable(_p0 annotGroup) (_r0 bool) { return }

func (_r *nativeReader) imageDisplayRect(_p0 nreader.Annotation) (_r0 ui.Rect, _r1 bool) { return }

func (_r *nativeReader) imageHandleHit(_p0 float32, _p1 float32) (_r0 nreader.Annotation, _r1 imgHandle, _r2 bool) {
	return
}

func (_r *nativeReader) imageResizeCommit() {}

func (_r *nativeReader) imageResizeMove(_p0 nreader.Point) {}

func (_r *nativeReader) imageResizeStart(_p0 nreader.Annotation, _p1 imgHandle, _p2 int, _p3 nreader.Point) {
}

func (_r *nativeReader) imageResizeTarget() (_r0 nreader.Annotation, _r1 bool) { return }

func (_r *nativeReader) imageThumbCard(_p1 nreader.Annotation) {}

func (_r *nativeReader) inkAt(_p0 int, _p1 nreader.Point) (_r0 nreader.Annotation, _r1 bool) { return }

func (_r *nativeReader) inkWidthDefault() (_r0 float32) { return }

func (_r *nativeReader) libraryURI() (_r0 string) { return }

func (_r *nativeReader) loadAnnotations() {}

func (_r *nativeReader) loadNotes() {}

func (_r *nativeReader) loadThumb(_p0 thumbKey, _p1 int, _p2 pdfapi.Rect) {}

func (_r *nativeReader) loadToolSizes() {}

func (_r *nativeReader) noteCitation() (_r0 *noteCitation, _r1 error) { return }

func (_r *nativeReader) noteDragCommit() {}

func (_r *nativeReader) noteDragMove(_p0 nreader.Point) {}

func (_r *nativeReader) noteDragStart(_p0 nreader.Annotation, _p1 nreader.Point) {}

func (_r *nativeReader) notesView() {}

func (_r *nativeReader) overPopup(_p0 float32, _p1 float32) (_r0 bool) { return }

func (_r *nativeReader) overSizeOverlay(_p0 float32, _p1 float32) (_r0 bool) { return }

func (_r *nativeReader) overTextEditor(_p0 float32, _p1 float32) (_r0 bool) { return }

func (_r *nativeReader) pageH(_p0 int) (_r0 float32) { return }

func (_r *nativeReader) popupRect() (_r0 ui.Rect, _r1 bool) { return }

func (_r *nativeReader) pruneAnnotSel() {}

func (_r *nativeReader) quoteGroup(_p0 string) (_r0 string) { return }

func (_r *nativeReader) rebuildGroups() {}

func (_r *nativeReader) reopenAttachmentTabs() {}

func (_r *nativeReader) saveAnnotationImage(_p0 string, _p1 int, _p2 pdfapi.Rect) (_r0 error) { return }

func (_r *nativeReader) saveImageRegion(_p0 int, _p1 pdfapi.Rect) {}

func (_r *nativeReader) saveInk(_p0 int, _p1 [][]nreader.Point) {}

func (_r *nativeReader) selectAllAnnots() {}

func (_r *nativeReader) selectAnnotCard(_p0 nreader.Annotation, _p1 ui.Modifiers) {}

func (_r *nativeReader) selectionAnchor() (_r0 ui.Rect, _r1 bool) { return }

func (_r *nativeReader) selectionPane() (_r0 *readerPane) { return }

func (_r *nativeReader) selectionPopup() {}

func (_r *nativeReader) selectionTarget() (_r0 int, _r1 []pdfapi.Rect, _r2 string, _r3 int) { return }

func (_r *nativeReader) setAnnotColorMany(_p0 []string, _p1 string) {}

func (_r *nativeReader) setColor(_p0 string, _p1 string) {}

func (_r *nativeReader) setComment(_p0 string, _p1 string) {}

func (_r *nativeReader) setTags(_p0 string, _p1 []string) {}

func (_r *nativeReader) setTextFontSize(_p0 string, _p1 float32) {}

func (_r *nativeReader) strokeInkSelection(_p0 *ui.Painter, _p1 nreader.PageBox, _p2 ui.Rect, _p3 nreader.Annotation, _p4 st.Color) {
}

func (_r *nativeReader) textAnnotEditor() {}

func (_r *nativeReader) textAt(_p0 int, _p1 nreader.Point) (_r0 nreader.Annotation, _r1 bool) { return }

func (_r *nativeReader) textCursor() (_r0 st.CursorShape, _r1 bool) { return }

func (_r *nativeReader) textDragCommit() {}

func (_r *nativeReader) textDragMove(_p0 float32, _p1 float32) {}

func (_r *nativeReader) textDragStart(_p0 nreader.Annotation, _p1 int, _p2 nreader.Point, _p3 float32, _p4 float32) (_r0 bool) {
	return
}

func (_r *nativeReader) textPagePointOn(_p0 int, _p1 float32, _p2 float32) (_r0 nreader.Point) {
	return
}

func (_r *nativeReader) textRotateHandleHit(_p0 float32, _p1 float32) (_r0 nreader.Annotation, _r1 bool) {
	return
}

func (_r *nativeReader) thumbVisible(_p0 nreader.Annotation) {}

func (_r *nativeReader) toReader(_p0 nreader.Annotation) (_r0 reader.Annotation) { return }

func (_r *nativeReader) toolSizeOverlay() {}

func (_r *nativeReader) trackEraser(_p0 float32, _p1 float32) {}

func (_r *readerTab) closeReader() {}

func (_r *readerTab) loaded() (_r0 bool) { return }
