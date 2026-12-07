package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/store"
)

type annotStore interface {
	Annotations(ctx context.Context, attachmentKey string) ([]reader.Annotation, error)
	SaveAnnotation(ctx context.Context, a reader.Annotation) error
	DeleteAnnotation(ctx context.Context, key string) error
}

type viewStateStore interface {
	ViewState(ctx context.Context, attachmentKey string) (json.RawMessage, error)
	SaveViewState(ctx context.Context, attachmentKey string, state json.RawMessage) error
}

type nativeBudget struct {
	CacheMB    int
	PoolMB     int
	Bitmaps    int
	BitmapsMB  int
	MemLimitMB int
}

type nativeOptions struct {
	Budget             nativeBudget
	Key                string
	Title              string
	Author             string
	Store              annotStore
	ViewState          viewStateStore
	LibraryID          int
	LibraryType        string
	ReadOnly           bool
	Engine             string
	SharedLimit        bool
	Scale              string
	DefaultZoom        string
	HideSidebar        bool
	Notes              noteStore
	NoteDB             *store.Store
	NoteHub            *noteHub
	OnNoteSaved        func(id int64, html string)
	OnShowItem         func(id int64)
	App                *App
	LibraryURI         string
	Wake               func()
	ThemePref          func(key, def string) string
	ThemeSet           func(key, value string) error
	CustomThemes       func() []reader.CustomTheme
	SetCustomThemes    func(themes []reader.CustomTheme) error
	Pref               func(key, def string) string
	PrefSet            func(key, value string) error
	EditColors         func()
	Translate          trFunc
	Find               string
	Attachments        []readerAttachItem
	OnSwitchAttachment func(id int64)
	Pool               *nreader.Pool
	SkipFreeOS         bool
	ToolbarExtra       func(c *ui.Context)
}

type bitmapEntry struct {
	bmp      *ui.Bitmap
	img      *image.RGBA
	used     int64
	released bool
	stale    bool
}

type nativeReader struct {
	readerExtra

	doc   pdfapi.Document
	opts  nativeOptions
	tl    *nreader.TextLayer
	pool  *nreader.Pool
	cache *nreader.Cache
	sched *nreader.Scheduler

	*readerPane

	splitType  int
	splitSize  float32
	activeView int
	panes      [2]*readerPane
	frameWants []nreader.Request

	pages    int
	labels   []string
	frame    int64
	status   string
	onResult func()

	bmps         map[nreader.TileKey]*bitmapEntry
	maxBitmaps   int
	maxBitmapMem int64
	bitmapBytes  int64
	wants        []nreader.Request

	outline []pdfapi.OutlineItem
	annots  []nreader.Annotation
	sel     nreader.Selection
	selView int
	drag    bool
	from    nreader.Locator
	pen     string
	active  string

	links     linkCache
	linkHover bool
	downLink  pdfapi.Link
	downX     float32
	downY     float32
	hasDown   bool

	query        string
	pendingFind  string
	hits         []nreader.Hit
	hitIdx       int
	highlightAll bool
	matchCase    bool
	wholeWords   bool

	sideOpen        bool
	sideTab         int
	thumbList       ui.ListState
	thumbKeys       []nreader.TileKey
	thumbSel        ui.Selection[int]
	thumbAnchor     int
	pageDelAsk      bool
	pageDelPages    []int
	annotQ          string
	outlineQ        string
	outlineEdit     outlineEditState
	annotSelColors  []string
	annotSelTags    []string
	annotSelAuthors []string
	hand            bool
	handDrag        bool
	handX           float32
	handY           float32
	pageDraft       string
	pageEditing     bool
	pageBoxFocus    bool

	commentKey    string
	commentDraft  string
	commentFocus  bool
	tagKey        string
	tagDraft      string
	annotMenu     annotMenuState
	pageLabelEdit pageLabelState
	annotSel      annotSelection

	textEditKey    string
	textEditDraft  string
	textEditFocus  bool
	textEditShown  bool
	textEditCommit bool
	textCreate     textCreateState
	textDrag       textDragState
	ptrX           float32
	ptrY           float32
	ptrSet         bool
	toolCur        toolCursorState
	lastCursor     ui.Cursor
	markupHover    bool
	downAnnotKey   string
	downAnnotX     float32
	downAnnotY     float32
	annotPopupKey  string
	pendingMarkup  map[string]int

	tool          int
	sizes         readerToolSizes
	ink           []nreader.Point
	inkAll        [][]nreader.Point
	dragInk       bool
	inkPage       int
	erase         inkEraser
	eraser        eraserCursor
	eraserMode    int
	eraserMask    uint8
	eraserMaskSet bool
	noteDrag    noteDrag
	imgResize   imageResize
	imgThumbs   imageThumbs
	themeID     string
	pageTheme   *pdfapi.PageTheme
	pageDark    bool
	themes      readerThemeState
	paper       paperState
	paperDoc    string
	attachments []readerAttachItem
	attachOpen  bool
	switchTo    int64
	groups      []annotGroup
	groupIdx    map[string]int
	merges      map[string]string
	retired     []*image.RGBA
	imgFrom     nreader.Point
	imgRect     pdfapi.Rect
	imgSel      bool
	imgPage     int

	fillMu      sync.Mutex
	filled      map[string]string
	fillStarted bool
	fillStop    context.CancelFunc
	fillWG      sync.WaitGroup

	saveTimer time.Time
	closed    bool
	dispose   func()
	prevLimit int64
	tr        trCard
}

func readerRenderWorkers() int {
	return min(max(2, runtime.GOMAXPROCS(0)/2), 6)
}

