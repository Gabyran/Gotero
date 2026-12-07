//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/bilingual"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
	"gotero/internal/pdf2zh"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

const (
	prefBiOn          = "bilingual.on"
	prefBiFrom        = "bilingual.from"
	prefBiTo          = "bilingual.to"
	prefBiModel       = "bilingual.model"
	prefBiConcurrency = "bilingual.concurrency"
	prefBiSkipRefs    = "bilingual.skipRefs"
	prefBiWholeTables = "bilingual.wholeTables"
	prefBiAutostart   = "bilingual.autostart"
	prefBiStyle       = "bilingual.style"
	prefBiColor       = "bilingual.color"
	prefBiFont        = "bilingual.font"
	prefBiFontSize    = "bilingual.fontSize"
	prefBiLine        = "bilingual.lineHeight"
	prefBiPrompt      = "bilingual.prompt"

	biConcurrencyDef = 6
	biConcurrencyMax = 16
	biFontSizeDef    = 15
	biFontSizeMin    = 11
	biFontSizeMax    = 26
	biCropScale      = 2.5

	biProgressiveThreshold = 24
	biWindowBefore         = 2
	biWindowSize           = 20
	biCropWorkers          = 3
)

type biMode int

const (
	biModePDF biMode = iota
	biModeRead
	biModeDual
)

type biInk struct {
	key  string
	name string
	hex  string
}

var biInks = []biInk{
	{"ink", "墨蓝", "#1d3557"},
	{"teal", "黛青", "#2f5d62"},
	{"pine", "松绿", "#3c6e47"},
	{"ochre", "赭石", "#8a5a2b"},
	{"plum", "紫檀", "#5b3a6b"},
	{"graphite", "石墨", "#3f4450"},
}

var biStyles = []string{"line", "tint", "none"}

var biStyleNames = []string{"左侧细线", "浅底色", "不区分"}

var biLineHeights = []float32{1.45, 1.65, 1.85}

var biLineNames = []string{"紧凑", "适中", "宽松"}

func (a *App) biPref(key, def string) string {
	if a == nil || a.st == nil {
		return def
	}
	return a.st.Pref(key, def)
}

func (a *App) biEnabled() bool { return a.biPref(prefBiOn, "1") != "0" }

func (a *App) biBool(key string, def bool) bool {
	d := "0"
	if def {
		d = "1"
	}
	return a.biPref(key, d) != "0"
}

func (a *App) biTarget() string {
	if v := strings.TrimSpace(a.biPref(prefBiTo, "")); v != "" {
		return v
	}
	if a != nil && a.st != nil {
		return a.trTarget()
	}
	return trDefaultTo
}

func (a *App) biConcurrency() int {
	return clampInt(prefInt(a.biPref(prefBiConcurrency, ""), biConcurrencyDef), 1, biConcurrencyMax)
}

func (a *App) biStyle() string {
	v := a.biPref(prefBiStyle, "tint")
	for _, s := range biStyles {
		if s == v {
			return v
		}
	}
	return "tint"
}

func (a *App) biInk() biInk {
	v := a.biPref(prefBiColor, biInks[0].key)
	for _, k := range biInks {
		if k.key == v {
			return k
		}
	}
	return biInks[0]
}

func (a *App) biLineMode() int {
	return clampInt(prefInt(a.biPref(prefBiLine, ""), 1), 0, len(biLineHeights)-1)
}

func (a *App) biFontSize() float32 {
	return float32(clampInt(prefInt(a.biPref(prefBiFontSize, ""), biFontSizeDef), biFontSizeMin, biFontSizeMax))
}

func (a *App) biSerif() bool { return a.biPref(prefBiFont, "serif") != "sans" }

func (a *App) biStore() bilingual.Store {
	if a == nil || a.dir == "" {
		return bilingual.Store{}
	}
	return bilingual.Store{Dir: filepath.Join(a.dir, "bilingual")}
}

func (a *App) biModelSel() string {
	sel := strings.TrimSpace(a.biPref(prefBiModel, ""))
	if sel == "" {
		sel = a.biPref(aichat.PrefDefault, "")
	}
	return sel
}

func (a *App) biResolve() (aichat.Provider, string, bool) {
	return aichat.Resolve(a.aiProviders(), a.biModelSel())
}

var biTranslateHook func(ctx context.Context, u bilingual.Unit) (string, error)

func (a *App) biTranslator() (bilingual.Translator, string, string, bool) {
	if biTranslateHook != nil {
		return biTranslateHook, "Test", "test-model", true
	}
	p, model, ok := a.biResolve()
	if !ok {
		return nil, "", "", false
	}
	from := a.biPref(prefBiFrom, "auto")
	to := a.biTarget()
	prompt := a.biPref(prefBiPrompt, "")
	fn := func(ctx context.Context, u bilingual.Unit) (string, error) {
		ms := bilingual.Messages(prompt, u, from, to)
		msgs := make([]aichat.Message, len(ms))
		for i, m := range ms {
			msgs[i] = aichat.Message{Role: m.Role, Content: m.Content}
		}
		return aichat.Stream(ctx, nil, p, model, msgs, func(string) {})
	}
	return fn, aiSvcTitle(p), model, true
}

func (a *App) biBatchTranslator() (bilingual.BatchTranslator, bilingual.Translator, string, string, bool) {
	if biTranslateHook != nil {
		return nil, biTranslateHook, "Test", "test-model", true
	}
	p, model, ok := a.biResolve()
	if !ok {
		return nil, nil, "", "", false
	}
	from := a.biPref(prefBiFrom, "auto")
	to := a.biTarget()
	prompt := a.biPref(prefBiPrompt, "")
	stream := func(ctx context.Context, ms []bilingual.Message, onDelta func(string)) (string, error) {
		msgs := make([]aichat.Message, len(ms))
		for i, m := range ms {
			msgs[i] = aichat.Message{Role: m.Role, Content: m.Content}
		}
		return aichat.Stream(ctx, nil, p, model, msgs, onDelta)
	}
	return bilingual.NewBatchTranslator(prompt, from, to, stream), nil, aiSvcTitle(p), model, true
}

func biClassifyErr(err error) (retryable, rateLimited bool) {
	var ae *aichat.Error
	if errors.As(err, &ae) {
		if ae.Status == 429 {
			return true, true
		}
		if ae.Status == 500 || ae.Status == 502 || ae.Status == 503 || ae.Status == 504 || ae.Status == 529 {
			return true, false
		}
	}
	return false, false
}

func biErrText(err error, host string) string {
	if err == nil {
		return ""
	}
	if host == "" {
		host = tr("模型服务")
	}
	var ae *aichat.Error
	if errors.As(err, &ae) {
		if ae.Status == 429 {
			return trf("%s 返回 429，请求发得太快了。", host)
		}
		return biAIErr(ae) + "。"
	}
	if bilingual.IsEmpty(err) {
		return tr("模型没有返回译文。")
	}
	return err.Error()
}

