//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/bilingual"
	"gotero/internal/icons"
	"gotero/internal/pdf2zh"
)

const (
	pdf2zhRunning = iota + 1
	pdf2zhFinished
	pdf2zhFailed
)

// pdf2zhTranslateHook allows unit tests to run pdf2zh UI flows deterministically offline.
var pdf2zhTranslateHook pdf2zh.Translator

type pdf2zhJob struct {
	attID       int64
	parentID    int64
	key         string
	path        string
	engine      pdf2zh.EngineKind
	stage       string
	done        int
	total       int
	state       int
	msg         string
	monoPath    string
	dualPath    string
	attachedID  int64
	cancel      context.CancelFunc
	serviceName string
}

type pdf2zhOutcome struct {
	state      int
	msg        string
	res        pdf2zh.Result
	attachedID int64
}

type pdf2zhDialogState struct {
	open         bool
	files        []ocrFile
	parentID     int64
	sel          int
	all          bool
	rangeText    string
	pages        int
	modeChoice   string
	layoutChoice string
}

func (a *App) canPDF2ZH(ids []int64) bool {
	return a.pdf2zhOn() && len(ids) == 1 && len(a.ocrFiles(ids)) > 0
}

func (a *App) resolveParentItemID(id int64) int64 {
	if a.st == nil || id == 0 {
		return 0
	}
	if r, err := a.st.Query(`SELECT type, parent FROM items WHERE id=?`, id); err == nil && r.Next() {
		typ := r.Str("type")
		parent := r.Int("parent")
		if typ == "attachment" {
			return parent
		}
		if typ != "note" && typ != "annotation" {
			return id
		}
	}
	return 0
}

func (a *App) openPDF2ZHDialog(ids []int64) {
	files := a.ocrFiles(ids)
	if len(files) == 0 {
		a.setStatus(tr("没有可翻译的 PDF 文件"))
		return
	}
	a.pdf2zhRefreshStatus()
	parentID := int64(0)
	if len(ids) > 0 {
		parentID = a.resolveParentItemID(ids[0])
	}
	if parentID == 0 {
		parentID = a.resolveParentItemID(files[0].id)
	}

	modeChoice := tr("双语对照")
	switch a.pdf2zhMode() {
	case pdf2zh.OutputMono:
		modeChoice = tr("纯译文")
	case pdf2zh.OutputBoth:
		modeChoice = tr("双语 + 纯译文")
	}
	layoutChoice := tr("左右并排")
	if a.pdf2zhDualLayout() == pdf2zh.DualAlternating {
		layoutChoice = tr("逐页交替")
	}

	d := &a.pdf2zhDlg
	*d = pdf2zhDialogState{
		open:         true,
		files:        files,
		parentID:     parentID,
		all:          true,
		pages:        a.ocrPageCount(files[0].key),
		modeChoice:   modeChoice,
		layoutChoice: layoutChoice,
	}
	a.invalidate()
}

func (a *App) pdf2zhDialog(c *ui.Context) {
	d := &a.pdf2zhDlg
	marginModal(c, &d.open, func() {
		t := c.Theme()
		ui.Column(c).Width(480 - 2*t.Space(5)).Gap(10).Children(func() {
			ui.Text(c, tr("PDF 全文翻译")).Bold()
			ui.Text(c, tr("保留原版双栏排版、图表与数学公式，生成新的双语或纯译文 PDF，不会改动原文件。")).FontSize(12).TextColor(t.TextMuted)

			// Prompt to download DocLayout-YOLO ONNX model on first open if not yet downloaded.
			a.pdf2zhModelPromptCard(c, "p2z-dlg")

			if len(d.files) > 1 {
				ui.Column(c).Gap(4).Children(func() {
					for i, f := range d.files {
						if ui.Radio(c.Key(fmt.Sprintf("p2z-file-%d", i)), &d.sel, i, f.title).Changed() {
							d.pages = a.ocrPageCount(f.key)
						}
					}
				})
			}

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("输出")).FontSize(12).Width(64)
				modeOpts := []string{tr("双语对照"), tr("纯译文"), tr("双语 + 纯译文")}
				marginSelect(c.Key("p2z-dlg-mode"), &d.modeChoice, modeOpts).FontSize(12).Width(140).Label(tr("输出"))
				if d.modeChoice != tr("纯译文") {
					layoutOpts := []string{tr("左右并排"), tr("逐页交替")}
					marginSelect(c.Key("p2z-dlg-layout"), &d.layoutChoice, layoutOpts).FontSize(12).Width(116).Label(tr("双语版式"))
				}
			})

			ui.Column(c).Gap(6).Children(func() {
				ui.Radio(c.Key("p2z-pages-all"), &d.all, true, trf("全部页面（%d 页）", d.pages)).FontSize(12)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Radio(c.Key("p2z-pages-range"), &d.all, false, tr("页面范围")).FontSize(12)
					ui.TextInput(c.Key("p2z-pages-input"), &d.rangeText).Width(120).Disabled(d.all).Placeholder(tr("比如 1-5,8")).Label(tr("页面范围"))
				})
			})

			rangeOK := true
			if !d.all && d.pages > 0 {
				if _, err := pdf2zh.ParsePageSpec(d.rangeText, d.pages); err != nil {
					rangeOK = false
				}
			}
			if !rangeOK {
				ui.Text(c, trf("页码范围不对（共 %d 页）", d.pages)).FontSize(12).TextColor(t.Danger)
			}

			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("p2z-dlg-cancel"), tr("取消")).Clicked() {
					d.open = false
				}
				if ui.PrimaryButton(c.Key("p2z-dlg-start"), tr("开始翻译")).Disabled(!rangeOK).Clicked() {
					a.confirmPDF2ZH()
				}
			})
		})
	})
}

