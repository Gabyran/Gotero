package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
)

const (
	prefOCRLanguages = "ocr.languages"
	prefOCRFast      = "ocr.fast"
)

type ocrDownloadTask struct {
	downloaded int64
	total      int64
	cancel     context.CancelFunc
	cleanOnEnd bool
}

type ocrScanModalState struct {
	open     bool
	dir      string
	scanning bool
	matches  []modelmgr.ScanMatch
	picked   map[string]bool
	msg      string
	scanned  bool
	seq      int
	cancel   context.CancelFunc
}

type ocrSettingsState struct {
	loaded   bool
	cfg      modelmgr.Config
	states   []modelmgr.PackState
	advOpen  bool
	rtPath   string
	rtSHA    string
	mirror   string
	msg      string
	errMsg   string
	dl       map[string]*ocrDownloadTask
	scan     ocrScanModalState
	mgrFn    func() *modelmgr.Manager
	pickFile func() (string, error)
}

type ocrLangPreset struct {
	label string
	value string
}

var ocrLangPresets = []ocrLangPreset{
	{label: "自动判断", value: ""},
	{label: "中文 + 英语", value: "zh-Hans,en-US"},
	{label: "简体中文", value: "zh-Hans"},
	{label: "繁体中文", value: "zh-Hant"},
	{label: "英语", value: "en-US"},
	{label: "西班牙语", value: "es-ES"},
	{label: "日语", value: "ja-JP"},
	{label: "法语 / 德语", value: "fr-FR,de-DE"},
}

func (a *App) ocrModelDir() string {
	return modelmgr.DefaultRoot(a.dir)
}

func (a *App) ocrModelManager() *modelmgr.Manager {
	if a.ocrSet.mgrFn != nil {
		return a.ocrSet.mgrFn()
	}
	return modelmgr.New(a.ocrModelDir())
}

func (a *App) ocrReloadState() {
	mgr := a.ocrModelManager()
	cfg, err := mgr.LoadConfig()
	if err != nil {
		a.ocrSet.errMsg = err.Error()
		return
	}
	a.ocrSet.cfg = cfg
	a.ocrSet.states = mgr.InspectAll()
	a.ocrSet.rtPath = cfg.RuntimePath
	a.ocrSet.rtSHA = cfg.RuntimeSHA256
	if len(cfg.Mirrors) > 0 {
		a.ocrSet.mirror = cfg.Mirrors[0]
	} else {
		a.ocrSet.mirror = ""
	}
	a.ocrSet.loaded = true
}

func (a *App) ocrAnyAvailable() bool {
	if ocrAvailableFn() {
		return true
	}
	return ocr.ONNXAvailable(a.ocrModelDir())
}

func (a *App) ocrSavedLanguages() []string {
	if a.st == nil {
		return nil
	}
	return ocr.ParseLanguages(a.st.Pref(prefOCRLanguages, ""))
}

func (a *App) ocrSavedFast() bool {
	if a.st == nil {
		return true
	}
	return a.st.PrefBool(prefOCRFast, true)
}

func (a *App) ocrSavedEngine() string {
	cfg, err := a.ocrModelManager().LoadConfig()
	if err != nil || cfg.Engine == "" {
		return ocr.EngineAuto
	}
	return cfg.Engine
}

func ocrPackTitle(p modelmgr.Pack) string {
	switch p.ID {
	case modelmgr.PackPPOCRv5CJK:
		return tr("中文与多语言")
	case modelmgr.PackPPOCRv5Latin:
		return tr("拉丁语系（英 / 西 / 法 / 德）")
	default:
		if p.Description != "" {
			return tr(p.Description)
		}
		return p.ID
	}
}

func ocrPackSizeLabel(p modelmgr.Pack) string {
	var total int64
	for _, f := range p.Files {
		total += f.Bytes
	}
	if total > 0 {
		return fmt.Sprintf("%.1f MB", float64(total)/(1024*1024))
	}
	switch p.ID {
	case modelmgr.PackPPOCRv5CJK:
		return "20.5 MB"
	case modelmgr.PackPPOCRv5Latin:
		return "11.2 MB"
	default:
		return ""
	}
}