func biErrShort(err error, host string) string {
	if host == "" {
		host = tr("模型服务")
	}
	var ae *aichat.Error
	if errors.As(err, &ae) {
		if ae.Status == 429 {
			return trf("%s 限流了（429）", host)
		}
		return biAIErr(ae)
	}
	if bilingual.IsEmpty(err) {
		return tr("模型没有返回译文")
	}
	return clipText(err.Error(), 40)
}

func biAIErr(ae *aichat.Error) string {
	if ae.Kind == aichat.ErrStatus {
		return trf("服务出错了（%d）", ae.Status)
	}
	return tr(ae.Error())
}

func biIs429(err error) bool {
	var ae *aichat.Error
	return errors.As(err, &ae) && ae.Status == 429
}

type biUnit struct {
	unit  bilingual.Unit
	block int
	kind  pdfreflow.Kind
	title bool
}

type biDoc struct {
	a   *App
	tab *readerTab
	doc pdfapi.Document

	mode    biMode
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	started bool
	ready   bool
	failed  string
	res     pdfreflow.Result
	flowDoc *flowdoc.Doc
	labels  []string

	fullReady  bool
	fullRes    pdfreflow.Result
	fullDoc    *flowdoc.Doc
	fullLabels []string

	cropSem chan struct{}

	syncPage   int
	flow       *flowReader
	restorePos *flowPos
	savedSig   string
	savedAt    time.Time

	blockRB   []int
	blockPage []int
	anchors   map[int][]int
	markers   map[int]int
	tableLbl  map[int]int
	refHead   int
	units     []biUnit
	unitsSig  string

	job      *bilingual.Job
	jobSig   string
	prefSig  string
	vpFirst  int
	vpLast   int
	host     string
	model    string
	noModel  bool
	wasBusy  bool
	finished time.Time

	hoverKey string
	editKey  string
	editText string
	copied   string
}

func (a *App) biDocFor(tab *readerTab) *biDoc {
	if tab.bi == nil {
		ctx, cancel := context.WithCancel(context.Background())
		d := &biDoc{
			a:       a,
			tab:     tab,
			ctx:     ctx,
			cancel:  cancel,
			refHead: -1,
			vpFirst: -1,
			vpLast:  -1,
			cropSem: make(chan struct{}, biCropWorkers),
		}
		if tab.r != nil {
			d.doc = tab.r.doc
		}
		tab.bi = d
	}
	return tab.bi
}

func (d *biDoc) wake() {
	if d.a != nil {
		d.a.invalidate()
	}
}

func (d *biDoc) close() {
	if d == nil {
		return
	}
	d.saveState()
	if d.mode != biModePDF && d.flow != nil && d.tab != nil && d.tab.r != nil {
		if i, _, ok := d.flow.topBlock(); ok && i >= 0 && i < len(d.blockPage) {
			if d.tab.r.layout != nil {
				d.tab.r.jumpTo(d.blockPage[i])
			} else {
				d.tab.r.openPage = d.blockPage[i]
				if d.tab.r.pending != nil {
					d.tab.r.pending.page = d.blockPage[i]
					d.tab.r.pending.top = nil
					d.tab.r.pending.left = nil
				}
			}
		}
	}
	d.cancel()
	if d.job != nil {
		d.job.Close()
	}
	d.wg.Wait()
	if d.flow != nil {
		d.flow.close()
		d.flow = nil
	}
}

func (d *biDoc) setMode(m biMode) {
	if m == d.mode {
		return
	}
	prev := d.mode
	if prev == biModePDF && d.tab.r != nil {
		if d.tab.r.layout != nil {
			d.syncPage = d.tab.r.currentPage()
		} else if d.tab.r.pending != nil {
			d.syncPage = d.tab.r.pending.page
		} else if d.tab.page > 0 {
			d.syncPage = d.tab.page
		}
		if d.flow != nil {
			d.jumpToPage(d.syncPage)
		}
	}
	if m == biModePDF && d.flow != nil && d.tab.r != nil {
		if i, _, ok := d.flow.topBlock(); ok && i >= 0 && i < len(d.blockPage) {
			d.tab.r.jumpTo(d.blockPage[i])
		}
	}
	if prev == biModeDual && d.job != nil {
		d.job.Stop()
	}
	d.mode = m
	d.editKey = ""
	if m != biModePDF {
		d.build()
	}
	if d.flow != nil && (prev == biModeDual || m == biModeDual) {
		d.flow.relayout()
	}
	d.saveState()
	d.wake()
}

func docLayoutRegionKind(c pdf2zh.DocLayoutClass) pdfreflow.RegionKind {
	switch c {
	case pdf2zh.ClassTitle:
		return pdfreflow.RegionTitle
	case pdf2zh.ClassPlainText:
		return pdfreflow.RegionText
	case pdf2zh.ClassAbandon:
		return pdfreflow.RegionAbandon
	case pdf2zh.ClassFigure:
		return pdfreflow.RegionFigure
	case pdf2zh.ClassFigureCaption:
		return pdfreflow.RegionFigureCaption
	case pdf2zh.ClassTable:
		return pdfreflow.RegionTable
	case pdf2zh.ClassTableCaption:
		return pdfreflow.RegionTableCaption
	case pdf2zh.ClassIsolateFormula:
		return pdfreflow.RegionFormula
	case pdf2zh.ClassFormulaCaption:
		return pdfreflow.RegionFormulaCaption
	default:
		return pdfreflow.RegionUnknown
	}
}

func (d *biDoc) pdfFilePath() string {
	if d.a == nil || d.tab == nil || d.tab.att == 0 {
		return ""
	}
	p, err := d.a.filePathOf(d.tab.att)
	if err != nil {
		return ""
	}
	return p
}

// enrichPagesWithDocLayout attaches cached or ONNX-detected DocLayout-YOLO
// regions to extracted reflow pages so standalone formulas and figures stay
// cleanly cropped and protected in immersive bilingual mode. Zero overhead
// when DocLayout-YOLO is not downloaded and no cached boxes exist.
func (d *biDoc) enrichPagesWithDocLayout(ctx context.Context, pages []pdfreflow.Page, startPage int) {
	if len(pages) == 0 || d.a == nil || d.a.dir == "" {
		return
	}
	pdfPath := d.pdfFilePath()
	if pdfPath == "" {
		return
	}
	indices := make([]int, len(pages))
	for i := range pages {
		indices[i] = startPage + i
	}
	boxesByPage, ok, err := pdf2zh.DetectPageLayouts(ctx, d.a.dir, pdfPath, indices)
	if err != nil || !ok || len(boxesByPage) == 0 {
		return
	}
	for i := range pages {
		boxes := boxesByPage[startPage+i]
		if len(boxes) == 0 {
			continue
		}
		regions := make([]pdfreflow.LayoutRegion, 0, len(boxes))
		for _, bx := range boxes {
			kind := docLayoutRegionKind(bx.Class)
			if kind == pdfreflow.RegionUnknown {
				continue
			}
			regions = append(regions, pdfreflow.LayoutRegion{
				Kind: kind,
				Rect: pdfapi.Rect{
					X0: float32(bx.Bounds.X0),
					Y0: float32(bx.Bounds.Y0),
					X1: float32(bx.Bounds.X1),
					Y1: float32(bx.Bounds.Y1),
				},
				Conf: bx.Conf,
			})
		}
		pages[i].Layout = regions
	}
}

