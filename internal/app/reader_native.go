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
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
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
	ToolbarExtra       func()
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

	outline   []pdfapi.OutlineItem
	annots    []nreader.Annotation
	sel       nreader.Selection
	selView   int
	drag      bool
	dragDownX float32
	dragDownY float32
	dragMoved bool
	from      nreader.Locator
	dragTo    nreader.Locator
	hasDragTo bool
	pen       string
	active    string

	links        linkCache
	linkHover    bool
	hoverPreview hoverPreviewState
	downLink     pdfapi.Link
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
	thumbKeys       []nreader.TileKey
	thumbSel        pageSet
	thumbShown      map[int]int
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

	textEditKey   string
	textEditDraft string
	textEditFocus bool
	textEditShown bool
	textDrag      textDragState
	textCreate    textCreateState
	toolCur       toolCursorState
	lastCursor    style.CursorShape
	markupHover   bool
	downAnnotKey  string
	downAnnotX    float32
	downAnnotY    float32
	annotPopupKey string
	menuHitKey    string
	pendingMarkup map[string]int
	eraserMode    int
	eraserMask    uint8
	eraserMaskSet bool
	ptrX          float32
	ptrY          float32
	ptrSet        bool
	ptrPane       *readerPane
	ptrMods       ui.Modifiers

	tool        int
	sizes       readerToolSizes
	ink         []nreader.Point
	inkAll      [][]nreader.Point
	dragInk     bool
	inkPage     int
	erase       inkEraser
	eraser      eraserCursor
	noteDrag     noteDrag
	imgResize    imageResize
	markupResize markupResize
	imgThumbs    imageThumbs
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
	releaseMemLimit func()
	tr        trCard
	colFocus  colFocusState

	sigOnce     sync.Once
	sigs        *readerSignals
	uiMu        sync.Mutex
	uiCtx       *ui.Context
	pokeQueued  atomic.Pointer[ui.Context]
	tilesQueued atomic.Pointer[ui.Context]
	hoverTextQueued atomic.Pointer[ui.Context]
	wantQueued  atomic.Pointer[ui.Context]
	rawWake     func()
	flushing    bool
	canvasEls   [2]ui.Element
	thumbEls    map[int]ui.Element
	searchEl    ui.Element
	pageBoxEl   ui.Element
	clipboard   func(string)
}

type pageSet map[int]bool

func (p *pageSet) Has(i int) bool { return (*p)[i] }

func (p *pageSet) Add(i int) {
	if *p == nil {
		*p = pageSet{}
	}
	(*p)[i] = true
}

func (p *pageSet) Remove(i int) { delete(*p, i) }

func (p *pageSet) Clear() { *p = nil }

func (p *pageSet) Len() int { return len(*p) }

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
		budget.MemLimitMB = 96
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
		thumbShown:   map[int]int{},
		thumbEls:     map[int]ui.Element{},
		colFocus:     colFocusState{hoverPage: -1, hoverIdx: -1},
	}
	r.rawWake = opts.Wake
	if wake := opts.Wake; wake != nil {
		r.opts.Wake = func() {
			wake()
			r.poke()
		}
	} else {
		r.opts.Wake = r.poke
	}
	r.focusCanvas = true
	if !opts.SharedLimit {
		r.releaseMemLimit = acquireReaderMemLimit(readerMemLimit(budget.MemLimitMB))
	}
	r.cache = nreader.NewCache(r.pool, int64(budget.CacheMB)<<20)
	r.sched = nreader.NewScheduler(doc, r.pool, r.cache, workers)
	r.sched.Notify = r.tilesNotify(opts.Wake)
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
	if opts.App != nil && opts.App.windowPtr() != nil {
		go func() {
			ol, err := doc.Outline(context.Background())
			if err != nil || len(ol) == 0 {
				return
			}
			opts.App.onUI(func() {
				if r.closed {
					return
				}
				r.outline = ol
				r.wp3bBump()
			})
		}()
	} else {
		r.outline, _ = doc.Outline(ctx)
	}
	r.loadAnnotations()
	r.loadToolSizes()
	r.loadCustomThemes()
	r.restoreState()
	r.restoreContext()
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
	nativeColorPickForget(r)
	r.aiStop()
	flushing := r.flushing
	r.flushing = true
	r.commitComment()
	r.flushing = flushing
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
	r.tl.Close()
	r.imgThumbs.setClosed(true)
	r.imgThumbs.wait()
	r.closeHoverPreview()
	if r.doc != nil {
		_ = r.doc.Close()
	}
	if r.releaseMemLimit != nil {
		r.releaseMemLimit()
		r.releaseMemLimit = nil
	}
	if !r.opts.SkipFreeOS {
		debug.FreeOSMemory()
	}
	if r.dispose != nil {
		r.dispose()
		r.dispose = nil
	}
}

func (r *nativeReader) tilesNotify(_ func()) func() {
	return func() {
		r.tilesReady()
	}
}

func (r *nativeReader) view() {
	r.viewWith(true)
}

func (r *nativeReader) toolbarOnlyView() {
	r.sig()
	r.toolbar()
}

func (r *nativeReader) bodyOnlyView() {
	r.viewWith(false)
}

