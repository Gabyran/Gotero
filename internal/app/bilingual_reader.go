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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/bilingual"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
	"gotero/internal/pdf2zh"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
	"gotero/internal/reader"
)

const (
	prefReaderReflow  = "reader.reflow"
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

func (a *App) biEnabled() bool { return a.prefFeatureOn(prefBiOn, true) }

func (a *App) reflowOn() bool { return a.prefFeatureOn(prefReaderReflow, true) }

func (a *App) biAllowedMode(want biMode) biMode {
	if want == biModeDual && !a.biEnabled() {
		want = biModeRead
	}
	if want == biModeRead && !a.reflowOn() {
		want = biModePDF
	}
	return want
}

func (a *App) biLeaveDisabledModes() {
	for _, tab := range a.allTabs() {
		if tab != nil && tab.bi != nil {
			tab.bi.setMode(a.biAllowedMode(tab.bi.mode))
		}
	}
}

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
	return flowClipText(oneLine(err.Error()), 40)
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

	gen         int
	annotsDirty bool
	hover       *ui.Signal[string]
	editKey  *ui.Signal[string]
	editText *ui.Signal[string]
	copied   *ui.Signal[string]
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

			hover:    ui.NewSignal(""),
			editKey:  ui.NewSignal(""),
			editText: ui.NewSignal(""),
			copied:   ui.NewSignal(""),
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
		d.a.onUI(d.sync)
	}
}

func (d *biDoc) sync() {
	if d.ctx.Err() == nil && d.flow != nil {
		d.applyFullUpgrade()
		if d.mode == biModeDual {
			d.ensureJob()
			if d.job != nil {
				p := d.job.Progress()
				busy := p.Waiting+p.Running > 0
				if d.wasBusy && !busy && p.Failed == 0 && p.Missing == 0 {
					d.finished = time.Now()
					time.AfterFunc(4*time.Second, d.wake)
				}
				d.wasBusy = busy
			}
		}
	}
	bumpRev(d.a.biRev())
	if d.a != nil {
		d.a.syncEditMenu()
	}
}

func (d *biDoc) syncBackToPDF(notify bool) {
	if d.flow == nil || d.tab == nil || d.tab.r == nil {
		return
	}
	i, _, ok := d.flow.topBlock()
	if !ok || i < 0 || i >= len(d.blockPage) {
		return
	}
	page := d.blockPage[i]
	if d.tab.r.layout != nil {
		d.tab.r.jumpTo(page)
		if notify {
			d.tab.r.moved()
		}
		return
	}
	d.tab.r.openPage = page
	if d.tab.r.pending != nil {
		d.tab.r.pending.page = page
		d.tab.r.pending.top = nil
		d.tab.r.pending.left = nil
	}
}

func (d *biDoc) close() {
	if d == nil {
		return
	}
	d.saveState()
	d.syncAnnotsToPDF()
	if d.mode != biModePDF {
		d.syncBackToPDF(false)
	}
	if d.cancel != nil {
		d.cancel()
	}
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
		switch {
		case d.tab.r.layout != nil:
			d.syncPage = d.tab.r.currentPage()
		case d.tab.r.pending != nil:
			d.syncPage = d.tab.r.pending.page
		case d.tab.page > 0:
			d.syncPage = d.tab.page
		}
		if d.flow != nil {
			d.jumpToPage(d.syncPage)
		}
	}
	if prev == biModePDF && m != biModePDF && d.flow != nil {
		d.annotsDirty = false
		d.flow.reloadAnnotations()
	}
	if m == biModePDF {
		d.syncAnnotsToPDF()
		d.syncBackToPDF(true)
	}
	if prev == biModeDual && d.job != nil {
		d.job.Stop()
	}
	d.mode = m
	d.editKey.Set("")
	if m != biModePDF {
		d.build()
	}
	if d.flow != nil && (prev == biModeDual || m == biModeDual) {
		d.flow.relayout()
	}
	d.saveState()
	d.sync()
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

