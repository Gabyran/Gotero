package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"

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
	a.invalidate()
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
	return a.prefFeatureOn(prefPDF2ZHAutoAttach, true)
}

func (a *App) pdf2zhSkipRefs() bool {
	return a.prefFeatureOn(prefPDF2ZHSkipRefs, true)
}

func (a *App) pdf2zhTranslateTables() bool {
	return a.prefFeatureOn(prefPDF2ZHTables, false)
}

func (a *App) pdf2zhTarget() string {
	if v := strings.TrimSpace(a.pdf2zhPref(prefPDF2ZHTo, "")); v != "" {
		return v
	}
	return a.biTarget()
}

func (a *App) pdf2zhConcurrency() int {
	return clampInt(prefInt(a.pdf2zhPref(prefPDF2ZHConc, ""), 4), 1, 12)
}

func (a *App) startPDF2ZHModelDownload() {
	s := &a.pdf2zhSet
	if s.downloading {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.downloading = true
	s.dlCancel = cancel
	s.dlDoneBytes = 0
	s.dlTotalBytes = 0
	s.errMsg = ""
	s.msg = ""
	mgr := a.pdf2zhEnvMgr()

	go func() {
		_, err := mgr.EnsureAllReady(ctx, modelmgr.DownloadOptions{}, func(stage string, done, total int64) {
			a.onUI(func() {
				a.pdf2zhSet.dlStage = stage
				a.pdf2zhSet.dlDoneBytes = done
				a.pdf2zhSet.dlTotalBytes = total
				a.invalidatePluginsUI()
				a.invalidate()
			})
		})
		cancel()
		a.onUI(func() {
			a.pdf2zhSet.downloading = false
			a.pdf2zhSet.dlCancel = nil
			a.pdf2zhRefreshStatus()
			if err != nil {
				if ctx.Err() != nil {
					a.pdf2zhSet.msg = tr("已取消下载")
				} else {
					a.pdf2zhSet.errMsg = err.Error()
				}
			} else {
				a.pdf2zhSet.msg = tr("DocLayout-YOLO 版面模型已就绪")
			}
			a.invalidatePluginsUI()
			a.invalidate()
		})
	}()
	a.invalidatePluginsUI()
	a.invalidate()
}

func (a *App) cancelPDF2ZHModelDownload() {
	if a.pdf2zhSet.dlCancel != nil {
		a.pdf2zhSet.dlCancel()
	}
}

func (a *App) removePDF2ZHModel() {
	s := &a.pdf2zhSet
	if s.downloading {
		return
	}
	if err := a.pdf2zhEnvMgr().RemoveLayoutModel(); err != nil {
		s.errMsg = err.Error()
	} else {
		s.errMsg = ""
		s.msg = tr("已删除 DocLayout-YOLO 版面模型")
		a.pdf2zhRefreshStatus()
	}
	a.invalidatePluginsUI()
}

// pdf2zhTranslator builds the translator / chat / OpenAI config reusing Gotero's
// existing AI models, translation service, and termbase (zero duplicate API keys).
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

	// 1. Prefer configured AI model (reused from AI 问答 / 双语对照 / Magpie / CC Switch).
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

	// 2. Fallback to Gotero's configured translation service (defaults to free zero-key Microsoft Edge).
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

func (a *App) pdf2zhModelPromptCard(c *ui.Context, keyPrefix string) {
	t := c.Theme()
	s := &a.pdf2zhSet
	if !s.loaded {
		a.pdf2zhRefreshStatus()
	}
	if s.status.ONNXActive {
		return
	}
	ui.Row(c).Padding(10, 12).Gap(10).Radius(8).AlignItems(ui.Center).
		Background(t.Accent.Alpha(0.08)).Border(1, t.Accent.Alpha(0.22)).Children(func() {
		ui.Icon(c, icons.Get("download")).FontSize(16).TextColor(t.Accent)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, tr("建议下载 DocLayout-YOLO 版面与公式识别模型（71.8 MB）")).FontSize(12).Bold()
			desc := tr("BabelDOC 同款纯 ONNX 模型与运行库，免 Python / 免 uv，一键下齐即可精准识别公式、图表与段落。不下载也可直接用内置规则版引擎。")
			if s.downloading {
				stageName := tr("版面模型")
				if s.dlStage == "runtime" {
					stageName = "ONNX Runtime"
				}
				if s.dlTotalBytes > 0 {
					desc = trf("正在下载 %s 并校验 SHA-256：%s / %s", stageName, biSizeText(s.dlDoneBytes), biSizeText(s.dlTotalBytes))
				} else {
					desc = trf("正在连接镜像源下载 %s…", stageName)
				}
			}
			ui.Text(c, desc).FontSize(11).TextColor(t.TextMuted)
		})
		if s.downloading {
			if ui.Button(c.Key(keyPrefix+"-dl-cancel"), tr("取消")).Clicked() {
				a.cancelPDF2ZHModelDownload()
			}
		} else {
			if ui.PrimaryButton(c.Key(keyPrefix+"-dl-start"), tr("下载模型")).Clicked() {
				a.startPDF2ZHModelDownload()
			}
		}
	})
}

