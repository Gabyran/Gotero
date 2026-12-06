package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/langtr"
	"gotero/internal/pdf2zh"
)

const (
	prefPDF2ZHEngine     = "pdf2zh.engine"
	prefPDF2ZHMode       = "pdf2zh.mode"
	prefPDF2ZHDualLayout = "pdf2zh.dualLayout"
	prefPDF2ZHMirror     = "pdf2zh.mirror"
	prefPDF2ZHAutoAttach = "pdf2zh.autoAttach"
	prefPDF2ZHTo         = "pdf2zh.to"
	prefPDF2ZHConc       = "pdf2zh.concurrency"
	prefPDF2ZHSkipRefs   = "pdf2zh.skipRefs"
	prefPDF2ZHTables     = "pdf2zh.translateTables"
)

type pdf2zhSettingsState struct {
	loaded        bool
	status        pdf2zh.EnvStatus
	installing    bool
	installCancel context.CancelFunc
	installMsg    string
	installDone   int
	installTotal  int
	errMsg        string
	msg           string
	engineChoice  string
	modeChoice    string
	layoutChoice  string
	mirrorChoice  string
	toChoice      string
	envMgrFn      func() *pdf2zh.EnvManager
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

func (a *App) pdf2zhMirror() string {
	v := strings.ToLower(strings.TrimSpace(a.pdf2zhPref(prefPDF2ZHMirror, "china")))
	if v == "official" {
		return "official"
	}
	return "china"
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

func (a *App) startPDF2ZHInstall() {
	s := &a.pdf2zhSet
	if s.installing {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.installing = true
	s.installCancel = cancel
	s.installMsg = tr("正在准备 uv 与 BabelDOC 隔离环境…")
	s.installDone, s.installTotal = 0, 4
	s.errMsg = ""
	s.msg = ""
	mirror := a.pdf2zhMirror()
	mgr := a.pdf2zhEnvMgr()

	go func() {
		st, err := mgr.Install(ctx, pdf2zh.InstallOptions{
			MirrorMode: mirror,
			Progress: func(p pdf2zh.Progress) {
				a.onUI(func() {
					a.pdf2zhSet.installDone = p.Done
					a.pdf2zhSet.installTotal = p.Total
					a.pdf2zhSet.installMsg = p.Message
					a.invalidatePluginsUI()
				})
			},
		})
		cancel()
		a.onUI(func() {
			a.pdf2zhSet.installing = false
			a.pdf2zhSet.installCancel = nil
			a.pdf2zhSet.status = st
			a.pdf2zhSet.loaded = true
			if err != nil {
				if ctx.Err() != nil {
					a.pdf2zhSet.msg = tr("已取消安装")
				} else {
					a.pdf2zhSet.errMsg = err.Error()
				}
			} else {
				a.pdf2zhSet.msg = tr("BabelDOC 引擎已就绪")
			}
			a.invalidatePluginsUI()
		})
	}()
	a.invalidatePluginsUI()
}

func (a *App) cancelPDF2ZHInstall() {
	if a.pdf2zhSet.installCancel != nil {
		a.pdf2zhSet.installCancel()
	}
}

func (a *App) uninstallPDF2ZH() {
	s := &a.pdf2zhSet
	if s.installing {
		return
	}
	if err := a.pdf2zhEnvMgr().Uninstall(); err != nil {
		s.errMsg = err.Error()
	} else {
		s.errMsg = ""
		s.msg = tr("已卸载隔离托管的 BabelDOC 环境")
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
	eng := langtr.NewEngine(svc)
	trFn := func(ctx context.Context, text, from, to string) (string, error) {
		r, err := eng.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
		if err != nil {
			return "", err
		}
		return r.Text, nil
	}
	return trFn, nil, pdf2zh.OpenAIConfig{}, terms, label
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

	// 1. Engine & BabelDOC Environment Card
	a.settingsCap(c, tr("翻译引擎"), nil)
	a.settingsCard(c, func() {
		engOpts := []string{
			tr("自动（已装 BabelDOC 时优先用，否则用内置纯 Go）"),
			tr("内置纯 Go 引擎（零下载秒用）"),
			tr("BabelDOC 引擎（复杂公式与版面增强）"),
		}
		engVals := []string{"auto", "go", "babeldoc"}
		if s.engineChoice == "" {
			cur := string(a.pdf2zhEngine())
			s.engineChoice = engOpts[0]
			for i, v := range engVals {
				if v == cur {
					s.engineChoice = engOpts[i]
					break
				}
			}
		}
		a.settingsRow(c, tr("默认引擎"), tr("纯 Go 引擎零依赖开箱即用；BabelDOC 适合满屏复杂 LaTeX 公式的理工科论文"), func() {
			if marginSelect(c.Key("pdf2zh.engine"), &s.engineChoice, engOpts).FontSize(settingsRowLabel).Width(240).Label(tr("默认引擎")).Changed() {
				for i, o := range engOpts {
					if o == s.engineChoice {
						a.setPDF2ZHPref(prefPDF2ZHEngine, engVals[i])
						break
					}
				}
			}
		})
		a.settingsRowSep(c)

		// BabelDOC isolated runtime status + one-click install/uninstall
		sub := tr("未安装（仍可直接使用内置纯 Go 引擎；点右侧按钮一键拉取隔离环境，不污染系统 Python）")
		if s.installing {
			sub = s.installMsg
			if s.installTotal > 0 {
				sub = trf("正在安装 (%d/%d)：%s", s.installDone, s.installTotal, s.installMsg)
			}
		} else if s.status.BabelDOCReady {
			origin := tr("系统 PATH")
			if s.status.BabelDOCManaged {
				origin = tr("Gotero 隔离托管")
			}
			ver := s.status.BabelDOCVersion
			if ver != "" {
				ver = " · " + ver
			}
			sizeStr := ""
			if s.status.DiskBytes > 0 && s.status.BabelDOCManaged {
				sizeStr = " · " + biSizeText(s.status.DiskBytes)
			}
			sub = trf("已就绪（%s%s%s）", origin, ver, sizeStr)
		}
		a.settingsRow(c, "BabelDOC", sub, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if s.installing {
					if ui.Button(c.Key("pdf2zh.install.cancel"), tr("取消")).Clicked() {
						a.cancelPDF2ZHInstall()
					}
				} else if s.status.BabelDOCReady {
					if ui.Button(c.Key("pdf2zh.refresh"), tr("刷新")).Clicked() {
						a.pdf2zhRefreshStatus()
					}
					if s.status.BabelDOCManaged {
						if ui.Button(c.Key("pdf2zh.uninstall"), tr("卸载")).Clicked() {
							a.uninstallPDF2ZH()
						}
					}
				} else {
					if ui.PrimaryButton(c.Key("pdf2zh.install"), tr("一键安装 BabelDOC")).Clicked() {
						a.startPDF2ZHInstall()
					}
				}
			})
		})
		a.settingsRowSep(c)

		mirrorOpts := []string{tr("国内镜像（清华 PyPI + HF-Mirror）"), tr("官方源（PyPI + HuggingFace）")}
		mirrorVals := []string{"china", "official"}
		if s.mirrorChoice == "" {
			s.mirrorChoice = mirrorOpts[0]
			if a.pdf2zhMirror() == "official" {
				s.mirrorChoice = mirrorOpts[1]
			}
		}
		a.settingsRow(c, tr("下载镜像"), tr("一键安装 BabelDOC 与预热版面模型时使用的源"), func() {
			if marginSelect(c.Key("pdf2zh.mirror"), &s.mirrorChoice, mirrorOpts).FontSize(settingsRowLabel).Width(220).Label(tr("下载镜像")).Changed() {
				for i, o := range mirrorOpts {
					if o == s.mirrorChoice {
						a.setPDF2ZHPref(prefPDF2ZHMirror, mirrorVals[i])
						break
					}
				}
			}
		})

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
		a.settingsRow(c, tr("翻译表格文字"), tr("BabelDOC 引擎实验性选项：尝试翻译表格内文本"), func() {
			if ui.Checkbox(c.Key("pdf2zh.tables"), &trTables, "").Changed() {
				a.setBoolPref(prefPDF2ZHTables, trTables)
			}
		})
	})
}