func (d *biDoc) enrichPagesWithDocLayout(ctx context.Context, pages []pdfreflow.Page, startPage int) {
	if len(pages) == 0 {
		return
	}
	d.attachInkProbes(pages, startPage)
	if d.a == nil || d.a.dir == "" {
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
		d.flow.scroll = nil
		d.gen++
		d.mapBlocks()
		toc := d.buildFlowTOC()
		if d.flow.opts.Reflow != nil {
			d.flow.opts.Reflow.TOC = toc
		}
		if len(toc) > 0 {
			d.flow.toc = toc
		} else {
			d.flow.buildSnapshotTOC(fullDoc)
		}
		if d.flow.sigs != nil {
			bumpRev(d.flow.sigs.docRev)
		}
		d.flow.resetResolvedAnnots()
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
		Key:        d.tab.key,
		Title:      title,
		ViewType:   "pdfreflow",
		EditColors: a.openAnnotColorSettings,
		Author:     a.readerAuthor(),
		Reflow: &flowReflow{
			Doc:      fdoc,
			TOC:      d.buildFlowTOC(),
			Res:      d.crop,
			ResImage: d.cropImage,
			Position: d.annotPosition,
			Resolve:  d.resolveAnnot,
		},
		Wake:      d.wake,
		App:       a,
		Translate: a.trTranslateForDoc(d.tab.key),
		Extras: &flowExtras{
			Toolbar:        func() { a.biSegment(d.tab) },
			Strip:          d.strip,
			Has:            func(int) bool { return true },
			After:          d.after,
			OnViewport:     d.onViewport,
			OnAnnotsChange: d.onAnnotsChanged,
		},
	}
	if d.tab != nil && d.tab.r != nil {
		ro := d.tab.r.opts
		opts.Store = ro.Store
		opts.ReadOnly = ro.ReadOnly
		opts.LibraryID = ro.LibraryID
		opts.LibraryType = ro.LibraryType
		if ro.Author != "" {
			opts.Author = ro.Author
		}
		if ro.EditColors != nil {
			opts.EditColors = ro.EditColors
		}
		if ro.CustomThemes != nil {
			opts.CustomThemes = ro.CustomThemes
		}
		if ro.Pref != nil {
			opts.Pref = ro.Pref
		}
		if ro.PrefSet != nil {
			opts.PrefSet = ro.PrefSet
		}
	} else if a.st != nil {
		opts.Store = a.st
		opts.LibraryID, opts.LibraryType = a.readerDefaultLibrary()
	}
	if opts.Pref == nil && a.st != nil {
		opts.Pref = a.st.Pref
	}
	if opts.PrefSet == nil && a.st != nil {
		opts.PrefSet = a.st.SetPref
	}
	if opts.CustomThemes == nil && a.st != nil {
		opts.CustomThemes = func() []reader.CustomTheme {
			list, _ := a.st.ReaderCustomThemes()
			return list
		}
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
	d.flow.resetResolvedAnnots()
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

func (d *biDoc) autoSave() {
	if d.flow != nil && time.Since(d.savedAt) >= 2*time.Second {
		d.saveState()
	}
}

func (d *biDoc) onViewport(first, last int) {
	d.autoSave()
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
		sharedCache := a.sharedTrCache()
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

func (d *biDoc) rowSig(i int) string {
	d.a.biRev().Get()
	d.a.sig().prefsRev.Get()
	edit := d.editKey.Get()
	f := d.flow
	if f == nil {
		return ""
	}
	sg := f.sig()
	sg.themeID.Get()
	sg.themeDark.Get()
	sg.layoutRev.Get()
	if !d.has(i) {
		return ""
	}
	var b strings.Builder
	add := func(parts ...string) {
		for _, p := range parts {
			b.WriteString(p)
			b.WriteByte(0)
		}
	}
	add(strconv.Itoa(int(d.mode)), strconv.Itoa(int(f.fontSize)), strconv.FormatBool(f.themeDark), sg.themeID.Peek(), strconv.Itoa(int(f.columnWidth())))
	if p, ok := d.tableLbl[i]; ok {
		add("t", d.pageLabel(p))
	}
	if p, ok := d.markers[i]; ok {
		add("m", d.pageLabel(p))
	}
	if d.mode != biModeDual || d.job == nil {
		return b.String()
	}
	add(d.a.biStyle(), d.a.biInk().key, strconv.Itoa(int(d.effectiveFontSize())), strconv.Itoa(d.a.biLineMode()), strconv.FormatBool(d.a.biSerif()), d.host)
	for _, n := range d.anchors[i] {
		key := d.units[n].unit.Key
		e, st, err := d.job.Get(key)
		add(key, strconv.FormatBool(e.Off), strconv.Itoa(int(st)), e.Text, strconv.FormatBool(edit == key))
		if err != nil {
			add(err.Error())
		}
		if st == bilingual.StateRunning {
			add(d.job.Partial(key))
		}
	}
	if i == d.refHead {
		add("r", strconv.Itoa(d.job.Progress().Refs))
	}
	return b.String()
}

func (d *biDoc) after(i int) {
	ui.DynamicOn(func() string { return d.rowSig(i) }, func(string) { d.rowExtra(i) })
}

func (d *biDoc) rowExtra(i int) {
	f := d.flow
	if f == nil {
		return
	}
	if p, ok := d.tableLbl[i]; ok {
		ui.Text(trf("PDF 原表 · 第 %s 页", d.pageLabel(p))).Style(s.FontSize(11), s.TextColor(f.muted(0.5)), s.MarginBottom(f.fontSize*0.8))
	}
	if d.mode == biModeDual && d.job != nil {
		for _, n := range d.anchors[i] {
			d.card(d.units[n])
		}
		if i == d.refHead {
			d.refsNotice()
		}
	}
	if p, ok := d.markers[i]; ok {
		d.pageMarker(p)
	}
}

func (d *biDoc) pageMarker(p int) {
	f := d.flow
	label := trf("第 %s 页", d.pageLabel(p))
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Margin(s.Pad(spaceTight, 0, f.fontSize, 0))).Label(label).Children(func() {
		line := func() { ui.Box().Style(s.Height(1), s.Grow(1), s.Background(f.shade(0.1))) }
		line()
		ui.Text(label).Style(s.FontSize(11), s.TextColor(f.muted(0.4)), s.SingleLine(true))
		line()
	})
}

func (d *biDoc) refsNotice() {
	p := d.job.Progress()
	if p.Refs == 0 {
		return
	}
	f := d.flow
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.MarginBottom(f.fontSize*0.9)).Children(func() {
		ui.Text(trf("参考文献 %d 条没翻，省额度", p.Refs)).Style(s.FontSize(12), s.TextColor(f.muted(0.5)))
		ui.Text("·").Style(s.FontSize(12), s.TextColor(f.muted(0.4)))
		ui.ButtonBase().Label(tr("这篇翻一下")).OnClick(func() {
			d.ensureTranslator()
			d.job.TranslateRefs()
			d.sync()
		}).Style(s.Padding(spaceHair, spaceTight), s.Radius(4), hoverFade(s.Background(f.shade(0.06)))).Children(func() {
			ui.Text(tr("这篇翻一下")).Style(s.FontSize(12), s.TextColor(f.accent))
		})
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

func (d *biDoc) retranslate(key string) {
	d.ensureTranslator()
	d.job.Retranslate(key)
	d.sync()
}

func (d *biDoc) inkColor() s.Color {
	f := d.flow
	col := s.Hex(d.a.biInk().hex)
	if f != nil && f.themeDark {
		col = col.Mix(s.RGB(255, 255, 255), 0.62)
	}
	return col
}

func biApplyStyle(el ui.Element, style string, ink s.Color, heading, title bool) ui.Element {
	switch {
	case title:
		el.Style(s.Padding(spaceHair, 0))
	case style == "tint":
		el.Style(s.Background(ink.Alpha(0.055)), s.Radius(8))
		if heading {
			el.Style(s.Padding(spaceTight, spacePair), s.AlignSelf(s.Start))
		} else {
			el.Style(s.Padding(spaceGroup, spaceInset))
		}
	case style == "line":
		el.Style(s.BorderWidth(s.Pad(0, 0, 0, 2)), s.BorderColor(ink.Alpha(0.42)), s.Padding(spaceHair, 0, spaceHair, spaceInset))
		if heading {
			el.Style(s.AlignSelf(s.Start))
		}
	}
	return el
}

func (d *biDoc) effectiveFontSize() float32 {
	if strings.TrimSpace(d.a.biPref(prefBiFontSize, "")) != "" {
		return d.a.biFontSize()
	}
	if d.flow != nil && d.flow.fontSize > 0 {
		return clampF(d.flow.fontSize-1, flowFontMin, flowFontMax)
	}
	return d.a.biFontSize()
}

func (d *biDoc) textStyle(el ui.Element, heading bool) ui.Element {
	size := d.effectiveFontSize()
	if heading {
		size += 2
		el.Style(s.FontWeight(600))
	}
	el.Style(s.FontSize(max(size, 10)), s.LineHeight(biLineHeights[d.a.biLineMode()]), s.TextColor(d.inkColor()))
	if d.a.biSerif() {
		el.Style(s.Font(flowSerif))
	}
	return el
}

func (d *biDoc) bodyText(text string, heading, title bool) {
	t := d.textStyle(ui.Text(text), heading)
	if title {
		t.Style(s.TextAlign(s.Center), s.Width(s.Fill))
	}
}

func (d *biDoc) card(bu biUnit) {
	key := bu.unit.Key
	e, st, err := d.job.Get(key)
	if e.Off {
		return
	}
	editing := d.editKey.Peek() == key
	heading := bu.kind == pdfreflow.Heading
	switch st {
	case bilingual.StateSkipped, bilingual.StateNone:
		if !editing {
			return
		}
	}
	if bu.unit.Ref && st != bilingual.StateDone && st != bilingual.StateWaiting && st != bilingual.StateRunning && !editing {
		return
	}
	f := d.flow
	if st == bilingual.StateFailed {
		ui.Column().Key("card-"+key).Style(s.Gap(spaceTight), s.Padding(spaceGroup, spaceInset), s.Radius(8), s.Background(s.Palette.Danger.Alpha(0.06)),
			s.MarginBottom(f.fontSize*1.1), biCardTransition).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("这段没翻成：")+biErrText(err, d.host)).Style(s.FontSize(13), s.LineHeight(1.5), s.TextColor(s.Palette.Danger), s.Grow(1), s.Shrink(1))
				ui.Button(tr("重试")).OnClick(func() { d.retranslate(key) })
			})
			if biIs429(err) {
				ui.Text(tr("过一会儿点「重试」；常这样就到设置里把并发调低。")).Style(s.FontSize(11.5), s.TextColor(f.muted(0.5)))
			}
		})
		return
	}
	el := ui.Column().Key("card-"+key).Style(s.Gap(spaceGroup), s.MarginBottom(f.fontSize*1.1), biCardTransition)
	biApplyStyle(el, d.a.biStyle(), d.inkColor(), heading, bu.title)
	el.OnHover(func(in bool) {
		if in {
			d.hover.Set(key)
		} else if d.hover.Peek() == key {
			d.hover.Set("")
		}
	})
	el.Children(func() {
		if editing {
			d.editor(key)
			return
		}
		if st == bilingual.StateWaiting || st == bilingual.StateRunning {
			if st == bilingual.StateRunning {
				if live := d.job.Partial(key); live != "" {
					d.bodyText(live, heading, bu.title)
					return
				}
			}
			ink := d.inkColor()
			lines := []float32{1, 0.62}
			if heading {
				lines = []float32{0.4}
			}
			for _, w := range lines {
				ui.Box().Style(s.Height(f.fontSize*0.62), s.Width(f.columnWidth()*0.86*w), s.Radius(4), s.Background(ink.Alpha(0.09)), s.Margin(spaceTight, 0))
			}
			return
		}
		switch bu.kind {
		case pdfreflow.Table:
			d.tableCard(e.Text)
		case pdfreflow.TOC:
			d.tocCard(bu, e.Text)
		default:
			d.bodyText(e.Text, heading, bu.title)
		}
		if st == bilingual.StateDone {
			ui.Show(func() bool { return d.hover.Get() == key }, func() { d.actions(key, e) })
		}
	})
}

