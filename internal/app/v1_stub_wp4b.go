// WP-4b 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-4b 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/importer"
	"gotero/internal/store"
	"gotero/internal/translate"
	"io"
	"sync"
)

const migStepAI = 6
const migStepConfirm = 3
const migStepDone = 5
const migStepPreview = 2
const prefDocxHandler = "fileHandler.docx"
const prefMarkdownHandler = "fileHandler.markdown"

type advCond struct {
	cond string
	op   string
	val  string
}

type advState struct {
	conds    []advCond
	any      bool
	noKids   bool
	key      string
	name     string
	results  []store.Row
	naming   bool
	draft    string
	collKeys map[int64]string
}

type bgGroup struct {
	sync.WaitGroup
}

type condDef struct {
	id    string
	label string
}

type createBibState struct {
	open bool
	ids  []int64
}

type createParentState struct{}

type debugMenuRefs struct{}

type debugOutput struct {
	out io.Writer
}

func (_r *debugOutput) setDataDir(_p0 string) {}

type dropTarget struct {
	parent string
}

type exportDialog struct {
	ids  []int64
	name string
}

type exportFormat struct {
	id      string
	label   string
	options map[string]any
}

type exportPDFTarget struct{}

type findPDFState struct{}

type fullTextStore struct {
	*store.Store
	app *App
}

type fulltextState struct{}

type importAttachReport struct{}

type importState struct {
	translator func(context.Context) (translate.Translator, func(), error)
	quote      func(context.Context, []map[string]any, bool) (*cite.Content, error)
	clip       func(cite.Content) error
	reveal     func(string)
	openDlg    func(mygo.OpenDialogOptions) ([]string, error)
	saveDlg    func(mygo.SaveDialogOptions) (string, error)
	wg         bgGroup
	mu         sync.Mutex
	queue      []func()
	exp        *exportDialog
	uri        *uriDialog
}

type migReceiptState struct {
	ai aiImportState
}

type migrateState struct {
	step       int
	sel        string
	probe      importer.Summary
	totalItems int
	result     *importer.Result
	rc         migReceiptState
}

type rtfScanState struct{}

type uriDialog struct {
	target dropTarget
}

var builtinFormats []exportFormat
var createBibLocales []struct {
	id    string
	label string
}

func appVersion() string { return mygo.App.Version() }

func attachBatchRunning() (_r0 int, _r1 int, _r2 bool) { return }

func bibLocaleID(_p0 string) (_r0 string) { return }

func bibLocaleLabel(_p0 string) (_r0 string) { return }

func boolPref(_p0 bool) (_r0 string) { return }

func condDefs() (_r0 []condDef) { return }

func itoa(_p0 int) (_r0 string) { return }

func recognizable(_p0 string) (_r0 bool) { return }

func renamable(_p0 connector.ItemData) (_r0 bool) { return }

func (_r *App) aboutView() {}

func (_r *App) addFiles(_p0 int64, _p1 bool) {}

func (_r *App) addView() {}

func (_r *App) advView() {}

func (_r *App) attachFile(_p0 context.Context, _p1 dropTarget, _p2 string, _p3 bool) (_r0 connector.Item, _r1 error) {
	return
}

func (_r *App) attachmentDisplayName(_p0 string, _p1 string) (_r0 string) { return }

func (_r *App) attachmentViewType(_p0 int64, _p1 string) (_r0 string) { return }

func (_r *App) autoRecognize() (_r0 bool) { return }

func (_r *App) autoRename() (_r0 bool) { return }

func (a *App) bg(f func()) {
	a.imp.wg.Add(1)
	go func() {
		defer a.imp.wg.Done()
		f()
	}()
}

func (_r *App) canCreateParent(_p0 []int64) (_r0 bool) { return }

func (_r *App) cancelFindPDF() {}

func (_r *App) cancelImportAttachments() {}

func (_r *App) cancelMigrationAndWait() {}

func (_r *App) cellDrop(_p0 ui.Element, _p1 int64) {}

func (_r *App) cleanPrintDir() {}

func (_r *App) closeExport() {}

func (_r *App) convertCAJToPDF(_p0 []int64) {}

func (_r *App) copyCitation(_p0 bool) {}

func (_r *App) createBibDialog() {}

func (_r *App) createParentDialog() {}

func (_r *App) createParentItems(_p0 []int64) {}

func (a *App) debugWindow() *mygo.Window {
	a.dbgWinMu.Lock()
	defer a.dbgWinMu.Unlock()
	return a.debugWin
}

func (_r *App) detachForMigration() (_r0 error) { return }

func (_r *App) docxOpensInSystem() (_r0 bool) { return }

func (_r *App) dropHint() {}

func (_r *App) exportColl(_p0 int64, _p1 string) {}

func (_r *App) exportData(_p0 context.Context, _p1 []int64, _p2 bool) (_r0 []translate.Item, _r1 error) {
	return
}

func (_r *App) exportFormats() (_r0 []exportFormat) { return }

func (_r *App) exportIDs(_p0 []int64, _p1 string) {}

func (_r *App) exportLibrary() {}

func (_r *App) exportPDFSelection() {}

func (_r *App) exportPDFWithTitle(_p0 exportPDFTarget, _p1 string) {}

func (_r *App) exportView() {}

func (_r *App) filePathOf(_p0 int64) (_r0 string, _r1 error) { return }