func (d *biDoc) build() {
	d.mu.Lock()
	if d.started || d.doc == nil {
		if d.doc == nil && !d.started {
			d.started = true
			d.failed = tr("这个 PDF 打不开。")
		}
		d.mu.Unlock()
		return
	}
	d.started = true
	startPage := d.syncPage
	d.mu.Unlock()
	doc, ctx := d.doc, d.ctx
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		total := doc.PageCount()
		if total <= biProgressiveThreshold {
			pages, err := pdfreflow.Extract(ctx, doc)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				d.mu.Lock()
				d.failed = err.Error()
				d.mu.Unlock()
				d.wake()
				return
			}
			d.enrichPagesWithDocLayout(ctx, pages, 0)
			if ctx.Err() != nil {
				return
			}
			res := pdfreflow.Build(pages)
			fdoc := res.FlowDoc()
			labels := make([]string, len(pages))
			for i, p := range pages {
				labels[i] = p.Label
			}
			d.mu.Lock()
			if len(res.Units()) == 0 || fdoc == nil || len(fdoc.Blocks) == 0 {
				d.failed = "notext"
			} else {
				d.res, d.flowDoc, d.labels, d.ready = res, fdoc, labels, true
			}
			d.mu.Unlock()
			d.wake()
			return
		}

		// Large PDF: Stage 1 extracts a fast window around the current page so the
		// reader displays within ~15-40ms; Stage 2 extracts remaining pages in parallel
		// without duplicating Stage 1 work and upgrades seamlessly.
		winStart := max(0, startPage-biWindowBefore)
		winEnd := min(total, winStart+biWindowSize)
		if winEnd-winStart < biWindowSize && winStart > 0 {
			winStart = max(0, winEnd-biWindowSize)
		}

		winPages, err := pdfreflow.ExtractRange(ctx, doc, winStart, winEnd)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			d.mu.Lock()
			d.failed = err.Error()
			d.mu.Unlock()
			d.wake()
			return
		}

		d.enrichPagesWithDocLayout(ctx, winPages, winStart)
		if ctx.Err() != nil {
			return
		}
		winRes := pdfreflow.BuildRange(winPages, winStart, total)
		winDoc := winRes.FlowDoc()
		publishedWindow := false
		if len(winRes.Units()) > 0 && winDoc != nil && len(winDoc.Blocks) > 0 {
			labels := make([]string, total)
			for i, p := range winPages {
				labels[winStart+i] = p.Label
			}
			d.mu.Lock()
			d.res, d.flowDoc, d.labels, d.ready = winRes, winDoc, labels, true
			d.mu.Unlock()
			publishedWindow = true
			d.wake()
		}

		// Stage 2: extract remaining pages before/after the window and stitch.
		var before, after []pdfreflow.Page
		var errBefore, errAfter error
		var swg sync.WaitGroup
		if winStart > 0 {
			swg.Add(1)
			go func() {
				defer swg.Done()
				before, errBefore = pdfreflow.ExtractRange(ctx, doc, 0, winStart)
			}()
		}
		if winEnd < total {
			swg.Add(1)
			go func() {
				defer swg.Done()
				after, errAfter = pdfreflow.ExtractRange(ctx, doc, winEnd, total)
			}()
		}
		swg.Wait()
		if ctx.Err() != nil {
			return
		}
		if errBefore != nil || errAfter != nil {
			if !publishedWindow {
				err = errBefore
				if err == nil {
					err = errAfter
				}
				d.mu.Lock()
				d.failed = err.Error()
				d.mu.Unlock()
				d.wake()
			}
			return
		}

		if len(before) > 0 {
			d.enrichPagesWithDocLayout(ctx, before, 0)
		}
		if len(after) > 0 {
			d.enrichPagesWithDocLayout(ctx, after, winEnd)
		}
		if ctx.Err() != nil {
			return
		}
		allPages := make([]pdfreflow.Page, 0, total)
		allPages = append(allPages, before...)
		allPages = append(allPages, winPages...)
		allPages = append(allPages, after...)

		fullRes := pdfreflow.Build(allPages)
		fullDoc := fullRes.FlowDoc()
		fullLabels := make([]string, len(allPages))
		for i, p := range allPages {
			fullLabels[i] = p.Label
		}
		d.mu.Lock()
		if len(fullRes.Units()) == 0 || fullDoc == nil || len(fullDoc.Blocks) == 0 {
			if !publishedWindow {
				d.failed = "notext"
			}
		} else if !publishedWindow {
			d.res, d.flowDoc, d.labels, d.ready = fullRes, fullDoc, fullLabels, true
		} else {
			d.fullRes, d.fullDoc, d.fullLabels, d.fullReady = fullRes, fullDoc, fullLabels, true
		}
		d.mu.Unlock()
		d.wake()
	}()
}

func (d *biDoc) cropImage(src string) (image.Image, error) {
	page, rect, ok := pdfreflow.ParseCrop(src)
	if !ok || d.doc == nil {
		return nil, errors.New("bad crop")
	}
	if d.cropSem != nil {
		select {
		case d.cropSem <- struct{}{}:
			defer func() { <-d.cropSem }()
		case <-d.ctx.Done():
			return nil, d.ctx.Err()
		}
	}
	return pdfapi.RenderTo(d.ctx, d.doc, pdfapi.RenderRequest{Page: page, Scale: biCropScale, Area: rect})
}