func (a *App) settingsOCR(c *ui.Context) {
	if !a.ocrSet.loaded {
		a.ocrReloadState()
	}
	t := c.Theme()
	m := margin(t)
	hasSystem := ocrAvailableFn()

	a.settingsHead(c, tr("文字识别"), tr("离线识别扫描版 PDF，写入可搜索的文字层。"))

	ocrOn := a.ocrOn()
	a.settingsCard(c, func() {
		if a.settingsSwitchRow(c, "ocr.on", tr("启用离线文字识别（OCR）"), tr("关闭后隐藏扫描件 PDF 的识别提示条和右键菜单入口"), &ocrOn) {
			a.setOCROn(ocrOn)
		}
	})
	if !ocrOn {
		return
	}

	if !hasSystem {
		ui.Row(c).FillWidth().Padding(9, 14).Gap(8).Radius(8).AlignItems(ui.Center).
			Background(m.Warn.Alpha(0.10)).Border(1, m.Warn.Alpha(0.24)).Children(func() {
			ui.Icon(c, icons.Get("info")).FontSize(14).TextColor(m.Warn).Shrink(0)
			ui.Text(c, tr("当前系统没有内置文字识别。下载下方的本地模型即可离线使用。")).
				FontSize(12).LineHeight(1.4).Grow(1).Shrink(1)
		})
	}

	// Card 1: Core recognition controls (R2-A clean single-line rows).
	a.settingsCard(c, func() {
		engIdx := 0
		switch a.ocrSet.cfg.Engine {
		case ocr.EngineSystem:
			engIdx = 1
		case ocr.EngineONNX:
			engIdx = 2
		}
		a.settingsRow(c, tr("识别引擎"), "", func() {
			if ui.Segmented(c.Key("ocr.engine"), &engIdx, tr("自动"), tr("系统"), tr("本地模型")).
				FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("识别引擎")).Changed() {
				next := ocr.EngineAuto
				switch engIdx {
				case 1:
					next = ocr.EngineSystem
				case 2:
					next = ocr.EngineONNX
				}
				a.ocrSet.cfg.Engine = next
				if err := a.ocrModelManager().SaveConfig(a.ocrSet.cfg); err != nil {
					a.ocrSet.errMsg = err.Error()
				} else {
					a.ocrSet.errMsg = ""
				}
			}
		})

		a.settingsRowSep(c)

		curLang := ""
		if a.st != nil {
			curLang = a.st.Pref(prefOCRLanguages, "")
		}
		langLabels := make([]string, len(ocrLangPresets))
		langShown := tr(ocrLangPresets[0].label)
		for i, p := range ocrLangPresets {
			langLabels[i] = tr(p.label)
			if p.value == curLang {
				langShown = langLabels[i]
			}
		}
		a.settingsRow(c, tr("识别语言"), "", func() {
			if marginSelect(c.Key("ocr.lang"), &langShown, langLabels).
				FontSize(settingsRowLabel).Width(164).Label(tr("识别语言")).Changed() {
				for i, l := range langLabels {
					if l == langShown && a.st != nil {
						_ = a.st.SetPref(prefOCRLanguages, ocrLangPresets[i].value)
						break
					}
				}
			}
		})

		if hasSystem {
			a.settingsRowSep(c)
			fast := a.ocrSavedFast()
			if a.settingsSwitchRow(c, "ocr.fast", tr("英文快速模式"), "", &fast) && a.st != nil {
				a.setBoolPref(prefOCRFast, fast)
			}
		}
	})

	// Section: Local models (R2-A compact rows + right-aligned Scan Local button).
	a.settingsCap(c, tr("本地模型"), func() {
		if ui.Button(c.Key("ocr.scan.open"), tr("扫描本机…")).Clicked() {
			a.ocrOpenScanModal()
		}
	})
	a.settingsCard(c, func() {
		for i, st := range a.ocrSet.states {
			if i > 0 {
				a.settingsRowSep(c)
			}
			a.ocrModelRow(c, st, i == 0)
		}
	})

	// Card 3: Collapsible Advanced (Runtime · Mirrors).
	a.settingsCard(c, func() {
		hdr := ui.ButtonBase(c.Key("ocr.adv.toggle")).FillWidth().Padding(9, 14).MinHeight(40).
			Gap(8).AlignItems(ui.Center).Label(tr("运行库 · 镜像源"))
		hovered := hdr.Hovered()
		hoverFade(hdr, hovered)
		if hovered {
			hdr.Background(t.SurfaceHover)
		}
		hdr.Children(func() {
			ui.Text(c, tr("高级")).FontSize(settingsRowLabel).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, tr("运行库 · 镜像源")).FontSize(12).TextColor(t.TextMuted)
			ic := "chevron-right"
			if a.ocrSet.advOpen {
				ic = "chevron-down"
			}
			ui.Icon(c, icons.Get(ic)).FontSize(14).TextColor(t.TextMuted)
		})
		if hdr.Clicked() {
			a.ocrSet.advOpen = !a.ocrSet.advOpen
		}

		if a.ocrSet.advOpen {
			a.settingsRowSep(c)
			a.ocrAdvancedBody(c)
		}
	})

	if a.ocrSet.errMsg != "" {
		ui.Text(c, a.ocrSet.errMsg).FontSize(12).TextColor(t.Danger).Padding(4, 2)
	} else if a.ocrSet.msg != "" {
		ui.Text(c, a.ocrSet.msg).FontSize(12).TextColor(t.TextMuted).Padding(4, 2)
	}

	a.ocrScanDialog(c)
}