func (a *App) confirmPDF2ZH() {
	d := &a.pdf2zhDlg
	if d.sel < 0 || d.sel >= len(d.files) {
		return
	}
	f := d.files[d.sel]
	eng := a.pdf2zhEngine()
	mode := pdf2zh.OutputDual
	switch d.modeChoice {
	case tr("纯译文"):
		mode = pdf2zh.OutputMono
	case tr("双语 + 纯译文"):
		mode = pdf2zh.OutputBoth
	}
	layout := pdf2zh.DualSideBySide
	if d.layoutChoice == tr("逐页交替") {
		layout = pdf2zh.DualAlternating
	}
	pageSpec := ""
	if !d.all {
		pageSpec = strings.TrimSpace(d.rangeText)
	}
	parentID := d.parentID
	d.open = false
	a.startPDF2ZH(f.id, parentID, f.key, f.path, eng, mode, layout, pageSpec)
}

func (a *App) startPDF2ZH(attID, parentID int64, key, path string, eng pdf2zh.EngineKind, mode pdf2zh.OutputMode, layout pdf2zh.DualLayout, pageSpec string) {
	if a.pdf2zhJobs == nil {
		a.pdf2zhJobs = map[string]*pdf2zhJob{}
	}
	if j, ok := a.pdf2zhJobs[key]; ok && j.state == pdf2zhRunning {
		return
	}
	trFn, chatFn, oaCfg, terms, svcName := a.pdf2zhTranslator()
	ctx, cancel := context.WithCancel(context.Background())
	job := &pdf2zhJob{
		attID:       attID,
		parentID:    parentID,
		key:         key,
		path:        path,
		engine:      eng,
		state:       pdf2zhRunning,
		cancel:      cancel,
		serviceName: svcName,
	}
	a.pdf2zhJobs[key] = job
	a.setStatus(trf("正在翻译 PDF（%s）…", svcName))

	autoAttach := a.pdf2zhAutoAttach()
	fromLang := a.pdf2zhFrom()
	toLang := a.pdf2zhTarget()
	conc := a.pdf2zhConcurrency()
	skipRefs := a.pdf2zhSkipRefs()
	trTables := a.pdf2zhTranslateTables()
	dataDir := a.dir
	biStore := a.biStore()
	biEntries, _ := biStore.Load(key, toLang)
	var biMu sync.Mutex
	biDirty := false

	go func() {
		outDir, err := os.MkdirTemp("", "gotero-pdf2zh-*")
		if err != nil {
			outDir = filepath.Dir(path)
		} else if !autoAttach || parentID == 0 {
			_ = os.RemoveAll(outDir)
			outDir = filepath.Dir(path)
		}

		res, runErr := pdf2zh.TranslatePDF(ctx, pdf2zh.Options{
			InputPath:       path,
			OutputDir:       outDir,
			Engine:          eng,
			Mode:            mode,
			DualLayout:      layout,
			Pages:           pageSpec,
			From:            fromLang,
			To:              toLang,
			Concurrency:     conc,
			SkipReferences:  skipRefs,
			TranslateTables: trTables,
			DataDir:         dataDir,
			Terms:           terms,
			Translator:      trFn,
			ExternalCacheGet: func(text, _ string) (string, bool) {
				biMu.Lock()
				defer biMu.Unlock()
				for _, kind := range []bilingual.UnitKind{bilingual.UnitText, bilingual.UnitHeading} {
					if e, ok := biEntries[bilingual.KeyOf(kind, text)]; ok && !e.Off && strings.TrimSpace(e.Text) != "" {
						return e.Text, true
					}
				}
				return "", false
			},
			ExternalCachePut: func(text, _, translated string) {
				if strings.TrimSpace(translated) == "" {
					return
				}
				biMu.Lock()
				k := bilingual.KeyOf(bilingual.UnitText, text)
				if existing, ok := biEntries[k]; !ok || (!existing.Edited && !existing.Off) {
					biEntries[k] = bilingual.Entry{Text: strings.TrimSpace(translated), Model: svcName, At: time.Now().Unix()}
					biDirty = true
				}
				biMu.Unlock()
			},
			OpenAI: oaCfg,
			Progress: func(p pdf2zh.Progress) {
				a.onUI(func() {
					if a.pdf2zhJobs[key] != job {
						return
					}
					job.stage = p.Stage
					job.done = p.Done
					job.total = p.Total
					job.msg = p.Message
					if p.Total > 0 {
						a.setStatus(trf("PDF 翻译 %d/%d · %s", p.Done, p.Total, p.Message))
					}
					a.invalidate()
				})
			},
		}, pdf2zh.BabelDOCOptions{
			Chat: chatFn,
		})
		cancel()

		biMu.Lock()
		if biDirty && key != "" && biStore.Dir != "" {
			_ = biStore.Save(key, toLang, filepath.Base(path), biEntries)
		}
		biMu.Unlock()

		out := pdf2zhOutcome{state: pdf2zhFinished, res: res}
		if runErr != nil {
			out.state = pdf2zhFailed
			if ctx.Err() != nil {
				out.msg = tr("已取消 PDF 翻译")
			} else {
				out.msg = runErr.Error()
			}
			if outDir != filepath.Dir(path) {
				_ = os.RemoveAll(outDir)
			}
			a.onUI(func() { a.pdf2zhDone(job, out) })
			return
		}

		a.onUI(func() {
			if autoAttach && parentID != 0 && a.st != nil {
				var firstAttached int64
				for _, p := range []string{res.DualPath, res.MonoPath} {
					if p == "" {
						continue
					}
					if newID, aErr := a.st.AddAttachment(parentID, p, false); aErr == nil && firstAttached == 0 {
						firstAttached = newID
					}
				}
				out.attachedID = firstAttached
				if outDir != filepath.Dir(path) {
					_ = os.RemoveAll(outDir)
				}
				if firstAttached != 0 {
					a.refreshLibrary(a.selID)
				}
			}
			a.pdf2zhDone(job, out)
		})
	}()
}