func (d *biDoc) crop(src string) ([]byte, error) {
	img, err := d.cropImage(src)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (d *biDoc) pageLabel(p int) string {
	if p >= 0 && p < len(d.labels) && strings.TrimSpace(d.labels[p]) != "" {
		return strings.TrimSpace(d.labels[p])
	}
	return strconv.Itoa(p + 1)
}

func (d *biDoc) applyFullUpgrade() {
	d.mu.Lock()
	if !d.fullReady {
		d.mu.Unlock()
		return
	}
	fullRes := d.fullRes
	fullDoc := d.fullDoc
	fullLabels := d.fullLabels
	d.fullReady = false
	d.fullRes = pdfreflow.Result{}
	d.fullDoc = nil
	d.fullLabels = nil
	d.res = fullRes
	d.flowDoc = fullDoc
	d.labels = fullLabels
	d.mu.Unlock()

	anchorPage := d.syncPage
	anchorOrd := 0
	anchorOff := 0
	haveAnchor := false
	if d.flow != nil {
		topIdx := -1
		if d.flow.jump != nil && d.flow.jump.Block >= 0 && d.flow.jump.Block < len(d.blockPage) {
			topIdx = d.flow.jump.Block
			anchorOff = max(0, d.flow.jump.Offset)
			haveAnchor = true
		} else if i, off, ok := d.flow.topBlockOffset(); ok && i >= 0 && i < len(d.blockPage) {
			topIdx = i
			anchorOff = max(0, off)
			haveAnchor = true
		}
		if haveAnchor {
			anchorPage = d.blockPage[topIdx]
			for j := 0; j < topIdx; j++ {
				if d.blockPage[j] == anchorPage {
					anchorOrd++
				}
			}
		}
		d.flow.replaceReflowDoc(fullDoc, 0)
		d.flow.scroll.MaxY = 0
		d.mapBlocks()
		targetBlock := 0
		if haveAnchor || anchorPage > 0 {
			count := 0
			lastOnPage := -1
			firstGE := -1
			foundExact := false
			for i, p := range d.blockPage {
				if p == anchorPage {
					if count == anchorOrd {
						targetBlock = i
						foundExact = true
						break
					}
					lastOnPage = i
					count++
				} else if p > anchorPage && firstGE < 0 {
					firstGE = i
				}
			}
			if !foundExact {
				if lastOnPage >= 0 {
					targetBlock = lastOnPage
				} else if firstGE >= 0 {
					targetBlock = firstGE
				}
			}
		}
		d.flow.jump = &flowPos{Chapter: 0, Block: targetBlock, Offset: anchorOff}
		d.vpFirst, d.vpLast = -1, -1
		d.prefSig = ""
		if d.job != nil {
			d.job.Close()
			d.job = nil
			d.jobSig = ""
		}
	}
}

func (d *biDoc) ensureFlow() bool {
	if d.flow != nil {
		d.applyFullUpgrade()
		return true
	}
	d.mu.Lock()
	ready := d.ready
	res := d.res
	fdoc := d.flowDoc
	if d.fullReady {
		res = d.fullRes
		fdoc = d.fullDoc
		d.res = res
		d.flowDoc = fdoc
		d.labels = d.fullLabels
		d.fullReady = false
		d.fullRes = pdfreflow.Result{}
		d.fullDoc = nil
		d.fullLabels = nil
	}
	d.mu.Unlock()
	if !ready {
		return false
	}
	a := d.a
	title := d.tab.title
	if res.Title != "" {
		title = res.Title
	}
	opts := flowOptions{
		Key:       d.tab.key + "#reflow",
		Title:     title,
		ViewType:  "pdfreflow",
		ReadOnly:  true,
		Reflow:    &flowReflow{Doc: fdoc, Res: d.crop, ResImage: d.cropImage},
		Wake:      d.wake,
		App:       a,
		Translate: a.trTranslateCards,
		Extras: &flowExtras{
			Toolbar:    func(c *ui.Context) { a.biSegment(c, d.tab) },
			Strip:      d.strip,
			Has:        d.has,
			After:      d.after,
			OnViewport: d.onViewport,
		},
	}
	if a.st != nil {
		opts.Pref = a.st.Pref
		opts.PrefSet = a.st.SetPref
	}
	f, err := newFlowReader(opts)
	if err != nil {
		d.mu.Lock()
		d.failed = err.Error()
		d.ready = false
		d.mu.Unlock()
		return false
	}
	d.flow = f
	d.mapBlocks()
	if d.restorePos != nil {
		rp := *d.restorePos
		d.restorePos = nil
		if n := len(d.flow.blocks()); n > 0 {
			rp.Block = clampInt(rp.Block, 0, n-1)
			d.flow.jump = &rp
		}
	} else {
		d.jumpToPage(d.syncPage)
	}
	return true
}

func (d *biDoc) jumpToPage(page int) {
	if d.flow == nil || page <= 0 {
		return
	}
	for i, p := range d.blockPage {
		if p >= page {
			d.flow.jump = &flowPos{Chapter: 0, Block: i}
			return
		}
	}
}

func (d *biDoc) mapBlocks() {
	blocks := d.flow.blocks()
	byID := make(map[string]int, len(d.res.Blocks))
	for k, b := range d.res.Blocks {
		byID[b.ID] = k
	}
	d.blockRB = make([]int, len(blocks))
	d.blockPage = make([]int, len(blocks))
	cur := -1
	for i, b := range blocks {
		for _, id := range b.IDs {
			if k, ok := byID[id]; ok {
				cur = k
				break
			}
		}
		d.blockRB[i] = cur
		if cur >= 0 {
			d.blockPage[i] = d.res.Blocks[cur].Page
		}
	}
	d.markers = map[int]int{}
	d.tableLbl = map[int]int{}
	d.refHead = -1
	firstRef := -1
	for k, b := range d.res.Blocks {
		if b.Ref {
			firstRef = k
			break
		}
	}
	refHeadRB := -1
	if firstRef > 0 {
		for k := firstRef - 1; k >= 0; k-- {
			if d.res.Blocks[k].Kind == pdfreflow.Heading {
				refHeadRB = k
				break
			}
		}
	}
	for i := range blocks {
		k := d.blockRB[i]
		if k < 0 {
			continue
		}
		if i+1 < len(blocks) && d.blockRB[i+1] != k && d.blockPage[i+1] > d.blockPage[i] {
			d.markers[i] = d.blockPage[i+1]
		}
		rb := d.res.Blocks[k]
		if rb.Kind == pdfreflow.Table && !rb.Skip && blocks[i].Kind != flowdoc.KindTableRow && (i+1 >= len(blocks) || d.blockRB[i+1] != k) {
			d.tableLbl[i] = rb.Page
		}
		if k == refHeadRB && d.refHead < 0 {
			d.refHead = i
		}
	}
	d.unitsSig = ""
}

func (d *biDoc) buildUnits(whole bool) {
	sig := strconv.FormatBool(whole)
	if d.unitsSig == sig {
		return
	}
	d.unitsSig = sig
	d.units = nil
	d.anchors = map[int][]int{}
	last := map[int]int{}
	rows := map[int][]int{}
	for i, k := range d.blockRB {
		if k < 0 {
			continue
		}
		last[k] = i
		if d.flow != nil && i < len(d.flow.blocks()) && d.flow.blocks()[i].Kind == flowdoc.KindTableRow {
			rows[k] = append(rows[k], i)
		}
	}
	add := func(u bilingual.Unit, at int, kind pdfreflow.Kind, title bool) {
		d.units = append(d.units, biUnit{unit: u, block: at, kind: kind, title: title})
		d.anchors[at] = append(d.anchors[at], len(d.units)-1)
	}
	for k, b := range d.res.Blocks {
		at, ok := last[k]
		if !ok || b.Skip {
			continue
		}
		switch b.Kind {
		case pdfreflow.Para, pdfreflow.Caption:
			if strings.TrimSpace(b.Text) == "" {
				continue
			}
			u := bilingual.NewUnit(bilingual.UnitText, b.Text)
			u.Ref = b.Ref
			add(u, at, b.Kind, false)
		case pdfreflow.Heading:
			if strings.TrimSpace(b.Text) == "" {
				continue
			}
			add(bilingual.NewUnit(bilingual.UnitHeading, b.Text), at, b.Kind, b.Level == 1 && b.Text == d.res.Title)
		case pdfreflow.Table:
			if whole && len(b.Rows) > 0 {
				add(bilingual.NewUnit(bilingual.UnitTable, pdfreflow.RowsText(b.Rows)), at, b.Kind, false)
			}
		case pdfreflow.TOC:
			if whole {
				add(bilingual.NewUnit(bilingual.UnitTOC, pdfreflow.RowsText(b.Rows)), at, b.Kind, false)
				continue
			}
			rs := rows[k]
			for j, row := range b.Rows {
				if j >= len(rs) || len(row) == 0 || strings.TrimSpace(row[0]) == "" {
					continue
				}
				add(bilingual.NewUnit(bilingual.UnitHeading, row[0]), rs[j], pdfreflow.Heading, false)
			}
		}
	}
}

func (d *biDoc) onViewport(first, last int) {
	if d.flow != nil && time.Since(d.savedAt) >= 2*time.Second {
		d.saveState()
	}
	if d.job == nil || d.mode != biModeDual {
		return
	}
	if first == d.vpFirst && last == d.vpLast {
		return
	}
	d.vpFirst, d.vpLast = first, last
	d.prioritizeForBlockRange(first, last)
}

func (d *biDoc) prioritizeForBlockRange(first, last int) {
	if d.job == nil {
		return
	}
	n := len(d.blockRB)
	if n == 0 {
		return
	}
	first = max(0, min(first, n-1))
	last = max(first, min(last, n-1))
	var visible, nearby []string
	for i := first; i <= last; i++ {
		for _, ui := range d.anchors[i] {
			visible = append(visible, d.units[ui].unit.Key)
		}
	}
	nearEnd := min(n-1, last+32)
	for i := last + 1; i <= nearEnd; i++ {
		for _, ui := range d.anchors[i] {
			nearby = append(nearby, d.units[ui].unit.Key)
		}
	}
	nearStart := max(0, first-8)
	for i := nearStart; i < first; i++ {
		for _, ui := range d.anchors[i] {
			nearby = append(nearby, d.units[ui].unit.Key)
		}
	}
	d.job.Prioritize(visible, nearby)
}

func (d *biDoc) prioritizeAroundSyncPage() {
	if d.job == nil || len(d.blockPage) == 0 {
		return
	}
	start := 0
	if d.syncPage > 0 {
		for i, p := range d.blockPage {
			if p >= d.syncPage {
				start = i
				break
			}
		}
	}
	d.prioritizeForBlockRange(start, min(len(d.blockPage)-1, start+14))
}

func (d *biDoc) biPrefSignature() string {
	a := d.a
	hook := "0"
	if biTranslateHook != nil {
		hook = "1"
	}
	return hook + "\x00" +
		a.biPref(aichat.PrefProviders, "") + "\x00" +
		a.biPref(prefBiModel, "") + "\x00" +
		a.biPref(aichat.PrefDefault, "") + "\x00" +
		a.biPref(prefBiFrom, "auto") + "\x00" +
		a.biTarget() + "\x00" +
		a.biPref(prefBiPrompt, "") + "\x00" +
		a.biPref(prefBiConcurrency, "") + "\x00" +
		a.biPref(prefBiSkipRefs, "1") + "\x00" +
		a.biPref(prefBiWholeTables, "1") + "\x00" +
		d.unitsSig
}

func (d *biDoc) ensureJob() {
	a := d.a
	whole := a.biBool(prefBiWholeTables, true)
	d.buildUnits(whole)
	prefSig := d.biPrefSignature()
	if d.job != nil && d.prefSig == prefSig {
		return
	}
	d.prefSig = prefSig
	target := a.biTarget()
	sig := target + "|" + d.unitsSig
	batchTr, singleTr, host, model, ok := a.biBatchTranslator()
	d.noModel = !ok
	if d.job == nil || d.jobSig != sig {
		if d.job != nil {
			d.job.Close()
		}
		us := make([]bilingual.Unit, len(d.units))
		for i, u := range d.units {
			us[i] = u.unit
		}
		title := d.res.Title
		if title == "" {
			title = d.tab.title
		}
		var classify func(error) (bool, bool)
		if batchTr != nil {
			classify = biClassifyErr
		}
		sharedCache := pdf2zh.OpenSharedCache(a.dir)
		d.job = bilingual.NewJob(bilingual.Options{
			Store:         a.biStore(),
			Doc:           d.tab.key,
			Target:        target,
			Title:         title,
			Model:         model,
			Concurrency:   a.biConcurrency(),
			SkipRefs:      a.biBool(prefBiSkipRefs, true),
			Wake:          d.wake,
			ClassifyError: classify,
			SharedGet:     sharedCache.GetTranslation,
			SharedPut:     sharedCache.PutTranslation,
			SharedSave:    sharedCache.Save,
		}, us)
		d.jobSig = sig
		d.vpFirst, d.vpLast = -1, -1
		d.host, d.model = host, model
		d.prioritizeAroundSyncPage()
		if ok {
			if batchTr != nil {
				d.job.SetBatchTranslator(batchTr)
				if a.biBool(prefBiAutostart, true) {
					if d.job.StartBatch(batchTr) > 0 {
						d.wasBusy = true
					}
				}
			} else {
				d.job.SetTranslator(singleTr)
				if a.biBool(prefBiAutostart, true) {
					if d.job.Start(singleTr) > 0 {
						d.wasBusy = true
					}
				}
			}
		}
		return
	}
	d.job.SetConcurrency(a.biConcurrency())
	d.job.SetSkipRefs(a.biBool(prefBiSkipRefs, true))
	if ok && (host != d.host || model != d.model) {
		d.host, d.model = host, model
		d.job.SetModel(model)
	}
	if ok {
		if batchTr != nil {
			d.job.SetBatchTranslator(batchTr)
		} else {
			d.job.SetTranslator(singleTr)
		}
	}
}

func (d *biDoc) startAll() {
	batchTr, singleTr, _, _, ok := d.a.biBatchTranslator()
	if !ok || d.job == nil {
		return
	}
	if d.vpFirst >= 0 && d.vpLast >= d.vpFirst {
		d.prioritizeForBlockRange(d.vpFirst, d.vpLast)
	} else {
		d.prioritizeAroundSyncPage()
	}
	if batchTr != nil {
		if d.job.StartBatch(batchTr) > 0 {
			d.wasBusy = true
		}
	} else {
		if d.job.Start(singleTr) > 0 {
			d.wasBusy = true
		}
	}
}

func (d *biDoc) has(i int) bool {
	if _, ok := d.markers[i]; ok {
		return true
	}
	if _, ok := d.tableLbl[i]; ok {
		return true
	}
	if d.mode != biModeDual {
		return false
	}
	return len(d.anchors[i]) > 0 || i == d.refHead
}

func (d *biDoc) after(c *ui.Context, i int) {
	f := d.flow
	if f == nil {
		return
	}
	if p, ok := d.tableLbl[i]; ok {
		ui.Text(c, trf("PDF 原表 · 第 %s 页", d.pageLabel(p))).FontSize(11).TextColor(f.muted(0.5)).Margin(0, 0, f.fontSize*0.8, 0)
	}
	if d.mode == biModeDual && d.job != nil {
		for _, ui := range d.anchors[i] {
			d.card(c, d.units[ui])
		}
		if i == d.refHead {
			d.refsNotice(c)
		}
	}
	if p, ok := d.markers[i]; ok {
		d.pageMarker(c, p)
	}
}

func (d *biDoc) pageMarker(c *ui.Context, p int) {
	f := d.flow
	col := f.muted(0.4)
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Margin(4, 0, f.fontSize, 0).Label(trf("第 %s 页", d.pageLabel(p))).Children(func() {
		ui.Box(c).Height(1).Grow(1).Background(f.shade(0.1))
		ui.Text(c, trf("第 %s 页", d.pageLabel(p))).FontSize(11).TextColor(col).SingleLine()
		ui.Box(c).Height(1).Grow(1).Background(f.shade(0.1))
	})
}

func (d *biDoc) refsNotice(c *ui.Context) {
	p := d.job.Progress()
	if p.Refs == 0 {
		return
	}
	f := d.flow
	ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(0, 0, f.fontSize*0.9, 0).Children(func() {
		ui.Text(c, trf("参考文献 %d 条没翻，省额度", p.Refs)).FontSize(12).TextColor(f.muted(0.5))
		ui.Text(c, "·").FontSize(12).TextColor(f.muted(0.4))
		b := ui.ButtonBase(c.Key("bi-refs-go")).Padding(1, 4).Radius(4).Label(tr("这篇翻一下"))
		if b.Hovered() {
			b.Background(f.shade(0.06))
		}
		b.Children(func() {
			ui.Text(c, tr("这篇翻一下")).FontSize(12).TextColor(f.accent)
		})
		if b.Clicked() {
			d.ensureTranslator()
			d.job.TranslateRefs()
		}
	})
}

func (d *biDoc) ensureTranslator() bool {
	batchTr, singleTr, _, _, ok := d.a.biBatchTranslator()
	if ok && d.job != nil {
		if batchTr != nil {
			d.job.SetBatchTranslator(batchTr)
		} else {
			d.job.SetTranslator(singleTr)
		}
	}
	return ok
}

func (d *biDoc) inkColor() ui.Color {
	f := d.flow
	col := ui.Hex(d.a.biInk().hex)
	if f != nil && f.themeDark {
		col = col.Mix(ui.RGB(255, 255, 255), 0.62)
	}
	return col
}

func biApplyStyle(el ui.Element, style string, ink ui.Color, heading, title bool) ui.Element {
	switch {
	case title:
		el.Padding(2, 0)
	case style == "tint":
		el.Background(ink.Alpha(0.055)).Radius(8)
		if heading {
			el.Padding(5, 12).AlignSelf(ui.Start)
		} else {
			el.Padding(9, 14)
		}
	case style == "line":
		el.BorderWidth(0, 0, 0, 2).BorderColor(ink.Alpha(0.42)).Padding(2, 0, 2, 14)
		if heading {
			el.AlignSelf(ui.Start)
		}
	}
	return el
}

func (d *biDoc) cardFrame(c *ui.Context, key string, heading, title bool) ui.Element {
	el := ui.Column(c.Key("bi-card-" + key)).Gap(6)
	biApplyStyle(el, d.a.biStyle(), d.inkColor(), heading, title)
	el.Margin(0, 0, d.flow.fontSize*1.1, 0)
	return el
}

func (d *biDoc) textStyle(el ui.Element, heading bool) ui.Element {
	size := d.a.biFontSize()
	if heading {
		size += 2
		el.FontWeight(600)
	}
	el.FontSize(max(size, 10)).LineHeight(biLineHeights[d.a.biLineMode()]).TextColor(d.inkColor())
	if d.a.biSerif() {
		el.Font(flowSerif)
	}
	return el
}

func (d *biDoc) card(c *ui.Context, bu biUnit) {
	key := bu.unit.Key
	e, st, err := d.job.Get(key)
	if e.Off {
		return
	}
	heading := bu.kind == pdfreflow.Heading
	switch st {
	case bilingual.StateSkipped, bilingual.StateNone:
		if d.editKey != key {
			return
		}
	}
	if bu.unit.Ref && st != bilingual.StateDone && st != bilingual.StateWaiting && st != bilingual.StateRunning && d.editKey != key {
		return
	}
	f := d.flow
	if st == bilingual.StateFailed {
		danger := c.Theme().Danger
		box := ui.Column(c.Key("bi-fail-"+key)).Gap(4).Padding(9, 14).Radius(8).Background(danger.Alpha(0.06)).Margin(0, 0, f.fontSize*1.1, 0)
		box.Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("这段没翻成：")+biErrText(err, d.host)).FontSize(13).LineHeight(1.5).TextColor(danger).Grow(1).Shrink(1)
				if ui.Button(c.Key("bi-retry-"+key), tr("重试")).Clicked() {
					d.ensureTranslator()
					d.job.Retranslate(key)
				}
			})
			if biIs429(err) {
				ui.Text(c, tr("过一会儿点「重试」；常这样就到设置里把并发调低。")).FontSize(11.5).TextColor(f.muted(0.5))
			}
		})
		return
	}
	el := d.cardFrame(c, key, heading, bu.title)
	hov := el.Hovered()
	if hov {
		d.hoverKey = key
	} else if d.hoverKey == key {
		d.hoverKey = ""
	}
	el.Children(func() {
		if d.editKey == key {
			d.editor(c, key)
			return
		}
		if st == bilingual.StateWaiting || st == bilingual.StateRunning {
			if st == bilingual.StateRunning {
				if live := d.job.Partial(key); live != "" {
					t := d.textStyle(ui.Text(c, live), heading)
					if bu.title {
						t.TextAlign(ui.Center).FillWidth()
					}
					return
				}
			}
			ink := d.inkColor()
			lines := []float32{1, 0.62}
			if heading {
				lines = []float32{0.4}
			}
			for _, w := range lines {
				ui.Box(c).Height(f.fontSize*0.62).Width(f.columnWidth()*0.86*w).Radius(4).Background(ink.Alpha(0.09)).Margin(3, 0)
			}
			return
		}
		switch bu.kind {
		case pdfreflow.Table:
			d.tableCard(c, e.Text)
		case pdfreflow.TOC:
			d.tocCard(c, bu, e.Text)
		default:
			t := d.textStyle(ui.Text(c, e.Text), heading)
			if bu.title {
				t.TextAlign(ui.Center).FillWidth()
			}
		}
		if hov && st == bilingual.StateDone {
			d.actions(c, key, e)
		}
	})
}

