package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/connector"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
	"gotero/internal/reader"
)

type flowThemeDef struct {
	id     string
	label  string
	bg, fg [3]uint8
	dark   bool
}

var flowBuiltinThemes = []flowThemeDef{
	{id: "", label: "原始", bg: [3]uint8{255, 255, 255}, fg: [3]uint8{0, 0, 0}},
	{id: "snow", label: "雪色", bg: [3]uint8{0xEC, 0xEF, 0xF4}, fg: [3]uint8{0x3B, 0x42, 0x52}},
	{id: "sepia", label: "棕褐", bg: [3]uint8{0xF4, 0xEC, 0xD8}, fg: [3]uint8{0x5B, 0x46, 0x36}},
	{id: "dark", label: "深色", bg: [3]uint8{0x24, 0x27, 0x2D}, fg: [3]uint8{0xD9, 0xD7, 0xD1}, dark: true},
	{id: "black", label: "黑色", bg: [3]uint8{0, 0, 0}, fg: [3]uint8{255, 255, 255}, dark: true},
}

func flowThemeLookup(id string) (flowThemeDef, bool) {
	if len(readerThemeDefs) > 0 {
		if def, ok := readerThemeLookup(id); ok {
			bg := def.background()
			return flowThemeDef{id: id, label: def.label, bg: [3]uint8{bg.R, bg.G, bg.B}, fg: def.fg}, true
		}
	}
	for _, t := range flowBuiltinThemes {
		if t.id == id {
			return t, true
		}
	}
	return flowThemeDef{}, false
}

func (t flowThemeDef) background() s.Color {
	return s.RGB(t.bg[0], t.bg[1], t.bg[2])
}

func flowClampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func flowClipText(str string, maxRunes int) string {
	r := []rune(str)
	if len(r) <= maxRunes || maxRunes <= 0 {
		return str
	}
	return string(r[:maxRunes]) + "…"
}

func flowIsoNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func flowLumaColor(c s.Color) float32 {
	return 0.299*float32(c.R) + 0.587*float32(c.G) + 0.114*float32(c.B)
}

func flowIconButton(icon, label string) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(16))
	})
}

func flowFlatIcon(icon, label string) ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(spaceTight), s.Radius(5),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

type flowKind int

const (
	flowEPUB flowKind = iota
	flowSnapshot
	flowDocx
	flowMarkdown
	flowPDF
)

func (k flowKind) singlePage() bool {
	return k == flowSnapshot || k == flowDocx || k == flowMarkdown || k == flowPDF
}

func (k flowKind) reloadable() bool {
	return k == flowDocx || k == flowMarkdown
}

const (
	flowTopInset    = 44
	flowBottomInset = 80
	prefFlowFont    = "reader.flow.fontSize"
	prefFlowZoom    = "reader.flow.zoom"
	prefFlowLine    = "reader.flow.lineHeight"
	prefFlowWidth   = "reader.flow.width"
	prefFlowMode    = "reader.flow.mode"
	prefFlowJustify = "reader.flow.justify"
	flowZoomMin     = 0.5
	flowZoomMax     = 4.0
	flowZoomDef     = 1.0
	flowFontMin     = 8.5
	flowFontMax     = 68
	flowFontDef     = 17
	flowLineDef     = 1
	flowWidthDef    = 1
	flowModeDef     = 0
	flowChapterCap  = 4
)

var flowZoomSteps = []float32{0.5, 0.67, 0.75, 0.8, 0.9, 1.0, 1.1, 1.25, 1.5, 1.75, 2.0, 2.5, 3.0, 4.0}

var flowLineHeights = []float32{1.45, 1.7, 2.0}

var flowColumnWidths = []float32{520, 620, 760}

type flowTOC struct {
	Title   string
	Level   int
	Chapter int
	Anchor  string
	Block   int
}

type flowChapter struct {
	index    int
	spine    int
	title    string
	href     string
	doc      *flowdoc.Doc
	node     *html.Node
	body     *html.Node
	failed   string
	imgIndex map[string]*flowdoc.Image
}

type flowSearchKey struct {
	q      string
	cs, ww bool
}

type flowAnnotChange struct {
	before map[string]*flowAnnot
}

type flowAnnotHistory struct {
	undo []flowAnnotChange
	redo []flowAnnotChange
	off  bool
}

type flowPos struct {
	Chapter int
	Block   int
	Offset  int
}

type flowState struct {
	Chapter int    `json:"chapter"`
	Block   int    `json:"block"`
	Offset  int    `json:"offset"`
	CFI     string `json:"cfi,omitempty"`
	Pct     int    `json:"pct,omitempty"`
}

type flowImage struct {
	src      string
	bmp      *ui.Bitmap
	decoded  image.Image
	decoding bool
	failed   bool
	w, h     float32
	nativeW  int
	nativeH  int
	used     int64
}

type flowFailure struct {
	Title   string
	Detail  string
	Missing bool
}

type flowReflow struct {
	Doc      *flowdoc.Doc
	HTML     string
	TOC      []flowTOC
	Res      func(src string) ([]byte, error)
	ResImage func(src string) (image.Image, error)
	Position func(parts []flowSelPart) (position, sortIndex, pageLabel string, ok bool)
	Resolve  func(a *flowAnnot) (start, end, block int, ok bool)
}

type flowExtras struct {
	Toolbar        func()
	Strip          func()
	Has            func(block int) bool
	After          func(block int)
	OnViewport     func(first, last int)
	OnAnnotsChange func()
}

type flowOptions struct {
	Key               string
	Title             string
	ContentType       string
	ViewType          string
	Path              string
	Store             annotStore
	ViewState         viewStateStore
	Pref              func(key, def string) string
	PrefSet           func(key, value string) error
	EditColors        func()
	Open              func() (io.ReadSeekCloser, error)
	External          func()
	Reveal            func()
	OpenURL           func(string)
	OpenFile          func(string)
	OpenAttachment    func(string)
	SiblingAttachment func(string) (string, bool)
	Wake              func()
	SearchLibrary     func(string)
	Source            string
	SourceDate        string
	ReadOnly          bool
	LibraryID         int
	LibraryType       string
	Author            string
	CustomThemes      func() []reader.CustomTheme
	App               *App
	Translate         trFunc
	Find              string
	Reflow            *flowReflow
	Extras            *flowExtras
}

