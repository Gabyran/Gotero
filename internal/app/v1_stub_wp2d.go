// WP-2d 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-2d 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/autobib"
	"gotero/internal/citations"
	"gotero/internal/importer"
	"gotero/internal/jrank"
	"gotero/internal/reader"
	"gotero/internal/store"
	"sync"
)

const annotToolbarShow = 5
const citedField = "DOI"
const citedKind = "cited"
const heatTimeKind = "readTime"
const jrankKindCAS = "jcas"
const jrankKindIF = "jif"
const jrankKindJCR = "jjcr"
const jrankKindRank = "jrank"
const jrankMsgOK jrankMsgKind = 1
const ocrChangedMsg = "识别期间文件被改过，这次没有写入，重试一下"
const ocrFailed = 3
const ocrFinished = 2
const ocrRunning = 1
const pdf2zhRunning = 1
const prefCitedOn = "cited.on"
const prefJRankExtra = "jrank.writeExtra"
const prefJRankFree = "jrank.free"
const prefJRankKey = "jrank.easyscholarKey"
const prefWebDAVAuto = "sync.webdav.auto"
const prefWebDAVEnabled = "sync.webdav.enabled"
const prefWebDAVInitializedURL = "sync.webdav.initializedURL"
const prefWebDAVLastSummary = "sync.webdav.lastSummary"
const prefWebDAVLastSyncAt = "sync.webdav.lastSyncAt"
const prefWebDAVPassword = "sync.webdav.password"
const prefWebDAVURL = "sync.webdav.url"
const prefWebDAVUsername = "sync.webdav.username"

type aiImportState struct {
	srcs []importer.ExternalAISource
	msg  string
}

type aiSettingsState struct{}

type annotColorEdit struct {
	loaded  bool
	usageOn bool
}

type annotColorPick struct{}

type autobibCache struct {
	mu      sync.Mutex
	targets []autobib.Target
	states  map[string]autobibTargetState
	loaded  bool
	loading bool
}

type autobibTargetState struct{}

type heatPreset struct {
	Key  string
	Name string
	pick func(*marginTokens) st.Color
}

type heatState struct {
	colorDraft string
	colorErr   string
	migrateMsg string
}

type heatStrengthLevel struct {
	Name string
}

type jrankMsgKind int

type jrankSettings struct {
	loaded bool
	input  string
	msg    string
	kind   jrankMsgKind
}

type ocrDialogState struct {
	open      bool
	all       bool
	rangeText string
}

type ocrJob struct {
	state   int
	msg     string
	written bool
}

type ocrOutcome struct{}

type ocrSettingsState struct{}

type pdf2zhDialogState struct{}

type pdf2zhJob struct {
	state int
}

type pdf2zhSettingsState struct{}

type webdavIntervalChoice struct {
	label string
}

type webdavSyncState struct {
	schedMu   sync.Mutex
	schedStop chan struct{}
}

var autobibState autobibCache
var detectExternalAI = importer.DetectExternalAI

var heatPresets []heatPreset
var heatStrengths []heatStrengthLevel
var jrankVenueFields []string
var ocrAvailableFn func() bool
var webdavFieldNames map[string]string
var webdavIntervalChoices []webdavIntervalChoice

func aiSvcTitle(_p0 aichat.Provider) (_r0 string) { return }

func annotColorDots(_p1 []reader.AnnotColor, _p2 string, _p3 float32, _p4 string, _p5 bool, _p6 func(), _p7 func(string)) {
}

func annotColorEditItem(_p0 *ui.Menu, _p1 bool, _p2 func()) {}

func annotColorFilterChip(_p1 []reader.AnnotColor, _p2 string, _p3 bool) (_r0 ui.Element) { return }

func annotColorHexOf(_p0 []reader.AnnotColor, _p1 string) (_r0 string) { return }

func annotColorMatches(_p0 []string, _p1 []reader.AnnotColor, _p2 string) (_r0 bool) { return }

func annotColorMenuItem(_p0 *ui.Menu, _p1 []reader.AnnotColor, _p2 string, _p3 string) (_r0 *ui.MenuItem) {
	return
}

func annotColorMenuLabel(_p0 []reader.AnnotColor, _p1 string, _p2 string) (_r0 string) { return }

func annotColorShown(_p0 string) (_r0 string) { return }

func annotColorsInAnnots(_p0 []reader.AnnotColor, _p1 []string) (_r0 []string) { return }