func newNativeReader(doc pdfapi.Document, opts nativeOptions) *nativeReader {
	budget := opts.Budget
	if budget.CacheMB <= 0 {
		budget.CacheMB = 32
	}
	if budget.PoolMB <= 0 {
		budget.PoolMB = 32
	}
	if budget.Bitmaps <= 0 {
		budget.Bitmaps = 14
	}
	if budget.BitmapsMB <= 0 {
		budget.BitmapsMB = 48
	}
	if budget.MemLimitMB <= 0 {
		budget.MemLimitMB = 64
	}
	workers := readerRenderWorkers()
	first := newReaderPane()
	second := newReaderPane()
	pool := opts.Pool
	if pool == nil {
		pool = nreader.NewPool(workers, int64(budget.PoolMB)<<20)
	}
	r := &nativeReader{
		readerPane:   first,
		panes:        [2]*readerPane{first, second},
		splitSize:    50,
		doc:          doc,
		opts:         opts,
		tl:           nreader.NewTextLayer(doc),
		pool:         pool,
		bmps:         map[nreader.TileKey]*bitmapEntry{},
		maxBitmaps:   budget.Bitmaps,
		maxBitmapMem: int64(budget.BitmapsMB) << 20,
		highlightAll: true,
		pen:          annotPenDefault(opts.Pref),
		sideOpen:     !opts.HideSidebar,
		sideTab:      2,
		attachments:  opts.Attachments,
	}
	r.focusCanvas = true
	if !opts.SharedLimit {
		r.prevLimit = debug.SetMemoryLimit(readerMemLimit(budget.MemLimitMB))
	}
	r.cache = nreader.NewCache(r.pool, int64(budget.CacheMB)<<20)
	r.sched = nreader.NewScheduler(doc, r.pool, r.cache, workers)
	r.sched.Notify = opts.Wake
	r.sched.Start()
	r.pages = doc.PageCount()
	r.labels = make([]string, r.pages)
	ctx := context.Background()
	for i := 0; i < r.pages; i++ {
		if l, err := doc.Label(i); err == nil {
			r.labels[i] = l
		} else {
			r.labels[i] = fmt.Sprint(i + 1)
		}
	}
	r.outline, _ = doc.Outline(ctx)
	r.loadAnnotations()
	r.loadToolSizes()
	r.loadCustomThemes()
	r.restoreState()
	if strings.TrimSpace(opts.Find) != "" {
		r.pendingFind = strings.TrimSpace(opts.Find)
	}
	return r
}

func (r *nativeReader) close() {
	if r.closed {
		return
	}
	r.closed = true
	r.aiStop()
	r.flushReaderNote()
	r.saveState()
	if r.fillStop != nil {
		r.fillStop()
	}
	r.fillWG.Wait()
	r.sched.Stop()
	r.drain()
	for k := range r.bmps {
		r.dropBitmap(k)
	}
	r.wants = nil
	r.thumbKeys = nil
	r.cache.Clear()
	r.freeRetired()
	if r.opts.Pool == nil {
		r.pool.Trim()
	}
	r.tl.Forget()
	r.imgThumbs.setClosed(true)
	r.imgThumbs.wait()
	if r.doc != nil {
		_ = r.doc.Close()
	}
	if r.prevLimit > 0 {
		debug.SetMemoryLimit(r.prevLimit)
		r.prevLimit = 0
	}
	if !r.opts.SkipFreeOS {
		debug.FreeOSMemory()
	}
	if r.dispose != nil {
		r.dispose()
		r.dispose = nil
	}
}

func (r *nativeReader) view(c *ui.Context) {
	r.frame++
	r.freeRetired()
	r.syncPane()
	r.syncPageTheme(c.Theme().Dark)
	r.wants = r.wants[:0]
	r.frameWants = r.frameWants[:0]
	r.suspended = false
	r.pump()
	t := c.Theme()
	r.thumbKeys = r.thumbKeys[:0]
	r.shortcuts(c)
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		r.toolbar(c)
		ui.Divider(c)
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			if r.sideOpen {
				r.sidebar(c)
				ui.Box(c).Width(1).Background(t.Border)
			}
			r.readingColumn(c)
			if r.notes.open {
				ui.Box(c).Width(1).Background(t.Border)
				r.contextPane(c)
			}
		})
		r.statusbar(c)
		r.annotColorPicker(c)
		r.annotDeleteConfirm(c)
		r.pageLabelDialog(c)
		r.pageDeleteConfirm(c)
		r.outlineEditDialog(c)
		r.translationCard(c)
	})
	if r.pendingFind != "" && r.layout != nil {
		q := r.pendingFind
		r.pendingFind = ""
		r.query = q
		r.runSearch()
		if r.opts.Wake != nil {
			r.opts.Wake()
		}
	}
	if r.switchTo != 0 {
		id := r.switchTo
		r.switchTo = 0
		if r.opts.OnSwitchAttachment != nil {
			r.opts.OnSwitchAttachment(id)
		}
		return
	}
	r.evict()
	r.autosave()
	r.applyAnnotMenu(c)
}

func (r *nativeReader) outlineList(c *ui.Context) {
	t := c.Theme()
	if len(r.outline) == 0 {
		ui.Text(c, "这份文档没有目录").FontSize(11).TextColor(t.TextMuted)
		if !r.opts.ReadOnly {
			if ui.Button(c, "生成目录").Clicked() {
				r.openOutlineEdit(1)
			}
		}
		return
	}
	for _, item := range r.visibleOutline() {
		row := ui.Box(c).Padding(4, 6).Radius(5).Focusable().Label(item.Title)
		row.Padding(0, 0, 0, float32(item.Depth)*10)
		row.Children(func() {
			ui.Text(c, item.Title).FontSize(12).SingleLine()
		})
		if row.Clicked() {
			r.jumpToRecorded(item.Page)
		}
	}
}