type flowReader struct {
	opts       flowOptions
	kind       flowKind
	key, title string

	book    *epub.Book
	closer  io.Closer
	spine   []int
	spineOf map[int]int
	snap    *flowChapter

	docs   map[int]*flowChapter
	docsMu sync.Mutex

	res      func(string) ([]byte, error)
	resImg   func(string) (image.Image, error)
	baseDir  string
	fileMod  time.Time
	fileSize int64
	statAt   time.Time

	toc []flowTOC

	lensMu      sync.Mutex
	chapterLens []int
	totalLen    int
	lensReady   bool

	cur         int
	encrypted   bool
	failure     *flowFailure
	fallbackAll bool

	fontSize  float32
	lineMode  int
	justify   bool
	widthMode int
	pageMode  int
	themeID   string
	themeDark bool
	themeDef  flowThemeDef
	custom    []reader.CustomTheme

	scroll         *ui.ScrollState
	listEl         ui.Element
	sideEl         ui.Element
	listRect       ui.Rect
	rowRects       map[int]ui.Rect
	rowEls         map[int]ui.Element
	extraEls       map[int]ui.Element
	paraIDs        map[uint64]int
	paraKeyByID    map[uint64]flowParaKey
	paraMaps       map[int][]int
	paraRects      map[int]ui.Rect
	layout         *flowLayout
	extraRects     map[int]ui.Rect
	measuring      *flowMeasure
	builtBlocks    int
	selRanges      map[flowParaKey][2]int
	frameSel       map[flowParaKey][2]int
	frameCaret     map[flowParaKey]int
	selectionColor s.Color
	dbgSel         map[int][2]int
	frameParas     map[flowParaKey]ui.Element
	frameParaRects map[flowParaKey]ui.Rect
	paraText       map[int]string
	justifyCache   map[int]flowJustifyEntry
	accent         s.Color
	sideOpen       bool
	sideTab        int
	tocQ           string
	annotQ         string
	annotSelColors []string
	colorPick      annotColorPick
	appearance     bool
	status         string

	query        string
	hits         []flowHit
	hitIdx       int
	searchGen    int
	searching    bool
	hitsVer      int
	searchMu     sync.Mutex
	highlightAll bool
	matchCase    bool
	wholeWords   bool
	focusSearch  bool
	focusBody    bool
	searchEl     *ui.TextInputElement
	searchCache  map[flowSearchKey]map[int][]flowHit
	findFirst    bool
	findJump     bool

	annots        []flowAnnot
	annotSel      string
	annotSelKeys  []string
	annotScrollTo string
	pointerX      float32
	pointerY      float32
	pointerIn     bool
	selSuppress   bool
	pressCanceled bool
	lastSelSig    string
	releaseSeen   bool
	pendingPress  int
	liveTool      int
	liveKey       string
	liveSig       string
	footHref      string
	footAt        time.Time
	footOpen      bool
	footText      string
	zoomSrc       string
	zoomChapter   int
	debugSel      bool
	debugMenu     bool
	debugPress    bool
	selDrag       bool
	selPressed    bool

	clipboard        func(string)
	active           string
	commentKey       string
	commentDraft     string
	commentFocus     bool
	popCommentFocus  bool
	cardCommentFocus bool
	commentWant      bool
	popEditKey       string
	popFocusKey      string
	popCommentEl     ui.Element
	cardCommentEl    ui.Element
	cardEls          map[string]ui.Element
	tagKey           string
	tagDraft         string
	delAsk           bool
	delKeys          []string
	hist             flowAnnotHistory
	tool             int
	pen              string

	back []flowPos
	fwd  []flowPos

	marks        map[int][]flowMark
	marksChapter int
	marksHits    int
	marksDirty   bool

	imgs       map[string]*flowImage
	imgsMu     sync.Mutex
	imageBytes int64
	imageUse   int64

	jump     *flowPos
	jumpWait int
	savedAt  time.Time
	stateSig string

	framed  bool
	closed  bool
	selBarW float32
	selBarH float32
	tr      trCard

	sigOnce  sync.Once
	sigs     *flowSignals
	uiMu     sync.Mutex
	uiCtx    *ui.Context
	watchCtx *ui.Context
}

type flowSignals struct {
	cur          *ui.Signal[int]
	sideOpen     *ui.Signal[bool]
	sideTab      *ui.Signal[int]
	tocQ         *ui.Signal[string]
	annotQ       *ui.Signal[string]
	tool         *ui.Signal[int]
	pen          *ui.Signal[string]
	appearance   *ui.Signal[bool]
	query        *ui.Signal[string]
	focusSearch  *ui.Signal[bool]
	status       *ui.Signal[string]
	zoomSrc      *ui.Signal[string]
	zoomOpen     *ui.Signal[bool]
	delAsk       *ui.Signal[bool]
	active       *ui.Signal[string]
	annotSel     *ui.Signal[string]
	commentKey   *ui.Signal[string]
	commentDraft *ui.Signal[string]

	fontSize  *ui.Signal[float64]
	lineMode  *ui.Signal[int]
	widthMode *ui.Signal[int]
	pageMode  *ui.Signal[int]
	justify   *ui.Signal[bool]
	themeID   *ui.Signal[string]
	themeDark *ui.Signal[bool]

	docRev    *ui.Signal[int]
	bodyRev   *ui.Signal[int]
	layoutRev *ui.Signal[int]
	annotsRev *ui.Signal[int]
	hitsRev   *ui.Signal[int]
	lensRev   *ui.Signal[int]
	navRev    *ui.Signal[int]
	imgRev    *ui.Signal[int]
	selRev    *ui.Signal[int]
}

func (r *flowReader) sig() *flowSignals {
	r.sigOnce.Do(func() {
		fs := float64(r.fontSize)
		if fs <= 0 {
			fs = flowFontDef
		}
		r.sigs = &flowSignals{
			cur:          ui.NewSignal(r.cur),
			sideOpen:     ui.NewSignal(r.sideOpen),
			sideTab:      ui.NewSignal(r.sideTab),
			tocQ:         ui.NewSignal(r.tocQ),
			annotQ:       ui.NewSignal(r.annotQ),
			tool:         ui.NewSignal(r.tool),
			pen:          ui.NewSignal(r.pen),
			appearance:   ui.NewSignal(r.appearance),
			query:        ui.NewSignal(r.query),
			focusSearch:  ui.NewSignal(r.focusSearch),
			status:       ui.NewSignal(r.status),
			zoomSrc:      ui.NewSignal(r.zoomSrc),
			zoomOpen:     ui.NewSignal(r.zoomSrc != ""),
			delAsk:       ui.NewSignal(r.delAsk),
			active:       ui.NewSignal(r.active),
			annotSel:     ui.NewSignal(r.annotSel),
			commentKey:   ui.NewSignal(r.commentKey),
			commentDraft: ui.NewSignal(r.commentDraft),
			fontSize:     ui.NewSignal(fs),
			lineMode:     ui.NewSignal(r.lineMode),
			widthMode:    ui.NewSignal(r.widthMode),
			pageMode:     ui.NewSignal(r.pageMode),
			justify:      ui.NewSignal(r.justify),
			themeID:      ui.NewSignal(r.themeID),
			themeDark:    ui.NewSignal(r.themeDark),
			docRev:       ui.NewSignal(0),
			bodyRev:      ui.NewSignal(0),
			layoutRev:    ui.NewSignal(0),
			annotsRev:    ui.NewSignal(0),
			hitsRev:      ui.NewSignal(0),
			lensRev:      ui.NewSignal(0),
			navRev:       ui.NewSignal(0),
			imgRev:       ui.NewSignal(0),
			selRev:       ui.NewSignal(0),
		}
	})
	return r.sigs
}

func (r *flowReader) scrollState() *ui.ScrollState {
	if r.scroll == nil {
		r.scroll = ui.NewScrollState()
	}
	return r.scroll
}

func (r *flowReader) scrollY() float32 {
	return ui.Untrack(func() float32 { return r.scrollState().Y() })
}

func (r *flowReader) scrollMaxY() float32 {
	return ui.Untrack(func() float32 { return r.scrollState().MaxY() })
}