func (r *nativeReader) viewWith(showToolbar bool) {
	c := ui.Current()
	r.mount(c)
	sg := r.sig()
	r.hoverPreviewSig()
	r.suspended = false
	r.clipboard = c.Clipboard().SetText
	r.syncPane()
	if a := r.opts.App; a != nil && a.st != nil {
		a.useTheme()
	} else {
		c.SetThemes(readerStyledTheme(nil, ui.LightTheme()), readerStyledTheme(nil, ui.DarkTheme()))
	}
	ui.Watch(func() bool { return c.Theme().Dark }, func(dark, _ bool) {
		r.syncPageTheme(dark)
		r.changed()
	})
	r.shortcuts()
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(style.Palette.Background))
	root.ObserveInput(func(ui.InputEvent) { r.poke() })
	root.Children(func() {
		if showToolbar {
			r.toolbar()
			ui.Divider()
		}
		ui.Row().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
			ui.Show(sg.sideOpen.Get, func() {
				r.sidebar()
				ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
			})
			r.readingColumn()
			ui.Show(sg.ctxOpen.Get, func() {
				ui.Box().Style(style.Width(1), style.Background(style.Palette.Border))
				r.contextPane()
			})
		})
		r.statusbar()
		r.annotColorPicker()
		r.annotDeleteConfirm()
		r.pageLabelDialog()
		r.pageDeleteConfirm()
		r.outlineEditDialog()
		r.translationCard()
	})
	ui.OnCleanup(func() {
		r.suspended = true
		r.hideHoverPreview()
		r.canvasEls = [2]ui.Element{}
		clear(r.thumbEls)
		clear(r.thumbShown)
	})
}

func (r *nativeReader) outlineList() {
	sg := r.sig()
	ui.Show(func() bool {
		sg.rev.Get()
		return len(r.outline) == 0
	}, func() {
		ui.Text("这份文档没有目录").Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
		if !r.opts.ReadOnly {
			ui.Button("生成目录").OnClick(func() {
				r.openOutlineEdit(1)
				r.changed()
			})
		}
	}, func() {
		ui.For(func() []outlineRow {
			sg.rev.Get()
			items := r.visibleOutline()
			rows := make([]outlineRow, len(items))
			for i, item := range items {
				rows[i] = outlineRow{i, item}
			}
			return rows
		}, func(o outlineRow) int { return o.i }, func(o outlineRow) {
			item := o.item
			ui.Box().Style(style.Padding(spaceTight, spaceGroup, spaceTight, spaceGroup+float32(item.Depth)*spacePair), style.Radius(5)).Focusable().Label(item.Title).
				OnClick(func() {
					r.jumpToRecorded(item.Page)
					r.changed()
				}).
				Children(func() {
					ui.Text(item.Title).Style(style.FontSize(12), style.SingleLine(true))
				})
		})
	})
}

type outlineRow struct {
	i    int
	item pdfapi.OutlineItem
}

func (r *nativeReader) onPane(pane *readerPane, fn func()) {
	r.usePane(pane)
	defer r.syncPane()
	fn()
}

func (r *nativeReader) canvas(pane *readerPane) {
	sg := r.sig()
	idx := 0
	label := "阅读区"
	if pane == r.panes[1] {
		idx = 1
		label = "阅读区（副）"
	}
	ui.Box().Style(
		style.Grow(1), style.Width(style.Fill), style.Height(style.Fill),
		style.Dynamic(func() style.Attr { return style.Cursor(sg.cursor.Get()) }),
	).Children(func() {
		r.canvasInner(pane, idx, label)
	})
}