func (a *App) pdf2zhDone(job *pdf2zhJob, out pdf2zhOutcome) {
	if a.pdf2zhJobs[job.key] != job {
		return
	}
	job.state = out.state
	job.engine = out.res.Engine
	job.monoPath = out.res.MonoPath
	job.dualPath = out.res.DualPath
	job.attachedID = out.attachedID
	job.cancel = nil

	if out.state == pdf2zhFailed {
		job.msg = out.msg
		a.setStatus(trf("PDF 翻译失败：%s", out.msg))
	} else {
		job.msg = trf("PDF 翻译完成（%s）", string(out.res.Engine))
		a.setStatus(job.msg)
	}
	a.invalidate()
}

func (r *nativeReader) pdf2zhStrip(c *ui.Context) {
	if r == nil || r.opts.App == nil {
		return
	}
	r.opts.App.pdf2zhStripForKey(c, r.opts.Key)
}

func (a *App) pdf2zhStripForKey(c *ui.Context, key string) {
	if a == nil || a.pdf2zhJobs == nil || key == "" {
		return
	}
	job, ok := a.pdf2zhJobs[key]
	if !ok || job == nil {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(6, 12).Gap(8).AlignItems(ui.Center).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Icon(c, icons.Get("scroll")).FontSize(14).TextColor(t.Accent)
		text := job.msg
		if job.state == pdf2zhRunning {
			if job.total > 0 {
				text = trf("正在翻译 PDF（%d/%d）%s", job.done, job.total, job.msg)
			} else {
				text = tr("正在翻译 PDF…")
			}
		}
		ui.Text(c, text).FontSize(12).Grow(1)
		if job.state == pdf2zhRunning {
			if ui.Button(c.Key("p2z-strip-cancel-"+job.key), tr("取消")).Clicked() {
				if job.cancel != nil {
					job.cancel()
				}
			}
		} else {
			if job.state == pdf2zhFinished && job.attachedID != 0 {
				if ui.PrimaryButton(c.Key("p2z-strip-open-"+job.key), tr("打开译文")).Clicked() {
					id := job.attachedID
					delete(a.pdf2zhJobs, job.key)
					a.openNativeReader(id)
				}
			}
			if ui.Button(c.Key("p2z-strip-close-"+job.key), tr("关闭")).Clicked() {
				delete(a.pdf2zhJobs, job.key)
			}
		}
	})
}