func (r *flowReader) postUI(fn func()) {
	r.uiMu.Lock()
	c := r.uiCtx
	closed := r.closed
	r.uiMu.Unlock()
	if c != nil && !closed {
		c.Post(fn)
	}
}

func (r *flowReader) setStatus(msg string) {
	r.status = msg
	r.sig().status.Set(msg)
}

func (r *flowReader) setActive(key string) {
	if r.commentKey != "" && r.commentKey != key {
		r.commitComment()
	}
	if r.popEditKey != "" && r.popEditKey != key {
		r.popEditKey = ""
	}
	if r.popFocusKey != "" && r.popFocusKey != key {
		r.popFocusKey = ""
	}
	r.active = key
	r.annotSel = key
	sg := r.sig()
	sg.active.Set(key)
	sg.annotSel.Set(key)
	if key != "" {
		if a, ok := r.annotByKey(key); ok && r.commentKey != key {
			r.commentKey = key
			r.commentDraft = a.Comment
			sg.commentKey.Set(key)
			sg.commentDraft.Set(a.Comment)
		}
	} else {
		r.commentKey = ""
		r.commentDraft = ""
		sg.commentKey.Set("")
		sg.commentDraft.Set("")
	}
	if r.opts.App != nil {
		r.opts.App.syncEditMenu()
	}
}

func (r *flowReader) setSideOpen(on bool) {
	r.sideOpen = on
	r.sig().sideOpen.Set(on)
}

func (r *flowReader) setSideTab(tab int) {
	r.sideTab = tab
	r.sig().sideTab.Set(tab)
}

func (r *flowReader) setTool(id int) {
	r.tool = id
	r.sig().tool.Set(id)
}

func (r *flowReader) notifyAnnotsChanged() {
	sg := r.sig()
	bumpRev(sg.annotsRev)
	bumpRev(sg.docRev)
	if x := r.opts.Extras; x != nil && x.OnAnnotsChange != nil {
		x.OnAnnotsChange()
	}
	if r.opts.App != nil {
		r.opts.App.syncEditMenu()
	}
}

func (r *flowReader) isTyping() bool {
	if r == nil {
		return true
	}
	r.uiMu.Lock()
	c := r.uiCtx
	r.uiMu.Unlock()
	if c != nil && c.FocusTakesText() {
		return true
	}
	if r.focusSearch || r.commentFocus || r.popCommentFocus || r.cardCommentFocus || r.popEditKey != "" || r.tagKey != "" {
		return true
	}
	if r.searchEl != nil && r.searchEl.Valid() && r.searchEl.Focused() {
		return true
	}
	if r.popCommentEl.Valid() && r.popCommentEl.Focused() {
		return true
	}
	if r.cardCommentEl.Valid() && r.cardCommentEl.Focused() {
		return true
	}
	return false
}

func (r *flowReader) canUndoAnnot() bool {
	return r != nil && r.canWrite() && len(r.hist.undo) > 0
}

func (r *flowReader) canRedoAnnot() bool {
	return r != nil && r.canWrite() && len(r.hist.redo) > 0
}

func (r *flowReader) flowAnnotAction(ch flowAnnotChange, undo bool) string {
	if len(ch.before) == 0 {
		return ""
	}
	hasAdd, hasDel, hasEdit := false, false, false
	for key, old := range ch.before {
		_, ok := r.annotByKey(key)
		switch {
		case old == nil && ok:
			if undo {
				hasAdd = true
			} else {
				hasDel = true
			}
		case old != nil && !ok:
			if undo {
				hasDel = true
			} else {
				hasAdd = true
			}
		case old == nil && !ok:
			hasDel = true
		case old != nil && ok:
			hasEdit = true
		}
	}
	switch {
	case hasAdd && !hasDel && !hasEdit:
		return annotActionAdd
	case hasDel && !hasAdd && !hasEdit:
		return annotActionDelete
	default:
		return annotActionEdit
	}
}

func (r *flowReader) undoAnnotAction() string {
	if !r.canUndoAnnot() {
		return ""
	}
	return r.flowAnnotAction(r.hist.undo[len(r.hist.undo)-1], true)
}

func (r *flowReader) redoAnnotAction() string {
	if !r.canRedoAnnot() {
		return ""
	}
	return r.flowAnnotAction(r.hist.redo[len(r.hist.redo)-1], false)
}

func (r *flowReader) resetResolvedAnnots() {
	for i := range r.annots {
		r.annots[i].resolved = false
		r.annots[i].ok = false
		r.annots[i].outside = false
		r.annots[i].chapter = -1
	}
	r.marksDirty = true
	r.ensureMarks()
	if r.sigs != nil {
		bumpRev(r.sigs.annotsRev)
		bumpRev(r.sigs.docRev)
	}
}

func (r *flowReader) reloadAnnotations() {
	r.loadAnnotations()
	if r.active != "" {
		if _, ok := r.annotByKey(r.active); !ok {
			r.setActive("")
		}
	}
	r.marksDirty = true
	r.ensureMarks()
	if r.sigs != nil {
		bumpRev(r.sigs.annotsRev)
		bumpRev(r.sigs.docRev)
	}
}

func (r *flowReader) openImageZoom(src string) {
	r.zoomSrc = src
	r.zoomChapter = r.cur
	sg := r.sig()
	sg.zoomSrc.Set(src)
	sg.zoomOpen.Set(src != "")
}

func (r *flowReader) closeImageZoom() {
	r.zoomSrc = ""
	sg := r.sig()
	sg.zoomSrc.Set("")
	sg.zoomOpen.Set(false)
}

func newFlowReader(opts flowOptions) (*flowReader, error) {
	r := &flowReader{
		opts:         opts,
		key:          opts.Key,
		title:        opts.Title,
		docs:         map[int]*flowChapter{},
		imgs:         map[string]*flowImage{},
		sideOpen:     prefFuncFeatureOn(opts.Pref, prefReaderSidebar, true),
		spineOf:      map[int]int{},
		marksChapter: -1,
		marksDirty:   true,
		scroll:       ui.NewScrollState(),
		rowRects:     map[int]ui.Rect{},
		rowEls:       map[int]ui.Element{},
		extraEls:     map[int]ui.Element{},
		paraIDs:      map[uint64]int{},
		paraKeyByID:  map[uint64]flowParaKey{},
		paraMaps:     map[int][]int{},
		paraRects:    map[int]ui.Rect{},
		selRanges:    map[flowParaKey][2]int{},
		frameSel:     map[flowParaKey][2]int{},
		frameCaret:   map[flowParaKey]int{},
		frameParas:     map[flowParaKey]ui.Element{},
		frameParaRects: map[flowParaKey]ui.Rect{},
		paraText:       map[int]string{},
		pen:          annotPenDefault(opts.Pref),
		searchCache:  map[flowSearchKey]map[int][]flowHit{},
	}
	switch opts.ViewType {
	case "docx":
		r.kind = flowDocx
	case "markdown":
		r.kind = flowMarkdown
	case "pdfreflow":
		r.kind = flowPDF
	case "snapshot":
		r.kind = flowSnapshot
	case "epub":
		r.kind = flowEPUB
	default:
		if strings.Contains(strings.ToLower(opts.ContentType), "html") {
			r.kind = flowSnapshot
		} else {
			r.kind = flowEPUB
		}
	}
	r.loadPrefs()
	r.syncTheme(false)
	if err := r.loadDocument(); err != nil {
		return nil, err
	}
	r.loadAnnotations()
	r.restoreState()
	if strings.TrimSpace(opts.Find) != "" {
		r.startFind(opts.Find)
	}
	return r, nil
}