func (r *nativeReader) canvas(c *ui.Context, pane *readerPane) {
	t := c.Theme()
	label := "阅读区"
	if pane == r.panes[1] {
		label = "阅读区（副）"
	}
	box := ui.Box(c).Grow(1).Fill().Clip().Focusable().Label(label)
	box.Background(t.Background)
	if !box.Hovered() {
		if pane.barDrag == barAxisNone {
			pane.barHover = barAxisNone
		}
		if r.paneActive(pane) && !r.erase.active && !r.dragInk {
			r.clearHoverCursors()
		}
	}
	r.updateLinkHover()
	r.updateMarkupHover()
	cur := r.canvasCursor(pane)
	if r.paneActive(pane) {
		r.lastCursor = cur
	}
	box.Cursor(cur)
	box.Draw(func(p *ui.Painter, rect ui.Rect) {
		r.usePane(pane)
		defer r.syncPane()
		p.Clip(rect, 0, func() { r.drawPages(p, rect) })
	})
	box.HandleInput(func(ev ui.InputEvent) bool {
		r.usePane(pane)
		if ev.Kind == ui.InputPointerDown {
			r.activatePane(pane)
		}
		defer r.syncPane()
		return r.handleInput(ev)
	})
	box.PopoverMenu(func(m *ui.Menu) {
		r.usePane(pane)
		defer r.syncPane()
		r.canvasMenu(c, m)
	})
	if r.focusCanvas && pane == r.panes[0] {
		r.focusCanvas = false
		box.Focus()
	}
	box.Children(func() {
		if r.paneActive(pane) {
			r.toolSizeOverlay(c)
			r.textAnnotEditor(c)
			r.annotPopup(c)
		}
		if r.selectionPane() == pane {
			r.selectionPopup(c)
		}
	})
	if pane != r.panes[0] {
		return
	}
	box.OnShortcut(ui.Cmd, ui.KeyC, func() {
		if r.sel.Empty() {
			return
		}
		c.WriteClipboard(r.sel.Text)
		r.status = fmt.Sprintf("已复制 %d 字", len([]rune(r.sel.Text)))
	})
	box.OnShortcut(ui.Cmd, ui.KeyPageDown, func() { r.turnPage(1) })
	box.OnShortcut(ui.Cmd, ui.KeyPageUp, func() { r.turnPage(-1) })
}

func (r *nativeReader) drawPages(p *ui.Painter, rect ui.Rect) {
	r.viewW, r.viewH = rect.W, rect.H
	r.canvasX, r.canvasY = rect.X, rect.Y
	r.ratio = p.Scale()
	if r.ratio <= 0 {
		r.ratio = 1
	}
	if r.pending != nil {
		r.applyPending(rect.W)
	}
	r.relayout(rect.W)
	if r.openPage > 0 {
		r.jumpTo(r.openPage)
		r.openPage = 0
	}
	r.clampScroll()
	vis := r.visiblePages(rect.H)
	var want []nreader.Request
	for _, i := range vis {
		for _, t := range r.pageTiles(i) {
			if e := r.bmps[t.Key()]; e == nil || e.stale {
				want = append(want, t)
			}
		}
	}
	for _, t := range r.wants {
		if e := r.bmps[t.Key()]; e == nil || e.stale {
			want = append(want, t)
		}
	}
	r.frameWants = append(r.frameWants, want...)
	r.sched.Want(r.frameWants)
	p.Fill(rect, r.themeBackground(), 0)
	for _, i := range vis {
		box := r.layout.Pages[i]
		dst := ui.Rect{X: rect.X + box.X - r.scrollX, Y: rect.Y + box.Y - r.scroll, W: box.W, H: box.H}
		if dst.Y > rect.Y+rect.H || dst.Y+dst.H < rect.Y {
			continue
		}
		tiles := r.pageTiles(i)
		p.Fill(dst, pageBG(r), 1)
		if r.missing(tiles) {
			stand := r.stand(i, tiles[0].Scale)
			for _, k := range stand {
				r.drawKey(p, k, dst)
			}
			if len(stand) == 0 {
				p.Text(dst.X+12, dst.Y+12, fmt.Sprint(i+1), 12, ui.RGBA(150, 150, 150, 1))
			}
		}
		for _, t := range tiles {
			r.drawKey(p, t.Key(), dst)
		}
		border := ui.RGBA(0, 0, 0, 0.12)
		if r.darkPage() {
			border = ui.RGBA(255, 255, 255, 0.07)
		}
		p.Stroke(dst, border, 1, 1)
		r.drawOverlays(p, i, dst, box)
	}
	r.drawScrollbars(p, rect)
}

func (r *nativeReader) drawDashedRect(p *ui.Painter, dr ui.Rect, col ui.Color, w float32) {
	if dr.W <= 0 || dr.H <= 0 {
		return
	}
	path := (&ui.Path{}).
		MoveTo(dr.X, dr.Y).
		LineTo(dr.X+dr.W, dr.Y).
		LineTo(dr.X+dr.W, dr.Y+dr.H).
		LineTo(dr.X, dr.Y+dr.H).
		Close().
		Dash(0, 5, 3)
	p.StrokePath(path, w, col)
}