func (a *App) settingsPDF2ZH(c *ui.Context) {
	t := c.Theme()
	s := &a.pdf2zhSet
	if !a.pdf2zhOn() {
		return
	}
	if !s.loaded {
		a.pdf2zhRefreshStatus()
	}

	// Opening the plugin prompts to download BOTH ONNX Runtime & DocLayout-YOLO model if not ready.
	if !s.status.ONNXActive {
		a.pdf2zhModelPromptCard(c, "pdf2zh.set")
	}

	// 1. Pure-Go ONNX Layout Model Card
	a.settingsCap(c, tr("版面与公式识别模型（纯 Go + ONNX）"), nil)
	a.settingsCard(c, func() {
		modelSub := tr("未下载（约 71.8 MB，ModelScope / HF-Mirror 多镜像 + SHA-256 校验，免 Python）")
		if s.downloading {
			if s.dlTotalBytes > 0 {
				modelSub = trf("正在下载：%s / %s", biSizeText(s.dlDoneBytes), biSizeText(s.dlTotalBytes))
			} else {
				modelSub = tr("正在下载 DocLayout-YOLO ONNX 模型…")
			}
		} else if s.status.LayoutModelReady {
			if s.status.RuntimeReady {
				modelSub = tr("已下载并已接入 ONNX Runtime，纯 Go 引擎将自动启用 10 类版面与数学公式识别")
			} else {
				modelSub = tr("模型已下载；前往「文字识别」设置好 ONNX 运行库后即可启用推理（未配时自动回退规则版）")
			}
		}
		a.settingsRow(c, "DocLayout-YOLO ONNX", modelSub, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if s.downloading {
					if ui.Button(c.Key("pdf2zh.dl.cancel"), tr("取消")).Clicked() {
						a.cancelPDF2ZHModelDownload()
					}
				} else if s.status.LayoutModelReady {
					if !s.status.RuntimeReady {
						if ui.Button(c.Key("pdf2zh.goto.ocr"), tr("去配 ONNX 运行库")).Clicked() {
							a.openPluginPage(builtinPluginKey("ocr"))
						}
					}
					if ui.Button(c.Key("pdf2zh.model.remove"), tr("删除模型")).Clicked() {
						a.removePDF2ZHModel()
					}
				} else {
					if ui.PrimaryButton(c.Key("pdf2zh.dl.start"), tr("下载模型（71.8 MB）")).Clicked() {
						a.startPDF2ZHModelDownload()
					}
				}
			})
		})

		if s.status.BabelDOCReady {
			a.settingsRowSep(c)
			engOpts := []string{
				tr("纯 Go 内置引擎（自动结合 DocLayout-YOLO ONNX）"),
				tr("本机外部 BabelDOC（已检测到）"),
			}
			engVals := []string{"auto", "babeldoc"}
			if s.engineChoice == "" {
				s.engineChoice = engOpts[0]
				if a.pdf2zhEngine() == pdf2zh.EngineBabelDOC {
					s.engineChoice = engOpts[1]
				}
			}
			a.settingsRow(c, tr("执行引擎"), trf("检测到本机已有 babeldoc：%s", s.status.BabelDOCPath), func() {
				if marginSelect(c.Key("pdf2zh.engine"), &s.engineChoice, engOpts).FontSize(settingsRowLabel).Width(240).Label(tr("执行引擎")).Changed() {
					for i, o := range engOpts {
						if o == s.engineChoice {
							a.setPDF2ZHPref(prefPDF2ZHEngine, engVals[i])
							break
						}
					}
				}
			})
		}

		if s.errMsg != "" {
			a.settingsRowSep(c)
			ui.Row(c).Padding(8, 14).Children(func() {
				ui.Text(c, s.errMsg).FontSize(12).TextColor(t.Danger)
			})
		} else if s.msg != "" {
			a.settingsRowSep(c)
			ui.Row(c).Padding(8, 14).Children(func() {
				ui.Text(c, s.msg).FontSize(12).TextColor(t.TextMuted)
			})
		}
	})

	// 2. Output & Translation Options Card
	a.settingsCap(c, tr("导出与翻译"), nil)
	a.settingsCard(c, func() {
		targets := langtr.Targets()
		toOpts := make([]string, len(targets))
		for i, tg := range targets {
			toOpts[i] = tr(tg.Name)
		}
		if s.toChoice == "" {
			s.toChoice = tr(langtr.TargetName(a.pdf2zhTarget()))
		}
		a.settingsRow(c, tr("目标语言"), tr("默认复用「AI 问答」或「翻译」里已配好的服务与密钥，未配密钥时自动用微软翻译"), func() {
			if marginSelect(c.Key("pdf2zh.to"), &s.toChoice, toOpts).FontSize(settingsRowLabel).Width(130).Label(tr("目标语言")).Changed() {
				a.setPDF2ZHPref(prefPDF2ZHTo, trTargetFromName(s.toChoice))
			}
		})
		a.settingsRowSep(c)

		modeOpts := []string{tr("双语对照（dual）"), tr("纯译文（mono）"), tr("双语 + 纯译文都生成")}
		modeVals := []string{"dual", "mono", "both"}
		if s.modeChoice == "" {
			cur := string(a.pdf2zhMode())
			s.modeChoice = modeOpts[0]
			for i, v := range modeVals {
				if v == cur {
					s.modeChoice = modeOpts[i]
					break
				}
			}
		}
		a.settingsRow(c, tr("默认输出"), tr("原版 PDF 永远保持不动，译文单独输出为新 PDF"), func() {
			if marginSelect(c.Key("pdf2zh.mode"), &s.modeChoice, modeOpts).FontSize(settingsRowLabel).Width(170).Label(tr("默认输出")).Changed() {
				for i, o := range modeOpts {
					if o == s.modeChoice {
						a.setPDF2ZHPref(prefPDF2ZHMode, modeVals[i])
						break
					}
				}
			}
		})
		a.settingsRowSep(c)

		layoutOpts := []string{tr("左右并排（双倍页宽）"), tr("逐页交替（原文页 + 译文页）")}
		layoutVals := []string{"side-by-side", "alternating"}
		if s.layoutChoice == "" {
			s.layoutChoice = layoutOpts[0]
			if a.pdf2zhDualLayout() == pdf2zh.DualAlternating {
				s.layoutChoice = layoutOpts[1]
			}
		}
		a.settingsRow(c, tr("双语版式"), tr("左右并排适合宽屏对照，逐页交替适合打印与平板阅读"), func() {
			if marginSelect(c.Key("pdf2zh.layout"), &s.layoutChoice, layoutOpts).FontSize(settingsRowLabel).Width(200).Label(tr("双语版式")).Changed() {
				for i, o := range layoutOpts {
					if o == s.layoutChoice {
						a.setPDF2ZHPref(prefPDF2ZHDualLayout, layoutVals[i])
						break
					}
				}
			}
		})
		a.settingsRowSep(c)

		a.settingsRow(c, tr("并发数"), tr("同时发出的翻译请求数 / QPS"), func() {
			if v, ok := biStepper(c, "pdf2zh.conc", a.pdf2zhConcurrency(), 1, 12, tr("并发数")); ok {
				a.setPDF2ZHPref(prefPDF2ZHConc, strconv.Itoa(v))
			}
		})
		a.settingsRowSep(c)

		autoAttach := a.pdf2zhAutoAttach()
		a.settingsRow(c, tr("自动挂回条目附件"), tr("翻译完成后自动把新 PDF 挂为文献条目的子附件，方便直接打开与同步"), func() {
			if ui.Checkbox(c.Key("pdf2zh.autoAttach"), &autoAttach, "").Changed() {
				a.setBoolPref(prefPDF2ZHAutoAttach, autoAttach)
			}
		})
		a.settingsRowSep(c)

		skipRefs := a.pdf2zhSkipRefs()
		a.settingsRow(c, tr("跳过参考文献"), tr("纯 Go 引擎跳过 References 段落，节省翻译耗时与费用"), func() {
			if ui.Checkbox(c.Key("pdf2zh.skipRefs"), &skipRefs, "").Changed() {
				a.setBoolPref(prefPDF2ZHSkipRefs, skipRefs)
			}
		})
		a.settingsRowSep(c)

		trTables := a.pdf2zhTranslateTables()
		a.settingsRow(c, tr("翻译表格文字"), tr("尝试翻译表格区域内的文本（默认保护表格原样不动）"), func() {
			if ui.Checkbox(c.Key("pdf2zh.tables"), &trTables, "").Changed() {
				a.setBoolPref(prefPDF2ZHTables, trTables)
			}
		})
	})
}