func (r *flowReader) pref(key, def string) string {
	if r.opts.Pref == nil {
		return def
	}
	return r.opts.Pref(key, def)
}

func (r *flowReader) setPref(key, val string) {
	if r.opts.PrefSet != nil {
		_ = r.opts.PrefSet(key, val)
	}
}

func (r *flowReader) zoomScale() float32 {
	if r == nil || r.fontSize <= 0 {
		return flowZoomDef
	}
	return flowClampF(r.fontSize/flowFontDef, flowZoomMin, flowZoomMax)
}

func (r *flowReader) zoomPercent() int {
	return clampInt(int(math.Round(float64(r.zoomScale())*100)), int(flowZoomMin*100), int(flowZoomMax*100))
}

func (r *flowReader) setZoom(z float32) {
	z = flowClampF(z, flowZoomMin, flowZoomMax)
	targetFont := flowClampF(flowFontDef*z, flowFontMin, flowFontMax)
	if targetFont == r.fontSize {
		return
	}
	r.changeAppearance(func() {
		r.fontSize = targetFont
		r.setPref(prefFlowFont, strconv.Itoa(int(targetFont)))
		r.setPref(prefFlowZoom, strconv.FormatFloat(float64(z), 'f', 2, 64))
	})
}

func (r *flowReader) zoomIn() {
	cur := r.zoomScale()
	for _, step := range flowZoomSteps {
		if step > cur+0.005 {
			r.setZoom(step)
			return
		}
	}
	r.setZoom(flowZoomMax)
}

func (r *flowReader) zoomOut() {
	cur := r.zoomScale()
	for i := len(flowZoomSteps) - 1; i >= 0; i-- {
		if flowZoomSteps[i] < cur-0.005 {
			r.setZoom(flowZoomSteps[i])
			return
		}
	}
	r.setZoom(flowZoomMin)
}

func (r *flowReader) zoomReset() {
	r.setZoom(flowZoomDef)
}

func (r *flowReader) loadPrefs() {
	fontRaw := strings.TrimSpace(r.pref(prefFlowFont, ""))
	zoomRaw := strings.TrimSpace(r.pref(prefFlowZoom, ""))
	r.fontSize = flowFontDef
	if fontRaw != "" {
		if v, err := strconv.ParseFloat(fontRaw, 64); err == nil {
			r.fontSize = flowClampF(float32(v), flowFontMin, flowFontMax)
		} else {
			r.fontSize = flowClampF(float32(prefInt(fontRaw, flowFontDef)), flowFontMin, flowFontMax)
		}
	}
	if zoomRaw != "" {
		if z, err := strconv.ParseFloat(zoomRaw, 64); err == nil {
			zc := flowClampF(float32(z), flowZoomMin, flowZoomMax)
			zf := flowClampF(flowFontDef*zc, flowFontMin, flowFontMax)
			if fontRaw == "" || int(zf) == int(r.fontSize) {
				r.fontSize = zf
			}
		}
	}
	r.lineMode = clampInt(prefInt(r.pref(prefFlowLine, ""), flowLineDef), 0, len(flowLineHeights)-1)
	r.widthMode = clampInt(prefInt(r.pref(prefFlowWidth, ""), flowWidthDef), 0, len(flowColumnWidths)-1)
	r.pageMode = clampInt(prefInt(r.pref(prefFlowMode, ""), flowModeDef), 0, 1)
	r.justify = r.pref(prefFlowJustify, "1") != "0"
	if r.opts.CustomThemes != nil {
		r.custom = r.opts.CustomThemes()
	}
}

func prefInt(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func (r *flowReader) failureText(err error) string {
	if err == nil {
		return ""
	}
	if os.IsNotExist(err) || errors.Is(err, fs.ErrNotExist) {
		return "文件不在这里，可能还没下载完，或者链接失效了。"
	}
	return err.Error()
}

func (r *flowReader) setFailure(title, detail string, missing bool) {
	r.failure = &flowFailure{Title: title, Detail: detail, Missing: missing}
}

func (r *flowReader) loadDocument() error {
	if r.kind == flowPDF {
		return r.loadReflow()
	}
	if r.opts.Open == nil {
		r.setFailure("打不开这个文件", "没有可打开的文件", false)
		return nil
	}
	rc, err := r.opts.Open()
	if err != nil {
		detail := r.failureText(err)
		if detail == "" {
			detail = "读不到这个文件。"
		}
		r.setFailure("打不开这个文件", detail, os.IsNotExist(err) || errors.Is(err, fs.ErrNotExist))
		return nil
	}
	if r.kind == flowSnapshot {
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		return r.loadSnapshot(data)
	}
	if r.kind == flowDocx {
		return r.loadDocx(rc)
	}
	if r.kind == flowMarkdown {
		return r.loadMarkdown(rc)
	}
	if ra, ok := rc.(io.ReaderAt); ok {
		if size, err := rc.Seek(0, io.SeekEnd); err == nil {
			if _, err := rc.Seek(0, io.SeekStart); err != nil {
				rc.Close()
				return err
			}
			book, err := epub.NewReader(ra, size)
			if errors.Is(err, epub.ErrEncrypted) {
				r.encrypted = true
				r.book = book
				r.closer = rc
				return nil
			}
			if err != nil {
				rc.Close()
				r.setFailure("这个 EPUB 读不出来", r.epubErrorText(err), false)
				return nil
			}
			r.book = book
			r.closer = rc
			return r.loadBook()
		}
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return err
	}
	book, err := epub.NewReader(bytes.NewReader(data), int64(len(data)))
	if errors.Is(err, epub.ErrEncrypted) {
		r.encrypted = true
		r.book = book
		return nil
	}
	if err != nil {
		r.setFailure("这个 EPUB 读不出来", r.epubErrorText(err), false)
		return nil
	}
	r.book = book
	return r.loadBook()
}

func (r *flowReader) epubErrorText(err error) string {
	if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) {
		return "文件不是完整的 EPUB（压缩包损坏）。"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "container.xml"):
		return "文件里缺 META-INF/container.xml，不是能打开的 EPUB。"
	case strings.Contains(msg, "zip"):
		return "文件不是完整的 EPUB（压缩包损坏）。"
	}
	return msg
}

func (r *flowReader) loadSnapshot(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		r.setFailure("这个网页是空的", "网页快照里没有任何内容。", false)
		return nil
	}
	doc, root, err := flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{Readable: true})
	if err != nil {
		r.setFailure("这个网页读不出来", err.Error(), false)
		return nil
	}
	ensureImageBlocks(doc)
	if len(doc.Blocks) == 0 {
		doc, root, err = flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{})
		if err != nil {
			r.setFailure("这个网页读不出来", err.Error(), false)
			return nil
		}
		ensureImageBlocks(doc)
		r.fallbackAll = true
	}
	if len(doc.Blocks) == 0 {
		r.setFailure("没有找到正文", "这个网页里没有可以显示的文字。", false)
		return nil
	}
	ch := &flowChapter{index: 0, title: doc.Title, doc: doc, node: root, body: flowBody(root)}
	r.snap = ch
	r.docs[0] = ch
	r.cur = 0
	r.buildSnapshotTOC(doc)
	return nil
}