func (r *nativeReader) drawOverlays(p *ui.Painter, page int, dst ui.Rect, box nreader.PageBox) {
	for _, a := range r.annots {
		if a.Page != page {
			continue
		}
		erasing := r.erase.active && r.erase.delKeys[a.Key]
		col := r.annotationColor(a.Color)
		if a.Type == nreader.TypeInk {
			w := inkStrokeWidth(a, r.layout.Zoom)
			for _, path := range a.Paths {
				r.drawPath(p, box, dst, path, w, col)
			}
			if a.Key == r.active {
				r.strokeInkSelection(p, box, dst, a, col)
			}
			continue
		}
		if a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline {
			_, pending := r.pendingMarkup[a.Key]
			if a.Key != r.active && !erasing && !pending {
				continue
			}
			rects := nreader.MergeLineRects(a.Rects)
			for _, rr := range rects {
				dr := r.uiRect(box, dst, rr)
				if pending {
					if a.Type == nreader.TypeHighlight {
						r.drawHighlightFill(p, dr, col, 0)
					} else {
						uh := max(float32(1.5), 1.5*r.layout.Zoom)
						p.Fill(ui.Rect{X: dr.X, Y: dr.Y + dr.H - uh, W: dr.W, H: uh}, col, 0)
					}
				}
				if erasing {
					p.Fill(dr, ui.RGBA(255, 255, 255, 0.55), 0)
					r.drawDashedRect(p, dr, ui.RGBA(220, 38, 38, 0.85), 1.2)
				} else if a.Key == r.active {
					p.Stroke(dr, col, 1, 1.2)
				}
			}
			continue
		}
		rects := a.Rects
		switch {
		case r.noteDrag.active && r.noteDrag.key == a.Key:
			rects = []pdfapi.Rect{r.noteDrag.rect}
		case r.textDrag.active && r.textDrag.key == a.Key:
			rects = []pdfapi.Rect{r.textDrag.rect}
			a.FontSize = r.textDrag.font
			a.Rotation = r.textDrag.rotation
		}
		if r.imgResize.active && r.imgResize.key == a.Key {
			rects = []pdfapi.Rect{r.imgResize.rect}
		}
		for _, rr := range rects {
			dr := r.uiRect(box, dst, rr)
			if a.Type == nreader.TypeText {
				draw := func() {
					if r.textEditKey != a.Key {
						drawCol := col
						if erasing {
							drawCol = col.Alpha(0.3)
						}
						r.drawTextAnnot(p, dst, box, a, rr, drawCol)
					}
					if erasing {
						r.drawDashedRect(p, dr, ui.RGBA(220, 38, 38, 0.85), 1.2)
					} else if a.Key == r.active && r.textEditKey != a.Key {
						p.Stroke(dr, col, 1, 1.2)
						if r.editable(a) {
							r.drawTextHandles(p, dr, col)
							r.drawTextRotateHandle(p, dr, col)
						}
					}
				}
				if a.Rotation != 0 {
					p.Transform(ui.Rotation(a.Rotation), dr.X+dr.W/2, dr.Y+dr.H/2, draw)
				} else {
					draw()
				}
				continue
			}
			drawCol := col
			if erasing {
				drawCol = col.Alpha(0.3)
			}
			switch a.Type {
			case nreader.TypeImage:
				p.Stroke(dr, drawCol, 1, 1.5)
			case nreader.TypeNote:
				p.Fill(ui.Rect{X: dr.X, Y: dr.Y, W: 14, H: 14}, drawCol, 3)
			}
			if erasing {
				r.drawDashedRect(p, dr, ui.RGBA(220, 38, 38, 0.85), 1.2)
			} else if a.Key == r.active {
				p.Stroke(dr, col, 1, 1.2)
			}
		}
	}
	if len(r.ink) > 1 && r.dragInk {
		r.drawPath(p, box, dst, r.ink, max(1, r.inkWidthDefault()*r.layout.Zoom), r.annotationColor(r.pen))
	}
	if selRects := r.sel.Rects[page]; len(selRects) > 0 {
		switch r.tool {
		case toolHighlight:
			col := r.annotationColor(r.pen)
			for _, rr := range nreader.MergeLineRects(selRects) {
				r.drawHighlightFill(p, r.uiRect(box, dst, rr), col, 0)
			}
		case toolUnderline:
			col := r.annotationColor(r.pen)
			uh := max(float32(1.5), 1.5*r.layout.Zoom)
			for _, rr := range nreader.MergeLineRects(selRects) {
				dr := r.uiRect(box, dst, rr)
				p.Fill(dr, col.Alpha(0.10), 0)
				p.Fill(ui.Rect{X: dr.X, Y: dr.Y + dr.H - uh, W: dr.W, H: uh}, col, 0)
			}
		default:
			for _, rr := range selRects {
				p.Fill(r.uiRect(box, dst, rr), ui.RGBA(60, 130, 246, 0.28), 0)
			}
		}
	}
	if r.imgSel && r.imgPage == page && r.imgRect.W() > 0 && r.imgRect.H() > 0 {
		dr := r.uiRect(box, dst, r.imgRect)
		col := r.annotationColor(r.pen)
		p.Fill(dr, col.Alpha(0.12), 0)
		r.drawDashedRect(p, dr, col, 1.5)
	}
	if r.textCreate.active && r.textCreate.moved && r.textCreate.page == page && r.textCreate.rect.W() > 0 && r.textCreate.rect.H() > 0 {
		dr := r.uiRect(box, dst, r.textCreate.rect)
		col := r.annotationColor(r.pen)
		p.Fill(dr, col.Alpha(0.08), 0)
		r.drawDashedRect(p, dr, col, 1.2)
	}
	if a, ok := r.imageResizeTarget(); ok && a.Page == page {
		rect := a.Rects[0]
		if r.imgResize.active && r.imgResize.key == a.Key {
			rect = r.imgResize.rect
		}
		dr := r.uiRect(box, dst, rect)
		for _, pt := range imageHandlePoints(dr) {
			sq := ui.Rect{X: pt.X - imageHandleHalf, Y: pt.Y - imageHandleHalf, W: imageHandleHalf * 2, H: imageHandleHalf * 2}
			p.Fill(sq, ui.RGBA(255, 255, 255, 1), 1)
			p.Stroke(sq, ui.RGBA(60, 130, 246, 1), 1, 1)
		}
	}
	r.drawToolCursor(p, page, dst, box)
	for _, i := range r.pageHits(page) {
		col := ui.RGBA(255, 190, 0, 0.3)
		if i == r.hitIdx {
			col = ui.RGBA(255, 190, 0, 0.45)
		}
		for _, rr := range r.hits[i].Rects {
			p.Fill(r.uiRect(box, dst, rr), col, 0)
		}
	}
}