func (a *App) ocrModelRow(c *ui.Context, st modelmgr.PackState, isPrimary bool) {
	t := c.Theme()
	m := margin(t)
	title := ocrPackTitle(st.Pack)
	sizeText := ocrPackSizeLabel(st.Pack)

	if task := a.ocrSet.dl[st.Pack.ID]; task != nil {
		ui.Column(c).FillWidth().Gap(6).Padding(10, 14).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).Shrink(1).Children(func() {
					ui.Text(c, title).FontSize(settingsRowLabel)
					if task.total > 0 {
						ui.Text(c, fmt.Sprintf("%.1f / %.1f MB",
							float64(task.downloaded)/(1024*1024),
							float64(task.total)/(1024*1024))).
							FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
					}
				})
				if ui.Button(c.Key("ocr.pause."+st.Pack.ID), tr("暂停")).Clicked() {
					task.cleanOnEnd = false
					if task.cancel != nil {
						task.cancel()
					}
				}
				if ui.Button(c.Key("ocr.cancel."+st.Pack.ID), tr("取消")).Clicked() {
					task.cleanOnEnd = true
					if task.cancel != nil {
						task.cancel()
					}
				}
			})
			ratio := 0.0
			if task.total > 0 {
				ratio = float64(task.downloaded) / float64(task.total)
				if ratio > 1 {
					ratio = 1
				}
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Progress(c, ratio).Grow(1).Label(title)
				ui.Text(c, fmt.Sprintf("%d%%", int(ratio*100))).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
			})
		})
		return
	}

	switch st.Status {
	case modelmgr.StatusInstalled:
		desc := sizeText
		if st.External {
			if desc != "" {
				desc += " · " + tr("引用本机已有文件")
			} else {
				desc = tr("引用本机已有文件")
			}
		}
		a.settingsRow(c, title, desc, func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Background(m.OK)
				ui.Text(c, tr("已就绪")).FontSize(12).TextColor(t.TextMuted)
			})
			rmLabel := tr("删除")
			if st.External {
				rmLabel = tr("解除")
			}
			if ui.Button(c.Key("ocr.rm."+st.Pack.ID), rmLabel).Clicked() {
				if err := a.ocrModelManager().Remove(st.Pack.ID); err != nil {
					a.ocrSet.errMsg = err.Error()
				} else {
					a.ocrSet.errMsg = ""
					a.ocrReloadState()
				}
			}
		})

	case modelmgr.StatusCorrupted:
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(44).Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(settingsRowLabel)
				ui.Text(c, tr("校验未通过，未启用")).FontSize(12).TextColor(t.Danger)
			})
			if ui.Button(c.Key("ocr.repair."+st.Pack.ID), tr("重新下载")).Clicked() {
				a.ocrStartDownload(st.Pack.ID)
			}
		})

	case modelmgr.StatusIncomplete:
		desc := trf("已下载 %.1f MB · 可继续", float64(st.PartialSize)/(1024*1024))
		a.settingsRow(c, title, desc, func() {
			if ui.PrimaryButton(c.Key("ocr.resume."+st.Pack.ID), tr("继续下载")).Clicked() {
				a.ocrStartDownload(st.Pack.ID)
			}
		})

	default: // StatusNotInstalled
		a.settingsRow(c, title, sizeText, func() {
			if isPrimary {
				if ui.PrimaryButton(c.Key("ocr.dl."+st.Pack.ID), tr("下载")).Clicked() {
					a.ocrStartDownload(st.Pack.ID)
				}
			} else {
				if ui.Button(c.Key("ocr.dl."+st.Pack.ID), tr("下载")).Clicked() {
					a.ocrStartDownload(st.Pack.ID)
				}
			}
		})
	}
}

