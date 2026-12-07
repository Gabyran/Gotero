// WP-3c 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-3c 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"sync"
)

const flowEPUB flowKind = 0
const flowMarkdown flowKind = 3
const flowSnapshot flowKind = 1

type flowAnnot struct {
	Key      string
	Color    string
	Comment  string
	External bool
}

type flowAnnotChange struct{}

type flowAnnotHistory struct {
	undo []flowAnnotChange
}

type flowChapter struct {
	doc *flowdoc.Doc
}

type flowExtras struct{}

type flowFailure struct{}

type flowHit struct {
	Chapter int
	Block   int
}

type flowKind int

type flowLayout struct {
	heights []float32
	tops    []float32
}

type flowOptions struct {
	Key        string
	Store      annotStore
	ViewState  viewStateStore
	Pref       func(string, string) string
	PrefSet    func(string, string) error
	EditColors func()
	Wake       func()
	LibraryID  int
	App        *App
	Translate  trFunc
	Find       string
	Extras     *flowExtras
}

type flowParaKey struct{}

type flowPos struct {
	Chapter int
	Block   int
	Offset  int
}

type flowReader struct {
	opts           flowOptions
	kind           flowKind
	key            string
	docs           map[int]*flowChapter
	docsMu         sync.Mutex
	cur            int
	encrypted      bool
	failure        *flowFailure
	fontSize       float32
	themeDark      bool
	scroll         *ui.ScrollState
	listRect       ui.Rect
	rowRects       map[int]ui.Rect
	layout         *flowLayout
	builtBlocks    int
	selRanges      map[flowParaKey][2]int
	frameParaRects map[flowParaKey]ui.Rect
	accent         st.Color
	sideOpen       bool
	sideTab        int
	annotSelColors []string
	colorPick      annotColorPick
	status         string
	annots         []flowAnnot
	annotSelKeys   []string
	liveKey        string
	selDrag        bool
	clipboard      func(string)
	hist           flowAnnotHistory
	tool           int
	pen            string
	jump           *flowPos
	tr             trCard
}

type flowReflow struct{}

type flowSelPart struct {
	Block int
	Cell  int
	Start int
	End   int
}

type flowState struct {
	Pct int
}

var flowSerif string

func barTextButton(_p1 string) (_r0 ui.Element) { return }

func blockText(_p0 flowdoc.Block) (_r0 string) { return }

func newFlowReader(_p0 flowOptions) (_r0 *flowReader, _r1 error) { return }

func prefInt(_p0 string, _p1 int) (_r0 int) { return }

func (_r *App) loadFlowTab(_p0 *readerTab) (_r0 *flowReader, _r1 error) { return }

func (_r *App) tabIsFlow(_p0 *readerTab) (_r0 bool) { return }

func (_r *flowReader) annotByKey(_p0 string) (_r0 *flowAnnot, _r1 bool) { return }

func (_r *flowReader) applyPos(_p0 flowPos) {}

func (_r *flowReader) blockHeight(_p0 int) (_r0 float32) { return }

func (_r *flowReader) blockRunes(_p0 int) (_r0 int) { return }

func (_r *flowReader) blockTop(_p0 int) (_r0 float32) { return }

func (_r *flowReader) blocks() (_r0 []flowdoc.Block) { return }

func (_r *flowReader) canWrite() (_r0 bool) { return }

func (_r *flowReader) chapterCount() (_r0 int) { return }

func (_r *flowReader) chapterLength(_p0 int) (_r0 int, _r1 int, _r2 bool) { return }

func (_r *flowReader) chapterLensAt(_p0 int) (_r0 int) { return }

func (_r *flowReader) chapterTitle(_p0 int) (_r0 string) { return }

func (_r *flowReader) close() {}

func (_r *flowReader) columnWidth() (_r0 float32) { return }

func (_r *flowReader) createAnnotationLive(_p0 string, _p1 string, _p2 []flowSelPart) (_r0 string, _r1 bool) {
	return
}

func (_r *flowReader) currentPos() (_r0 flowPos) { return }

func (_r *flowReader) displayTitle() (_r0 string) { return }

func (_r *flowReader) hasSelection() (_r0 bool) { return }

func (_r *flowReader) hitCount() (_r0 int, _r1 int) { return }

func (_r *flowReader) hitList() (_r0 []flowHit) { return }

func (_r *flowReader) jumpToBlock(_p0 int) {}

func (_r *flowReader) layoutReady() (_r0 bool) { return }

func (_r *flowReader) loadAnnotations() {}

func (_r *flowReader) muted(_p0 float32) (_r0 st.Color) { return }

func (_r *flowReader) paraContent(_p0 flowParaKey) (_r0 string, _r1 []int, _r2 bool) { return }

func (_r *flowReader) relayout() {}

func (_r *flowReader) replaceReflowDoc(_p0 *flowdoc.Doc, _p1 int) {}

func (_r *flowReader) saveState() {}

func (_r *flowReader) searchDone() (_r0 bool) { return }

func (_r *flowReader) selectionAnchor() (_r0 ui.Rect, _r1 bool) { return }

func (_r *flowReader) selectionBarRect() (_r0 ui.Rect, _r1 bool) { return }

func (_r *flowReader) selectionParts() (_r0 []flowSelPart) { return }

func (_r *flowReader) selectionPlainText() (_r0 string) { return }

func (_r *flowReader) setAnnotColor(_p0 string, _p1 string) (_r0 bool) { return }

func (_r *flowReader) setAnnotComment(_p0 string, _p1 string) (_r0 bool) { return }

func (_r *flowReader) setChapter(_p0 int, _p1 string) {}

func (_r *flowReader) setFontSize(_p0 float32) {}

func (_r *flowReader) shade(_p0 float32) (_r0 st.Color) { return }

func (_r *flowReader) startFind(_p0 string) {}

func (_r *flowReader) topBlock() (_r0 int, _r1 ui.Rect, _r2 bool) { return }

func (_r *flowReader) topBlockOffset() (_r0 int, _r1 int, _r2 bool) { return }

func (_r *flowReader) view() {}

func (_r *flowReader) wake() {}