func (r *nativeReader) retireImage(img *image.RGBA) {
	if img != nil {
		r.retired = append(r.retired, img)
	}
}

func (r *nativeReader) freeRetired() {
	for i, img := range r.retired {
		r.pool.Put(img)
		r.retired[i] = nil
	}
	r.retired = r.retired[:0]
}

func (r *nativeReader) dropBitmap(k nreader.TileKey) {
	e := r.bmps[k]
	if e == nil {
		return
	}
	e.bmp.ReleasePixels()
	r.retireImage(e.img)
	e.img = nil
	delete(r.bmps, k)
	r.bitmapBytes -= tileBytes(k)
}

func (r *nativeReader) invalidatePage(page int) {
	if page < 0 {
		return
	}
	for k, e := range r.bmps {
		if k.Page != page || e == nil {
			continue
		}
		e.stale = true
	}
	r.cache.Drop(func(k nreader.TileKey) bool { return k.Page != page })
}

func (r *nativeReader) markPendingMarkup(key string, page int) {
	if key == "" || page < 0 {
		return
	}
	if r.pendingMarkup == nil {
		r.pendingMarkup = map[string]int{}
	}
	r.pendingMarkup[key] = page
}

func (r *nativeReader) clearPendingMarkupForPage(page int) {
	for k, p := range r.pendingMarkup {
		if p == page {
			delete(r.pendingMarkup, k)
		}
	}
}

func (r *nativeReader) drawPath(p *ui.Painter, box nreader.PageBox, dst ui.Rect, pts []nreader.Point, w float32, col ui.Color) {
	if len(pts) < 2 {
		return
	}
	var path ui.Path
	for i, pt := range pts {
		dx, dy := r.layout.DisplayPoint(box, pt.X, pt.Y)
		if i == 0 {
			path.MoveTo(dst.X+dx, dst.Y+dy)
		} else {
			path.LineTo(dst.X+dx, dst.Y+dy)
		}
	}
	p.StrokePath(&path, w, col)
}

func paneRect(l *nreader.Layout, box nreader.PageBox, dst ui.Rect, rr pdfapi.Rect) ui.Rect {
	dr := l.DisplayRect(box, rr)
	return ui.Rect{X: dst.X + dr.X0, Y: dst.Y + dr.Y0, W: dr.W(), H: dr.H()}
}

func (r *nativeReader) uiRect(box nreader.PageBox, dst ui.Rect, rr pdfapi.Rect) ui.Rect {
	return paneRect(r.layout, box, dst, rr)
}

func (r *nativeReader) drawTile(p *ui.Painter, key nreader.TileKey, dst ui.Rect) bool {
	e := r.bmps[key]
	if e == nil {
		return false
	}
	e.used = r.frame
	p.Image(e.bmp, dst, ui.FillBox)
	if !e.released {
		e.bmp.ReleasePixels()
		e.released = true
	}
	return true
}

func tileBytes(k nreader.TileKey) int64 {
	return int64(k.W) * int64(k.H) * 4
}

func (r *nativeReader) keepKeys() map[nreader.TileKey]bool {
	keep := map[nreader.TileKey]bool{}
	saved := r.readerPane
	shown := false
	for _, pane := range r.panes {
		if pane == nil || pane.layout == nil {
			continue
		}
		r.usePane(pane)
		r.keepPaneKeys(keep)
		shown = true
	}
	r.usePane(saved)
	if !shown {
		return nil
	}
	for _, k := range r.thumbKeys {
		keep[k] = true
	}
	return keep
}

func (r *nativeReader) keepPaneKeys(keep map[nreader.TileKey]bool) {
	for _, i := range r.visiblePages(r.viewH) {
		tiles := r.pageTiles(i)
		for _, t := range tiles {
			keep[t.Key()] = true
		}
		if r.missing(tiles) {
			for _, k := range r.stand(i, tiles[0].Scale) {
				keep[k] = true
			}
		}
	}
}

func (r *nativeReader) evict() {
	keep := r.keepKeys()
	if keep != nil {
		// Active scales across open panes so stale zoom/theme/rotation bitmaps
		// are dropped immediately while recently-scrolled pages at the current
		// view settings remain warm in the bounded LRU below.
		wantScale := r.zoom * r.ratio
		for k, e := range r.bmps {
			if keep[k] {
				continue
			}
			if k.Theme != r.themeID || k.Rotate != r.rotate || (wantScale > 0 && k.Scale != wantScale) {
				r.dropBitmap(k)
				continue
			}
			// Once off-screen and uploaded to GPU, release CPU pixels back to the pool.
			if e.released && e.img != nil {
				r.retireImage(e.img)
				e.img = nil
			}
		}
	}
	if len(r.bmps) <= r.maxBitmaps && r.bitmapBytes <= r.maxBitmapMem {
		return
	}
	type pair struct {
		k nreader.TileKey
		u int64
	}
	var list []pair
	for k, e := range r.bmps {
		if e.used == r.frame || (keep != nil && keep[k]) {
			continue
		}
		list = append(list, pair{k, e.used})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].u < list[j].u })
	for _, it := range list {
		if len(r.bmps) <= r.maxBitmaps && r.bitmapBytes <= r.maxBitmapMem {
			return
		}
		if r.bmps[it.k] != nil {
			r.dropBitmap(it.k)
		}
	}
}

func (r *nativeReader) pump() {
	for {
		select {
		case res, ok := <-r.sched.Results():
			if !ok {
				return
			}
			r.apply(res)
		default:
			return
		}
	}
}