func (r *flowReader) loadReflow() error {
	src := r.opts.Reflow
	if src == nil {
		r.setFailure("没有可重排的文字", "这个 PDF 里没有读得出的文字。", false)
		return nil
	}
	var (
		doc  *flowdoc.Doc
		root *html.Node
		err  error
	)
	if src.Doc != nil {
		doc = src.Doc
	} else {
		if strings.TrimSpace(src.HTML) == "" {
			r.setFailure("没有可重排的文字", "这个 PDF 里没有读得出的文字。", false)
			return nil
		}
		doc, root, err = flowdoc.ParseHTMLRoot(strings.NewReader(src.HTML), flowdoc.Options{})
		if err != nil {
			r.setFailure("重排失败", err.Error(), false)
			return nil
		}
	}
	ensureImageBlocks(doc)
	if len(doc.Blocks) == 0 {
		r.setFailure("没有可重排的文字", "这个 PDF 里没有读得出的文字。", false)
		return nil
	}
	ch := &flowChapter{index: 0, title: doc.Title, doc: doc, node: root, body: flowBody(root)}
	r.docsMu.Lock()
	r.snap = ch
	r.docs[0] = ch
	r.docsMu.Unlock()
	r.cur = 0
	r.res = src.Res
	r.resImg = src.ResImage
	if len(src.TOC) > 0 {
		r.toc = append([]flowTOC(nil), src.TOC...)
	} else {
		r.buildSnapshotTOC(doc)
	}
	return nil
}

func (r *flowReader) replaceReflowDoc(doc *flowdoc.Doc, jumpBlock int) {
	if doc == nil || len(doc.Blocks) == 0 {
		return
	}
	ensureImageBlocks(doc)
	ch := &flowChapter{index: 0, title: doc.Title, doc: doc}
	r.docsMu.Lock()
	r.snap = ch
	r.docs[0] = ch
	r.docsMu.Unlock()
	r.cur = 0
	r.layout = nil
	r.measuring = nil
	r.extraRects = map[int]ui.Rect{}
	r.rowRects = map[int]ui.Rect{}
	r.rowEls = map[int]ui.Element{}
	r.extraEls = map[int]ui.Element{}
	r.paraKeyByID = map[uint64]flowParaKey{}
	r.justifyCache = nil
	r.marksDirty = true
	if r.opts.Reflow != nil && len(r.opts.Reflow.TOC) > 0 {
		r.toc = append([]flowTOC(nil), r.opts.Reflow.TOC...)
	} else {
		r.buildSnapshotTOC(doc)
	}
	if jumpBlock >= 0 && jumpBlock < len(doc.Blocks) {
		r.jump = &flowPos{Chapter: 0, Block: jumpBlock}
	}
	if r.sigs != nil {
		r.sigs.cur.Set(0)
		bumpRev(r.sigs.bodyRev)
		bumpRev(r.sigs.docRev)
	}
}

func (r *flowReader) loadBook() error {
	if r.encrypted {
		return nil
	}
	items := r.book.Spine()
	for i, item := range items {
		mt := strings.ToLower(item.MediaType)
		if mt != "" && !strings.Contains(mt, "html") {
			continue
		}
		r.spineOf[i] = len(r.spine)
		r.spine = append(r.spine, i)
	}
	if len(r.spine) == 0 {
		return errors.New("这本书里没有可读的章节")
	}
	r.buildBookTOC()
	r.cur = 0
	r.startLengths()
	return nil
}

func (r *flowReader) startLengths() {
	if r.book == nil || len(r.spine) == 0 {
		return
	}
	spine := append([]int(nil), r.spine...)
	go func() {
		lens := make([]int, len(spine))
		total := 0
		for i, sp := range spine {
			n, err := r.book.TextLength(sp)
			if err != nil {
				return
			}
			lens[i] = n
			total += n
		}
		r.lensMu.Lock()
		r.chapterLens, r.totalLen, r.lensReady = lens, total, true
		r.lensMu.Unlock()
		r.wake()
	}()
}

func (r *flowReader) chapterLensAt(i int) int {
	r.lensMu.Lock()
	defer r.lensMu.Unlock()
	if i < 0 || i >= len(r.chapterLens) {
		return 0
	}
	return r.chapterLens[i]
}

func (r *flowReader) chapterLength(i int) (int, int, bool) {
	r.lensMu.Lock()
	defer r.lensMu.Unlock()
	if !r.lensReady || i < 0 || i >= len(r.chapterLens) || r.totalLen <= 0 {
		return 0, 0, false
	}
	return r.chapterLens[i], r.totalLen, true
}

func (r *flowReader) chapterCount() int {
	if r.kind.singlePage() {
		r.docsMu.Lock()
		snap := r.snap
		r.docsMu.Unlock()
		if snap == nil {
			return 0
		}
		return 1
	}
	if r.encrypted {
		return 0
	}
	return len(r.spine)
}

func (r *flowReader) chapterIndexOfSpine(spine int) int {
	if i, ok := r.spineOf[spine]; ok {
		return i
	}
	return -1
}

func (r *flowReader) chapterAt(i int) *flowChapter {
	if i < 0 || i >= r.chapterCount() {
		return nil
	}
	r.docsMu.Lock()
	defer r.docsMu.Unlock()
	if ch, ok := r.docs[i]; ok {
		return ch
	}
	ch := r.loadChapter(i)
	r.docs[i] = ch
	r.trimChapters(i)
	return ch
}

func (r *flowReader) loadChapter(i int) *flowChapter {
	spine := r.spine[i]
	item := r.book.Spine()[spine]
	ch := &flowChapter{index: i, spine: spine, href: item.Href, title: r.chapterTitle(i)}
	node, err := r.book.Document(spine)
	if err != nil {
		ch.failed = err.Error()
		return ch
	}
	doc, err := flowdoc.Parse(node, flowdoc.Options{LoadResource: func(href string) ([]byte, error) {
		return r.book.ReadFile(r.book.Resolve(item.Href, href))
	}})
	if err != nil {
		ch.failed = err.Error()
		return ch
	}
	ch.node = node
	ch.doc = doc
	ch.body = flowBody(node)
	if ch.title == "" {
		ch.title = strings.TrimSpace(doc.Title)
	}
	return ch
}

func (r *flowReader) trimChapters(keep int) {
	if len(r.docs) <= flowChapterCap {
		return
	}
	for key := range r.docs {
		if key == keep || key == r.cur || len(r.docs) <= flowChapterCap {
			continue
		}
		delete(r.docs, key)
	}
}

func flowBody(root *html.Node) *html.Node {
	var find func(*html.Node) *html.Node
	find = func(n *html.Node) *html.Node {
		if n.Type == html.ElementNode && strings.EqualFold(n.Data, "body") {
			return n
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if got := find(c); got != nil {
				return got
			}
		}
		return nil
	}
	if root == nil {
		return nil
	}
	if b := find(root); b != nil {
		return b
	}
	return root
}

func (r *flowReader) currentChapter() *flowChapter {
	return r.chapterAt(r.cur)
}

