//go:build mygo_v0_pending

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
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/connector"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
	"gotero/internal/reader"
)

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
	prefFlowLine    = "reader.flow.lineHeight"
	prefFlowWidth   = "reader.flow.width"
	prefFlowMode    = "reader.flow.mode"
	prefFlowJustify = "reader.flow.justify"
	flowFontMin     = 12
	flowFontMax     = 28
	flowFontDef     = 17
	flowLineDef     = 1
	flowWidthDef    = 1
	flowModeDef     = 0
	flowChapterCap  = 4
)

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
	Res      func(src string) ([]byte, error)
	ResImage func(src string) (image.Image, error)
}

type flowExtras struct {
	Toolbar    func(c *ui.Context)
	Strip      func(c *ui.Context)
	Has        func(block int) bool
	After      func(c *ui.Context, block int)
	OnViewport func(first, last int)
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
	themeDef  readerThemeDef
	custom    []reader.CustomTheme

	scroll         ui.ScrollState
	listRect       ui.Rect
	rowRects       map[int]ui.Rect
	paraIDs        map[uint64]int
	paraMaps       map[int][]int
	paraRects      map[int]ui.Rect
	layout         *flowLayout
	extraRects     map[int]ui.Rect
	measuring      *flowMeasure
	builtBlocks    int
	selRanges      map[flowParaKey][2]int
	frameSel       map[flowParaKey][2]int
	frameCaret     map[flowParaKey]int
	selectionColor ui.Color
	dbgSel         map[int][2]int
	frameParas     map[flowParaKey]ui.Element
	frameParaRects map[flowParaKey]ui.Rect
	paraText       map[int]string
	justifyCache   map[int]flowJustifyEntry
	accent         ui.Color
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

	clipboard    func(string)
	active       string
	commentKey   string
	commentDraft string
	commentFocus bool
	commentWant  bool
	tagKey       string
	tagDraft     string
	delAsk       bool
	delKeys      []string
	hist         flowAnnotHistory
	tool         int
	pen          string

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
	tr      trCard
}

func newFlowReader(opts flowOptions) (*flowReader, error) {
	r := &flowReader{
		opts:         opts,
		key:          opts.Key,
		title:        opts.Title,
		docs:         map[int]*flowChapter{},
		imgs:         map[string]*flowImage{},
		sideOpen:     true,
		spineOf:      map[int]int{},
		marksChapter: -1,
		marksDirty:   true,
		rowRects:     map[int]ui.Rect{},
		paraIDs:      map[uint64]int{},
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

func (r *flowReader) loadPrefs() {
	r.fontSize = clampF(float32(prefInt(r.pref(prefFlowFont, ""), flowFontDef)), flowFontMin, flowFontMax)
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
	r.buildSnapshotTOC(doc)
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
	r.extraRects = nil
	r.rowRects = map[int]ui.Rect{}
	r.justifyCache = nil
	r.marksDirty = true
	r.buildSnapshotTOC(doc)
	if jumpBlock >= 0 && jumpBlock < len(doc.Blocks) {
		r.jump = &flowPos{Chapter: 0, Block: jumpBlock}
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
	if r.closed {
		return
	}
	r.closed = true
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
}

func (r *flowReader) syncTheme(dark bool) {
	if r.themeDark != dark {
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
	td, ok := readerThemeLookup(want)
	if !ok {
		if ct, found := r.customTheme(want); found {
			td, ok = customThemeDef(ct), true
		}
	}
	if !ok {
		td = readerThemeDefs[0]
		want = ""
	}
	r.themeID = want
	r.themeDef = td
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
	r.syncTheme(r.themeDark)
}

func (r *flowReader) pageBackground() ui.Color {
	return r.themeDef.background()
}

func (r *flowReader) pageForeground() ui.Color {
	b := r.themeDef.fg
	return ui.RGB(b[0], b[1], b[2])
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
					frac := clampF(float32(intra/float64(rect.H)), 0, 1)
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
		r.rowRects = map[int]ui.Rect{}
		r.layout = nil
		r.measuring = nil
		r.selRanges = map[flowParaKey][2]int{}
		r.active = ""
	}
	r.jump = &p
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
	r.rowRects = map[int]ui.Rect{}
	r.layout = nil
	r.measuring = nil
	r.selRanges = map[flowParaKey][2]int{}
	r.jump = &flowPos{Chapter: i, Block: block}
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
	frac := clampF(float32(top)/float32(blocks), 0, 1)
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
		Translate:   a.trTranslateCards,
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
				a.query = q
				a.runSearch()
				a.selectTab(nil)
			})
		},
		Wake: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
		CustomThemes: func() []reader.CustomTheme {
			list, _ := a.st.ReaderCustomThemes()
			return list
		},
	}
	return newFlowReader(opts)
}