func (r *nativeReader) apply(res nreader.Result) {
	if res.Err != nil {
		if errors.Is(res.Err, context.Canceled) {
			return
		}
		r.status = "渲染失败：" + res.Err.Error()
		return
	}
	if res.Img == nil {
		return
	}
	key := res.Req.Key()
	img := res.Img
	if res.Cached {
		img = r.cache.Take(key)
		if img == nil {
			return
		}
	}
	if len(r.annots) > 0 {
		if size, err := r.doc.Size(res.Req.Page); err == nil {
			shifted := *img
			shifted.Rect = img.Rect.Add(image.Pt(res.Req.X, res.Req.Y))
			nreader.MultiplyMarkup(&shifted, res.Req.Page, size, res.Req.Rotate, res.Req.Scale, r.annots, res.Req.ThemeDef)
		}
	}
	if e := r.bmps[key]; e != nil {
		e.bmp.Update(img)
		r.retireImage(e.img)
		e.img = img
		e.released = false
		e.stale = false
		e.used = r.frame
	} else {
		r.bmps[key] = &bitmapEntry{bmp: ui.NewBitmap(img), img: img, used: r.frame}
		r.bitmapBytes += tileBytes(key)
	}
	r.clearPendingMarkupForPage(res.Req.Page)
	if r.onResult != nil {
		r.onResult()
	}
}

func (r *nativeReader) pageRequest(page int) nreader.Request {
	box := r.layout.Pages[page]
	w := int(box.W*r.ratio + 0.5)
	h := int(box.H*r.ratio + 0.5)
	return nreader.Request{Page: page, Scale: r.zoom * r.ratio, Rotate: r.rotate, SkipMarkup: true, W: max(1, w), H: max(1, h), Theme: r.themeID, ThemeDef: r.pageTheme}
}

func (r *nativeReader) thumbRequest(page int) nreader.Request {
	box := r.layout.Pages[page]
	w := int(110 * r.ratio)
	h := int(110 * box.H / box.W * r.ratio)
	return nreader.Request{Page: page, Scale: r.zoom * float32(w) / box.W, Rotate: r.rotate, SkipMarkup: true, W: max(1, w), H: max(1, h), Theme: r.themeID, ThemeDef: r.pageTheme}
}

func (r *nativeReader) relayout(width float32) {
	if width <= 0 {
		width = r.viewW
	}
	if r.fit {
		if z, ok := r.fitZoom(width); ok {
			r.zoom = z
		}
	}
	if r.layout != nil && r.layW == width && r.applied == r.zoom && r.appRot == r.rotate && r.appSpread == r.spread && r.appScroll == r.scrollMode {
		return
	}
	ax, ay := r.viewW/2, r.viewH/2
	anchored := r.anchored
	if anchored {
		ax, ay = r.anchorX, r.anchorY
		r.anchored = false
	}
	page := -1
	var fx, fy float32
	if l := r.layout; l != nil && len(l.Pages) > 0 && (anchored || r.scroll > 0 || r.scrollX > 0) {
		page = l.PageAtPoint(r.scrollX+ax, r.scroll+ay)
		b := l.Pages[page]
		fx = (r.scrollX + ax - b.X) / b.W
		fy = (r.scroll + ay - b.Y) / b.H
	}
	opts := nreader.LayoutOptions{Zoom: r.zoom, Width: width, Rotate: r.rotate, Gap: 14, Margin: 14, Spread: r.spread, Scroll: r.scrollMode}
	l, err := nreader.BuildLayout(r.doc, opts)
	if err == nil && l.RowW+28 > width {
		opts.Width = l.RowW + 28
		l, err = nreader.BuildLayout(r.doc, opts)
	}
	if err != nil {
		r.status = err.Error()
		return
	}
	r.layout = l
	r.layW = width
	r.applied = r.zoom
	r.appRot = r.rotate
	r.appSpread = r.spread
	r.appScroll = r.scrollMode
	if page >= 0 && page < len(l.Pages) {
		b := l.Pages[page]
		r.scroll = b.Y + fy*b.H - ay
		r.scrollX = b.X + fx*b.W - ax
	}
	r.clampScroll()
}

func (r *nativeReader) clampScroll() {
	if r.layout == nil {
		return
	}
	r.scroll = clampF(r.scroll, 0, r.layout.MaxScroll(r.viewH))
	r.scrollX = clampF(r.scrollX, 0, max(0, r.layout.TotalW-r.viewW))
}

func (r *nativeReader) currentPage() int {
	if r.layout == nil {
		return 0
	}
	if r.layout.Scroll == nreader.ScrollHorizontal {
		return r.layout.PageAtPoint(r.scrollX+r.viewW/2, r.scroll+r.viewH/2)
	}
	return r.layout.PageAt(r.scroll + r.viewH/2)
}

func (r *nativeReader) visiblePages(viewH float32) []int {
	if r.layout == nil {
		return nil
	}
	if r.layout.Scroll == nreader.ScrollHorizontal {
		return r.layout.VisibleX(r.scrollX, r.viewW, 0.25, 0.75)
	}
	return r.layout.Visible(r.scroll, viewH, 0.25, 0.75)
}

func (r *nativeReader) jumpTo(page int) {
	if r.layout == nil || page < 0 || page >= r.pages {
		return
	}
	if r.layout.Scroll == nreader.ScrollHorizontal {
		r.scrollX = r.layout.ScrollXForPage(page)
		return
	}
	r.scroll = r.layout.ScrollForPage(page, r.viewH)
}