func (r *flowReader) blocks() []flowdoc.Block {
	r.maybeReload()
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return nil
	}
	return ch.doc.Blocks
}

func (r *flowReader) buildBookTOC() {
	r.toc = nil
	var walk func(items []epub.TOCItem, level int)
	walk = func(items []epub.TOCItem, level int) {
		for _, it := range items {
			spine := r.book.SpineIndex(it.Href)
			ci := r.chapterIndexOfSpine(spine)
			if ci < 0 {
				if len(it.Children) > 0 {
					walk(it.Children, level)
				}
				continue
			}
			r.toc = append(r.toc, flowTOC{Title: strings.TrimSpace(it.Title), Level: level, Chapter: ci, Anchor: hrefFragment(it.Href), Block: -1})
			walk(it.Children, level+1)
		}
	}
	walk(r.book.TOC(), 0)
	if len(r.toc) == 0 {
		for i := range r.spine {
			title := r.chapterTitle(i)
			if title == "" {
				title = fmt.Sprintf("第 %d 章", i+1)
			}
			r.toc = append(r.toc, flowTOC{Title: title, Chapter: i, Block: -1})
		}
	}
}

func (r *flowReader) buildSnapshotTOC(doc *flowdoc.Doc) {
	r.toc = nil
	for i, b := range doc.Blocks {
		if b.Kind != flowdoc.KindHeading {
			continue
		}
		title := strings.TrimSpace(blockText(b))
		if title == "" {
			continue
		}
		r.toc = append(r.toc, flowTOC{Title: title, Level: max(0, b.Level-1), Chapter: 0, Block: i})
	}
}

func (r *flowReader) chapterTitle(i int) string {
	for _, e := range r.toc {
		if e.Chapter != i {
			continue
		}
		if e.Title != "" && (e.Anchor == "" || e.Block >= 0) {
			return e.Title
		}
	}
	for _, e := range r.toc {
		if e.Chapter == i && e.Title != "" {
			return e.Title
		}
	}
	return ""
}

func hrefFragment(href string) string {
	if i := strings.IndexByte(href, '#'); i >= 0 {
		frag, err := url.PathUnescape(href[i+1:])
		if err != nil {
			return href[i+1:]
		}
		return frag
	}
	return ""
}

func blockText(b flowdoc.Block) string {
	var sb strings.Builder
	for _, s := range b.Spans {
		sb.WriteString(s.Text)
	}
	for _, cell := range b.Cells {
		for _, s := range cell {
			sb.WriteString(s.Text)
		}
	}
	return sb.String()
}

func (r *flowReader) close() {
	r.uiMu.Lock()
	if r.closed {
		r.uiMu.Unlock()
		return
	}
	r.closed = true
	r.uiCtx = nil
	r.uiMu.Unlock()
	r.commitComment()
	r.saveState()
	if r.closer != nil {
		r.closer.Close()
		r.closer = nil
	}
	if r.book != nil {
		r.book.Close()
	}
	r.imgsMu.Lock()
	r.imgs = map[string]*flowImage{}
	r.imgsMu.Unlock()
	r.docsMu.Lock()
	r.docs = map[int]*flowChapter{}
	r.docsMu.Unlock()
}

func (r *flowReader) wake() {
	if r.opts.Wake != nil {
		r.opts.Wake()
	}
	r.postUI(func() {
		sg := r.sig()
		bumpRev(sg.imgRev)
		bumpRev(sg.hitsRev)
		bumpRev(sg.lensRev)
		bumpRev(sg.docRev)
		r.applyPendingFind()
	})
}

func (r *flowReader) syncThemeState(dark bool) {
	changed := r.themeDark != dark
	if changed {
		r.marksDirty = true
	}
	r.themeDark = dark
	id := prefReaderLightTheme
	def := ""
	if dark {
		id = prefReaderDarkTheme
		def = "dark"
	}
	want := r.pref(id, def)
	td, ok := flowThemeLookup(want)
	if !ok {
		if ct, found := r.customTheme(want); found {
			td, ok = flowCustomThemeDef(ct), true
		}
	}
	if !ok {
		td = flowBuiltinThemes[0]
		want = ""
	}
	if r.themeID != want {
		changed = true
	}
	r.themeID = want
	r.themeDef = td
}

func (r *flowReader) syncTheme(dark bool) {
	r.syncThemeState(dark)
	if r.opts.App != nil && r.uiCtx != nil && r.watchCtx != r.uiCtx {
		c := r.uiCtx
		r.watchCtx = c
		sg := r.sig()
		ui.OnCleanup(func() {
			r.uiMu.Lock()
			if r.watchCtx == c {
				r.watchCtx = nil
			}
			r.uiMu.Unlock()
		})
		ui.Watch(func() uint32 {
			sg.focusSearch.Get()
			sg.commentKey.Get()
			sg.active.Get()
			sg.annotsRev.Get()
			sg.query.Get()
			sg.annotQ.Get()
			sg.tocQ.Get()
			var mask uint32
			if r.isTyping() {
				mask |= 1 << 0
			}
			if r.focusSearch {
				mask |= 1 << 1
			}
			if r.searchEl != nil && r.searchEl.Valid() && r.searchEl.Focused() {
				mask |= 1 << 2
			}
			if r.popCommentEl.Focused() {
				mask |= 1 << 3
			}
			if r.cardCommentEl.Focused() {
				mask |= 1 << 4
			}
			return mask
		}, func(_, _ uint32) {
			c.Post(r.opts.App.syncEditMenu)
		})
	}
}

func (r *flowReader) applyThemeSignals(dark bool) {
	prevDark, prevID := r.themeDark, r.themeID
	r.syncThemeState(dark)
	if r.sigs != nil {
		r.sigs.themeDark.Set(r.themeDark)
		r.sigs.themeID.Set(r.themeID)
		if prevDark != r.themeDark || prevID != r.themeID {
			bumpRev(r.sigs.docRev)
		}
	}
}

func (r *flowReader) customTheme(id string) (reader.CustomTheme, bool) {
	for _, t := range r.custom {
		if t.ID == id {
			return t, true
		}
	}
	return reader.CustomTheme{}, false
}

func (r *flowReader) chooseTheme(id string) {
	key := prefReaderLightTheme
	if r.themeDark {
		key = prefReaderDarkTheme
	}
	r.setPref(key, id)
	r.themeID = ""
	r.syncThemeState(r.themeDark)
	if r.sigs != nil {
		r.sigs.themeID.Set(r.themeID)
		bumpRev(r.sigs.docRev)
	}
}

func flowCustomThemeDef(ct reader.CustomTheme) flowThemeDef {
	if len(readerThemeDefs) > 0 {
		def := customThemeDef(ct)
		bg := def.background()
		return flowThemeDef{id: ct.ID, label: def.label, bg: [3]uint8{bg.R, bg.G, bg.B}, fg: def.fg}
	}
	bg, err1 := s.ParseHex(ct.Background)
	if err1 != nil {
		bg = s.RGB(255, 255, 255)
	}
	fg, err2 := s.ParseHex(ct.Foreground)
	if err2 != nil {
		fg = s.RGB(0, 0, 0)
	}
	label := ct.Label
	if label == "" {
		label = ct.ID
	}
	return flowThemeDef{
		id:    ct.ID,
		label: label,
		bg:    [3]uint8{bg.R, bg.G, bg.B},
		fg:    [3]uint8{fg.R, fg.G, fg.B},
		dark:  flowLumaColor(bg) < 128,
	}
}

