package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/ocrpdf"
	"gotero/internal/pdf"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

const (
	ocrRunning = iota + 1
	ocrFinished
	ocrFailed
)

const (
	ocrFailMsg        = "识别没完成，原文件没有改动"
	ocrUnavailableMsg = "这台电脑用不了系统文字识别，原文件没有改动"
	ocrChangedMsg     = "识别期间文件被改过，这次没有写入，重试一下"
	ocrHintMsg        = "这份 PDF 是扫描件，选不了字，也搜不到内容"
	ocrHelpMsg        = "把识别出的文字写进这份 PDF，之后能选字、能搜索，页面看起来不变。语言自动判断，已经有文字的页面会跳过。"
	ocrNoteMsg        = "完成后会替换原文件，批注不受影响。"
	ocrHintPrefPrefix = "reader.ocrHintClosed."
)

var ocrRecognizeFn func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)

var ocrAvailableFn = ocr.Available

var ocrPrewarmFn = ocr.Prewarm

var (
	ocrRevMu       sync.Mutex
	ocrRevMap      = map[*App]*ui.Signal[int]{}
	ocrReaderMu    sync.Mutex
	ocrReaderMap   = map[*nativeReader]*ocrReaderState{}
)

type ocrReaderState struct {
	once          sync.Once
	checked       bool
	scannedVal    bool
	hintClosedVal bool
	scanned       *ui.Signal[bool]
	hintClosed    *ui.Signal[bool]
}

func (st *ocrReaderState) initSignals() {
	st.once.Do(func() {
		st.scanned = ui.NewSignal(st.scannedVal)
		st.hintClosed = ui.NewSignal(st.hintClosedVal)
	})
}

func (st *ocrReaderState) setScanned(v bool) {
	st.scannedVal = v
	if st.scanned != nil {
		st.scanned.Set(v)
	}
}

func (st *ocrReaderState) setHintClosed(v bool) {
	st.hintClosedVal = v
	if st.hintClosed != nil {
		st.hintClosed.Set(v)
	}
}

func (a *App) ocrRevSig() *ui.Signal[int] {
	h := a.hostApp()
	ocrRevMu.Lock()
	defer ocrRevMu.Unlock()
	sig := ocrRevMap[h]
	if sig == nil {
		sig = ui.NewSignal(0)
		ocrRevMap[h] = sig
	}
	return sig
}

func ocrReaderStateFor(r *nativeReader) *ocrReaderState {
	ocrReaderMu.Lock()
	defer ocrReaderMu.Unlock()
	st := ocrReaderMap[r]
	if st == nil {
		st = &ocrReaderState{}
		ocrReaderMap[r] = st
	}
	return st
}

type ocrJob struct {
	attID    int64
	key      string
	path     string
	done     int
	total    int
	state    int
	ocrPages int
	skipped  int
	msg      string
	cancel   context.CancelFunc
	pages    []int
	sum      [32]byte
	written  bool
}

type ocrOutcome struct {
	state    int
	msg      string
	ocrPages int
	skipped  int
	data     []byte
	fulltext string
}

type ocrFile struct {
	id    int64
	key   string
	title string
	path  string
}

type ocrDialogState struct {
	once      sync.Once
	openSig   *ui.Signal[bool]
	rev       *ui.Signal[int]
	selSig    *ui.Signal[int]
	allSig    *ui.Signal[bool]
	rangeSig  *ui.Signal[string]
	open      bool
	files     []ocrFile
	sel       int
	all       bool
	rangeText string
	pages     int
}

func (d *ocrDialogState) init() {
	d.once.Do(func() {
		d.openSig = ui.NewSignal(d.open)
		d.rev = ui.NewSignal(0)
		d.selSig = ui.NewSignal(d.sel)
		d.allSig = ui.NewSignal(d.all)
		d.rangeSig = ui.NewSignal(d.rangeText)
	})
}

func (r *nativeReader) readingColumn() {
	r.ocrDetectScanned()
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		r.ocrStrip()
		r.pdf2zhStrip()
		r.splitArea()
		if r.opts.App != nil {
			r.opts.App.ocrDialog()
			r.opts.App.pdf2zhDialog()
		}
	})
}

