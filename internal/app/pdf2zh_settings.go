package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/icons"
	"gotero/internal/langtr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/pdf2zh"
)

const (
	prefPDF2ZHEngine     = "pdf2zh.engine"
	prefPDF2ZHMode       = "pdf2zh.mode"
	prefPDF2ZHDualLayout = "pdf2zh.dualLayout"
	prefPDF2ZHAutoAttach = "pdf2zh.autoAttach"
	prefPDF2ZHTo         = "pdf2zh.to"
	prefPDF2ZHConc       = "pdf2zh.concurrency"
	prefPDF2ZHSkipRefs   = "pdf2zh.skipRefs"
	prefPDF2ZHTables     = "pdf2zh.translateTables"
)

type pdf2zhSettingsState struct {
	once          sync.Once
	rev           *ui.Signal[int]
	dlRev         *ui.Signal[int]
	modeSig       *ui.Signal[string]
	layoutSig     *ui.Signal[string]
	engineSig     *ui.Signal[string]
	autoAttachSig *ui.Signal[bool]
	trTablesSig   *ui.Signal[bool]

	loaded       bool
	status       pdf2zh.EnvStatus
	downloading  bool
	dlStage      string
	dlCancel     context.CancelFunc
	dlDoneBytes  int64
	dlTotalBytes int64
	errMsg       string
	msg          string
	engineChoice string
	modeChoice   string
	layoutChoice string
	toChoice     string
	envMgrFn     func() *pdf2zh.EnvManager
}

func (st *pdf2zhSettingsState) init() {
	st.once.Do(func() {
		st.rev = ui.NewSignal(0)
		st.dlRev = ui.NewSignal(0)
		st.modeSig = ui.NewSignal(st.modeChoice)
		st.layoutSig = ui.NewSignal(st.layoutChoice)
		st.engineSig = ui.NewSignal(st.engineChoice)
		st.autoAttachSig = ui.NewSignal(true)
		st.trTablesSig = ui.NewSignal(false)
	})
}

func (a *App) pdf2zhEnvMgr() *pdf2zh.EnvManager {
	if a.pdf2zhSet.envMgrFn != nil {
		return a.pdf2zhSet.envMgrFn()
	}
	return pdf2zh.NewEnvManager(a.dir)
}

func (a *App) pdf2zhRefreshStatus() {
	a.pdf2zhSet.status = a.pdf2zhEnvMgr().Status()
	a.pdf2zhSet.loaded = true
}

func (a *App) pdf2zhPref(key, def string) string {
	if a == nil || a.st == nil {
		return def
	}
	return a.st.Pref(key, def)
}

func (a *App) setPDF2ZHPref(key, v string) {
	if a.st == nil {
		return
	}
	_ = a.st.SetPref(key, v)
	a.pdf2zhSet.init()
	bumpRev(a.pdf2zhSet.rev)
}

func (a *App) pdf2zhEngine() pdf2zh.EngineKind {
	return pdf2zh.NormalizeEngine(a.pdf2zhPref(prefPDF2ZHEngine, "auto"))
}

func (a *App) pdf2zhMode() pdf2zh.OutputMode {
	return pdf2zh.NormalizeOutputMode(a.pdf2zhPref(prefPDF2ZHMode, "dual"))
}

func (a *App) pdf2zhDualLayout() pdf2zh.DualLayout {
	return pdf2zh.NormalizeDualLayout(a.pdf2zhPref(prefPDF2ZHDualLayout, "side-by-side"))
}

func (a *App) pdf2zhAutoAttach() bool {
	if a.st == nil {
		return true
	}
	return a.st.PrefBool(prefPDF2ZHAutoAttach, true)
}

func (a *App) pdf2zhSkipRefs() bool {
	if a.st == nil {
		return true
	}
	return a.st.PrefBool(prefBiSkipRefs, true)
}

func (a *App) pdf2zhTranslateTables() bool {
	if a.st == nil {
		return false
	}
	return a.st.PrefBool(prefPDF2ZHTables, false)
}

func (a *App) pdf2zhFrom() string {
	if v := strings.TrimSpace(a.biPref(prefBiFrom, "auto")); v != "" {
		return v
	}
	return "auto"
}

func (a *App) pdf2zhTarget() string {
	if t := a.biTarget(); t != "" {
		return t
	}
	return "zh"
}

func (a *App) pdf2zhConcurrency() int {
	n := a.biConcurrency()
	if n <= 0 {
		n = 4
	}
	return clampInt(n, 1, 12)
}