func (r *nativeReader) zoomBy(f, x, y float32) {
	r.fit = false
	r.zoom = clampF(r.zoom*f, nreader.MinZoom, nreader.MaxZoom)
	r.anchorX, r.anchorY, r.anchored = x, y, true
	r.relayout(r.viewW)
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (r *nativeReader) handleInput(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerDown {
		r.ptrX, r.ptrY, r.ptrSet = ev.X, ev.Y, true
	}
	switch ev.Kind {
	case ui.InputScroll:
		if ev.Mods&ui.Cmd != 0 {
			if ev.DY < 0 {
				r.zoomBy(1.1, ev.X, ev.Y)
			} else if ev.DY > 0 {
				r.zoomBy(1/1.1, ev.X, ev.Y)
			}
			return true
		}
		if r.layout == nil {
			return false
		}
		if r.scrollMode == nreader.ScrollHorizontal {
			r.scrollX += ev.DY + ev.DX
		} else {
			r.scroll += ev.DY
			r.scrollX += ev.DX
		}
		r.clampScroll()
		return true
	case ui.InputZoom:
		r.zoomBy(ev.Scale, ev.X, ev.Y)
		return true
	case ui.InputPointerDown:
		r.hasDown = false
		r.downAnnotKey = ""
		if ev.Button == 0 && r.textEditKey != "" && !r.overTextEditor(ev.X, ev.Y) {
			r.textEditCommit = true
			return true
		}
		if ev.Button != 0 || r.layout == nil || r.overPopup(ev.X, ev.Y) || r.overAnnotPopup(ev.X, ev.Y) || r.overSizeOverlay(ev.X, ev.Y) {
			return false
		}
		r.annotPopupKey = ""
		if r.scrollbarPointerDown(ev.X, ev.Y) {
			return true
		}
		r.barHover = barAxisNone
		if r.hand {
			r.handDrag = true
			r.handX, r.handY = ev.X, ev.Y
			return true
		}
		if r.linkClickable() {
			if link, ok := r.linkAt(ev.X, ev.Y); ok {
				r.downLink = link
				r.downX, r.downY = ev.X, ev.Y
				r.hasDown = true
			}
		}
		if r.tool == toolInk {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.dragInk = true
				r.inkPage = page
				r.ink = []nreader.Point{pt}
				return true
			}
			return false
		}
		if r.tool == toolEraser {
			r.trackEraser(ev.X, ev.Y)
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.eraserStart(page, pt)
				return true
			}
			return false
		}
		if r.tool == toolImage {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.imgSel = true
				r.imgPage = page
				r.imgFrom = pt
				r.imgRect = pdfapi.Rect{X0: pt.X, Y0: pt.Y, X1: pt.X, Y1: pt.Y}
				return true
			}
			return false
		}
		if r.tool == toolNote {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.addNoteAt(page, pt)
				return true
			}
			return false
		}
		if r.tool == toolText {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				return r.textCreateStart(page, pt)
			}
			return false
		}
		if a, h, ok := r.imageHandleHit(ev.X, ev.Y); ok {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.imageResizeStart(a, h, page, pt)
				return true
			}
		}
		if a, hit := r.textRotateHandleHit(ev.X, ev.Y); hit {
			r.textDragStart(a, a.Page, r.textPagePointOn(a.Page, ev.X, ev.Y), ev.X, ev.Y)
			return true
		}
		if a, hit := r.textResizeHandleHit(ev.X, ev.Y); hit {
			r.textDragStart(a, a.Page, r.textPagePointOn(a.Page, ev.X, ev.Y), ev.X, ev.Y)
			return true
		}
		if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
			if a, hit := r.textAt(page, pt); hit {
				if a.Key == r.textEditKey {
					return false
				}
				if !r.textDragStart(a, page, pt, ev.X, ev.Y) {
					r.active = a.Key
					r.sel = nreader.Selection{}
				}
				return true
			}
		}
		if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
			if a, hit := r.inkAt(page, pt); hit {
				r.active = a.Key
				r.sel = nreader.Selection{}
				return true
			}
		}
		if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
			if a, hit := noteAt(r.annots, page, pt); hit {
				r.active = a.Key
				r.sel = nreader.Selection{}
				r.noteDragStart(a, pt)
				return true
			}
		}
		if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
			if a, hit := imageAt(r.annots, page, pt); hit {
				r.active = a.Key
				r.sel = nreader.Selection{}
				return true
			}
		}
		if r.tool == toolSelect {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				if a, hit := r.markupAt(page, pt); hit {
					r.downAnnotKey = a.Key
					r.downAnnotX, r.downAnnotY = ev.X, ev.Y
				}
			}
		}
		if loc, ok := r.hitTest(ev.X, ev.Y); ok {
			r.drag = true
			r.selView = r.activeIndex()
			r.from = loc
			r.sel = nreader.Selection{}
			r.active = ""
			if r.tl != nil {
				if sel, err := r.tl.Select(context.Background(), loc, loc); err == nil {
					r.sel = sel
				}
			}
			return true
		}
		if r.downAnnotKey != "" {
			return true
		}
		return false
	case ui.InputPointerMove:
		if r.barDrag != barAxisNone {
			return r.scrollbarPointerMove(ev.X, ev.Y)
		}
		if r.handDrag {
			r.scrollX -= ev.X - r.handX
			r.scroll -= ev.Y - r.handY
			r.handX, r.handY = ev.X, ev.Y
			r.clampScroll()
			return true
		}
		if r.dragInk {
			r.trackToolCursor(ev.X, ev.Y)
			if _, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.ink = append(r.ink, pt)
			}
			return true
		}
		if r.erase.active {
			r.trackEraser(ev.X, ev.Y)
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.eraserMove(page, pt)
			}
			return true
		}
		if r.imgSel {
			if _, pt, ok := r.pagePoint(ev.X, ev.Y); ok {
				r.imgRect = pdfapi.Rect{X0: min(r.imgFrom.X, pt.X), Y0: min(r.imgFrom.Y, pt.Y), X1: max(r.imgFrom.X, pt.X), Y1: max(r.imgFrom.Y, pt.Y)}
			}
			return true
		}
		if r.textCreate.active {
			r.textCreateMove(ev.X, ev.Y)
			return true
		}
		if r.textDrag.active {
			r.textDragMove(ev.X, ev.Y)
			return true
		}
		if r.noteDrag.active {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok && page == r.noteDrag.page {
				r.noteDragMove(pt)
			}
			return true
		}
		if r.imgResize.active {
			if page, pt, ok := r.pagePoint(ev.X, ev.Y); ok && page == r.imgResize.page {
				r.imageResizeMove(pt)
			}
			return true
		}
		if !r.drag || r.layout == nil {
			return r.updateHoverOnMove(ev.X, ev.Y)
		}
		if loc, ok := r.hitTest(ev.X, ev.Y); ok && r.tl != nil {
			if sel, err := r.tl.Select(context.Background(), r.from, loc); err == nil {
				r.sel = sel
			}
		}
		return true
	case ui.InputPointerUp:
		if ev.Canceled {
			r.cancelGesture()
			return true
		}
		if r.barDrag != barAxisNone {
			r.barDrag = barAxisNone
			r.barHover, _ = r.scrollbarAxisAt(ev.X, ev.Y)
			return true
		}
		if r.hasDown {
			r.hasDown = false
			if dx, dy := ev.X-r.downX, ev.Y-r.downY; dx < 3 && dx > -3 && dy < 3 && dy > -3 {
				r.downAnnotKey = ""
				r.drag = false
				r.sel = nreader.Selection{}
				r.active = ""
				r.followLink(r.downLink)
				return true
			}
		}
		if r.handDrag {
			r.handDrag = false
			return true
		}
		if r.dragInk {
			r.dragInk = false
			if len(r.ink) > 1 {
				bounds := nreader.Annotation{Paths: [][]nreader.Point{r.ink}}.InkBounds()
				slop := r.gestureSlopPt()
				if bounds.W() > slop || bounds.H() > slop {
					r.saveInk(r.inkPage, [][]nreader.Point{r.ink})
				}
			}
			r.ink = nil
			return true
		}
		if r.erase.active {
			r.eraserCommit()
			return true
		}
		if r.textCreate.active {
			r.textCreateCommit()
			return true
		}
		if r.textDrag.active {
			r.textDragCommit()
			return true
		}
		if r.noteDrag.active {
			r.noteDragCommit()
			return true
		}
		if r.imgResize.active {
			r.imageResizeCommit()
			return true
		}
		if r.imgSel {
			r.imgSel = false
			if r.imgRect.W() > 8 && r.imgRect.H() > 8 {
				r.saveImageRegion(r.imgPage, r.imgRect)
			}
			return true
		}
		if r.downAnnotKey != "" {
			key := r.downAnnotKey
			r.downAnnotKey = ""
			if math.Hypot(float64(ev.X-r.downAnnotX), float64(ev.Y-r.downAnnotY)) <= gestureSlopPx {
				r.drag = false
				r.sel = nreader.Selection{}
				r.active = key
				r.annotPopupKey = key
				return true
			}
		}
		if r.drag {
			r.drag = false
			if !r.sel.Empty() && (r.tool == toolHighlight || r.tool == toolUnderline) {
				kind := nreader.TypeHighlight
				if r.tool == toolUnderline {
					kind = nreader.TypeUnderline
				}
				r.addAnnotation(kind)
				r.sel = nreader.Selection{}
			}
			return true
		}
		return false
	case ui.InputKeyDown:
		return r.handleKey(ev)
	}
	return false
}