func (r *nativeReader) canvasInner(pane *readerPane, idx int, label string) {
	sg := r.sig()
	box := ui.Box().Style(
		style.Grow(1), style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip),
		style.Background(style.Palette.Background),
	).Focusable().FocusRing(false).Label(label)
	r.canvasEls[idx] = box
	ui.OnCleanup(func() {
		if r.canvasEls[idx] == box {
			r.canvasEls[idx] = ui.Element{}
		}
	})
	size := box.Size()
	ui.Watch(size.Get, func(sz, _ ui.Size) {
		if sz.Width <= 0 || sz.Height <= 0 {
			return
		}
		r.onPane(pane, func() { r.viewport(sz.Width, sz.Height) })
		if r.pendingFind != "" && r.layout != nil {
			q := r.pendingFind
			r.pendingFind = ""
			r.query = q
			r.runSearch()
		}
		r.changed()
	})
	box.Draw(func(p *ui.Painter, rect ui.Rect) {
		if idx == 0 {
			r.frame++
			r.freeRetired()
		}
		r.syncPageTheme(p.Theme().Dark)
		r.onPane(pane, func() {
			p.Clip(rect, 0, func() { r.drawPages(p, rect) })
		})
		r.evict()
	})
	box.OnPointer(func(ev ui.PointerEvent) {
		r.onPane(pane, func() {
			switch ev.Kind {
			case ui.PointerPress:
				r.activatePane(pane)
				r.usePane(pane)
				r.ptrMods = ev.Mods
				r.pointerDown(ev.X, ev.Y, ev.Button)
				r.ptrMods = 0
				r.changed()
			case ui.PointerMove:
				dirty := r.pointerMove(ev.X, ev.Y)
				r.afterPointerMove(dirty)
			case ui.PointerRelease:
				r.pointerUp(ev.X, ev.Y)
				r.changed()
			case ui.PointerCancel:
				r.colFocus.down = false
				r.cancelGesture()
				r.changed()
			}
		})
	})
	box.OnPointerMove(func(x, y float32) {
		r.onPane(pane, func() {
			dirty := r.pointerMove(x, y)
			r.afterPointerMove(dirty)
		})
	})
	box.OnHover(func(in bool) {
		if in {
			return
		}
		visualDirty := false
		if pane.barDrag == barAxisNone && pane.barHover != barAxisNone {
			pane.barHover = barAxisNone
			visualDirty = true
		}
		if r.paneActive(pane) && !r.erase.active && !r.dragInk {
			if r.eraser.on || (r.hasToolOverlayCursor() && r.toolCur.on) || r.colFocus.hoverOn {
				visualDirty = true
			}
			r.ptrSet = false
			r.clearHoverCursors()
			r.clearColFocusHover()
			r.hideHoverPreview()
		}
		r.onPane(pane, func() {
			r.lastCursor = r.canvasCursor()
			r.afterPointerMove(visualDirty)
		})
	})
	box.OnScroll(func(ev ui.ScrollEvent) bool {
		took := false
		r.onPane(pane, func() {
			prevPage := r.currentPage()
			prevScroll, prevScrollX, prevZoom := r.scroll, r.scrollX, r.zoom
			took = r.wheel(ev)
			if r.scroll != prevScroll || r.scrollX != prevScrollX || r.zoom != prevZoom {
				if r.zoom != prevZoom {
					r.movedScroll(-1)
				} else {
					r.movedScroll(prevPage)
				}
			}
		})
		return took
	})
	box.OnPinch(func(pn ui.Pinch) {
		r.onPane(pane, func() {
			r.zoomBy(pn.Scale, pn.X, pn.Y)
			r.moved()
		})
	})
	box.OnKey(func(ev ui.KeyEvent) bool {
		took := false
		r.onPane(pane, func() {
			if ev.Key == ui.KeyEscape && r.DismissHoverPreview() {
				took = true
				r.changed()
				return
			}
			prevScroll, prevScrollX := r.scroll, r.scrollX
			took = r.handleKey(ev)
			if r.scroll != prevScroll || r.scrollX != prevScrollX {
				r.hideHoverPreview()
			}
			if took {
				r.changed()
			}
		})
		return took
	})
	box.PopoverMenu(func(m *ui.Menu) {
		r.onPane(pane, func() { r.canvasMenu(m) })
	})
	box.OnMenuPress(func(at ui.Point) {
		x, y, ok := box.WindowToLocal(at.X, at.Y)
		if !ok {
			return
		}
		r.onPane(pane, func() { r.ptrX, r.ptrY, r.ptrSet, r.ptrPane = x, y, true, pane })
	})
	if idx == 0 {
		if r.focusCanvas {
			r.focusCanvas = false
			box.AutoFocus()
		}
		box.OnShortcut(ui.Cmd, ui.KeyC, func() {
			if r.sel.Empty() {
				return
			}
			r.clipboard(r.sel.Text)
			r.setStatus(fmt.Sprintf("已复制 %d 字", len([]rune(r.sel.Text))))
		})
		box.OnShortcut(ui.Cmd, ui.KeyPageDown, func() {
			r.turnPage(1)
			r.changed()
		})
		box.OnShortcut(ui.Cmd, ui.KeyPageUp, func() {
			r.turnPage(-1)
			r.changed()
		})
	}
	box.Children(func() {
		ui.Show(func() bool {
			sg.rev.Get()
			return r.paneActive(pane)
		}, func() {
			r.toolSizeOverlay()
			r.textAnnotEditor()
			r.annotPopup()
		})
		r.hoverPreviewCard(pane)
		ui.Show(func() bool {
			sg.rev.Get()
			return r.selectionPane() == pane
		}, func() {
			r.selectionPopup()
		})
	})
}

func (r *nativeReader) viewport(w, h float32) {
	r.viewW, r.viewH = w, h
	if r.pending != nil {
		r.applyPending(w)
	}
	r.relayout(w)
	if r.openPage > 0 {
		r.jumpTo(r.openPage)
		r.openPage = 0
	}
	r.clampScroll()
}

func (r *nativeReader) allWants() []nreader.Request {
	var want []nreader.Request
	for _, pane := range r.panes {
		want = append(want, pane.want...)
	}
	r.wants = r.wants[:0]
	r.thumbKeys = r.thumbKeys[:0]
	if r.layout != nil {
		for page := range r.thumbShown {
			if page >= 0 && page < len(r.layout.Pages) {
				r.wants = append(r.wants, r.thumbRequest(page))
			}
		}
	}
	for _, t := range r.wants {
		r.thumbKeys = append(r.thumbKeys, t.Key())
		if e := r.bmps[t.Key()]; e == nil || e.stale {
			want = append(want, t)
		}
	}
	return want
}