func (a *App) startPDF2ZHModelDownload() {
	st := &a.pdf2zhSet
	st.init()
	if st.downloading {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.downloading = true
	st.dlCancel = cancel
	st.dlDoneBytes = 0
	st.dlTotalBytes = 0
	st.errMsg = ""
	st.msg = ""
	mgr := a.pdf2zhEnvMgr()
	bumpRev(st.rev)

	go func() {
		_, err := mgr.EnsureAllReady(ctx, modelmgr.DownloadOptions{}, func(stage string, done, total int64) {
			a.onUI(func() {
				st.dlStage = stage
				st.dlDoneBytes = done
				st.dlTotalBytes = total
				bumpRev(st.dlRev)
			})
		})
		cancel()
		a.onUI(func() {
			st.downloading = false
			st.dlCancel = nil
			a.pdf2zhRefreshStatus()
			if err != nil {
				if ctx.Err() != nil {
					st.msg = tr("已取消下载")
				} else {
					st.errMsg = err.Error()
				}
			} else {
				st.msg = tr("DocLayout-YOLO 版面模型已就绪")
			}
			bumpRev(st.rev)
		})
	}()
}

func (a *App) cancelPDF2ZHModelDownload() {
	if a.pdf2zhSet.dlCancel != nil {
		a.pdf2zhSet.dlCancel()
	}
}

func (a *App) removePDF2ZHModel() {
	st := &a.pdf2zhSet
	st.init()
	if st.downloading {
		return
	}
	if err := a.pdf2zhEnvMgr().RemoveLayoutModel(); err != nil {
		st.errMsg = err.Error()
	} else {
		st.errMsg = ""
		st.msg = tr("已删除 DocLayout-YOLO 版面模型")
		a.pdf2zhRefreshStatus()
	}
	bumpRev(st.rev)
}

func (a *App) pdf2zhTranslator() (pdf2zh.Translator, pdf2zh.ChatFunc, pdf2zh.OpenAIConfig, []pdf2zh.TermEntry, string) {
	if pdf2zhTranslateHook != nil {
		return pdf2zhTranslateHook, nil, pdf2zh.OpenAIConfig{}, nil, "Test"
	}
	var terms []pdf2zh.TermEntry
	if a.st != nil {
		if list, err := a.st.Terms(); err == nil {
			for _, t := range list {
				terms = append(terms, pdf2zh.TermEntry{Src: t.Src, Dst: t.Dst})
			}
		}
	}

	if p, model, ok := a.biResolve(); ok {
		oa := pdf2zh.OpenAIConfig{
			BaseURL: p.BaseURL,
			APIKey:  p.Key,
			Model:   model,
			Direct:  p.Protocol == aichat.ProtocolChat,
		}
		chatFn := func(ctx context.Context, msgs []pdf2zh.ChatMessage) (string, error) {
			am := make([]aichat.Message, len(msgs))
			for i, m := range msgs {
				am[i] = aichat.Message{Role: m.Role, Content: m.Content}
			}
			return aichat.Stream(ctx, nil, p, model, am, func(string) {})
		}
		trFn := func(ctx context.Context, text, from, to string) (string, error) {
			sys := fmt.Sprintf("You are an academic paper translator. Translate the text into %s accurately. Preserve any {v0}/{v1} placeholders verbatim. Output ONLY the translated text.", to)
			return aichat.Stream(ctx, nil, p, model, []aichat.Message{
				{Role: "system", Content: sys},
				{Role: "user", Content: text},
			}, func(string) {})
		}
		return trFn, chatFn, oa, terms, aiSvcTitle(p) + " · " + model
	}

	kind := a.trKind()
	if kind == "ai" || kind == "" {
		kind = "edge"
	}
	svc, label, err := a.trNewService(kind, nil)
	if err != nil {
		svc, _ = langtr.New(langtr.Options{Provider: langtr.Edge})
		label = trServiceName("edge")
	}
	var edgeDown atomic.Bool
	var fallbackSvc langtr.Service
	if kind == "edge" {
		if gSvc, gErr := langtr.New(langtr.Options{Provider: langtr.Google}); gErr == nil {
			fallbackSvc = gSvc
		}
	}
	trFn := func(ctx context.Context, text, from, to string) (string, error) {
		if fallbackSvc == nil || !edgeDown.Load() {
			r, err := svc.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
			if err == nil && strings.TrimSpace(r.Text) != "" {
				return r.Text, nil
			}
			if fallbackSvc == nil {
				return "", err
			}
			edgeDown.Store(true)
		}
		r2, err2 := fallbackSvc.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
		if err2 != nil {
			return "", err2
		}
		return r2.Text, nil
	}
	return trFn, nil, pdf2zh.OpenAIConfig{}, terms, label
}

func pdf2zhSizeLabel(bytes int64) string {
	if s := biSizeText(bytes); s != "" {
		return s
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func (a *App) pdf2zhModelPromptCard() {
	st := &a.pdf2zhSet
	st.init()
	if !st.loaded {
		a.pdf2zhRefreshStatus()
	}
	ui.Show(func() bool {
		st.rev.Get()
		return !st.status.ONNXActive
	}, func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Radius(8), s.Align(s.Center),
			s.Background(s.Palette.Accent.Alpha(0.08)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.22)),
		).Children(func() {
			ui.Icon(icons.Get("download")).Style(s.FontSize(16), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(tr("建议下载 DocLayout-YOLO 版面与公式识别模型（71.8 MB）")).Style(s.FontSize(12), s.FontWeight(s.Bold))
				ui.Text(func() string {
					st.rev.Get()
					st.dlRev.Get()
					if !st.downloading {
						return tr("BabelDOC 同款纯 ONNX 模型与运行库，免 Python / 免 uv，一键下齐即可精准识别公式、图表与段落。不下载也可直接用内置规则版引擎。")
					}
					stageName := tr("版面模型")
					if st.dlStage == "runtime" {
						stageName = "ONNX Runtime"
					}
					if st.dlTotalBytes > 0 {
						return trf("正在下载 %s 并校验 SHA-256：%s / %s", stageName, pdf2zhSizeLabel(st.dlDoneBytes), pdf2zhSizeLabel(st.dlTotalBytes))
					}
					return trf("正在连接镜像源下载 %s…", stageName)
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { st.rev.Get(); return st.downloading }, func() {
					ui.Button(tr("取消")).OnClick(a.cancelPDF2ZHModelDownload)
				}, func() {
					ui.PrimaryButton(tr("下载模型")).OnClick(a.startPDF2ZHModelDownload)
				})
			})
		})
	})
}

