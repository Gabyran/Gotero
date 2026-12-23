package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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

var pdf2zhTranslateHook pdf2zh.Translator

var (
	pdf2zhRevMu  sync.Mutex
	pdf2zhRevMap = map[*App]*ui.Signal[int]{}
)

func (a *App) pdf2zhRevSig() *ui.Signal[int] {
	pdf2zhRevMu.Lock()
	defer pdf2zhRevMu.Unlock()
	sig := pdf2zhRevMap[a]
	if sig == nil {
		sig = ui.NewSignal(0)
		pdf2zhRevMap[a] = sig
	}
	return sig
}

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
	once         sync.Once
	openSig      *ui.Signal[bool]
	rev          *ui.Signal[int]
	selSig       *ui.Signal[int]
	allSig       *ui.Signal[bool]
	rangeSig     *ui.Signal[string]
	modeSig      *ui.Signal[string]
	layoutSig    *ui.Signal[string]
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

func (d *pdf2zhDialogState) init() {
	d.once.Do(func() {
		d.openSig = ui.NewSignal(d.open)
		d.rev = ui.NewSignal(0)
		d.selSig = ui.NewSignal(d.sel)
		d.allSig = ui.NewSignal(d.all)
		d.rangeSig = ui.NewSignal(d.rangeText)
		d.modeSig = ui.NewSignal(d.modeChoice)
		d.layoutSig = ui.NewSignal(d.layoutChoice)
	})
}

func (a *App) canPDF2ZH(ids []int64) bool {
	on := a.st == nil || a.st.PrefBool(prefBiOn, true)
	return on && len(ids) == 1 && len(a.ocrFiles(ids)) > 0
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
	d.init()
	d.open = true
	d.files = files
	d.parentID = parentID
	d.sel = 0
	d.all = true
	d.rangeText = ""
	d.pages = a.ocrPageCount(files[0].key)
	d.modeChoice = modeChoice
	d.layoutChoice = layoutChoice
	d.selSig.Set(0)
	d.allSig.Set(true)
	d.rangeSig.Set("")
	d.modeSig.Set(modeChoice)
	d.layoutSig.Set(layoutChoice)
	d.openSig.Set(true)
	bumpRev(d.rev)
}

func (a *App) pdf2zhDialog() {
	c := ui.Current()
	d := &a.pdf2zhDlg
	d.init()
	marginModal(d.openSig, func() {
		t := themeSnap(c)
		ui.Column().Style(s.Width(480-2*t.Space(5)), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("PDF 全文翻译")).Style(s.FontWeight(s.Bold))
			ui.Text(tr("保留原版双栏排版、图表与数学公式，生成新的双语或纯译文 PDF，不会改动原文件。")).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

			a.pdf2zhModelPromptCard()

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

			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("输出")).Style(s.FontSize(12), s.Width(64))
				modeOpts := []string{tr("双语对照"), tr("纯译文"), tr("双语 + 纯译文")}
				marginSelect(d.modeSig, modeOpts).Style(s.FontSize(12), s.Width(140)).Label(tr("输出")).OnChange(func() {
					d.modeChoice = d.modeSig.Peek()
				})
				ui.Show(func() bool { return d.modeSig.Get() != tr("纯译文") }, func() {
					layoutOpts := []string{tr("左右并排"), tr("逐页交替")}
					marginSelect(d.layoutSig, layoutOpts).Style(s.FontSize(12), s.Width(116)).Label(tr("双语版式")).OnChange(func() {
						d.layoutChoice = d.layoutSig.Peek()
					})
				})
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
						ui.TextInput(d.rangeSig).Placeholder(tr("比如 1-5,8")).
							OnChange(func() { d.rangeText = d.rangeSig.Peek() }).
							Disabled(d.allSig).Style(s.Width(120)).Label(tr("页面范围"))
					})
				})
			})

			rangeOK := func() bool {
				d.rev.Get()
				if d.allSig.Get() || d.pages <= 0 {
					return true
				}
				_, err := pdf2zh.ParsePageSpec(d.rangeSig.Get(), d.pages)
				return err == nil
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
				ui.PrimaryButton(tr("开始翻译")).Disabled(func() bool { return !rangeOK() }).OnClick(a.confirmPDF2ZH)
			})
		})
	})
	ui.Watch(d.openSig.Get, func(open, _ bool) {
		d.open = open
	})
}

func (a *App) confirmPDF2ZH() {
	d := &a.pdf2zhDlg
	d.init()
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
	d.openSig.Set(false)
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
	bumpRev(a.pdf2zhRevSig())
	a.setStatus(trf("正在翻译 PDF（%s）…", svcName))

	autoAttach := a.pdf2zhAutoAttach()
	fromLang := a.pdf2zhFrom()
	toLang := a.pdf2zhTarget()
	conc := a.pdf2zhConcurrency()
	skipRefs := a.pdf2zhSkipRefs()
	trTables := a.pdf2zhTranslateTables()
	dataDir := a.dir
	biStore := a.biStore()
	if biStore.Dir == "" && a.dir != "" {
		biStore = bilingual.Store{Dir: filepath.Join(a.dir, "bilingual")}
	}
	biEntries, _ := biStore.Load(key, toLang)
	if biEntries == nil {
		biEntries = map[string]bilingual.Entry{}
	}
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
					bumpRev(a.pdf2zhRevSig())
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
					a.refreshLibrary(a.sig().selID.Peek())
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
	bumpRev(a.pdf2zhRevSig())
}

func (r *nativeReader) pdf2zhStrip() {
	if r == nil || r.opts.App == nil {
		return
	}
	r.opts.App.pdf2zhStripForKey(r.opts.Key)
}

func (a *App) pdf2zhStripForKey(key string) {
	if a == nil || key == "" {
		return
	}
	rev := a.pdf2zhRevSig()
	ui.Dynamic(func() {
		rev.Get()
		if a.pdf2zhJobs == nil {
			return
		}
		job, ok := a.pdf2zhJobs[key]
		if !ok || job == nil {
			return
		}
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Center),
			s.Background(s.Palette.Surface),
			s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Icon(icons.Get("scroll")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent))
			text := job.msg
			if job.state == pdf2zhRunning {
				if job.total > 0 {
					text = trf("正在翻译 PDF（%d/%d）%s", job.done, job.total, job.msg)
				} else {
					text = tr("正在翻译 PDF…")
				}
			}
			ui.Text(text).Style(s.FontSize(12), s.Grow(1))
			if job.state == pdf2zhRunning {
				ui.Button(tr("取消")).OnClick(func() {
					if job.cancel != nil {
						job.cancel()
					}
				})
			} else {
				if job.state == pdf2zhFinished && job.attachedID != 0 {
					ui.PrimaryButton(tr("打开译文")).OnClick(func() {
						id := job.attachedID
						delete(a.pdf2zhJobs, job.key)
						bumpRev(rev)
						a.openNativeReader(id)
					})
				}
				ui.Button(tr("关闭")).OnClick(func() {
					delete(a.pdf2zhJobs, job.key)
					bumpRev(rev)
				})
			}
		})
	})
}