func (r *flowReader) pageBackground() s.Color {
	return r.themeDef.background()
}

func (r *flowReader) pageForeground() s.Color {
	b := r.themeDef.fg
	return s.RGB(b[0], b[1], b[2])
}

func (r *flowReader) columnWidth() float32 {
	return flowColumnWidths[clampInt(r.widthMode, 0, len(flowColumnWidths)-1)]
}

func (r *flowReader) lineHeight() float32 {
	return flowLineHeights[clampInt(r.lineMode, 0, len(flowLineHeights)-1)]
}

func (r *flowReader) loadAnnotations() {
	if r.opts.Store == nil {
		return
	}
	list, err := r.opts.Store.Annotations(context.Background(), r.key)
	if err != nil {
		return
	}
	r.marksDirty = true
	r.annots = make([]flowAnnot, 0, len(list))
	for _, a := range list {
		d := a.Data
		if d.Deleted {
			continue
		}
		kind := strings.ToLower(d.AnnotationType)
		if kind == "" {
			kind = "highlight"
		}
		tags := make([]string, 0, len(d.Tags))
		for _, t := range d.Tags {
			tags = append(tags, t.Tag)
		}
		r.annots = append(r.annots, flowAnnot{
			Key:          a.Key,
			Type:         kind,
			Color:        d.AnnotationColor,
			Text:         d.AnnotationText,
			Comment:      d.AnnotationComment,
			Author:       d.AnnotationAuthorName,
			Raw:          d.AnnotationPosition,
			Page:         d.AnnotationPageLabel,
			SortIndex:    d.AnnotationSortIndex,
			DateAdded:    d.DateAdded,
			DateModified: d.DateModified,
			External:     d.AnnotationIsExternal,
			Tags:         tags,
			chapter:      -1,
		})
	}
}

func (r *flowReader) rowForBlock(block int) int {
	return clampInt(block, 0, max(0, len(r.blocks())-1)) + 1
}

func (r *flowReader) blockRunes(block int) int {
	blocks := r.blocks()
	if block < 0 || block >= len(blocks) {
		return 0
	}
	return runeLen(blockText(blocks[block]))
}

func runeLen(s string) int { return len([]rune(s)) }

func (r *flowReader) currentPos() flowPos {
	p := flowPos{Chapter: r.cur}
	if !r.framed {
		if r.jump != nil {
			return *r.jump
		}
		return p
	}
	block, rect, ok := r.topBlock()
	if ok {
		p.Block = block
		if r.listRect.H > 0 && rect.H > 0 {
			intra := float64(r.listRect.Y - rect.Y)
			if intra > 0 {
				total := r.blockRunes(block)
				if total > 0 {
					frac := flowClampF(float32(intra/float64(rect.H)), 0, 1)
					p.Offset = int(frac*float32(total) + 0.5)
				}
			}
		}
	}
	return p
}

func (r *flowReader) applyPos(p flowPos) {
	if p.Chapter < 0 || p.Chapter >= r.chapterCount() {
		return
	}
	if p.Chapter != r.cur {
		r.cur = p.Chapter
		r.marksDirty = true
		r.ensureMarks()
		r.rowRects = map[int]ui.Rect{}
		r.rowEls = map[int]ui.Element{}
		r.extraEls = map[int]ui.Element{}
		r.paraKeyByID = map[uint64]flowParaKey{}
		r.layout = nil
		r.measuring = nil
		r.selRanges = map[flowParaKey][2]int{}
		r.setActive("")
		if r.sigs != nil {
			r.sigs.cur.Set(r.cur)
			bumpRev(r.sigs.bodyRev)
			bumpRev(r.sigs.docRev)
			bumpRev(r.sigs.selRev)
		}
	}
	r.jump = &p
	if r.sigs != nil {
		r.applyJump()
		bumpRev(r.sigs.layoutRev)
	}
}

func (r *flowReader) recordPos() {
	p := r.currentPos()
	if n := len(r.back); n > 0 && r.back[n-1] == p {
		return
	}
	r.back = append(r.back, p)
	if len(r.back) > 50 {
		r.back = r.back[len(r.back)-50:]
	}
	r.fwd = nil
	if r.sigs != nil {
		bumpRev(r.sigs.navRev)
	}
}

func (r *flowReader) canBack() bool { return len(r.back) > 0 }

func (r *flowReader) canForward() bool { return len(r.fwd) > 0 }

func (r *flowReader) goBack() {
	if len(r.back) == 0 {
		return
	}
	cur := r.currentPos()
	p := r.back[len(r.back)-1]
	r.back = r.back[:len(r.back)-1]
	r.fwd = append(r.fwd, cur)
	r.applyPos(p)
	if r.sigs != nil {
		bumpRev(r.sigs.navRev)
	}
}

func (r *flowReader) goForward() {
	if len(r.fwd) == 0 {
		return
	}
	cur := r.currentPos()
	p := r.fwd[len(r.fwd)-1]
	r.fwd = r.fwd[:len(r.fwd)-1]
	r.back = append(r.back, cur)
	r.applyPos(p)
	if r.sigs != nil {
		bumpRev(r.sigs.navRev)
	}
}

func (r *flowReader) setChapter(i int, anchor string) {
	if i < 0 || i >= r.chapterCount() || i == r.cur && anchor == "" {
		return
	}
	r.recordPos()
	block := 0
	if anchor != "" {
		if ch := r.chapterAt(i); ch != nil && ch.doc != nil {
			if b := ch.doc.BlockByID(anchor); b >= 0 {
				block = b
			}
		}
	}
	r.cur = i
	r.marksDirty = true
	r.ensureMarks()
	r.rowRects = map[int]ui.Rect{}
	r.rowEls = map[int]ui.Element{}
	r.extraEls = map[int]ui.Element{}
	r.paraKeyByID = map[uint64]flowParaKey{}
	r.layout = nil
	r.measuring = nil
	r.selRanges = map[flowParaKey][2]int{}
	r.jump = &flowPos{Chapter: i, Block: block}
	if r.sigs != nil {
		r.sigs.cur.Set(i)
		bumpRev(r.sigs.bodyRev)
		bumpRev(r.sigs.docRev)
		bumpRev(r.sigs.selRev)
	}
	r.saveState()
}

func (r *flowReader) jumpToBlock(i int) {
	r.applyPos(flowPos{Chapter: r.cur, Block: clampInt(i, 0, max(0, len(r.blocks())-1))})
}

func (r *flowReader) progressText() string {
	n := r.chapterCount()
	if n == 0 {
		return ""
	}
	top := 0
	if block, _, ok := r.topBlock(); ok {
		top = block
	}
	blocks := max(1, len(r.blocks()))
	frac := flowClampF(float32(top)/float32(blocks), 0, 1)
	if r.kind.singlePage() {
		pct := int((frac*0.98 + 0.01) * 100)
		return fmt.Sprintf("%d%%", clampInt(pct, 0, 100))
	}
	curLen, total, ok := r.chapterLength(r.cur)
	if ok && total > 0 {
		before := 0
		for i := 0; i < r.cur; i++ {
			before += r.chapterLensAt(i)
		}
		pct := int((float32(before)+frac*float32(curLen))/float32(total)*100 + 0.5)
		return fmt.Sprintf("第 %d / %d 章 · 全书 %d%%", r.cur+1, n, clampInt(pct, 0, 100))
	}
	pct := int((float32(r.cur)+frac)/float32(n)*100 + 0.5)
	return fmt.Sprintf("第 %d / %d 章 · 全书 %d%%", r.cur+1, n, clampInt(pct, 0, 100))
}