func (d *biDoc) actions(c *ui.Context, key string, e bilingual.Entry) {
	t := c.Theme()
	ui.Row(c).Absolute().Top(-13).Right(6).Gap(2).Padding(2).Radius(7).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.12)).ZIndex(5).Children(func() {
		btn := func(id, icon, label string) bool {
			b := ui.ButtonBase(c.Key("bi-act-"+id+"-"+key)).Size(26, 22).Radius(5).AlignItems(ui.Center).Justify(ui.Center).Label(label).Tooltip(label)
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() { ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted) })
			return b.Clicked()
		}
		copyIcon := "copy"
		if d.copied == key {
			copyIcon = "check"
		}
		if btn("copy", copyIcon, tr("复制")) {
			c.WriteClipboard(e.Text)
			d.copied = key
		}
		if btn("edit", "pencil", tr("编辑")) {
			d.editKey, d.editText = key, e.Text
		}
		if btn("redo", "refresh-cw", tr("重新翻译")) {
			d.ensureTranslator()
			d.job.Retranslate(key)
		}
		if btn("del", "trash-2", tr("删除")) {
			d.job.Delete(key)
		}
	})
}

func (d *biDoc) editor(c *ui.Context, key string) {
	t := c.Theme()
	ui.TextArea(c.Key("bi-edit-"+key), &d.editText).Lines(3, 12).FontSize(14).Label(tr("编辑译文")).AutoFocus()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("改过的段落不会被重翻覆盖")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1)
		if ui.Button(c.Key("bi-edit-cancel"), tr("取消")).Clicked() {
			d.editKey = ""
		}
		if ui.Button(c.Key("bi-edit-save"), tr("保存")).Clicked() {
			d.job.Edit(key, d.editText)
			d.editKey = ""
		}
	})
}