var biActionShadow = s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(0, 0, 0, 0.12)}

func (d *biDoc) actions(key string, e bilingual.Entry) {
	c := ui.Current()
	ui.Row().Style(s.Position(s.Absolute), s.Top(-13), s.Right(6), s.Gap(spaceTight), s.Padding(spaceHair), s.Radius(7),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Shadow(biActionShadow), s.ZIndex(5)).Children(func() {
		btn := func(icon, label string, click func()) {
			ui.ButtonBase().Label(label).Tooltip(label).OnClick(click).Style(s.Width(26), s.Height(22), s.Radius(5),
				s.Align(s.Center), s.Justify(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).Children(func() {
				ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
		}
		ui.DynamicOn(func() bool { return d.copied.Get() == key }, func(done bool) {
			icon := "copy"
			if done {
				icon = "check"
			}
			btn(icon, tr("复制"), func() {
				c.Clipboard().SetText(e.Text)
				d.copied.Set(key)
			})
		})
		btn("pencil", tr("编辑"), func() {
			d.editText.Set(e.Text)
			d.editKey.Set(key)
		})
		btn("refresh-cw", tr("重新翻译"), func() { d.retranslate(key) })
		btn("trash-2", tr("删除"), func() {
			d.job.Delete(key)
			d.sync()
		})
	})
}

func (d *biDoc) editor(key string) {
	editArea := ui.TextArea(d.editText).Lines(3, 12).Label(tr("编辑译文")).AutoFocus().Style(s.FontSize(14))
	if d.a != nil {
		d.a.trackReaderTextInput(editArea)
	}
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(tr("改过的段落不会被重翻覆盖")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
		ui.Button(tr("取消")).OnClick(func() { d.editKey.Set("") })
		ui.Button(tr("保存")).OnClick(func() {
			d.job.Edit(key, d.editText.Peek())
			d.editKey.Set("")
			d.sync()
		})
	})
}

func (d *biDoc) cardHeader(title, note string) {
	f := d.flow
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(d.inkColor()))
		if note != "" {
			ui.Text(note).Style(s.FontSize(11), s.TextColor(f.muted(0.5)), s.Shrink(1))
		}
	})
}