func annotCurrentColorButton(_p1 []reader.AnnotColor, _p2 string, _p3 string, _p4 func(), _p5 func(string)) {
}

func annotPenDefault(_p0 func(string, string) string) (_r0 string) { return }

func autobibShortPath(_p0 string, _p1 string) (_r0 string) { return }

func autobibThousands(_p0 int) (_r0 string) { return }

func citedIsColumn(_p0 string) (_r0 bool) { return }

func colorHex(_p0 st.Color) (_r0 string) { return }

func heatDuration(_p0 int) (_r0 string) { return }

func heatHint(_p0 store.ReadTimeDetail) (_r0 string) { return }

func isJRankKind(_p0 string) (_r0 bool) { return }

func jrankSortKey(_p0 string) (_r0 bool) { return }

func (_r *App) aiImportDialog() {}

func (_r *App) aiImportList(_p1 *aiImportState) {}

func (_r *App) aiOpenImport(_p0 func(int)) {}

func (_r *App) aiProviders() (_r0 []aichat.Provider) { return }

func (_r *App) annotColorNames() (_r0 map[string]string) { return }

func (_r *App) annotColors() (_r0 []reader.AnnotColor) { return }

func (_r *App) autobibCollMenuItem(_p0 *ui.Menu, _p1 int64) {}

func (_r *App) autobibSettings() {}

func (_r *App) canOCR(_p0 []int64) (_r0 bool) { return }

func (_r *App) canPDF2ZH(_p0 []int64) (_r0 bool) { return }

func (_r *App) citedAutoLookup(_p0 []store.Row) {}

func (_r *App) citedBatchRunning() (_r0 int, _r1 int, _r2 bool) { return }

func (_r *App) citedCell(_p1 *ui.Theme, _p2 store.Row, _p3 st.Color) {}

func (_r *App) citedEntry(_p0 citations.Query, _p1 bool) (_r0 citations.Entry) { return }

func (_r *App) citedInfoRow(_p1 *ui.Theme) {}

func (_r *App) citedItemMenu(_p0 *itemMenuBuild, _p1 []int64) {}

func (_r *App) citedOn() (_r0 bool) { return }

func (_r *App) citedPrepareSort(_p0 []store.Row, _p1 string) {}

func (_r *App) citedQuery(_p0 store.Row) (_r0 citations.Query) { return }

func (_r *App) citedReady() (_r0 bool) { return }

func (_r *App) citedSetColumn(_p0 bool) {}

func (_r *App) citedSortValue(_p0 store.Row) (_r0 string) { return }

func (_r *App) citekeyMenuItem(_p0 *itemMenuBuild, _p1 []int64) {}

func (_r *App) heatClearAll() {}

func (_r *App) heatColor(_p0 *ui.Theme) (_r0 st.Color) { return }

func (_r *App) heatColorSpec() (_r0 string) { return }

func (_r *App) heatDetailOf(_p0 int64) (_r0 store.ReadTimeDetail, _r1 bool) { return }

func (_r *App) heatEnabled() (_r0 bool) { return }

func (_r *App) heatImportLegacy() {}

func (_r *App) heatInfoRow(_p1 *ui.Theme, _p2 *store.Detail) {}

func (_r *App) heatLeave() {}

func (_r *App) heatMenuItems(_p0 *itemMenuBuild, _p1 []int64) {}

func (_r *App) heatOf(_p0 int64) (_r0 store.ReadTimeHeat) { return }

func (_r *App) heatSortValue(_p0 int64) (_r0 string) { return }

func (_r *App) heatStrength() (_r0 int) { return }

func (_r *App) heatTabTick(_p1 *readerTab) {}

func (_r *App) heatTimeCell(_p1 *ui.Theme, _p2 int64, _p3 bool) {}

func (_r *App) heatTitleBand(_p1 *ui.Theme, _p2 int64, _p3 bool) {}

func (_r *App) heatTouch(_p0 ui.InputEvent) {}

func (_r *App) journalRankRow(_p1 *ui.Theme, _p2 string, _p3 bool) {}

func (_r *App) jrankAutoLookup(_p0 []store.Row) {}

func (_r *App) jrankAutoLookupWanted() (_r0 bool) { return }

func (_r *App) jrankCell(_p1 *ui.Theme, _p2 store.Row, _p3 string, _p4 st.Color, _p5 bool) {}

func (_r *App) jrankExtraOn() (_r0 bool) { return }

func (_r *App) jrankFreeOn() (_r0 bool) { return }