func (d *biDoc) cardHeader(c *ui.Context, title, note string) {
	f := d.flow
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(d.inkColor())
		if note != "" {
			ui.Text(c, note).FontSize(11).TextColor(f.muted(0.5)).Shrink(1)
		}
	})
}

func (d *biDoc) tableCard(c *ui.Context, text string) {
	d.cardHeader(c, tr("整张表一起翻"), tr("行列由模型还原，复杂表格请对照原表"))
	rows := pdfreflow.ParseRows(text)
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	size := max(d.a.biFontSize()-1.5, 10)
	ui.Column(c).FillWidth().Children(func() {
		for ri, row := range rows {
			ui.Row(c).FillWidth().Gap(10).Padding(4, 0).BorderWidth(0, 0, 1, 0).BorderColor(d.inkColor().Alpha(0.1)).Children(func() {
				for ci := 0; ci < cols; ci++ {
					cell := ""
					if ci < len(row) {
						cell = row[ci]
					}
					t := ui.Text(c, cell).FontSize(size).LineHeight(1.4).TextColor(d.inkColor()).Basis(0).Grow(1).Shrink(1).MinWidth(0)
					if ri == 0 {
						t.FontWeight(600)
					}
				}
			})
		}
	})
}

func (d *biDoc) tocCard(c *ui.Context, bu biUnit, text string) {
	f := d.flow
	k := -1
	if bu.block >= 0 && bu.block < len(d.blockRB) {
		k = d.blockRB[bu.block]
	}
	note := ""
	if k >= 0 {
		b := d.res.Blocks[k]
		from, to := b.Pages[0], b.Pages[1]
		if to > from {
			note = trf("第 %s – %s 页，跨页已合并", d.pageLabel(from), d.pageLabel(to))
		} else {
			note = trf("第 %s 页", d.pageLabel(from))
		}
	}
	d.cardHeader(c, tr("目录整页合成一张"), note)
	size := max(d.a.biFontSize()-1, 10)
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		for _, row := range pdfreflow.ParseRows(text) {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				ui.Text(c, row[0]).FontSize(size).LineHeight(1.45).TextColor(d.inkColor()).Grow(1).Shrink(1).MinWidth(0)
				if len(row) > 1 {
					ui.Text(c, row[len(row)-1]).FontSize(size - 1).TextColor(f.muted(0.5)).Shrink(0)
				}
			})
		}
	})
}