func (d *biDoc) tableCard(text string) {
	d.cardHeader(tr("整张表一起翻"), tr("行列由模型还原，复杂表格请对照原表"))
	rows := pdfreflow.ParseRows(text)
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	size := max(d.effectiveFontSize()-1.5, 10)
	ink := d.inkColor()
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		for ri, row := range rows {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceTight, 0), s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(ink.Alpha(0.1))).Children(func() {
				for ci := 0; ci < cols; ci++ {
					cell := ""
					if ci < len(row) {
						cell = row[ci]
					}
					t := ui.Text(cell).Style(s.FontSize(size), s.LineHeight(1.4), s.TextColor(ink), s.Basis(0), s.Grow(1), s.Shrink(1), s.MinWidth(0))
					if ri == 0 {
						t.Style(s.FontWeight(600))
					}
				}
			})
		}
	})
}

func (d *biDoc) tocCard(bu biUnit, text string) {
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
	d.cardHeader(tr("目录整页合成一张"), note)
	size := max(d.effectiveFontSize()-1, 10)
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
		for _, row := range pdfreflow.ParseRows(text) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spacePair)).Children(func() {
				ui.Text(row[0]).Style(s.FontSize(size), s.LineHeight(1.45), s.TextColor(d.inkColor()), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if len(row) > 1 {
					ui.Text(row[len(row)-1]).Style(s.FontSize(size-1), s.TextColor(f.muted(0.5)), s.Shrink(0))
				}
			})
		}
	})
}