func (r *nativeReader) pagePoint(x, y float32) (int, nreader.Point, bool) {
	if r.layout == nil {
		return 0, nreader.Point{}, false
	}
	cy := y + r.scroll
	page := r.layout.PageAtPoint(x+r.scrollX, cy)
	box := r.layout.Pages[page]
	px, py := r.layout.PagePoint(box, x+r.scrollX-box.X, cy-box.Y)
	return page, nreader.Point{X: px, Y: py}, true
}

func (r *nativeReader) hitTest(x, y float32) (nreader.Locator, bool) {
	if r.layout == nil {
		return nreader.Locator{}, false
	}
	cy := y + r.scroll
	page := r.layout.PageAtPoint(x+r.scrollX, cy)
	box := r.layout.Pages[page]
	px, py := r.layout.PagePoint(box, x+r.scrollX-box.X, cy-box.Y)
	loc, err := r.tl.Hit(context.Background(), page, px, py)
	if err != nil {
		return nreader.Locator{}, false
	}
	return loc, true
}

func (r *nativeReader) startFind(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	r.query = q
	if r.layout == nil {
		r.pendingFind = q
		return
	}
	r.runSearch()
}

func (r *nativeReader) runSearch() {
	r.hits = nil
	r.hitIdx = 0
	q := strings.TrimSpace(r.query)
	if q == "" || r.pages == 0 {
		return
	}
	pages := make([]int, r.pages)
	for i := range pages {
		pages[i] = i
	}
	hits, err := r.tl.Search(context.Background(), q, pages, 200, nreader.SearchOptions{CaseSensitive: r.matchCase, WholeWord: r.wholeWords})
	if err != nil {
		r.status = err.Error()
		return
	}
	r.hits = hits
	r.status = fmt.Sprintf("%d 处匹配", len(hits))
	if len(hits) > 0 {
		r.jumpToHit(hits[0])
	}
}

func (r *nativeReader) stepHit(dir int) {
	if len(r.hits) == 0 {
		return
	}
	r.hitIdx = (r.hitIdx + dir + len(r.hits)) % len(r.hits)
	r.jumpToHit(r.hits[r.hitIdx])
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\n", " "))
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

func isoNow() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

func (r *nativeReader) quote(a nreader.Annotation) string {
	text := a.Text
	if text == "" {
		text = a.Comment
	}
	author := r.opts.Author
	if author == "" {
		author = "gotero"
	}
	return fmt.Sprintf("%s, %s: “%s”", author, a.PageLabel, clipText(text, 200))
}