func (d *biDoc) strip(c *ui.Context) {
	if d.a != nil && d.tab != nil {
		d.a.pdf2zhStripForKey(c, d.tab.key)
	}
	if d.mode != biModeDual || d.job == nil {
		return
	}
	t := c.Theme()
	p := d.job.Progress()
	busy := p.Waiting+p.Running > 0
	if d.wasBusy && !busy && p.Failed == 0 && p.Missing == 0 {
		d.finished = time.Now()
		time.AfterFunc(4*time.Second, d.wake)
	}
	d.wasBusy = busy
	row := func(body func(), frac float32) {
		ui.Column(c).FillWidth().Height(32).Background(t.Surface).Children(func() {
			ui.Row(c).FillWidth().Grow(1).Padding(0, 14).Gap(8).AlignItems(ui.Center).Children(body)
			bar := ui.Row(c).FillWidth().Height(2)
			if frac >= 0 {
				bar.Children(func() {
					ui.Box(c).Height(2).Grow(frac).Basis(0).Background(t.Accent)
					ui.Box(c).Height(2).Grow(1 - frac).Basis(0).Background(t.Border)
				})
			} else {
				bar.Background(t.Border)
			}
		})
	}
	sep := func() { ui.Text(c, "·").FontSize(12).TextColor(t.TextMuted) }
	link := func(key, label string) bool {
		b := ui.ButtonBase(c.Key(key)).Padding(2, 6).Radius(5).Label(label)
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() { ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(t.Accent) })
		return b.Clicked()
	}
	muted := func(s string) { ui.Text(c, s).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(1) }
	switch {
	case d.noModel && p.Done < p.Total:
		row(func() {
			ui.Text(c, tr("还没配好模型。双语对照用「AI 问答」里的模型服务。")).FontSize(12).SingleLine().Shrink(1)
			if link("bi-strip-settings", tr("去设置")) {
				d.a.openAISettings()
			}
		}, -1)
	case busy:
		frac := float32(0)
		if p.Total > 0 {
			frac = float32(p.Done) / float32(p.Total)
		}
		row(func() {
			ui.Text(c, trf("正在翻译 %d / %d 段", p.Done, p.Total)).FontSize(12).SingleLine()
			if d.model != "" {
				sep()
				muted(d.model)
			}
			if p.Refs > 0 {
				sep()
				muted(trf("参考文献 %d 段跳过", p.Refs))
			}
			sep()
			if link("bi-strip-stop", tr("停止")) {
				d.job.Stop()
			}
		}, frac)
	case p.Failed > 0:
		row(func() {
			ui.Text(c, trf("译完 %d / %d 段", p.Done, p.Total)).FontSize(12).SingleLine()
			sep()
			ui.Text(c, trf("%d 段没翻成：", p.Failed)+biErrShort(p.LastErr, d.host)).FontSize(12).TextColor(t.Danger).SingleLine().Shrink(1)
			sep()
			if link("bi-strip-retry", trf("重试 %d 段", p.Failed)) {
				d.ensureTranslator()
				d.job.Retry()
			}
		}, -1)
	case p.Missing > 0:
		row(func() {
			if p.Done == 0 {
				ui.Text(c, trf("这篇还没翻，共 %d 段", p.Total)).FontSize(12).SingleLine()
			} else {
				ui.Text(c, trf("已翻 %d / %d 段", p.Done, p.Total)).FontSize(12).SingleLine()
			}
			sep()
			label := tr("开始翻译")
			if p.Done > 0 {
				label = tr("接着翻")
			}
			if link("bi-strip-start", label) {
				d.startAll()
			}
		}, -1)
	case !d.finished.IsZero() && time.Since(d.finished) < 4*time.Second:
		row(func() {
			ui.Text(c, trf("这本书已经译完，%d 段", p.Done)).FontSize(12).SingleLine()
		}, 1)
	default:
		return
	}
	ui.Divider(c)
}