type biStripState struct {
	kind    string
	done    int
	total   int
	refs    int
	failed  int
	err     string
	model   string
	noSaved bool
}

func (d *biDoc) stripState() biStripState {
	d.a.biRev().Get()
	if d.mode != biModeDual || d.job == nil {
		return biStripState{}
	}
	p := d.job.Progress()
	st := biStripState{done: p.Done, total: p.Total, refs: p.Refs, failed: p.Failed, model: d.model}
	switch {
	case d.noModel && p.Done < p.Total:
		st.kind = "nomodel"
	case p.Waiting+p.Running > 0:
		st.kind = "busy"
	case p.Failed > 0:
		st.kind = "failed"
		st.err = biErrShort(p.LastErr, d.host)
	case p.Missing > 0:
		st.kind = "missing"
	case !d.finished.IsZero() && time.Since(d.finished) < 4*time.Second:
		st.kind = "finished"
	default:
		return biStripState{}
	}
	return st
}

func (d *biDoc) strip() {
	if d.a != nil && d.tab != nil {
		d.a.pdf2zhStripForKey(d.tab.key)
	}
	ui.DynamicOn(d.stripState, d.stripBar)
}

func (d *biDoc) stripBar(st biStripState) {
	if st.kind == "" {
		return
	}
	frac := float32(-1)
	switch st.kind {
	case "busy":
		frac = 0
		if st.total > 0 {
			frac = float32(st.done) / float32(st.total)
		}
	case "finished":
		frac = 1
	}
	text := func(v string) ui.Element {
		return ui.Text(v).Style(s.FontSize(12), s.SingleLine(true))
	}
	sep := func() { ui.Text("·").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) }
	muted := func(v string) { text(v).Style(s.TextColor(s.Palette.TextMuted), s.Shrink(1)) }
	link := func(label string, click func()) {
		ui.ButtonBase().Label(label).OnClick(click).Style(s.Padding(spaceHair, spaceGroup), s.Radius(5),
			hoverFade(s.Background(s.Palette.SurfaceHover))).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Accent))
		})
	}
	body := func() {
		switch st.kind {
		case "nomodel":
			text(tr("还没配好模型。双语对照用「AI 问答」里的模型服务。")).Style(s.Shrink(1))
			link(tr("去设置"), d.a.openAISettings)
		case "busy":
			text(trf("正在翻译 %d / %d 段", st.done, st.total))
			if st.model != "" {
				sep()
				muted(st.model)
			}
			if st.refs > 0 {
				sep()
				muted(trf("参考文献 %d 段跳过", st.refs))
			}
			sep()
			link(tr("停止"), func() {
				d.job.Stop()
				d.sync()
			})
		case "failed":
			text(trf("译完 %d / %d 段", st.done, st.total))
			sep()
			text(trf("%d 段没翻成：", st.failed)+st.err).Style(s.TextColor(s.Palette.Danger), s.Shrink(1))
			sep()
			link(trf("重试 %d 段", st.failed), func() {
				d.ensureTranslator()
				d.job.Retry()
				d.sync()
			})
		case "missing":
			label := tr("开始翻译")
			if st.done == 0 {
				text(trf("这篇还没翻，共 %d 段", st.total))
			} else {
				text(trf("已翻 %d / %d 段", st.done, st.total))
				label = tr("接着翻")
			}
			sep()
			link(label, func() {
				d.startAll()
				d.sync()
			})
		case "finished":
			text(trf("这本书已经译完，%d 段", st.done))
		}
	}
	ui.Column().Key("bi-strip").Style(s.Width(s.Fill), s.Height(33), s.NoShrink(true), s.Overflow(s.Clip), s.Background(s.Palette.Surface), biStripTransition).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Padding(0, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(body)
		bar := ui.Row().Style(s.Width(s.Fill), s.Height(2))
		if frac < 0 {
			bar.Style(s.Background(s.Palette.Border))
			return
		}
		bar.Children(func() {
			ui.Box().Style(s.Height(2), s.Grow(frac), s.Basis(0), s.Background(s.Palette.Accent))
			ui.Box().Style(s.Height(2), s.Grow(1-frac), s.Basis(0), s.Background(s.Palette.Border))
		})
		ui.Divider()
	})
}