func (r *flowReader) saveState() {
	if r.opts.ViewState == nil || r.key == "" {
		return
	}
	p := r.pendingPos()
	if p == nil {
		return
	}
	st := flowState{Chapter: p.Chapter, Block: p.Block, Offset: p.Offset}
	if permille := r.progressPermille(*p); permille > 0 {
		st.Pct = clampInt((permille*100+progressTotal/2)/progressTotal, 1, 100)
	}
	if r.kind == flowEPUB {
		if ch := r.chapterAt(p.Chapter); ch != nil && ch.doc != nil {
			off := 0
			if p.Block >= 0 && p.Block < len(ch.doc.Blocks) {
				off = ch.doc.Blocks[p.Block].Start + p.Offset
			}
			if node, noff, ok := ch.doc.NodeAt(off); ok {
				st.CFI = r.book.CFIFromPosition(ch.spine, ch.node, node, noff)
			}
		}
	}
	raw, err := json.Marshal(st)
	if err != nil || string(raw) == r.stateSig {
		return
	}
	r.savedAt = time.Now()
	if err := r.opts.ViewState.SaveViewState(context.Background(), r.key, raw); err == nil {
		r.stateSig = string(raw)
		r.progressSaved(p)
	}
}

func (r *flowReader) pendingPos() *flowPos {
	if r.jump != nil {
		p := *r.jump
		return &p
	}
	if r.framed {
		p := r.currentPos()
		return &p
	}
	return nil
}

func (r *flowReader) autosave() {
	if r.opts.ViewState == nil || time.Since(r.savedAt) < 2*time.Second {
		return
	}
	r.saveState()
}

func (r *flowReader) restoreState() {
	if r.opts.ViewState == nil || r.key == "" {
		return
	}
	raw, err := r.opts.ViewState.ViewState(context.Background(), r.key)
	if err != nil || len(raw) == 0 {
		return
	}
	r.stateSig = string(raw)
	var st flowState
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	p := flowPos{Chapter: st.Chapter, Block: st.Block, Offset: st.Offset}
	if p.Chapter < 0 || p.Chapter >= r.chapterCount() {
		p = flowPos{}
	}
	if r.kind == flowEPUB && st.CFI != "" {
		if ch := r.chapterAt(p.Chapter); ch != nil && ch.doc != nil {
			if spine, s, _, err := r.book.ResolveCFI(st.CFI); err == nil && spine == ch.spine {
				if off, ok := ch.doc.OffsetOf(s.Node, s.Offset); ok {
					if b := ch.doc.BlockAt(off); b >= 0 {
						inner := off - ch.doc.Blocks[b].Start
						if inner >= 0 && inner <= 400 {
							p.Block, p.Offset = b, inner
						}
					}
				}
			}
		}
	}
	r.cur = p.Chapter
	r.jump = &p
}

func ensureImageBlocks(doc *flowdoc.Doc) {
	if doc == nil || len(doc.Blocks) > 0 {
		return
	}
	for _, img := range doc.Images() {
		doc.Blocks = append(doc.Blocks, flowdoc.Block{Kind: flowdoc.KindImage, Image: img})
	}
}

func (r *flowReader) displayTitle() string {
	if r.book != nil {
		if title := strings.TrimSpace(r.book.Metadata().Title); title != "" {
			return title
		}
	}
	if r.snap != nil {
		if title := strings.TrimSpace(r.snap.title); title != "" {
			return title
		}
		if r.snap.doc != nil {
			if title := strings.TrimSpace(r.snap.doc.Title); title != "" {
				return title
			}
		}
	}
	return ""
}

func (r *flowReader) sourceMeta() string {
	var parts []string
	if u, err := urlParse(strings.TrimSpace(r.opts.Source)); err == nil && u != "" {
		parts = append(parts, u)
	}
	if d := strings.TrimSpace(r.opts.SourceDate); d != "" {
		if len(d) > 10 {
			d = d[:10]
		}
		parts = append(parts, d)
	}
	return strings.Join(parts, " · ")
}

func urlParse(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("no host")
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), nil
}

func (a *App) tabIsFlow(tab *readerTab) bool {
	if a.st == nil || tab == nil {
		return false
	}
	att, err := a.st.Attachment(context.Background(), tab.key)
	if err != nil {
		return false
	}
	switch att.ViewType() {
	case "epub", "snapshot", "docx", "markdown":
		return true
	}
	return false
}

func (a *App) attachmentAddedDate(key string) string {
	if a.st == nil || key == "" {
		return ""
	}
	rows, err := a.st.Query(`SELECT dateAdded FROM items WHERE key=?`, key)
	if err != nil {
		return ""
	}
	for rows.Next() {
		return rows.Str("dateAdded")
	}
	return ""
}

func (a *App) loadFlowTab(tab *readerTab) (*flowReader, error) {
	att, err := a.st.Attachment(context.Background(), tab.key)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	libID := 1
	libType := string(connector.LibraryTypeUser)
	if libs, err := a.st.Libraries(ctx); err == nil && len(libs) > 0 {
		libID = libs[0].ID
		libType = string(libs[0].Type)
	}
	opts := flowOptions{
		Key:         tab.key,
		Title:       tab.title,
		Find:        tab.find,
		ContentType: att.ContentType,
		ViewType:    att.ViewType(),
		Path:        a.attachmentLocalPath(tab.att),
		Store:       a.st,
		ViewState:   a.st,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
		EditColors:  a.openAnnotColorSettings,
		Translate:   a.trTranslateForDoc(tab.key),
		Open: func() (io.ReadSeekCloser, error) {
			return a.st.OpenAttachment(ctx, tab.key)
		},
		Source:         att.URL,
		SourceDate:     a.attachmentAddedDate(tab.key),
		ReadOnly:       libType == string(connector.LibraryTypeGroup),
		LibraryID:      libID,
		LibraryType:    libType,
		Author:         a.readerAuthor(),
		External:       func() { a.openExternal(tab.att) },
		OpenURL:        func(u string) { a.openExternalURL(u) },
		OpenFile:       func(p string) { a.openLocalFile(p) },
		OpenAttachment: func(key string) { a.openAttachmentByKey(key) },
		SiblingAttachment: func(name string) (string, bool) {
			return a.siblingAttachmentFor(tab.key, name)
		},
		App: a,
		SearchLibrary: func(q string) {
			a.afterBuild(func() {
				a.sig().query.Set(q)
				a.runSearch()
				a.selectTab(nil)
			})
		},
		Wake: func() {
			a.onUI(func() {})
		},
		CustomThemes: func() []reader.CustomTheme {
			list, _ := a.st.ReaderCustomThemes()
			return list
		},
	}
	return newFlowReader(opts)
}