func (a *App) ocrAdvancedBody(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Padding(10, 14).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, tr("ONNX 运行库路径")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("ocr.adv.rtpath"), &a.ocrSet.rtPath).Grow(1).
					Placeholder(modelmgr.CurrentRuntimeLibraryName()).Label(tr("ONNX 运行库路径"))
				if ui.Button(c.Key("ocr.adv.rtpick"), tr("浏览…")).Clicked() {
					a.ocrPickRuntimeFile()
				}
			})
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, tr("运行库 SHA-256（可选）")).FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c.Key("ocr.adv.rtsha"), &a.ocrSet.rtSHA).FillWidth().
				Placeholder(tr("留空将在保存时自动计算并锁定 SHA-256")).Label(tr("运行库 SHA-256（可选）"))
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, tr("自定义镜像源（可选）")).FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c.Key("ocr.adv.mirror"), &a.ocrSet.mirror).FillWidth().
				Placeholder("https://…").Label(tr("自定义镜像源（可选）"))
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tr("模型目录：")+a.ocrModelManager().Root()).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1).Shrink(1)
			if ui.PrimaryButton(c.Key("ocr.adv.save"), tr("保存")).Clicked() {
				a.ocrSaveAdvanced()
			}
		})
	})
}

func (a *App) ocrPickRuntimeFile() {
	pick := a.ocrSet.pickFile
	if pick == nil {
		pick = func() (string, error) {
			paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择 ONNX 运行库")})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		}
	}
	go func() {
		p, err := pick()
		if err != nil || strings.TrimSpace(p) == "" {
			return
		}
		a.onUI(func() {
			a.ocrSet.rtPath = strings.TrimSpace(p)
		})
	}()
}

func (a *App) ocrSaveAdvanced() {
	rtPath := strings.TrimSpace(a.ocrSet.rtPath)
	rtSHA := strings.TrimSpace(a.ocrSet.rtSHA)
	if rtPath != "" {
		pinned, err := modelmgr.PinRuntime(rtPath, rtSHA)
		if err != nil {
			a.ocrSet.errMsg = err.Error()
			return
		}
		rtSHA = pinned
		a.ocrSet.rtSHA = pinned
	} else {
		rtSHA = ""
		a.ocrSet.rtSHA = ""
	}
	a.ocrSet.cfg.RuntimePath = rtPath
	a.ocrSet.cfg.RuntimeSHA256 = rtSHA
	mir := strings.TrimSpace(a.ocrSet.mirror)
	if mir != "" {
		a.ocrSet.cfg.Mirrors = []string{mir}
	} else {
		a.ocrSet.cfg.Mirrors = nil
	}
	if err := a.ocrModelManager().SaveConfig(a.ocrSet.cfg); err != nil {
		a.ocrSet.errMsg = err.Error()
		return
	}
	a.ocrSet.errMsg = ""
	a.ocrSet.msg = tr("已保存高级设置")
	a.ocrReloadState()
}

func (a *App) ocrStartDownload(packID string) {
	if a.ocrSet.dl == nil {
		a.ocrSet.dl = map[string]*ocrDownloadTask{}
	}
	if a.ocrSet.dl[packID] != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &ocrDownloadTask{cancel: cancel}
	a.ocrSet.dl[packID] = task
	a.ocrSet.errMsg = ""
	a.ocrSet.msg = ""

	mgr := a.ocrModelManager()
	go func() {
		_, err := mgr.Download(ctx, packID, modelmgr.DownloadOptions{
			Progress: func(p modelmgr.Progress) {
				a.onUI(func() {
					if a.ocrSet.dl[packID] != task {
						return
					}
					task.downloaded = p.Downloaded
					task.total = p.Total
				})
			},
		})
		cancel()
		a.onUI(func() {
			clean := task.cleanOnEnd
			delete(a.ocrSet.dl, packID)
			if clean {
				if st, ierr := mgr.Inspect(packID); ierr == nil && st.Status != modelmgr.StatusInstalled {
					_ = mgr.Remove(packID)
				}
				a.ocrSet.errMsg = ""
			} else if err != nil && ctx.Err() == nil {
				a.ocrSet.errMsg = err.Error()
			}
			a.ocrReloadState()
		})
	}()
}

func (a *App) ocrCancelScan() {
	s := &a.ocrSet.scan
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.scanning = false
}

func (a *App) ocrOpenScanModal() {
	s := &a.ocrSet.scan
	a.ocrCancelScan()
	s.open = true
	s.msg = ""
	s.matches = nil
	s.picked = map[string]bool{}
	s.scanned = false
	if s.dir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			s.dir = filepath.Join(home, "Downloads")
		}
	}
	if s.dir != "" {
		a.ocrRunScanDir(s.dir)
	}
}