func (a *App) settingsPDF2ZHLayoutCard() {
	st := &a.pdf2zhSet
	st.init()
	if !st.loaded {
		a.pdf2zhRefreshStatus()
	}

	a.settingsCap(tr("版面与公式识别"), nil)
	a.settingsCard(func() {
		modelSub := func() string {
			st.rev.Get()
			st.dlRev.Get()
			if st.downloading {
				stageName := tr("版面模型")
				if st.dlStage == "runtime" {
					stageName = "ONNX Runtime"
				}
				if st.dlTotalBytes > 0 {
					return trf("正在下载 %s 并校验 SHA-256：%s / %s", stageName, pdf2zhSizeLabel(st.dlDoneBytes), pdf2zhSizeLabel(st.dlTotalBytes))
				}
				return trf("正在连接镜像源下载 %s…", stageName)
			}
			if st.status.LayoutModelReady {
				if st.status.RuntimeReady {
					return tr("已就绪 · 自动用于沉浸双语与双语 PDF 导出，精准识别多栏版面、图表与独立公式")
				}
				return tr("模型已下载，还缺 ONNX 运行库；补齐后即可在沉浸双语与 PDF 导出中启用精准版面识别")
			}
			return tr("未下载（约 71.8 MB）· 免 Python 一键下齐模型与 ONNX 运行库，同时增强沉浸双语与双语 PDF 导出（精准识别多栏、图表与独立公式）；不下载也可用内置规则引擎")
		}

		ui.Row().Style(settingsRowStyle).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text("DocLayout-YOLO ONNX").Style(s.FontSize(settingsRowLabel), s.LineHeight(1.23))
				ui.Text(modelSub).Style(settingsDescStyle)
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.DynamicOn(st.rev.Get, func(int) {
					if st.downloading {
						ui.Button(tr("取消")).OnClick(a.cancelPDF2ZHModelDownload)
					} else if st.status.LayoutModelReady {
						if !st.status.RuntimeReady {
							ui.PrimaryButton(tr("下载运行库")).OnClick(a.startPDF2ZHModelDownload)
						}
						ui.Button(tr("删除模型")).OnClick(a.removePDF2ZHModel)
					} else {
						ui.PrimaryButton(tr("下载模型（71.8 MB）")).OnClick(a.startPDF2ZHModelDownload)
					}
				})
			})
		})

		ui.Show(func() bool { st.rev.Get(); return st.errMsg != "" }, func() {
			a.settingsRowSep()
			ui.Row().Style(s.Padding(8, 14)).Children(func() {
				ui.Text(func() string { st.rev.Get(); return st.errMsg }).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
		})
		ui.Show(func() bool { st.rev.Get(); return st.errMsg == "" && st.msg != "" }, func() {
			a.settingsRowSep()
			ui.Row().Style(s.Padding(8, 14)).Children(func() {
				ui.Text(func() string { st.rev.Get(); return st.msg }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (a *App) settingsPDF2ZHExportCard() {
	st := &a.pdf2zhSet
	st.init()
	if !st.loaded {
		a.pdf2zhRefreshStatus()
	}

	modeOpts := []string{tr("双语对照（dual）"), tr("纯译文（mono）"), tr("双语 + 纯译文都生成")}
	modeVals := []string{"dual", "mono", "both"}
	modeInit := modeOpts[0]
	curMode := string(a.pdf2zhMode())
	for i, v := range modeVals {
		if v == curMode {
			modeInit = modeOpts[i]
			break
		}
	}
	modeSig := ui.NewSignal(modeInit)

	layoutOpts := []string{tr("左右并排（双倍页宽）"), tr("逐页交替（原文页 + 译文页）")}
	layoutVals := []string{"side-by-side", "alternating"}
	layoutInit := layoutOpts[0]
	if a.pdf2zhDualLayout() == pdf2zh.DualAlternating {
		layoutInit = layoutOpts[1]
	}
	layoutSig := ui.NewSignal(layoutInit)

	autoAttachSig := ui.NewSignal(a.pdf2zhAutoAttach())
	trTablesSig := ui.NewSignal(a.pdf2zhTranslateTables())

	a.settingsCap(tr("导出原版排版 PDF"), nil)
	a.settingsCard(func() {
		a.settingsRow(tr("默认输出"), tr("原版 PDF 永远保持不动，译文单独输出为新 PDF，与沉浸双语共用语言、模型与译文缓存"), func() {
			marginSelect(modeSig, modeOpts).Style(s.FontSize(settingsRowLabel), s.Width(170)).
				Label(tr("默认输出")).OnChange(func() {
				chosen := modeSig.Peek()
				st.modeChoice = chosen
				for i, o := range modeOpts {
					if o == chosen {
						a.setPDF2ZHPref(prefPDF2ZHMode, modeVals[i])
						break
					}
				}
			})
		})
		a.settingsRowSep()

		a.settingsRow(tr("双语版式"), tr("左右并排适合宽屏对照，逐页交替适合打印与平板阅读"), func() {
			marginSelect(layoutSig, layoutOpts).Style(s.FontSize(settingsRowLabel), s.Width(200)).
				Label(tr("双语版式")).OnChange(func() {
				chosen := layoutSig.Peek()
				st.layoutChoice = chosen
				for i, o := range layoutOpts {
					if o == chosen {
						a.setPDF2ZHPref(prefPDF2ZHDualLayout, layoutVals[i])
						break
					}
				}
			})
		})
		a.settingsRowSep()

		a.settingsSwitchRow(tr("自动挂回条目附件"), tr("翻译完成后自动把新 PDF 挂为文献条目的子附件，方便直接打开与同步"), autoAttachSig, func(on bool) {
			if a.st != nil {
				_ = a.st.SetPref(prefPDF2ZHAutoAttach, strconv.FormatBool(on))
			}
		})
		a.settingsRowSep()

		a.settingsSwitchRow(tr("导出时翻译表格文字"), tr("尝试翻译 PDF 表格区域内的文本（默认保护表格原样不动）"), trTablesSig, func(on bool) {
			if a.st != nil {
				_ = a.st.SetPref(prefPDF2ZHTables, strconv.FormatBool(on))
			}
		})

		if st.status.BabelDOCReady {
			a.settingsRowSep()
			engOpts := []string{
				tr("纯 Go 内置引擎（自动结合 DocLayout-YOLO ONNX）"),
				tr("本机外部 BabelDOC（已检测到）"),
			}
			engVals := []string{"auto", "babeldoc"}
			engInit := engOpts[0]
			if a.pdf2zhEngine() == pdf2zh.EngineBabelDOC {
				engInit = engOpts[1]
			}
			engSig := ui.NewSignal(engInit)
			a.settingsRow(tr("执行引擎"), trf("检测到本机已有 babeldoc：%s", st.status.BabelDOCPath), func() {
				marginSelect(engSig, engOpts).Style(s.FontSize(settingsRowLabel), s.Width(240)).
					Label(tr("执行引擎")).OnChange(func() {
					chosen := engSig.Peek()
					st.engineChoice = chosen
					for i, o := range engOpts {
						if o == chosen {
							a.setPDF2ZHPref(prefPDF2ZHEngine, engVals[i])
							break
						}
					}
				})
			})
		}
	})
}
