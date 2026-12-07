//go:build mygo_v0_pending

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
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/ocrpdf"
	"gotero/internal/pdf"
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
	open      bool
	files     []ocrFile
	sel       int
	all       bool
	rangeText string
	pages     int
}

func (r *nativeReader) readingColumn(c *ui.Context) {
	r.ocrDetectScanned()
	ui.Column(c).Grow(1).Fill().Children(func() {
		r.ocrStrip(c)
		r.pdf2zhStrip(c)
		r.splitArea(c)
		if r.opts.App != nil {
			r.opts.App.ocrDialog(c)
			r.opts.App.pdf2zhDialog(c)
		}
	})
}

func (r *nativeReader) ocrDetectScanned() {
	if r.ocrChecked {
		return
	}
	r.ocrChecked = true
	if r.opts.ReadOnly || !ocrAvailableFn() || !r.ocrIsPDF() {
		return
	}
	if r.opts.Pref != nil && r.opts.Pref(ocrHintPrefPrefix+r.opts.Key, "") == "1" {
		r.ocrHintClosed = true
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
	r.ocrScanned = true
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
	for _, s := range texts {
		for _, ch := range s {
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

func (r *nativeReader) ocrStrip(c *ui.Context) {
	a := r.opts.App
	if a == nil {
		return
	}
	job, ok := a.ocrJobs[r.opts.Key]
	if !ok {
		if !r.ocrScanned || r.ocrHintClosed {
			return
		}
		r.ocrHintStrip(c)
		return
	}
	t := c.Theme()
	switch job.state {
	case ocrRunning:
		ocrBar(c, t).Children(func() {
			ui.Text(c, trf("正在识别文字，第 %d / %d 页", job.done, job.total)).FontSize(12).SingleLine()
			value := 0.0
			if job.total > 0 {
				value = float64(job.done) / float64(job.total)
			}
			ui.Progress(c, value).Grow(1).Label(tr("识别进度"))
			if ui.Button(c, tr("取消")).Clicked() && job.cancel != nil {
				job.cancel()
			}
		})
	case ocrFinished:
		ocrBar(c, t).Children(func() {
			ui.Icon(c, icons.Get("check")).FontSize(14).TextColor(t.Success)
			ui.Text(c, ocrDoneText(job)).FontSize(12).Grow(1).SingleLine()
			if ocrCloseButton(c, t) {
				delete(a.ocrJobs, job.key)
			}
		})
	default:
		ocrBar(c, t).Children(func() {
			ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(t.Danger)
			ui.Text(c, tr(job.msg)).FontSize(12).Grow(1).SingleLine()
			if ui.Button(c, tr("重试")).Clicked() {
				a.startOCR(job.attID, job.key, job.path, job.pages)
			}
			if ocrCloseButton(c, t) {
				delete(a.ocrJobs, job.key)
			}
		})
	}
}

func (r *nativeReader) ocrHintStrip(c *ui.Context) {
	t := c.Theme()
	ocrBar(c, t).Children(func() {
		ui.Icon(c, icons.Get("square-dashed")).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, tr(ocrHintMsg)).FontSize(12).Grow(1).SingleLine()
		if ui.Button(c, tr("识别文字")).Clicked() {
			if a := r.opts.App; a != nil {
				if id := a.ocrAttID(r.opts.Key); id != 0 {
					a.openOCRDialog([]int64{id})
				}
			}
		}
		if ocrCloseButton(c, t) {
			r.ocrHintClosed = true
			if r.opts.PrefSet != nil {
				r.opts.PrefSet(ocrHintPrefPrefix+r.opts.Key, "1")
			}
		}
	})
}

func ocrBar(c *ui.Context, t *ui.Theme) ui.Element {
	return ui.Row(c).Height(36).Shrink(0).FillWidth().Padding(0, 8, 0, 12).Gap(8).Label(tr("文字识别")).
		AlignItems(ui.Center).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
}

func ocrCloseButton(c *ui.Context, t *ui.Theme) bool {
	return ui.ButtonBase(c).Width(22).Height(22).Label(tr("关闭")).Children(func() {
		ui.Icon(c, icons.Get("x")).FontSize(13).TextColor(t.TextMuted)
	}).Clicked()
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
	job := &ocrJob{attID: attID, key: key, path: path, state: ocrRunning, cancel: cancel, pages: pages}
	a.ocrJobs[key] = job
	go func() {
		out := a.ocrRun(ctx, job)
		cancel()
		a.onUI(func() { a.ocrDone(job, out) })
	}()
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
	if text, _, terr := importer.EngineTextSource(a.nativeEngine())(ctx, job.key, res.Data); terr == nil {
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
			a.setStatus(trf("正在识别文字，第 %d / %d 页", done, total))
		}
	})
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
				if err := replaceAttachmentFile(job.path, out.data); err != nil {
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
				rd.ocrScanned = false
			}
		}
		a.restoreBilingualModes(biModes)
		a.setStatus(ocrDoneText(job))
		delete(a.ocrJobs, job.key)
		a.invalidate()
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
		a.invalidate()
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
		r.ocrScanned = false
		a.invalidate()
		return
	}
	r.reopenAttachmentTabs()
	r.openPage = page
	r.ocrScanned = false
	a.restoreBilingualModes(biModes)
	a.invalidate()
}