func (r *nativeReader) drawPages(p *ui.Painter, rect ui.Rect) {
	r.pump()
	r.canvasX, r.canvasY = rect.X, rect.Y
	r.ratio = p.Scale()
	if r.ratio <= 0 {
		r.ratio = 1
	}
	r.viewport(rect.W, rect.H)
	if r.opts.App != nil {
		ts := r.opts.App.tabs()
		ts.lastViewW, ts.lastViewH, ts.lastRatio = rect.W, rect.H, r.ratio
	}
	vis := r.visiblePages(rect.H)
	r.want = r.want[:0]
	visTiles := make([][]nreader.Request, len(vis))
	cur := r.currentPage()
	var pref []nreader.Request
	for vi, i := range vis {
		tiles := r.pageTiles(i)
		visTiles[vi] = tiles
		onscreen := false
		if r.layout != nil && i >= 0 && i < len(r.layout.Pages) {
			box := r.layout.Pages[i]
			y0 := box.Y - r.scroll
			onscreen = y0 <= rect.H && y0+box.H >= 0
		}
		for _, t := range tiles {
			if e := r.bmps[t.Key()]; e == nil || e.stale {
				if i == cur {
					r.want = append([]nreader.Request{t}, r.want...)
				} else if onscreen {
					r.want = append(r.want, t)
				} else {
					pref = append(pref, t)
				}
			}
		}
	}
	r.want = append(r.want, pref...)
	r.sched.Want(r.allWants())
	p.Fill(rect, r.themeBackground(), 0)
	if r.layout == nil {
		return
	}
	for vi, i := range vis {
		box := r.layout.Pages[i]
		dst := ui.Rect{X: rect.X + box.X - r.scrollX, Y: rect.Y + box.Y - r.scroll, W: box.W, H: box.H}
		if dst.Y > rect.Y+rect.H || dst.Y+dst.H < rect.Y {
			continue
		}
		tiles := visTiles[vi]
		p.Fill(dst, pageBG(r), 1)
		if r.missing(tiles) {
			stand := r.stand(i, tiles[0].Scale)
			for _, k := range stand {
				r.drawKey(p, k, dst)
			}
			if len(stand) == 0 {
				p.Text(p.ShapeText(fmt.Sprint(i+1), style.FontSize(12), 0), dst.X+12, dst.Y+12, style.RGBA(150, 150, 150, 1))
			}
		}
		for _, t := range tiles {
			r.drawKey(p, t.Key(), dst)
		}
		border := style.RGBA(0, 0, 0, 0.12)
		if r.darkPage() {
			border = style.RGBA(255, 255, 255, 0.07)
		}
		p.Border(dst, border, 1, 1)
		r.drawOverlays(p, i, dst, box)
	}
	r.drawScrollbars(p, rect)
}