func (r *nativeReader) ocrDetectScanned() {
	st := ocrReaderStateFor(r)
	if st.checked {
		return
	}
	st.checked = true
	if r.opts.ReadOnly || !ocrAvailableFn() || !r.ocrIsPDF() {
		return
	}
	if r.opts.Pref != nil && r.opts.Pref(ocrHintPrefPrefix+r.opts.Key, "") == "1" {
		st.hintClosedVal = true
		return
	}
	if r.doc == nil {
		return
	}
	for i := 0; i < min(5, r.pages); i++ {
		if ocrPageChars(r.docText(i)) >= 20 {
			return
		}
	}
	st.scannedVal = true
	if r.opts.App != nil {
		r.opts.App.triggerOCRPrewarm()
	}
}

func (r *nativeReader) docText(page int) []string {
	if r.doc == nil {
		return nil
	}
	quads, err := r.doc.Text(context.Background(), page)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(quads))
	for _, q := range quads {
		out = append(out, q.Text)
	}
	return out
}

func ocrPageChars(texts []string) int {
	n := 0
	for _, str := range texts {
		for _, ch := range str {
			if !unicode.IsSpace(ch) {
				n++
			}
		}
	}
	return n
}

func (r *nativeReader) ocrIsPDF() bool {
	a := r.opts.App
	if a == nil || a.st == nil {
		return false
	}
	att, err := a.st.Attachment(context.Background(), r.opts.Key)
	if err != nil {
		return false
	}
	return att.ContentType == "application/pdf"
}

func (r *nativeReader) ocrStrip() {
	a := r.opts.App
	if a == nil {
		return
	}
	rev := a.ocrRevSig()
	st := ocrReaderStateFor(r)
	st.initSignals()
	ui.Dynamic(func() {
		rev.Get()
		job, ok := a.ocrJobs[r.opts.Key]
		if !ok {
			if !st.scanned.Get() || st.hintClosed.Get() {
				return
			}
			r.ocrHintStrip()
			return
		}
		switch job.state {
		case ocrRunning:
			ocrBar().Children(func() {
				ui.Text(ocrRunningText(job.done, job.total)).Style(s.FontSize(12), s.SingleLine(true))
				value := 0.0
				if job.total > 0 {
					value = float64(job.done) / float64(job.total)
				}
				ui.ProgressBar(value).Style(s.Grow(1)).Label(tr("识别进度"))
				ui.Button(tr("取消")).OnClick(func() {
					if job.cancel != nil {
						job.cancel()
					}
				})
			})
		case ocrFinished:
			ocrBar().Children(func() {
				ui.Icon(icons.Get("check")).Style(s.FontSize(14), s.TextColor(s.Palette.Success))
				ui.Text(ocrDoneText(job)).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true))
				ocrCloseButton(func() {
					delete(a.ocrJobs, job.key)
					bumpRev(rev)
				})
			})
		default:
			ocrBar().Children(func() {
				ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(14), s.TextColor(s.Palette.Danger))
				ui.Text(tr(job.msg)).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true))
				ui.Button(tr("重试")).OnClick(func() {
					a.startOCR(job.attID, job.key, job.path, job.pages)
				})
				ocrCloseButton(func() {
					delete(a.ocrJobs, job.key)
					bumpRev(rev)
				})
			})
		}
	})
}

func (r *nativeReader) ocrHintStrip() {
	st := ocrReaderStateFor(r)
	ocrBar().Children(func() {
		ui.Icon(icons.Get("square-dashed")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr(ocrHintMsg)).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true))
		ui.Button(tr("识别文字")).OnClick(func() {
			if a := r.opts.App; a != nil {
				if id := a.ocrAttID(r.opts.Key); id != 0 {
					a.openOCRDialog([]int64{id})
				}
			}
		})
		ocrCloseButton(func() {
			st.hintClosed.Set(true)
			if r.opts.PrefSet != nil {
				_ = r.opts.PrefSet(ocrHintPrefPrefix+r.opts.Key, "1")
			}
		})
	})
}

func ocrBar() ui.Element {
	return ui.Row().Style(
		s.Height(36), s.NoShrink(true), s.Width(s.Fill),
		s.Padding(0, spaceGroup, 0, spacePair), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(s.Palette.Border),
	).Label(tr("文字识别"))
}