func (a *App) biSegment(c *ui.Context, tab *readerTab) {
	if tab == nil {
		return
	}
	t := c.Theme()
	on := a.biEnabled()
	mode := biModePDF
	if tab.bi != nil {
		mode = tab.bi.mode
		if !on && mode == biModeDual {
			tab.bi.setMode(biModeRead)
			mode = biModeRead
		}
	}
	type seg struct {
		m     biMode
		key   string
		label string
	}
	segs := []seg{{biModePDF, "pdf", tr("原版")}, {biModeRead, "read", tr("阅读")}}
	if on {
		segs = append(segs, seg{biModeDual, "dual", tr("双语")})
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(0, 6, 0, 0).Children(func() {
		ui.Row(c).Padding(3).Gap(2).Radius(8).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Label(tr("阅读方式")).Children(func() {
			for _, s := range segs {
				active := s.m == mode
				b := ui.ButtonBase(c.Key("bi-seg-"+s.key)).Height(24).Padding(0, 9).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Label(s.label).Tooltip(s.label)
				col := t.TextMuted
				switch {
				case active:
					b.Background(t.Accent.Alpha(0.13))
					col = t.Accent
				case b.Hovered():
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					ui.Text(c, s.label).FontSize(12).FontWeight(500).TextColor(col).SingleLine()
				})
				if b.Clicked() && !active {
					a.biDocFor(tab).setMode(s.m)
				}
			}
		})
		if on && tab.att != 0 && tab.r != nil {
			busy := false
			if a.pdf2zhJobs != nil {
				if j := a.pdf2zhJobs[tab.key]; j != nil && j.state == pdf2zhRunning {
					busy = true
				}
			}
			exp := ui.ButtonBase(c.Key("bi-export-pdf")).Height(32).Padding(0, 9).Gap(5).Radius(8).
				Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Justify(ui.Center).
				Label(tr("导出双语 PDF")).Tooltip(tr("PDF 全文翻译（保留排版导出双语或纯译文 PDF）")).Disabled(busy)
			col := t.TextMuted
			if busy {
				col = t.Accent
			} else if exp.Hovered() {
				exp.Background(t.SurfaceHover)
				col = t.Text
			}
			exp.Children(func() {
				ui.Icon(c, icons.Get("download")).FontSize(13).TextColor(col)
				lbl := tr("导出 PDF")
				if busy {
					lbl = tr("翻译中…")
				}
				ui.Text(c, lbl).FontSize(12).FontWeight(500).TextColor(col).SingleLine()
			})
			if exp.Clicked() && !busy {
				a.openPDF2ZHDialog([]int64{tab.att})
			}
		}
	})
}

func (d *biDoc) view(c *ui.Context) {
	if d.ensureFlow() {
		if d.mode == biModeDual {
			d.ensureJob()
		}
		d.flow.view(c)
		if d.a != nil {
			d.a.pdf2zhDialog(c)
		}
		return
	}
	t := c.Theme()
	d.mu.Lock()
	failed := d.failed
	d.mu.Unlock()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		bar := ui.TitleBar{}
		ui.Toolbar(c, func() {
			ui.Text(c, d.tab.title).FontSize(12).SingleLine().Shrink(1)
			ui.Spacer(c)
			d.a.biSegment(c, d.tab)
		}).Height(max(bar.Height, 44)).Padding(0, bar.Right+10, 0, bar.Left+10).DragWindow().Label(tr("阅读器工具栏"))
		ui.Divider(c)
		ui.Column(c).Grow(1).FillWidth().Center().Gap(10).Children(func() {
			switch failed {
			case "":
				ui.Text(c, tr("正在把 PDF 重排成阅读模式…")).FontSize(13).TextColor(t.TextMuted)
			case "notext":
				ui.Icon(c, icons.Get("text-select")).FontSize(26).TextColor(t.TextMuted)
				ui.Text(c, tr("这个 PDF 没有可重排的文字")).FontSize(14)
				ui.Text(c, tr("可能是扫描版。先做文字识别，再回来用阅读模式。")).FontSize(12).TextColor(t.TextMuted)
				if ui.Button(c.Key("bi-back-pdf"), tr("回到原版")).Clicked() {
					d.setMode(biModePDF)
				}
			default:
				ui.Icon(c, icons.Get("circle-alert")).FontSize(26).TextColor(t.TextMuted)
				ui.Text(c, tr("重排没成功")).FontSize(14)
				ui.Text(c, failed).FontSize(12).TextColor(t.TextMuted).MaxLines(3)
				if ui.Button(c.Key("bi-back-pdf"), tr("回到原版")).Clicked() {
					d.setMode(biModePDF)
				}
			}
		})
	})
}