func (r *nativeReader) drawDashedRect(p *ui.Painter, dr ui.Rect, col style.Color, w float32) {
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

func noteBadgeRect(dr ui.Rect) ui.Rect {
	const size = 14
	return ui.Rect{X: dr.X + (dr.W-size)/2, Y: dr.Y + (dr.H-size)/2, W: size, H: size}
}

func (r *nativeReader) drawOverlays(p *ui.Painter, page int, dst ui.Rect, box nreader.PageBox) {
	r.drawColFocusOverlay(p, page, dst, box)
	eraseCol := style.RGBA(220, 38, 38, 0.85)
	selected := r.selectedMembers()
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
			if selected[a.Key] {
				r.strokeInkSelection(p, box, dst, a, col)
			}
			continue
		}
		if a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline {
			_, pending := r.pendingMarkup[a.Key]
			resizing := r.markupResize.active && r.markupResize.key == a.Key
			if !selected[a.Key] && !erasing && !pending && !resizing {
				continue
			}
			drawRects := nreader.MergeLineRects(a.Rects)
			if resizing && len(r.markupResize.rects) > 0 {
				drawRects = nreader.MergeLineRects(r.markupResize.rects)
			}
			for _, rr := range drawRects {
				dr := r.uiRect(box, dst, rr)
				if pending || (resizing && r.markupResize.moved) {
					if a.Type == nreader.TypeHighlight {
						r.drawHighlightFill(p, dr, col, 0)
					} else if !selected[a.Key] {
						uh := max(float32(1.5), 1.5*r.layout.Zoom)
						p.Fill(ui.Rect{X: dr.X, Y: dr.Y + dr.H - uh, W: dr.W, H: uh}, col, 0)
					}
				}
				if erasing {
					p.Fill(dr, style.RGBA(255, 255, 255, 0.55), 0)
					r.drawDashedRect(p, dr, eraseCol, 1.2)
				} else if selected[a.Key] {
					if a.Type == nreader.TypeUnderline {
						ax, ay := r.layout.DisplayPoint(box, rr.X0, rr.Y1)
						bx, by := r.layout.DisplayPoint(box, rr.X1, rr.Y1)
						w := nreader.UnderlineThickness(rr, r.layout.Zoom)
						p.Line(dst.X+ax, dst.Y+ay, dst.X+bx, dst.Y+by, w+3, col.Alpha(0.32))
						p.Line(dst.X+ax, dst.Y+ay, dst.X+bx, dst.Y+by, w, col)
					} else {
						p.Border(dr, col, 1.2, 1)
					}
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
		drawCol := col
		if erasing {
			drawCol = col.Alpha(0.3)
		}
		for _, rr := range rects {
			dr := r.uiRect(box, dst, rr)
			if a.Type == nreader.TypeText {
				draw := func() {
					if r.textEditKey != a.Key {
						r.drawTextAnnot(p, dst, box, a, rr, drawCol)
					}
					if erasing {
						r.drawDashedRect(p, dr, eraseCol, 1.2)
					} else if selected[a.Key] && r.textEditKey != a.Key {
						p.Border(dr, col, 1.2, 1)
						if a.Key == r.active && r.editable(a) {
							r.drawTextHandles(p, dr, col)
							r.drawTextRotateHandle(p, dr, col)
						}
					}
				}
				if a.Rotation != 0 {
					p.Transform(ui.Rotation(a.Rotation).Around(dr.X+dr.W/2, dr.Y+dr.H/2), draw)
				} else {
					draw()
				}
				continue
			}
			if a.Type == nreader.TypeNote {
				badge := noteBadgeRect(dr)
				p.Fill(badge, drawCol, 3)
				if erasing {
					r.drawDashedRect(p, dr, eraseCol, 1.2)
				} else if selected[a.Key] {
					p.Border(ui.Rect{X: badge.X - 2, Y: badge.Y - 2, W: badge.W + 4, H: badge.H + 4}, col, 1.5, 4.5)
				}
				continue
			}
			switch a.Type {
			case nreader.TypeImage:
				p.Border(dr, drawCol, 1.5, 1)
			}
			if erasing {
				r.drawDashedRect(p, dr, eraseCol, 1.2)
			} else if selected[a.Key] {
				p.Border(dr, col, 1.2, 1)
			}
		}
	}
	if len(r.ink) > 1 && r.dragInk {
		r.drawPath(p, box, dst, r.ink, inkZoomStrokeWidth(r.inkWidthDefault(), r.layout.Zoom), r.annotationColor(r.pen))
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
				p.Fill(r.uiRect(box, dst, rr), style.RGBA(60, 130, 246, 0.28), 0)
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
			p.Fill(sq, style.RGBA(255, 255, 255, 1), 1)
			p.Border(sq, style.RGBA(60, 130, 246, 1), 1, 1)
		}
	}
	r.drawMarkupHandles(p, page, dst, box)
	r.drawToolCursor(p, page, dst, box)
	for _, i := range r.pageHits(page) {
		col := style.RGBA(255, 190, 0, 0.3)
		if i == r.hitIdx {
			col = style.RGBA(255, 190, 0, 0.45)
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
	if r.cache != nil {
		r.cache.Drop(func(k nreader.TileKey) bool { return k.Page != page })
	}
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

func (r *nativeReader) drawPath(p *ui.Painter, box nreader.PageBox, dst ui.Rect, pts []nreader.Point, w float32, col style.Color) {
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

		wantScale := r.zoom * r.ratio
		for k, e := range r.bmps {
			if keep[k] {
				continue
			}
			if k.Theme != r.themeID || k.Rotate != r.rotate {
				r.dropBitmap(k)
				continue
			}
			if r.isThumbKey(k) {
				continue
			}
			if wantScale > 0 && k.Scale != wantScale {
				r.dropBitmap(k)
				continue
			}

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

func (r *nativeReader) pump() (pageChanged, thumbChanged bool) {
	for {
		select {
		case res, ok := <-r.sched.Results():
			if !ok {
				return pageChanged, thumbChanged
			}
			p, th := r.apply(res)
			pageChanged = pageChanged || p
			thumbChanged = thumbChanged || th
		default:
			return pageChanged, thumbChanged
		}
	}
}

func (r *nativeReader) apply(res nreader.Result) (pageChanged, thumbChanged bool) {
	if res.Err != nil {
		if errors.Is(res.Err, context.Canceled) {
			return false, false
		}
		r.status = "渲染失败：" + res.Err.Error()
		return false, false
	}
	if res.Img == nil {
		return false, false
	}
	key := res.Req.Key()
	img := res.Img
	if res.Cached {
		img = r.cache.Take(key)
		if img == nil {
			return false, false
		}
	}
	if len(r.annots) > 0 {
		if size, err := r.doc.Size(res.Req.Page); err == nil {
			annots := r.annots
			if r.markupResize.active && r.markupResize.moved && r.markupResize.page == res.Req.Page {
				annots = make([]nreader.Annotation, 0, len(r.annots))
				for _, a := range r.annots {
					if a.Key != r.markupResize.key {
						annots = append(annots, a)
					}
				}
			}
			shifted := *img
			shifted.Rect = img.Rect.Add(image.Pt(res.Req.X, res.Req.Y))
			nreader.MultiplyMarkup(&shifted, res.Req.Page, size, res.Req.Rotate, res.Req.Scale, annots, res.Req.ThemeDef)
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
	if r.isThumbKey(key) {
		return false, true
	}
	return true, false
}

func (r *nativeReader) pageRequest(page int) nreader.Request {
	box := r.layout.Pages[page]
	w := int(box.W*r.ratio + 0.5)
	h := int(box.H*r.ratio + 0.5)
	return nreader.Request{Page: page, Scale: r.zoom * r.ratio, Rotate: r.rotate, SkipMarkup: true, W: max(1, w), H: max(1, h), Theme: r.themeID, ThemeDef: r.pageTheme}
}

func (r *nativeReader) thumbRequest(page int) nreader.Request {
	box := r.layout.Pages[page]
	size := pdfapi.ContentSize(box.Points, box.Rotate)
	w := int(110 * r.ratio)
	h := int(110 * size.H / size.W * r.ratio)
	return nreader.Request{Page: page, Scale: float32(w) / size.W, Rotate: r.rotate, SkipMarkup: true, W: max(1, w), H: max(1, h), Theme: r.themeID, ThemeDef: r.pageTheme}
}

func (r *nativeReader) isThumbKey(k nreader.TileKey) bool {
	return r.layout != nil && k.Page >= 0 && k.Page < len(r.layout.Pages) && k == r.thumbRequest(k.Page).Key()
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
	var fx, fy, gapY float32
	var gapKind int
	if l := r.layout; l != nil && len(l.Pages) > 0 && (anchored || r.scroll > 0 || r.scrollX > 0) {
		page = l.PageAtPoint(r.scrollX+ax, r.scroll+ay)
		b := l.Pages[page]
		if b.W > 0 {
			fx = (r.scrollX + ax - b.X) / b.W
		}
		anchorY := r.scroll + ay
		switch {
		case anchorY < b.Y:
			gapKind, gapY = -1, anchorY-b.Y
		case anchorY > b.Y+b.H:
			gapKind, gapY = 1, anchorY-(b.Y+b.H)
		case b.H > 0:
			fy = (anchorY - b.Y) / b.H
		}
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
		switch gapKind {
		case -1:
			r.scroll = b.Y + gapY - ay
		case 1:
			r.scroll = b.Y + b.H + gapY - ay
		default:
			r.scroll = b.Y + fy*b.H - ay
		}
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
	if r == nil || r.readerPane == nil || r.layout == nil || len(r.layout.Pages) == 0 {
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

func (r *nativeReader) prewarmInitialPage(w, h, ratio float32) {
	if r == nil || r.sched == nil || w <= 0 || h <= 0 || ratio <= 0 {
		return
	}
	r.ratio = ratio
	r.viewport(w, h)
	if r.layout == nil {
		return
	}
	r.kickPageRender(r.currentPage())
}

func (r *nativeReader) kickPageRender(page int) {
	if r == nil || r.sched == nil || r.layout == nil || r.ratio <= 0 || page < 0 || page >= r.pages {
		return
	}
	tiles := r.pageTiles(page)
	wants := make([]nreader.Request, 0, len(tiles))
	for _, t := range tiles {
		if e := r.bmps[t.Key()]; e == nil || e.stale {
			wants = append(wants, t)
		}
	}
	if len(wants) == 0 {
		return
	}
	r.want = append(r.want[:0], wants...)
	r.sched.Want(r.allWants())
}

func (r *nativeReader) jumpTo(page int) {
	if r.layout == nil || page < 0 || page >= r.pages {
		return
	}
	r.hideHoverPreview()
	if r.layout.Scroll == nreader.ScrollHorizontal {
		r.scrollX = r.layout.ScrollXForPage(page)
	} else {
		r.scroll = r.layout.ScrollForPage(page, r.viewH)
	}
	r.kickPageRender(page)
}

func (r *nativeReader) zoomBy(f, x, y float32) {
	r.hideHoverPreview()
	r.fit = false
	r.zoom = clampF(r.zoom*f, nreader.MinZoom, nreader.MaxZoom)
	r.anchorX, r.anchorY, r.anchored = x, y, true
	r.relayout(r.viewW)
}

func clampF(v, lo, hi float32) float32 {
	if math.IsNaN(float64(v)) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (r *nativeReader) wheel(ev ui.ScrollEvent) bool {
	r.ptrX, r.ptrY, r.ptrSet = ev.X, ev.Y, true
	r.ptrPane = r.readerPane
	dx, dy := ev.Distance()
	if math.IsNaN(float64(dx)) || math.IsInf(float64(dx), 0) {
		dx = 0
	}
	if math.IsNaN(float64(dy)) || math.IsInf(float64(dy), 0) {
		dy = 0
	}
	if dx == 0 && dy == 0 {
		return true
	}
	r.hideHoverPreview()
	if ev.Mods&ui.Cmd != 0 {
		if dy < 0 {
			r.zoomBy(1.1, ev.X, ev.Y)
		} else if dy > 0 {
			r.zoomBy(1/1.1, ev.X, ev.Y)
		}
		return true
	}
	if r.layout == nil {
		return false
	}
	if r.scrollMode == nreader.ScrollHorizontal {
		r.scrollX += dy + dx
	} else {
		r.scroll += dy
		r.scrollX += dx
	}
	r.clampScroll()
	return true
}

func (r *nativeReader) pointerDown(x, y float32, button int) bool {
	r.ptrX, r.ptrY, r.ptrSet = x, y, true
	r.ptrPane = r.readerPane
	r.hasDown = false
	r.downAnnotKey = ""
	r.colFocus.down = false
	hadFocusBlock := r.annotPopupKey != "" || !r.sel.Empty() || len(r.selectedKeys()) > 0
	if button == 0 && r.textEditKey != "" && !r.overTextEditor(x, y) {
		r.finishTextEdit()
		return true
	}
	if button == 1 && !r.overPopup(x, y) && !r.overAnnotPopup(x, y) && !r.overSizeOverlay(x, y) && !r.overHoverPreview(x, y) {
		_, hit := r.menuAnnot()
		return hit
	}
	if button != 0 || r.layout == nil || r.overPopup(x, y) || r.overAnnotPopup(x, y) || r.overSizeOverlay(x, y) || r.overHoverPreview(x, y) {
		return false
	}
	r.annotPopupKey = ""
	if r.scrollbarPointerDown(x, y) {
		return true
	}
	r.barHover = barAxisNone
	if r.hand {
		r.handDrag = true
		r.handX, r.handY = x, y
		return true
	}
	if r.linkClickable() {
		if link, ok := r.linkAt(x, y); ok {
			r.downLink = link
			r.downX, r.downY = x, y
			r.hasDown = true
		}
	}
	if r.tool == toolInk {
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.dragInk = true
			r.inkPage = page
			r.ink = []nreader.Point{pt}
			return true
		}
		return false
	}
	if r.tool == toolEraser {
		r.trackEraser(x, y)
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.eraserStart(page, pt)
			return true
		}
		return false
	}
	if r.tool == toolImage {
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.imgSel = true
			r.imgPage = page
			r.imgFrom = pt
			r.imgRect = pdfapi.Rect{X0: pt.X, Y0: pt.Y, X1: pt.X, Y1: pt.Y}
			return true
		}
		return false
	}
	if r.tool == toolNote {
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.addNoteAt(page, pt)
			return true
		}
		return false
	}
	if r.tool == toolText {
		if page, pt, ok := r.pagePoint(x, y); ok {
			return r.textCreateStart(page, pt)
		}
		return false
	}
	if annotToggleMod(r.ptrMods) {
		if page, pt, ok := r.pagePoint(x, y); ok {
			if a, hit := r.annotAt(page, pt); hit {
				r.toggleAnnot(a.Key)
				r.sel = nreader.Selection{}
				r.revealAnnotCard(a.Key, true)
				return true
			}
		}
	}
	if a, h, ok := r.imageHandleHit(x, y); ok {
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.imageResizeStart(a, h, page, pt)
			return true
		}
	}
	if a, edge, ok := r.markupHandleHit(x, y); ok {
		r.markupResizeStart(a, edge, x, y)
		return true
	}
	if a, hit := r.textRotateHandleHit(x, y); hit {
		r.textDragStart(a, a.Page, r.textPagePointOn(a.Page, x, y), x, y)
		return true
	}
	if a, hit := r.textResizeHandleHit(x, y); hit {
		r.textDragStart(a, a.Page, r.textPagePointOn(a.Page, x, y), x, y)
		return true
	}
	if page, pt, ok := r.pagePoint(x, y); ok {
		if a, hit := r.textAt(page, pt); hit {
			if a.Key == r.textEditKey {
				return false
			}
			if !r.textDragStart(a, page, pt, x, y) {
				r.selectSingleAnnot(a.Key)
				r.sel = nreader.Selection{}
			}
			r.revealAnnotCard(a.Key, true)
			return true
		}
	}
	if page, pt, ok := r.pagePoint(x, y); ok {
		if a, hit := r.inkAt(page, pt); hit {
			r.selectOnCanvas(a.Key)
			return true
		}
	}
	if page, pt, ok := r.pagePoint(x, y); ok {
		if a, hit := noteAt(r.annots, page, pt); hit {
			r.selectOnCanvas(a.Key)
			r.annotPopupKey = a.Key
			r.noteDragStart(a, pt)
			return true
		}
	}
	if page, pt, ok := r.pagePoint(x, y); ok {
		if a, hit := imageAt(r.annots, page, pt); hit {
			r.selectOnCanvas(a.Key)
			return true
		}
	}
	if r.tool == toolSelect {
		if page, pt, ok := r.pagePoint(x, y); ok {
			if a, hit := markupAt(r.annots, page, pt, r.underlineHitPadPt()); hit {
				r.downAnnotKey = a.Key
				r.downAnnotX, r.downAnnotY = x, y
			}
		}
	}
	if r.tool == toolSelect && !r.hand && !hadFocusBlock && r.downAnnotKey == "" && (r.colFocus.active || r.clickZoomsColumn()) {
		r.colFocus.down = true
		r.colFocus.downX, r.colFocus.downY = x, y
	}
	if loc, ok := r.hitTest(x, y); ok {
		r.drag = true
		r.dragDownX, r.dragDownY = x, y
		r.dragMoved = false
		r.selView = r.activeIndex()
		r.from = loc
		r.dragTo = loc
		r.hasDragTo = true
		r.sel = nreader.Selection{}
		r.clearAnnotSelection()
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
	if page, pt, ok := r.pagePoint(x, y); ok {
		if a, hit := markupAt(r.annots, page, pt, r.underlineHitPadPt()); hit {
			r.selectMarkup(a)
			return true
		}
	}
	r.clearAnnotSelection()
	return false
}

func (r *nativeReader) pointerMove(x, y float32) bool {
	r.ptrX, r.ptrY, r.ptrSet = x, y, true
	r.ptrPane = r.readerPane
	r.hoverPreview.suppressed = false
	if r.barDrag != barAxisNone {
		return r.scrollbarPointerMove(x, y)
	}
	if r.handDrag {
		r.scrollX -= x - r.handX
		r.scroll -= y - r.handY
		r.handX, r.handY = x, y
		r.clampScroll()
		return true
	}
	if r.dragInk {
		r.trackToolCursor(x, y)
		if _, pt, ok := r.pagePoint(x, y); ok {
			r.ink = append(r.ink, pt)
		}
		return true
	}
	if r.erase.active {
		r.trackEraser(x, y)
		if page, pt, ok := r.pagePoint(x, y); ok {
			r.eraserMove(page, pt)
		}
		return true
	}
	if r.imgSel {
		if _, pt, ok := r.pagePoint(x, y); ok {
			r.imgRect = pdfapi.Rect{X0: min(r.imgFrom.X, pt.X), Y0: min(r.imgFrom.Y, pt.Y), X1: max(r.imgFrom.X, pt.X), Y1: max(r.imgFrom.Y, pt.Y)}
		}
		return true
	}
	if r.textCreate.active {
		r.textCreateMove(x, y)
		return true
	}
	if r.textDrag.active {
		r.textDragMove(x, y)
		return true
	}
	if r.noteDrag.active {
		if page, pt, ok := r.pagePoint(x, y); ok && page == r.noteDrag.page {
			r.noteDragMove(pt)
		}
		return true
	}
	if r.imgResize.active {
		if page, pt, ok := r.pagePoint(x, y); ok && page == r.imgResize.page {
			r.imageResizeMove(pt)
		}
		return true
	}
	if r.markupResize.active {
		r.markupResizeMove(x, y)
		return true
	}
	if !r.drag || r.layout == nil {
		return r.refreshHover(x, y)
	}
	if !r.dragMoved && math.Hypot(float64(x-r.dragDownX), float64(y-r.dragDownY)) > gestureSlopPx {
		r.dragMoved = true
	}
	if loc, ok := r.hitTest(x, y); ok && r.tl != nil {
		if r.hasDragTo && loc == r.dragTo {
			return false
		}
		r.dragTo = loc
		r.hasDragTo = true
		if sel, err := r.tl.Select(context.Background(), r.from, loc); err == nil {
			r.sel = sel
		}
		return true
	}
	return false
}

func (r *nativeReader) pointerUp(x, y float32) bool {
	colClick := r.colFocus.down && math.Hypot(float64(x-r.colFocus.downX), float64(y-r.colFocus.downY)) <= gestureSlopPx
	r.colFocus.down = false
	if r.barDrag != barAxisNone {
		r.barDrag = barAxisNone
		r.barHover, _ = r.scrollbarAxisAt(x, y)
		return true
	}
	if r.hasDown {
		r.hasDown = false
		if dx, dy := x-r.downX, y-r.downY; dx < 3 && dx > -3 && dy < 3 && dy > -3 {
			r.downAnnotKey = ""
			r.drag = false
			r.sel = nreader.Selection{}
			r.clearAnnotSelection()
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
	if r.markupResize.active {
		r.markupResizeCommit()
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
		if math.Hypot(float64(x-r.downAnnotX), float64(y-r.downAnnotY)) <= gestureSlopPx {
			r.drag = false
			r.dragMoved = false
			r.selectOnCanvas(key)
			r.annotPopupKey = key
			return true
		}
	}
	if r.drag {
		r.drag = false
		r.hasDragTo = false
		moved := r.dragMoved || math.Hypot(float64(x-r.dragDownX), float64(y-r.dragDownY)) > gestureSlopPx
		r.dragMoved = false
		if !moved {
			if page, pt, ok := r.pagePoint(x, y); ok {
				if a, hit := markupAt(r.annots, page, pt, r.underlineHitPadPt()); hit {
					r.selectMarkup(a)
					return true
				}
			}
			if colClick && r.sel.Empty() && r.handleColFocusClick(x, y) {
				return true
			}
		}
		if !r.sel.Empty() {
			if r.tool == toolHighlight || r.tool == toolUnderline {
				kind := nreader.TypeHighlight
				if r.tool == toolUnderline {
					kind = nreader.TypeUnderline
				}
				r.addAnnotation(kind)
				r.sel = nreader.Selection{}
			}
		} else if r.tool == toolSelect || r.tool == toolHighlight || r.tool == toolUnderline {
			if page, pt, ok := r.pagePoint(x, y); ok {
				if a, hit := markupAt(r.annots, page, pt, r.underlineHitPadPt()); hit {
					r.selectMarkup(a)
				}
			}
		}
		return true
	}
	if colClick && r.colFocus.active && r.sel.Empty() && r.handleColFocusClick(x, y) {
		return true
	}
	return false
}

func (r *nativeReader) underlineHitPadPt() float32 {
	const padPx = 6
	if r.layout == nil || r.layout.Zoom <= 0 {
		return padPx
	}
	return max(float32(4), padPx/r.layout.Zoom)
}

func (r *nativeReader) selectMarkup(a nreader.Annotation) {
	r.selectOnCanvas(a.Key)
}

func markupAt(annots []nreader.Annotation, page int, pt nreader.Point, underlinePad float32) (nreader.Annotation, bool) {

	for i := len(annots) - 1; i >= 0; i-- {
		a := annots[i]
		if a.Page != page || (a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline) || len(a.Rects) == 0 {
			continue
		}
		for _, rr := range nreader.MergeLineRects(a.Rects) {
			if pt.X >= rr.X0 && pt.X <= rr.X1 && pt.Y >= rr.Y0 && pt.Y <= rr.Y1 {
				return a, true
			}
		}
	}

	if underlinePad <= 0 {
		return nreader.Annotation{}, false
	}
	var best nreader.Annotation
	bestDist := underlinePad + 1
	found := false
	for i := len(annots) - 1; i >= 0; i-- {
		a := annots[i]
		if a.Page != page || a.Type != nreader.TypeUnderline || len(a.Rects) == 0 {
			continue
		}
		for _, rr := range nreader.MergeLineRects(a.Rects) {
			if pt.X < rr.X0-underlinePad || pt.X > rr.X1+underlinePad {
				continue
			}
			dy := float32(math.Abs(float64(pt.Y - rr.Y1)))
			if dy <= underlinePad && dy < bestDist {
				best = a
				bestDist = dy
				found = true
			}
		}
	}
	return best, found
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