func (_r *App) findAvailableFiles(_p0 []int64) {}

func (_r *App) fulltextSource() (_r0 importer.FileTextSource) { return }

func (_r *App) helpMenuItems() (_r0 []*mygo.MenuItem) { return }

func (_r *App) importCommands() (_r0 []command) { return }

func (_r *App) importDestination(_p0 context.Context) (_r0 int, _r1 int64) { return }

func (_r *App) importFile() {}

func (_r *App) importFromClipboard() {}

func (_r *App) importPath(_p0 string) {}

func (_r *App) initAdvanced(_p0 string) {}

func (_r *App) itemIDByKey(_p0 string) (_r0 int64) { return }

func (_r *App) itemJSON(_p0 context.Context, _p1 int, _p2 connector.Item) (_r0 translate.Item, _r1 error) {
	return
}

func (_r *App) libraryItemCount() (_r0 int) { return }

func (_r *App) linkURI(_p0 dropTarget, _p1 string, _p2 string) (_r0 error) { return }

func (_r *App) lookup() {}

func (_r *App) markdownOpensInSystem() (_r0 bool) { return }

func (_r *App) migBegin() {}

func (_r *App) migOfferExternalAI(_p0 []importer.ExternalAISource) (_r0 bool) { return }

func (_r *App) migrateAIView() {}

func (_r *App) migrateDoneView() {}

func (_r *App) migrateView() {}

func (_r *App) navDrop(_p1 string, _p2 ui.Element) {}

func (_r *App) newSavedSearch() {}

func (a *App) onUI(f func()) {
	if a.win != nil {
		a.win.Update(f)
		return
	}
	a.imp.mu.Lock()
	a.imp.queue = append(a.imp.queue, f)
	a.imp.mu.Unlock()
}

func (_r *App) openAbout() {}

func (_r *App) openAdd() {}

func (_r *App) openAdvanced(_p0 string) {}

func (_r *App) openCreateBib(_p0 []int64) {}

func (_r *App) openDialog(_p0 mygo.OpenDialogOptions) (_r0 []string, _r1 error) { return }

func (_r *App) openInBrowser(_p0 string) {}

func (_r *App) openLinkURI(_p0 int64) {}

func (_r *App) openMigration() {}

func (_r *App) pdfExportTarget(_p0 int64) (_r0 exportPDFTarget, _r1 bool) { return }

func (_r *App) printReader() {}

func (_r *App) recognizeID(_p0 int64) {}

func (_r *App) regularIDs(_p0 []int64) (_r0 []int64) { return }

func (_r *App) renameID(_p0 int64) {}

func (_r *App) reopenAfterMigration() (_r0 error) { return }

func (_r *App) revealFile(_p0 int64) {}

func (_r *App) revealItem(_p0 int64) {}

func (_r *App) rowDrop(_p1 int64) {}

func (_r *App) rtfScanDialog() {}

func (_r *App) runAdvanced() {}

func (_r *App) runOnMain(_p0 func()) {}

func (_r *App) saveDialog(_p0 mygo.SaveDialogOptions) (_r0 string, _r1 error) { return }

func (_r *App) saveTranslatedImport(_p0 context.Context, _p1 int, _p2 int64, _p3 translate.ImportResult, _p4 string, _p5 string, _p6 bool) (_r0 int, _r1 importAttachReport, _r2 error) {
	return
}

func (a *App) saveTranslatedInto(ctx context.Context, items []translate.Item, collName string) (_r0 int, _r1 error) {
	return
}

func (_r *App) saveTranslatedTreeIn(_p0 context.Context, _p1 int, _p2 int64, _p3 []translate.Item, _p4 string, _p5 []translate.Collection, _p6 bool) (_r0 int, _r1 error) {
	return
}

func (_r *App) savedByNav(_p0 string) (_r0 *store.SavedSearch) { return }

func (_r *App) savedSearchMenu(_p0 *ui.Menu, _p1 string) {}

func (_r *App) savedSearchRows() (_r0 []store.Row, _r1 error) { return }

func (_r *App) searchModals() {}

func (_r *App) selectedID() (_r0 int64) { return }

func (_r *App) setShowAttachmentFilenames(_p0 bool) {}

func (_r *App) showAttachmentFilenames() (_r0 bool) { return }

func (_r *App) showConvertCAJ(_p0 []int64) (_r0 bool) { return }

func (_r *App) showFindPDF(_p0 []int64) (_r0 bool) { return }

func (_r *App) standaloneRecognizable(_p0 int64) (_r0 bool) { return }

func (_r *App) tableDrop(_p1 ui.Element) (_r0 ui.Element) { return }

func (_r *App) toolsMenuItems() (_r0 []*mygo.MenuItem) { return }

func (_r *App) translator(_p0 context.Context) (_r0 translate.Translator, _r1 func(), _r2 error) {
	return
}

func (_r *App) userLib(_p0 context.Context) (_r0 int) { return }

func (_r *bgGroup) Wait() {}

func (_r *debugOutput) record(_p0 int, _p1 string) (_r0 bool) { return }

func (_r *debugOutput) setEnabled(_p0 bool) {}

func (_r *debugOutput) text() (_r0 string) { return }

func (_r *migrateState) setProfileSummary(_p0 importer.ProfileSummary) {}

func (_r fullTextStore) SaveFile(_p0 context.Context, _p1 string, _p2 connector.File) (_r0 error) {
	return
}