type biSegState struct {
	mode    biMode
	on      bool
	reflow  bool
	export  bool
	busy    bool
	drop    bool
	hasFlow bool
}

func (a *App) biSegState(tab *readerTab) biSegState {
	a.biRev().Get()
	a.sig().prefsRev.Get()
	a.pdf2zhRevSig().Get()
	st := biSegState{on: a.biEnabled(), reflow: a.reflowOn(), mode: biModePDF}
	if tab.bi != nil {
		st.mode = tab.bi.mode
		st.hasFlow = tab.bi.flow != nil
		if allowed := a.biAllowedMode(st.mode); allowed != st.mode {
			st.mode, st.drop = allowed, true
		}
	}
	st.export = st.on && tab.att != 0 && tab.r != nil
	if j := a.pdf2zhJobs[tab.key]; j != nil && j.state == pdf2zhRunning {
		st.busy = true
	}
	return st
}

func (a *App) readerTabTypingMask(tab *readerTab) uint32 {
	if a == nil || tab == nil {
		return 0
	}
	var mask uint32
	setBit := func(bit uint, on bool) {
		if on {
			mask |= 1 << bit
		}
	}
	if tab.bi != nil && tab.bi.mode != biModePDF && tab.bi.flow != nil {
		editing := tab.bi.editKey != nil && tab.bi.editKey.Get() != ""
		f := tab.bi.flow
		fsg := f.sig()
		fsg.focusSearch.Get()
		fsg.commentKey.Get()
		fsg.active.Get()
		fsg.query.Get()
		fsg.annotQ.Get()
		fsg.tocQ.Get()
		searchFocused := f.searchEl != nil && f.searchEl.Valid() && f.searchEl.Focused()
		popFocused := f.popCommentEl.Focused()
		cardFocused := f.cardCommentEl.Focused()
		setBit(0, editing || f.isTyping())
		setBit(1, f.focusSearch)
		setBit(2, searchFocused)
		setBit(3, popFocused)
		setBit(7, cardFocused)
		setBit(8, editing)
		return mask
	}
	if tab.r != nil {
		if tab.r.readerPane != nil {
			tab.r.sig().rev.Get()
		}
		searchFocused := tab.r.searchEl.Focused()
		pageFocused := tab.r.pageBoxEl.Focused()
		st := sidebarUI(tab.r)
		popFocused := st.popCommentEl.Focused()
		commentFocused := st.commentEl.Focused()
		tagFocused := st.tagEl.Focused()
		setBit(0, tab.r.isReaderTyping() || tab.r.focusSearch)
		setBit(1, tab.r.focusSearch)
		setBit(2, searchFocused)
		setBit(3, popFocused)
		setBit(4, commentFocused)
		setBit(5, tagFocused)
		setBit(6, pageFocused)
		return mask
	}
	return 0
}