func ocrCloseButton(onClick func()) {
	ui.ButtonBase().Style(s.Width(22), s.Height(22)).Label(tr("关闭")).Tooltip(tr("关闭提示")).OnClick(onClick).Children(func() {
		ui.Icon(icons.Get("x")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func ocrRunningText(done, total int) string {
	if total <= 0 {
		return tr("正在准备识别…")
	}
	if done <= 0 {
		return trf("正在准备识别，共 %d 页…", total)
	}
	return trf("正在识别文字，第 %d / %d 页", done, total)
}

func (a *App) ocrPrewarmLevel() (ocr.Level, bool) {
	if a == nil || !ocrAvailableFn() || ocrPrewarmFn == nil {
		return 0, false
	}
	if a.ocrSavedEngine() == ocr.EngineONNX {
		return 0, false
	}
	langs := a.ocrSavedLanguages()
	if a.ocrSavedFast() && len(langs) > 0 && modelmgr.RouteModelPack(langs) == modelmgr.PackPPOCRv5Latin {
		return ocr.LevelFast, true
	}
	return ocr.LevelAccurate, true
}

func (a *App) triggerOCRPrewarm() {
	level, ok := a.ocrPrewarmLevel()
	if !ok {
		return
	}
	ocrPrewarmFn(level)
}

func (a *App) ocrInitialTotal(key, path string, pages []int) int {
	if len(pages) > 0 {
		return len(pages)
	}
	if tab := a.ocrTab(key); tab != nil && tab.r != nil && tab.r.pages > 0 {
		return tab.r.pages
	}
	if a.ocrDlg.sel >= 0 && a.ocrDlg.sel < len(a.ocrDlg.files) &&
		a.ocrDlg.files[a.ocrDlg.sel].key == key && a.ocrDlg.pages > 0 {
		return a.ocrDlg.pages
	}
	if n := a.ocrPageCount(key); n > 0 {
		return n
	}
	if path != "" {
		if pdoc, err := pdf.OpenFile(path, pdf.Options{}); err == nil {
			n := pdoc.NumPages()
			pdoc.Close()
			return n
		}
	}
	return 0
}

func ocrDoneText(job *ocrJob) string {
	if job.msg != "" {
		return job.msg
	}
	switch {
	case job.ocrPages == 0:
		return tr("没有需要识别的页面，都已经有文字了")
	case job.skipped == 0:
		return trf("识别完成：%d 页写入了文字", job.ocrPages)
	}
	return trf("识别完成：%d 页写入了文字，%d 页本来就有文字，跳过了", job.ocrPages, job.skipped)
}

func (a *App) startOCR(attID int64, key, path string, pages []int) {
	if a.ocrJobs == nil {
		a.ocrJobs = map[string]*ocrJob{}
	}
	if j, ok := a.ocrJobs[key]; ok && j.state == ocrRunning {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	total := a.ocrInitialTotal(key, path, pages)
	job := &ocrJob{attID: attID, key: key, path: path, total: total, state: ocrRunning, cancel: cancel, pages: pages}
	a.ocrJobs[key] = job
	if a.ocrTab(key) == nil {
		a.setStatus(ocrRunningText(0, total))
	}
	bumpRev(a.ocrRevSig())
	go func() {
		out := a.ocrRun(ctx, job)
		cancel()
		a.onUI(func() { a.ocrDone(job, out) })
	}()
}

func (a *App) ocrEngine() pdfapi.Engine {
	if eng := a.nativeEngine(); eng != nil {
		return eng
	}
	return pdfengine.Engine{}
}

func (a *App) ocrRun(ctx context.Context, job *ocrJob) ocrOutcome {
	out := ocrOutcome{state: ocrFinished}
	fail := func(msg string) ocrOutcome {
		out.state, out.msg = ocrFailed, msg
		return out
	}
	data, err := os.ReadFile(job.path)
	if err != nil {
		return fail(ocrFailMsg)
	}
	sum := sha256.Sum256(data)
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return fail(ocrFailMsg)
	}
	defer doc.Close()
	langs := a.ocrSavedLanguages()
	fast := a.ocrSavedFast() && len(langs) > 0 && modelmgr.RouteModelPack(langs) == modelmgr.PackPPOCRv5Latin
	res, err := ocrpdf.Run(ctx, doc, ocrpdf.Options{
		Pages:     job.pages,
		Languages: langs,
		Fast:      fast,
		Engine:    a.ocrSavedEngine(),
		ModelDir:  a.ocrModelDir(),
		Recognize: ocrRecognizeFn,
		Progress: func(done, total int) {
			a.ocrProgress(job, done, total)
		},
	})
	out.ocrPages, out.skipped = res.OCRPages, res.SkippedPages
	if err != nil {
		if errors.Is(err, ocr.ErrUnavailable) {
			return fail(ocrUnavailableMsg)
		}
		return fail(ocrFailMsg)
	}
	if res.Data == nil {
		return out
	}
	job.sum = sum
	out.data = res.Data
	if text, _, terr := importer.EngineTextSource(a.ocrEngine())(ctx, job.key, res.Data); terr == nil {
		out.fulltext = text
	}
	return out
}

func (a *App) updateOCRFulltext(attID int64, fulltext string) error {
	if a.st == nil || attID == 0 {
		return nil
	}
	if fulltext != "" {
		if err := a.st.SetItemFullText(attID, fulltext); err != nil {
			return err
		}
	}
	return a.st.ReindexFulltextItem(attID)
}

func (a *App) ocrProgress(job *ocrJob, done, total int) {
	a.onUI(func() {
		if a.ocrJobs[job.key] != job {
			return
		}
		job.done, job.total = done, total
		if a.ocrTab(job.key) == nil {
			a.setStatus(ocrRunningText(done, total))
		}
		bumpRev(a.ocrRevSig())
	})
}

func ocrWriteAttachmentAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gotero-ocr-*.pdf")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if info, err := os.Stat(path); err == nil {
		_ = os.Chmod(tmp, info.Mode().Perm())
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (a *App) ocrDone(job *ocrJob, out ocrOutcome) {
	if a.ocrJobs[job.key] != job {
		return
	}
	if out.data == nil {
		a.ocrFinishUI(job, out.state, out.msg, out.ocrPages, out.skipped, false, nil, nil)
		return
	}
	a.bg(func() {
		cur, err := os.ReadFile(job.path)
		if err != nil || sha256.Sum256(cur) != job.sum {
			a.onUI(func() {
				a.ocrFinishUI(job, ocrFailed, ocrChangedMsg, out.ocrPages, out.skipped, false, nil, nil)
			})
			return
		}
		a.onUI(func() {
			if a.ocrJobs[job.key] != job {
				return
			}
			biModes := a.resetBilingualForPath(job.path)
			released := a.releaseReaderDocsForPath(job.path, nil)
			a.bg(func() {
				state, msg, written := out.state, out.msg, false
				if err := ocrWriteAttachmentAtomic(job.path, out.data); err != nil {
					state, msg = ocrFailed, ocrFailMsg
				} else {
					written = true
				}
				if written {
					if err := a.updateOCRFulltext(job.attID, out.fulltext); err != nil {
						msg = tr("识别完成，但全文索引没更新：") + err.Error()
					}
				}
				a.onUI(func() {
					a.ocrFinishUI(job, state, msg, out.ocrPages, out.skipped, written, released, biModes)
				})
			})
		})
	})
}

func (a *App) ocrFinishUI(job *ocrJob, state int, msg string, ocrPages, skipped int, written bool, released []*nativeReader, biModes map[*readerTab]biMode) {
	if a.ocrJobs[job.key] != job {
		for _, rd := range released {
			if !rd.closed {
				_ = rd.reopenDocument()
			}
		}
		a.restoreBilingualModes(biModes)
		return
	}
	job.state, job.msg = state, msg
	job.ocrPages, job.skipped = ocrPages, skipped
	job.written = written
	tab := a.ocrTab(job.key)
	if tab == nil {
		for _, rd := range released {
			if rd.closed {
				continue
			}
			_ = rd.reopenDocument()
			if job.written {
				ocrReaderStateFor(rd).setScanned(false)
			}
		}
		a.restoreBilingualModes(biModes)
		a.setStatus(ocrDoneText(job))
		delete(a.ocrJobs, job.key)
		bumpRev(a.ocrRevSig())
		return
	}
	if !job.written {
		for _, rd := range released {
			if rd.closed {
				continue
			}
			if rerr := rd.reopenDocument(); rerr != nil {
				rd.status = tr("重新打开失败：") + rerr.Error()
			}
		}
		a.restoreBilingualModes(biModes)
		bumpRev(a.ocrRevSig())
		return
	}
	r := tab.r
	page := r.currentPage()
	if err := r.reopenDocument(); err != nil {
		for _, rd := range released {
			if rd != r && !rd.closed {
				_ = rd.reopenDocument()
			}
		}
		a.restoreBilingualModes(biModes)
		r.status = tr("文字已写进 PDF，但刷新失败，关掉这个标签再打开就行")
		ocrReaderStateFor(r).setScanned(false)
		bumpRev(a.ocrRevSig())
		return
	}
	r.reopenAttachmentTabs()
	r.openPage = page
	ocrReaderStateFor(r).setScanned(false)
	a.restoreBilingualModes(biModes)
	bumpRev(a.ocrRevSig())
}

func (a *App) resetBilingualForPath(path string) map[*readerTab]biMode {
	var modes map[*readerTab]biMode
	for _, tab := range a.allTabs() {
		if tab == nil || tab.r == nil || tab.bi == nil {
			continue
		}
		p, err := a.attachmentFilePath(tab.r.opts.Key)
		if (err != nil || p == "") && tab.att != 0 {
			p, err = a.ocrFilePath(tab.att)
		}
		if err != nil || p != path {
			continue
		}
		if tab.bi.mode != biModePDF {
			if modes == nil {
				modes = map[*readerTab]biMode{}
			}
			modes[tab] = tab.bi.mode
		}
		tab.bi.close()
		tab.bi = nil
	}
	return modes
}

func (a *App) restoreBilingualModes(modes map[*readerTab]biMode) {
	for tab, mode := range modes {
		if tab == nil || tab.r == nil || tab.r.doc == nil {
			continue
		}
		if bi := a.biDocFor(tab); bi != nil {
			bi.setMode(mode)
		}
	}
}

func (a *App) ocrTab(key string) *readerTab {
	for _, tab := range a.allTabs() {
		if tab != nil && tab.r != nil && tab.key == key {
			return tab
		}
	}
	return nil
}

func (a *App) ocrAttID(key string) int64 {
	att, err := a.st.Attachment(context.Background(), key)
	if err != nil {
		return 0
	}
	id, err := a.st.ItemIDByKey(att.LibraryID, key)
	if err != nil {
		return 0
	}
	return id
}

func (a *App) ocrFilePath(id int64) (string, error) {
	if p, err := a.filePathOf(id); err == nil && p != "" {
		return p, nil
	}
	if a.st == nil {
		return "", fmt.Errorf("store is nil")
	}
	p, err := a.st.AttachmentLocalPath(id)
	if err != nil {
		return "", err
	}
	if p == "" {
		return "", fmt.Errorf("这个附件没有文件")
	}
	return p, nil
}

func (a *App) ocrFiles(ids []int64) []ocrFile {
	var out []ocrFile
	seen := map[int64]bool{}
	add := func(id int64, title string) {
		if seen[id] {
			return
		}
		path, err := a.ocrFilePath(id)
		if err != nil {
			return
		}
		key, err := a.st.ItemKey(id)
		if err != nil {
			return
		}
		if title == "" {
			title = filepath.Base(path)
		}
		seen[id] = true
		out = append(out, ocrFile{id: id, key: key, title: title, path: path})
	}
	for _, id := range ids {
		if _, ct, err := a.st.AttachmentPath(id); err == nil {
			if ct == "application/pdf" {
				title := ""
				if d, err := a.st.Detail(id); err == nil {
					title = d.Title
				}
				add(id, title)
			}
			continue
		}
		d, err := a.st.Detail(id)
		if err != nil {
			continue
		}
		for _, att := range d.Attachments {
			if att.Subtype == "application/pdf" {
				add(att.ID, att.Title)
			}
		}
	}
	return out
}

func (a *App) canOCR(ids []int64) bool {
	on := a.st == nil || a.st.PrefBool("ocr.on", true)
	return on && len(ids) == 1 && a.ocrAnyAvailable() && len(a.ocrFiles(ids)) > 0
}

func (a *App) openOCRDialog(ids []int64) {
	files := a.ocrFiles(ids)
	if len(files) == 0 {
		a.setStatus(tr("没有可以识别的 PDF 文件"))
		return
	}
	d := &a.ocrDlg
	d.init()
	d.open = true
	d.files = files
	d.sel = 0
	d.all = true
	d.rangeText = ""
	d.pages = a.ocrPageCount(files[0].key)
	d.selSig.Set(0)
	d.allSig.Set(true)
	d.rangeSig.Set("")
	d.openSig.Set(true)
	bumpRev(d.rev)
	a.triggerOCRPrewarm()
}

func (a *App) ocrPageCount(key string) int {
	doc, dispose, err := a.openNativeDocument(key)
	if err == nil && doc != nil {
		n := doc.PageCount()
		doc.Close()
		if dispose != nil {
			dispose()
		}
		return n
	}
	if a.st == nil {
		return 0
	}
	id := a.ocrAttID(key)
	if id == 0 {
		return 0
	}
	path, err := a.ocrFilePath(id)
	if err != nil {
		return 0
	}
	pdoc, err := pdf.OpenFile(path, pdf.Options{})
	if err != nil {
		return 0
	}
	n := pdoc.NumPages()
	pdoc.Close()
	return n
}

func (a *App) ocrDialog() {
	c := ui.Current()
	d := &a.ocrDlg
	d.init()
	marginModal(d.openSig, func() {
		t := themeSnap(c)
		ui.Column().Style(s.Width(420-2*t.Space(5)), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("识别文字")).Style(s.FontWeight(s.Bold))
			ui.Text(tr(ocrHelpMsg)).Style(s.FontSize(12))
			ui.Dynamic(func() {
				d.rev.Get()
				if len(d.files) > 1 {
					ui.Column().Style(s.Gap(spaceTight)).Children(func() {
						ui.RadioGroup(func() {
							for i, f := range d.files {
								idx := i
								key := f.key
								ui.Radio(d.selSig, idx, f.title).OnChange(func() {
									d.sel = d.selSig.Peek()
									d.pages = a.ocrPageCount(key)
									bumpRev(d.rev)
								})
							}
						})
					})
				}
			})
			ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
				ui.RadioGroup(func() {
					ui.DynamicOn(d.rev.Get, func(int) {
						ui.Radio(d.allSig, true, trf("全部页面（%d 页）", d.pages)).Style(s.FontSize(12)).OnChange(func() {
							d.all = d.allSig.Peek()
						})
					})
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Radio(d.allSig, false, tr("页面范围")).Style(s.FontSize(12)).OnChange(func() {
							d.all = d.allSig.Peek()
						})
						ui.TextInput(d.rangeSig).Placeholder(tr("比如 1-20")).
							OnChange(func() { d.rangeText = d.rangeSig.Peek() }).
							Disabled(d.allSig).Style(s.Width(110)).Label(tr("页面范围"))
					})
				})
			})
			ui.Text(tr(ocrNoteMsg)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			rangeOK := func() bool {
				d.rev.Get()
				d.allSig.Get()
				d.rangeSig.Get()
				_, ok := a.ocrRangePages()
				return ok
			}
			ui.Show(func() bool { return !rangeOK() }, func() {
				ui.Text(func() string {
					d.rev.Get()
					return trf("页码范围不对（共 %d 页）", d.pages)
				}).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					d.open = false
					d.openSig.Set(false)
				})
				ui.PrimaryButton(tr("开始识别")).Disabled(func() bool { return !rangeOK() }).OnClick(func() {
					if pages, ok := a.ocrRangePages(); ok {
						a.confirmOCR(pages)
					}
				})
			})
		})
	})
	ui.Watch(d.openSig.Get, func(open, _ bool) {
		d.open = open
	})
}