func (a *App) resetBilingualForPath(path string) map[*readerTab]biMode {
	var modes map[*readerTab]biMode
	for _, tab := range a.tabs().list {
		if tab == nil || tab.r == nil || tab.bi == nil {
			continue
		}
		p, err := a.attachmentFilePath(tab.r.opts.Key)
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
		a.biDocFor(tab).setMode(mode)
	}
}

func (a *App) ocrTab(key string) *readerTab {
	for _, tab := range a.tabs().list {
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

func (a *App) ocrFiles(ids []int64) []ocrFile {
	var out []ocrFile
	seen := map[int64]bool{}
	add := func(id int64, title string) {
		if seen[id] {
			return
		}
		path, err := a.filePathOf(id)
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
	return a.ocrOn() && len(ids) == 1 && a.ocrAnyAvailable() && len(a.ocrFiles(ids)) > 0
}

func (a *App) openOCRDialog(ids []int64) {
	files := a.ocrFiles(ids)
	if len(files) == 0 {
		a.setStatus(tr("没有可以识别的 PDF 文件"))
		return
	}
	d := &a.ocrDlg
	*d = ocrDialogState{open: true, files: files, all: true}
	d.pages = a.ocrPageCount(files[0].key)
}

func (a *App) ocrPageCount(key string) int {
	doc, dispose, err := a.openNativeDocument(key)
	if err != nil {
		return 0
	}
	n := doc.PageCount()
	doc.Close()
	if dispose != nil {
		dispose()
	}
	return n
}

func (a *App) ocrDialog(c *ui.Context) {
	d := &a.ocrDlg
	marginModal(c, &d.open, func() {
		t := c.Theme()
		ui.Column(c).Width(420 - 2*t.Space(5)).Gap(10).Children(func() {
			ui.Text(c, tr("识别文字")).Bold()
			ui.Text(c, tr(ocrHelpMsg)).FontSize(12)
			if len(d.files) > 1 {
				ui.Column(c).Gap(4).Children(func() {
					for i, f := range d.files {
						if ui.Radio(c, &d.sel, i, f.title).Changed() {
							d.pages = a.ocrPageCount(f.key)
						}
					}
				})
			}
			ui.Column(c).Gap(6).Children(func() {
				ui.Radio(c, &d.all, true, trf("全部页面（%d 页）", d.pages)).FontSize(12)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Radio(c, &d.all, false, tr("页面范围")).FontSize(12)
					ui.TextInput(c, &d.rangeText).Width(110).Disabled(d.all).Placeholder(tr("比如 1-20")).Label(tr("页面范围"))
				})
			})
			ui.Text(c, tr(ocrNoteMsg)).FontSize(11).TextColor(t.TextMuted)
			pages, ok := a.ocrRangePages()
			if !ok {
				ui.Text(c, trf("页码范围不对（共 %d 页）", d.pages)).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, tr("取消")).Clicked() {
					d.open = false
				}
				if ui.PrimaryButton(c, tr("开始识别")).Disabled(!ok).Clicked() {
					a.confirmOCR(pages)
				}
			})
		})
	})
}

func (a *App) ocrRangePages() ([]int, bool) {
	d := &a.ocrDlg
	if d.all {
		return nil, true
	}
	pages, err := parsePageRange(d.rangeText, d.pages)
	if err != nil {
		return nil, false
	}
	return pages, true
}

func (a *App) confirmOCR(pages []int) {
	d := &a.ocrDlg
	if d.sel < 0 || d.sel >= len(d.files) {
		return
	}
	f := d.files[d.sel]
	d.open = false
	a.startOCR(f.id, f.key, f.path, pages)
}

func parsePageRange(s string, pages int) ([]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("empty page range")
	}
	var out []int
	for _, part := range strings.Split(s, ",") {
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