func (a *App) biSegment(tab *readerTab) {
	if tab == nil {
		return
	}
	c := ui.Current()
	ui.Watch(func() uint32 {
		a.biRev().Get()
		return a.readerTabTypingMask(tab)
	}, func(_, _ uint32) {
		c.Post(a.syncEditMenu)
	})
	ui.DynamicOn(func() biSegState { return a.biSegState(tab) }, func(st biSegState) {
		if st.drop {
			c.Post(func() {
				if tab.bi != nil {
					tab.bi.setMode(a.biAllowedMode(tab.bi.mode))
				}
			})
		}
		a.biSegmentBar(tab, st)
	})
}

func (a *App) biSegmentBar(tab *readerTab, st biSegState) {
	type seg struct {
		m     biMode
		label string
		tip   string
	}
	segs := []seg{
		{biModePDF, tr("原版 PDF"), tr("保留 PDF 原始固定排版")},
	}
	if st.reflow {
		segs = append(segs, seg{biModeRead, tr("重排阅读"), tr("提取为单栏流式排版，便于连续阅读")})
	}
	if st.on {
		segs = append(segs, seg{biModeDual, tr("双语对照"), tr("原文与译文逐段对照阅读")})
	}
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Margin(0, spaceGroup, 0, 0)).Children(func() {
		if len(segs) > 1 {
			ui.Row().Style(s.Padding(spaceHair), s.Gap(spaceHair), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1),
				s.BorderColor(s.Palette.Border), s.Align(s.Center)).Label(tr("阅读方式")).Children(func() {
				for _, sg := range segs {
					sg := sg
					active := sg.m == st.mode
					col := s.Palette.TextMuted
					b := ui.ButtonBase().Key(sg.label).Label(sg.label).Tooltip(sg.tip).Style(s.Height(24), s.Padding(0, spaceGroup), s.Radius(6),
						s.Align(s.Center), s.Justify(s.Center))
					if active {
						col = s.Palette.Accent
					} else {
						b.Style(hoverFade(s.Background(s.Palette.SurfaceHover)))
						b.OnClick(func() { a.biDocFor(tab).setMode(sg.m) })
					}
					b.Children(func() {
						if active {
							ui.Box().Key("pill").PassThrough(true).Style(
								s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
								s.Radius(6), s.Background(s.Palette.Accent.Alpha(0.13)),
								ui.Animate(&ui.Transition{
									Animation: biSegPillSpring,
									Match:     biSegPillMatch{key: tab.key},
								}),
							)
						}
						ui.Text(sg.label).Style(
							s.FontSize(12), s.FontWeight(500), s.TextColor(col), s.SingleLine(true), s.ZIndex(1),
							ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}}),
						)
					})
				}
			})
		}
		if st.mode != biModePDF && tab.bi != nil && tab.bi.flow != nil {
			f := tab.bi.flow
			fsg := f.sig()
			ui.Row().Style(
				s.Padding(spaceHair), s.Gap(spaceHair), s.Radius(8),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Align(s.Center),
			).Label(tr("阅读模式缩放")).Children(func() {
				ui.ButtonBase().Label(tr("缩小")).Tooltip(tr("缩小")+" (Cmd/Ctrl+-)").
					Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
					OnClick(f.zoomOut).Children(func() {
					ui.Icon(icons.Get("minus")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
				ui.ButtonBase().Label(tr("重置缩放")).Tooltip(tr("重置缩放")+" (Cmd/Ctrl+0)").
					Style(s.Height(24), s.Padding(0, spaceTight), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
					OnClick(f.zoomReset).Children(func() {
					ui.Text(func() string {
						fsg.fontSize.Get()
						return strconv.Itoa(f.zoomPercent()) + "%"
					}).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
				})
				ui.ButtonBase().Label(tr("放大")).Tooltip(tr("放大")+" (Cmd/Ctrl++)").
					Style(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
					OnClick(f.zoomIn).Children(func() {
					ui.Icon(icons.Get("plus")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
		if !st.export {
			return
		}
		col := s.Palette.TextMuted
		label := tr("导出双语 PDF")
		exp := ui.ButtonBase().Label(tr("导出双语 PDF")).Tooltip(tr("PDF 全文翻译（保留排版导出双语或纯译文 PDF）")).Disabled(st.busy).
			Style(s.Height(32), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1),
				s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center))
		if st.busy {
			col = s.Palette.Accent
			label = tr("翻译中…")
		} else {
			exp.Style(hoverFade(s.Background(s.Palette.SurfaceHover)))
			exp.OnClick(func() { a.openPDF2ZHDialog([]int64{tab.att}) })
		}
		exp.Children(func() {
			ui.Icon(icons.Get("download")).Style(s.FontSize(13), s.TextColor(col))
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(col), s.SingleLine(true))
		})
	})
}

type biPhase struct {
	flow   bool
	failed string
	gen    int
}

func (d *biDoc) phase() biPhase {
	d.a.biRev().Get()
	if d.flow != nil {
		return biPhase{flow: true, gen: d.gen}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ready {
		return biPhase{flow: true, gen: d.gen}
	}
	return biPhase{failed: d.failed}
}

func (d *biDoc) view() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		d.toolbarView()
		ui.Divider()
		d.bodyView()
	})
}

func (d *biDoc) toolbarView() {
	c := ui.Current()
	ui.DynamicOn(d.phase, func(p biPhase) {
		if !p.flow {
			d.messageToolbar()
			return
		}
		if d.flow == nil {
			if !d.ensureFlow() {
				c.Post(d.sync)
				d.messageToolbar()
				return
			}
			d.flow.syncTheme(ui.Untrack(func() bool { return c.Theme().Dark }))
		}
		d.flow.toolbarOnlyView()
	})
}

func (d *biDoc) bodyView() {
	c := ui.Current()
	ui.Watch(d.a.sig().prefsRev.Get, func(_, _ int) { c.Post(d.sync) })
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
		ui.DynamicOn(d.phase, func(p biPhase) {
			if !p.flow {
				d.messageBody(p.failed)
				return
			}
			if d.flow == nil && !d.ensureFlow() {
				c.Post(d.sync)
				return
			}
			if d.mode == biModeDual {
				d.ensureJob()
			}
			f := d.flow
			ui.Watch(f.scrollState().Y, func(y, prev float32) {
				if y != prev {
					c.Post(d.autoSave)
				}
			})
			f.bodyOnlyView()
			c.Post(func() {
				f.uiMu.Lock()
				f.uiCtx = c
				f.uiMu.Unlock()
				f.applyThemeSignals(ui.Untrack(func() bool { return c.Theme().Dark }))
			})
			d.a.pdf2zhDialog()
		})
	})
}

func (d *biDoc) messageToolbar() {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Toolbar(func() {
		ui.Text(d.tab.title).Style(s.FontSize(12), s.SingleLine(true), s.Shrink(1))
		ui.Spacer()
		d.a.biSegment(d.tab)
	}).DragWindow().Label(tr("阅读器工具栏")).Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, 44)), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
	}))
}

func (d *biDoc) messageBody(failed string) {
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Align(s.Center), s.Justify(s.Center), s.Gap(spacePair)).Children(func() {
		back := func() {
			ui.Button(tr("回到原版")).OnClick(func() { d.setMode(biModePDF) })
		}
		switch failed {
		case "":
			ui.Text(tr("正在把 PDF 重排成阅读模式…")).Style(s.FontSize(13), muted)
		case "notext":
			ui.Icon(icons.Get("text-select")).Style(s.FontSize(26), muted)
			ui.Text(tr("这个 PDF 没有可重排的文字")).Style(s.FontSize(14))
			ui.Text(tr("可能是扫描版。先做文字识别，再回来用阅读模式。")).Style(s.FontSize(12), muted)
			back()
		default:
			ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(26), muted)
			ui.Text(tr("重排没成功")).Style(s.FontSize(14))
			ui.Text(failed).Style(s.FontSize(12), muted, s.MaxLines(3))
			back()
		}
	})
}