func (_r *App) jrankGet(_p0 jrank.Venue, _p1 bool) (_r0 jrank.Entry) { return }

func (_r *App) jrankItemMenu(_p0 *itemMenuBuild, _p1 []int64, _p2 []int64) {}

func (_r *App) jrankPrepareSort(_p0 []store.Row, _p1 string) {}

func (_r *App) jrankReady() (_r0 bool) { return }

func (_r *App) jrankRowVenue(_p0 store.Row) (_r0 jrank.Venue) { return }

func (_r *App) jrankSelection() (_r0 jrank.Selection) { return }

func (_r *App) jrankSortValue(_p0 store.Row, _p1 string) (_r0 string) { return }

func (_r *App) jrankVenueChanged(_p0 int64, _p1 string) {}

func (_r *App) loadHeat(_p0 []store.Row) {}

func (_r *App) ocrDialog() {}

func (_r *App) ocrDone(_p0 *ocrJob, _p1 ocrOutcome) {}

func (_r *App) openAISettings() {}

func (_r *App) openJournalRankSettings() {}

func (_r *App) openOCRDialog(_p0 []int64) {}

func (_r *App) openPDF2ZHDialog(_p0 []int64) {}

func (_r *App) pdf2zhDialog() {}

func (_r *App) pdf2zhStripForKey(_p1 string) {}

func (_r *App) readerHeatFlow(_p1 *ui.Theme, _p2 *flowReader) (_r0 bool) { return }

func (_r *App) readerHeatPDF(_p1 *ui.Theme, _p2 *nativeReader) (_r0 bool) { return }

func (_r *App) refreshCells() {}

func (_r *App) resetHeatAppearance() {}

func (_r *App) saveAnnotColors(_p0 []reader.AnnotColor) (_r0 error) { return }

func (_r *App) setHeatColor(_p0 string) (_r0 bool) { return }

func (_r *App) setHeatEnabled(_p0 bool) {}

func (_r *App) setHeatStrength(_p0 int) {}

func (_r *App) settingsAI() {}

func (_r *App) settingsAnnotColors() {}

func (_r *App) settingsCited() {}

func (_r *App) settingsJournalRank() {}

func (_r *App) settingsOCR() {}

func (_r *App) settingsPDF2ZHExportCard() {}

func (_r *App) settingsPDF2ZHLayoutCard() {}

func (_r *App) startAutoBib() {}

func (_r *App) startCitationCounts() {}

func (_r *App) startJournalRank() {}

func (_r *App) startOCR(_p0 int64, _p1 string, _p2 string, _p3 []int) {}

func (_r *App) startWebDAVSync() {}

func (_r *App) stopAutoBib() {}

func (_r *App) stopCitationCounts() {}

func (_r *App) stopJournalRank() {}

func (_r *App) stopWebDAVSync() {}

func (_r *App) useAIIconDir() {}

func (_r *App) webdavEnabled() (_r0 bool) { return }

func (_r *App) webdavLoadState() {}

func (_r *App) webdavSettingsPane() {}

func (_r *App) webdavSyncNow() {}

func (_r *aiImportState) chosen() (_r0 []importer.ExternalAISource) { return }

func (_r *aiImportState) count() (_r0 int) { return }

func (_r *annotColorEdit) load(_p0 []reader.AnnotColor) {}

func (_r *flowReader) annotColorMenu(_p0 *ui.Menu, _p1 []*flowAnnot) {}

func (_r *flowReader) annotColorPicker() {}

func (_r *flowReader) annotColors() (_r0 []reader.AnnotColor) { return }

func (_r *flowReader) annotTargets(_p0 string) (_r0 []*flowAnnot) { return }

func (_r *flowReader) flowAnnotFilterBar() {}

func (_r *flowReader) flowAnnotSelected(_p0 string) (_r0 bool) { return }

func (_r *flowReader) pickPen(_p0 string) {}

func (_r *flowReader) pruneFlowAnnotSel() {}

func (_r *flowReader) recolorAnnots(_p0 []string, _p1 string) {}

func (_r *flowReader) toggleFlowAnnotSel(_p0 string) {}

func (_r *nativeReader) annotColorPicker() {}

func (_r *nativeReader) annotColors() (_r0 []reader.AnnotColor) { return }

func (_r *nativeReader) openAnnotColorDialog(_p0 []string) {}

func (_r *nativeReader) pickPen(_p0 string) {}

func (_r *nativeReader) readingColumn() {}

func (_r *nativeReader) recolorAnnots(_p0 []string, _p1 string) {}