func (a *App) ocrRangePages() ([]int, bool) {
	d := &a.ocrDlg
	d.init()
	all := d.all
	if d.allSig != nil {
		all = d.allSig.Peek()
	}
	if all {
		return nil, true
	}
	rt := d.rangeText
	if d.rangeSig != nil && d.rangeSig.Peek() != "" {
		rt = d.rangeSig.Peek()
	}
	pages, err := parsePageRange(rt, d.pages)
	if err != nil {
		return nil, false
	}
	return pages, true
}

func (a *App) confirmOCR(pages []int) {
	d := &a.ocrDlg
	d.init()
	if d.sel < 0 || d.sel >= len(d.files) {
		return
	}
	f := d.files[d.sel]
	d.open = false
	d.openSig.Set(false)
	a.startOCR(f.id, f.key, f.path, pages)
}

func parsePageRange(str string, pages int) ([]int, error) {
	str = strings.TrimSpace(str)
	if str == "" {
		return nil, errors.New("empty page range")
	}
	var out []int
	for _, part := range strings.Split(str, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("invalid page range %q", part)
		}
		if a, b, ok := strings.Cut(part, "-"); ok {
			start, err := strconv.Atoi(strings.TrimSpace(a))
			if err != nil {
				return nil, err
			}
			end, err := strconv.Atoi(strings.TrimSpace(b))
			if err != nil {
				return nil, err
			}
			if start < 1 || end < 1 || start > end || end > pages {
				return nil, fmt.Errorf("invalid page range %q", part)
			}
			for i := start; i <= end; i++ {
				out = append(out, i-1)
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, err
		}
		if n < 1 || n > pages {
			return nil, fmt.Errorf("invalid page number %q", part)
		}
		out = append(out, n-1)
	}
	return out, nil
}