func (a *App) ocrPickScanDir() {
	pick := a.set.pickDir
	if pick == nil {
		pick = func() (string, error) {
			paths, err := a.openDialog(mygo.OpenDialogOptions{Title: tr("选择模型所在目录"), Directory: true})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		}
	}
	go func() {
		dir, err := pick()
		if err != nil || strings.TrimSpace(dir) == "" {
			return
		}
		a.onUI(func() {
			a.ocrSet.scan.dir = strings.TrimSpace(dir)
			a.ocrRunScanDir(a.ocrSet.scan.dir)
		})
	}()
}

func (a *App) ocrRunScanDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	s := &a.ocrSet.scan
	a.ocrCancelScan()
	s.seq++
	seq := s.seq
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.scanning = true
	s.msg = ""
	s.matches = nil
	s.picked = map[string]bool{} // Strictly all unchecked by default (owner rule).
	s.scanned = false
	mgr := a.ocrModelManager()
	go func() {
		matches, err := mgr.ScanDirectory(ctx, dir)
		canceled := ctx.Err() != nil
		cancel()
		a.onUI(func() {
			if s.seq != seq {
				return
			}
			s.cancel = nil
			s.scanning = false
			if canceled {
				return
			}
			s.scanned = true
			if err != nil {
				s.msg = err.Error()
				return
			}
			s.matches = matches
			s.picked = map[string]bool{}
		})
	}()
}

func (a *App) ocrScanDialog(c *ui.Context) {
	s := &a.ocrSet.scan
	wasOpen := s.open
	marginModal(c, &s.open, func() {
		t := c.Theme()
		ui.Column(c).Width(420).Gap(12).Children(func() {
			ui.Text(c, tr("导入本机已有模型")).Bold().FontSize(15)
			ui.Text(c, tr("按文件校验自动识别。勾选后直接引用，不复制也不改动原文件。")).
				FontSize(12).LineHeight(1.42).TextColor(t.TextMuted)

			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("ocr.scan.dir"), &s.dir).Grow(1).Label(tr("目录路径"))
				if ui.Button(c.Key("ocr.scan.pick"), tr("更换…")).Clicked() {
					a.ocrPickScanDir()
				}
				if ui.Button(c.Key("ocr.scan.go"), tr("扫描")).Clicked() {
					a.ocrRunScanDir(s.dir)
				}
			})

			switch {
			case s.scanning:
				ui.Text(c, tr("正在校验目录中的文件…")).FontSize(12).TextColor(t.TextMuted)
			case s.msg != "":
				ui.Text(c, s.msg).FontSize(12).TextColor(t.Danger)
			case len(s.matches) == 0 && s.scanned:
				ui.Text(c, tr("未找到校验匹配的模型文件。")).FontSize(12).TextColor(t.TextMuted)
			case len(s.matches) > 0:
				a.settingsCard(c, func() {
					for i, match := range s.matches {
						if i > 0 {
							a.settingsRowSep(c)
						}
						checked := s.picked[match.Pack.ID]
						label := ocrPackTitle(match.Pack)
						meta := ocrPackSizeLabel(match.Pack) + " · " + tr("校验匹配")
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 12).Children(func() {
							if ui.Checkbox(c.Key("ocr.scan.chk."+match.Pack.ID), &checked, label).Changed() {
								s.picked[match.Pack.ID] = checked
							}
							ui.Spacer(c)
							ui.Text(c, meta).FontSize(11.5).TextColor(t.TextMuted)
						})
					}
				})
			}

			pickedCount := 0
			for _, m := range s.matches {
				if s.picked[m.Pack.ID] {
					pickedCount++
				}
			}

			ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("ocr.scan.cancel"), tr("取消")).Clicked() {
					a.ocrCancelScan()
					s.open = false
				}
				if ui.PrimaryButton(c.Key("ocr.scan.import"), trf("导入（%d）", pickedCount)).
					Disabled(pickedCount == 0).Clicked() {
					mgr := a.ocrModelManager()
					for _, m := range s.matches {
						if s.picked[m.Pack.ID] {
							if err := mgr.RegisterExternal(m); err != nil {
								s.msg = err.Error()
								return
							}
						}
					}
					a.ocrCancelScan()
					s.open = false
					a.ocrSet.errMsg = ""
					a.ocrReloadState()
				}
			})
		})
	})
	if wasOpen && !s.open {
		a.ocrCancelScan()
	}
}
