package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/store"
)

const (
	prefOCRLanguages = "ocr.languages"
	prefOCRFast      = "ocr.fast"

	ocrModelSystem = "__system__"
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
	loaded     bool
	cfg        modelmgr.Config
	states     []modelmgr.PackState
	hasRuntime bool
	libLoaded  bool
	libGen     int64
	libProfile store.LibraryOCRProfile
	advOpen    bool
	rtPath     string
	rtSHA      string
	mirror     string
	msg        string
	errMsg     string
	dl         map[string]*ocrDownloadTask
	scan       ocrScanModalState
	mgrFn      func() *modelmgr.Manager
	pickFile   func() (string, error)
}

type ocrLibraryRecommendation struct {
	modelID string
	reason  string
}

func ocrLibrarySummaryReason(p store.LibraryOCRProfile) string {
	switch {
	case p.CJKItems > 0 && p.EnglishItems+p.AccentedLatin > 0:
		return trf("按文库推荐 · %d 篇文献（中英为主）", p.TotalItems)
	case p.CJKItems > 0:
		return trf("按文库推荐 · %d 篇文献（中文为主）", p.TotalItems)
	case p.EnglishItems > 0:
		return trf("按文库推荐 · %d 篇文献（英文为主）", p.TotalItems)
	default:
		return trf("按文库推荐 · %d 篇文献", p.TotalItems)
	}
}

func ocrRecommendForLibrary(p store.LibraryOCRProfile, hasSystem bool) ocrLibraryRecommendation {
	defaultID := ocrModelSystem
	if !hasSystem {
		defaultID = modelmgr.PackPPOCRv5CJK
	}
	if p.TotalItems == 0 {
		return ocrLibraryRecommendation{modelID: defaultID}
	}

	classified := p.CJKItems + p.EnglishItems + p.AccentedLatin

	// Heavy scanned-PDF library (>= 5 scanned PDFs with CJK or non-Western docs):
	// recommend the 165 MB High Accuracy PP-OCRv5 Server pack.
	if p.ScannedPDFCount >= 5 && (p.CJKItems > 0 || p.AccentedLatin == 0) {
		return ocrLibraryRecommendation{
			modelID: modelmgr.PackPPOCRv5ServerCJK,
			reason:  trf("按文库推荐 · 检测到 %d 份扫描件", p.ScannedPDFCount),
		}
	}

	// Predominantly Western European (accented Latin) library without CJK:
	// recommend the specialized 12.1 MB Latin pack for accurate accents & spacing.
	if p.CJKItems == 0 && p.AccentedLatin > 0 && p.AccentedLatin*4 >= classified {
		return ocrLibraryRecommendation{
			modelID: modelmgr.PackPPOCRv5Latin,
			reason:  trf("按文库推荐 · %d 篇西欧语文献为主", p.AccentedLatin),
		}
	}

	// Platforms without built-in OS OCR (Linux):
	// pure English/Latin libraries use the compact 12.1 MB Latin pack; CJK/mixed use 20.5 MB Mobile.
	if !hasSystem {
		if p.CJKItems == 0 && p.EnglishItems+p.AccentedLatin > 0 {
			return ocrLibraryRecommendation{
				modelID: modelmgr.PackPPOCRv5Latin,
				reason:  trf("按文库推荐 · %d 篇英文文献为主", p.TotalItems),
			}
		}
		return ocrLibraryRecommendation{
			modelID: modelmgr.PackPPOCRv5CJK,
			reason:  ocrLibrarySummaryReason(p),
		}
	}

	// Standard libraries on macOS / Windows: built-in OS OCR is fastest with zero disk footprint.
	return ocrLibraryRecommendation{
		modelID: ocrModelSystem,
		reason:  ocrLibrarySummaryReason(p),
	}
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

type ocrBadgeKind uint8

const (
	ocrBadgeNone ocrBadgeKind = iota
	ocrBadgeRec
	ocrBadgeAcc
)

type ocrCardMeta struct {
	title    string
	badge    string
	badgeKnd ocrBadgeKind
	desc     string
	speed    int // 1..5
	accuracy int // 1..5
	accHi    bool
	size     string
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
	a.ocrSet.hasRuntime = mgr.HasRuntime()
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

func ocrSystemMeta() ocrCardMeta {
	switch runtime.GOOS {
	case "darwin":
		return ocrCardMeta{
			title:    tr("系统内置（Apple Vision）"),
			badge:    tr("推荐"),
			badgeKnd: ocrBadgeRec,
			desc:     tr("中英等 18 种语言 · 日常清晰论文首选"),
			speed:    5,
			accuracy: 4,
			size:     tr("免下载"),
		}
	case "windows":
		return ocrCardMeta{
			title:    tr("系统内置（Windows OCR）"),
			badge:    tr("推荐"),
			badgeKnd: ocrBadgeRec,
			desc:     tr("中英等系统已装语言 · 日常清晰论文首选"),
			speed:    5,
			accuracy: 4,
			size:     tr("免下载"),
		}
	default:
		return ocrCardMeta{
			title:    tr("系统内置"),
			badge:    tr("推荐"),
			badgeKnd: ocrBadgeRec,
			desc:     tr("中英等系统已装语言 · 日常清晰论文首选"),
			speed:    5,
			accuracy: 4,
			size:     tr("免下载"),
		}
	}
}

func ocrPackTitle(p modelmgr.Pack) string {
	switch p.ID {
	case modelmgr.PackPPOCRv5ServerCJK:
		return tr("高精度版（PP-OCRv5）")
	case modelmgr.PackPPOCRv5CJK:
		return tr("轻量版（PP-OCRv5）")
	case modelmgr.PackPPOCRv5Latin:
		return tr("西欧语专版（PP-OCRv5）")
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
		mb := float64(total) / (1024 * 1024)
		if mb >= 100 {
			return fmt.Sprintf("%.0f MB", mb)
		}
		return fmt.Sprintf("%.1f MB", mb)
	}
	switch p.ID {
	case modelmgr.PackPPOCRv5ServerCJK:
		return "165 MB"
	case modelmgr.PackPPOCRv5CJK:
		return "20.5 MB"
	case modelmgr.PackPPOCRv5Latin:
		return "12.1 MB"
	default:
		return ""
	}
}

func ocrPackMeta(p modelmgr.Pack) ocrCardMeta {
	size := ocrPackSizeLabel(p)
	switch p.ID {
	case modelmgr.PackPPOCRv5ServerCJK:
		return ocrCardMeta{
			title:    ocrPackTitle(p),
			badge:    tr("最准确"),
			badgeKnd: ocrBadgeAcc,
			desc:     tr("中英等 5 种语言 · 模糊扫描、小字与复杂排版更准"),
			speed:    2,
			accuracy: 5,
			accHi:    true,
			size:     size,
		}
	case modelmgr.PackPPOCRv5CJK:
		return ocrCardMeta{
			title:    ocrPackTitle(p),
			desc:     tr("中英等 5 种语言 · 小巧省内存，普通电脑流畅跑"),
			speed:    4,
			accuracy: 3,
			size:     size,
		}
	case modelmgr.PackPPOCRv5Latin:
		return ocrCardMeta{
			title:    ocrPackTitle(p),
			desc:     tr("英文等 17 种语言 · 重音符号与词间空格更准"),
			speed:    4,
			accuracy: 4,
			size:     size,
		}
	default:
		return ocrCardMeta{
			title:    ocrPackTitle(p),
			desc:     tr(p.Description),
			speed:    3,
			accuracy: 3,
			size:     size,
		}
	}
}

func (a *App) ocrActiveModelID(hasSystem bool) string {
	cfg := a.ocrSet.cfg
	installed := func(id string) bool {
		for _, st := range a.ocrSet.states {
			if st.Pack.ID == id && st.Status == modelmgr.StatusInstalled {
				return true
			}
		}
		return false
	}
	firstInstalled := func() string {
		for _, st := range a.ocrSet.states {
			if st.Status == modelmgr.StatusInstalled {
				return st.Pack.ID
			}
		}
		return ""
	}
	switch cfg.Engine {
	case ocr.EngineSystem:
		if hasSystem {
			return ocrModelSystem
		}
	case ocr.EngineONNX:
		if cfg.Model != "" && installed(cfg.Model) {
			return cfg.Model
		}
		if id := firstInstalled(); id != "" {
			return id
		}
		return ""
	default: // auto or empty
		if hasSystem {
			return ocrModelSystem
		}
		if cfg.Model != "" && installed(cfg.Model) {
			return cfg.Model
		}
		return firstInstalled()
	}
	return ""
}

func (a *App) ocrSelectSystem() {
	a.ocrSet.cfg.Engine = ocr.EngineSystem
	a.ocrSet.cfg.Model = ""
	if err := a.ocrModelManager().SaveConfig(a.ocrSet.cfg); err != nil {
		a.ocrSet.errMsg = err.Error()
		return
	}
	a.ocrSet.errMsg = ""
	a.ocrSet.msg = ""
	a.ocrReloadState()
}

func (a *App) ocrSelectLocalPack(packID string) {
	a.ocrSet.cfg.Engine = ocr.EngineONNX
	a.ocrSet.cfg.Model = packID
	if err := a.ocrModelManager().SaveConfig(a.ocrSet.cfg); err != nil {
		a.ocrSet.errMsg = err.Error()
		return
	}
	a.ocrSet.errMsg = ""
	a.ocrSet.msg = ""
	a.ocrReloadState()
}

func (a *App) settingsOCR(c *ui.Context) {
	if !a.ocrSet.loaded {
		a.ocrReloadState()
	}
	t := c.Theme()
	m := margin(t)
	hasSystem := ocrAvailableFn()

	a.settingsHead(c, tr("文字识别"), tr("离线识别扫描版 PDF，生成可搜索文字层。"))

	ocrOn := a.ocrOn()
	if !ocrOn {
		a.settingsCard(c, func() {
			if a.settingsSwitchRow(c, "ocr.on", tr("启用离线文字识别（OCR）"), tr("关闭后隐藏扫描件 PDF 的识别提示条和右键菜单入口"), &ocrOn) {
				a.setOCROn(ocrOn)
			}
		})
		return
	}

	// Card 1: Core OCR controls (compact, R2-A).
	a.settingsCard(c, func() {
		if a.settingsSwitchRow(c, "ocr.on", tr("启用离线文字识别（OCR）"), "", &ocrOn) {
			a.setOCROn(ocrOn)
		}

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

	if !hasSystem {
		ui.Row(c).FillWidth().Padding(9, 14).Gap(8).Radius(8).AlignItems(ui.Center).
			Background(m.Warn.Alpha(0.10)).Border(1, m.Warn.Alpha(0.24)).Children(func() {
			ui.Icon(c, icons.Get("info")).FontSize(14).TextColor(m.Warn).Shrink(0)
			ui.Text(c, tr("当前系统没有内置文字识别。下载下方的本地模型即可离线使用。")).
				FontSize(12).LineHeight(1.4).Grow(1).Shrink(1)
		})
	}

	// Refresh local library profile lazily when store contents change.
	if a.st != nil {
		gen := a.st.ChangeGen()
		if !a.ocrSet.libLoaded || a.ocrSet.libGen != gen {
			if prof, err := a.st.LibraryOCRProfile(); err == nil {
				a.ocrSet.libProfile = prof
				a.ocrSet.libGen = gen
				a.ocrSet.libLoaded = true
			}
		}
	}
	rec := ocrRecommendForLibrary(a.ocrSet.libProfile, hasSystem)

	// Section: Unified OCR Models (Hex-inspired inline cards with 5-bar speed/accuracy comparison).
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(14, 2, 0, 2).Children(func() {
		ui.Text(c, tr("识别模型")).FontSize(12).FontWeight(600).LineHeight(1.33).TextColor(t.TextMuted).SingleLine()
		if rec.reason != "" {
			ui.Text(c, rec.reason).FontSize(11.5).LineHeight(1.33).TextColor(t.TextMuted).SingleLine().Grow(1).Shrink(1)
		} else {
			ui.Spacer(c)
		}
		if ui.Button(c.Key("ocr.scan.open"), tr("导入本机…")).Clicked() {
			a.ocrOpenScanModal()
		}
	})

	activeID := a.ocrActiveModelID(hasSystem)
	anyLocalInstalled := false
	for _, st := range a.ocrSet.states {
		if st.Status == modelmgr.StatusInstalled {
			anyLocalInstalled = true
			break
		}
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if hasSystem {
			a.ocrSystemCard(c, activeID == ocrModelSystem, rec.modelID == ocrModelSystem)
		}
		for _, st := range a.ocrSet.states {
			a.ocrLocalModelCard(c, st, activeID == st.Pack.ID, rec.modelID == st.Pack.ID, hasSystem)
		}
	})

	// Gentle inline runtime notice only when a local model is active/installed
	// and ONNX Runtime has not been configured yet.
	if (anyLocalInstalled || (activeID != "" && activeID != ocrModelSystem)) && !a.ocrSet.hasRuntime {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).Radius(8).AlignItems(ui.Center).
			Background(m.Warn.Alpha(0.10)).Border(1, m.Warn.Alpha(0.24)).Children(func() {
			ui.Icon(c, icons.Get("info")).FontSize(14).TextColor(m.Warn).Shrink(0)
			ui.Text(c, tr("本地模型需配合离线推理运行库使用")).
				FontSize(12).LineHeight(1.4).Grow(1).Shrink(1)
			if ui.Button(c.Key("ocr.rt.goto"), tr("去配置")).Clicked() {
				a.ocrSet.advOpen = true
			}
		})
	}

	// Quiet Advanced disclosure (Hex style, left-aligned under cards).
	ui.Row(c).FillWidth().Padding(2, 0, 0, 0).Children(func() {
		advBtn := ui.ButtonBase(c.Key("ocr.adv.toggle")).Padding(6, 4).Gap(5).Radius(6).
			AlignItems(ui.Center).Label(tr("高级设置"))
		if advBtn.Hovered() {
			advBtn.Background(m.Fill)
		}
		advBtn.Children(func() {
			ic := "chevron-right"
			if a.ocrSet.advOpen {
				ic = "chevron-down"
			}
			ui.Icon(c, icons.Get(ic)).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, tr("高级")).FontSize(12.5).TextColor(t.TextMuted)
		})
		if advBtn.Clicked() {
			a.ocrSet.advOpen = !a.ocrSet.advOpen
		}
	})

	if a.ocrSet.advOpen {
		a.settingsCard(c, func() {
			a.ocrAdvancedBody(c)
		})
	}

	if a.ocrSet.errMsg != "" {
		ui.Text(c, a.ocrSet.errMsg).FontSize(12).TextColor(t.Danger).Padding(4, 2)
	} else if a.ocrSet.msg != "" {
		ui.Text(c, a.ocrSet.msg).FontSize(12).TextColor(t.TextMuted).Padding(4, 2)
	}

	a.ocrScanDialog(c)
}

func (a *App) ocrModelCardShell(c *ui.Context, active bool, body func()) {
	t := c.Theme()
	bg := t.Surface
	border := t.Border
	if active {
		alpha := float32(0.05)
		borderAlpha := float32(0.45)
		if t.Dark {
			alpha = 0.085
			borderAlpha = 0.56
		}
		bg = t.Accent.Alpha(alpha)
		border = t.Accent.Alpha(borderAlpha)
	}
	ui.Column(c).FillWidth().Padding(11, 14).Gap(6).Radius(10).
		Background(bg).Border(1, border).Children(body)
}

func (a *App) ocrBadge(c *ui.Context, label string, kind ocrBadgeKind) {
	if label == "" {
		return
	}
	t := c.Theme()
	m := margin(t)
	var bg, border, fg ui.Color
	switch kind {
	case ocrBadgeRec:
		bg = m.AccentSoft
		border = t.Accent.Alpha(0.28)
		fg = t.Accent
	case ocrBadgeAcc:
		bg = m.Warn.Alpha(0.13)
		border = m.Warn.Alpha(0.28)
		fg = m.Warn
	default:
		bg = m.Fill
		border = m.Separator
		fg = m.InkSecondary
	}
	ui.Box(c).Padding(2, 7).Radius(5).Background(bg).Border(1, border).Children(func() {
		ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(fg).SingleLine()
	})
}

func (a *App) ocrMetricBars(c *ui.Context, label string, score int, active, highlight bool) {
	t := c.Theme()
	m := margin(t)
	fill := m.InkSecondary
	if active {
		fill = t.Accent
	} else if highlight {
		fill = m.Warn
	}
	empty := m.FillStrong
	ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		ui.Row(c).AlignItems(ui.Center).Gap(2.5).Children(func() {
			for i := 1; i <= 5; i++ {
				col := empty
				if i <= score {
					col = fill
				}
				ui.Box(c).Size(11, 5).Radius(2).Background(col)
			}
		})
	})
}

func (a *App) ocrActivePill(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Center).Gap(6).Padding(4, 4).Shrink(0).Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(t.Accent)
		ui.Text(c, tr("使用中")).FontSize(12.5).FontWeight(600).TextColor(t.Text).SingleLine()
	})
}

func (a *App) ocrSystemCard(c *ui.Context, active, recommended bool) {
	t := c.Theme()
	meta := ocrSystemMeta()
	a.ocrModelCardShell(c, active, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, meta.title).FontSize(settingsRowLabel).FontWeight(600).SingleLine()
				if recommended {
					a.ocrBadge(c, tr("推荐"), ocrBadgeRec)
				}
			})
			if active {
				a.ocrActivePill(c)
			} else if ui.Button(c.Key("ocr.use.system"), tr("使用")).Clicked() {
				a.ocrSelectSystem()
			}
		})
		ui.Text(c, meta.desc).FontSize(settingsRowDesc).LineHeight(1.38).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(18).Padding(2, 0, 0, 0).Children(func() {
			a.ocrMetricBars(c, tr("速度"), meta.speed, active, false)
			a.ocrMetricBars(c, tr("精度"), meta.accuracy, active, false)
			ui.Spacer(c)
			ui.Text(c, meta.size).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})
	})
}

func (a *App) ocrLocalModelCard(c *ui.Context, st modelmgr.PackState, active, recommended, hasSystem bool) {
	t := c.Theme()
	meta := ocrPackMeta(st.Pack)
	task := a.ocrSet.dl[st.Pack.ID]

	a.ocrModelCardShell(c, active && task == nil, func() {
		// Top row: model name + optional badges + right-side action/state
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, meta.title).FontSize(settingsRowLabel).FontWeight(600).SingleLine()
				if recommended {
					a.ocrBadge(c, tr("推荐"), ocrBadgeRec)
				}
				if meta.badge != "" && meta.badgeKnd != ocrBadgeRec {
					a.ocrBadge(c, meta.badge, meta.badgeKnd)
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
				switch {
				case task != nil:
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

				case st.Status == modelmgr.StatusInstalled:
					rmLabel := tr("删除")
					if st.External {
						rmLabel = tr("解除")
					}
					if active {
						if st.External {
							if ui.Button(c.Key("ocr.rm."+st.Pack.ID), rmLabel).Clicked() {
								a.ocrRemovePack(st.Pack.ID, hasSystem)
							}
						}
						a.ocrActivePill(c)
					} else {
						if ui.Button(c.Key("ocr.rm."+st.Pack.ID), rmLabel).Clicked() {
							a.ocrRemovePack(st.Pack.ID, hasSystem)
						}
						if ui.Button(c.Key("ocr.use."+st.Pack.ID), tr("使用")).Clicked() {
							a.ocrSelectLocalPack(st.Pack.ID)
						}
					}

				case st.Status == modelmgr.StatusCorrupted:
					if ui.Button(c.Key("ocr.repair."+st.Pack.ID), tr("重新下载")).Clicked() {
						a.ocrStartDownload(st.Pack.ID)
					}

				case st.Status == modelmgr.StatusIncomplete:
					if ui.PrimaryButton(c.Key("ocr.resume."+st.Pack.ID), tr("继续下载")).Clicked() {
						a.ocrStartDownload(st.Pack.ID)
					}

				default: // StatusNotInstalled
					if ui.Button(c.Key("ocr.dl."+st.Pack.ID), tr("下载")).Clicked() {
						a.ocrStartDownload(st.Pack.ID)
					}
				}
			})
		})

		// Description line (or status error/resume detail)
		desc := meta.desc
		descColor := t.TextMuted
		switch {
		case task == nil && st.Status == modelmgr.StatusCorrupted:
			desc = tr("校验未通过，未启用")
			descColor = t.Danger
		case task == nil && st.Status == modelmgr.StatusIncomplete:
			desc = trf("已下载 %.1f MB · 可继续", float64(st.PartialSize)/(1024*1024))
		case st.Status == modelmgr.StatusInstalled && st.External:
			desc += " · " + tr("引用本机已有文件")
		}
		ui.Text(c, desc).FontSize(settingsRowDesc).LineHeight(1.38).TextColor(descColor)

		// Metrics row: 5-segment speed & accuracy bars + right-aligned size
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(18).Padding(2, 0, 0, 0).Children(func() {
			a.ocrMetricBars(c, tr("速度"), meta.speed, active && task == nil, false)
			a.ocrMetricBars(c, tr("精度"), meta.accuracy, active && task == nil, meta.accHi)
			ui.Spacer(c)
			ui.Text(c, meta.size).FontSize(11.5).FontWeight(500).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})

		// Active download progress bar
		if task != nil {
			ratio := 0.0
			if task.total > 0 {
				ratio = float64(task.downloaded) / float64(task.total)
				if ratio > 1 {
					ratio = 1
				}
			}
			progressText := fmt.Sprintf("%d%%", int(ratio*100))
			if task.total > 0 {
				progressText = fmt.Sprintf("%.1f / %.1f MB · %d%%",
					float64(task.downloaded)/(1024*1024),
					float64(task.total)/(1024*1024),
					int(ratio*100))
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(3, 0, 0, 0).Children(func() {
				ui.Progress(c, ratio).Grow(1).Label(meta.title)
				ui.Text(c, progressText).FontSize(11.5).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
			})
		}
	})
}

func (a *App) ocrRemovePack(packID string, hasSystem bool) {
	mgr := a.ocrModelManager()
	wasSelected := a.ocrSet.cfg.Model == packID
	if err := mgr.Remove(packID); err != nil {
		a.ocrSet.errMsg = err.Error()
		return
	}
	if wasSelected && hasSystem {
		if cfg, err := mgr.LoadConfig(); err == nil {
			cfg.Engine = ocr.EngineSystem
			cfg.Model = ""
			_ = mgr.SaveConfig(cfg)
		}
	}
	a.ocrSet.errMsg = ""
	a.ocrReloadState()
}

func (a *App) ocrAdvancedBody(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Padding(10, 14).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, tr("推理运行库路径")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.TextInput(c.Key("ocr.adv.rtpath"), &a.ocrSet.rtPath).Grow(1).
					Placeholder(modelmgr.CurrentRuntimeLibraryName()).Label(tr("推理运行库路径"))
				if ui.Button(c.Key("ocr.adv.rtpick"), tr("浏览…")).Clicked() {
					a.ocrPickRuntimeFile()
				}
			})
			if a.ocrSet.rtSHA != "" {
				short := a.ocrSet.rtSHA
				if len(short) > 16 {
					short = short[:16] + "…"
				}
				ui.Text(c, tr("已自动锁定 SHA-256：")+short).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
			}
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
		// Recompute & pin SHA-256 automatically whenever a new runtime path is
		// chosen; re-verify existing pin if the path is unchanged.
		expected := ""
		if rtPath == strings.TrimSpace(a.ocrSet.cfg.RuntimePath) {
			expected = rtSHA
		}
		pinned, err := modelmgr.PinRuntime(rtPath, expected)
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
			} else if err == nil {
				// Auto-activate the newly downloaded model when runtime is ready
				// (or select it cleanly so user sees it active immediately).
				if cfg, cerr := mgr.LoadConfig(); cerr == nil {
					cfg.Engine = ocr.EngineONNX
					cfg.Model = packID
					_ = mgr.SaveConfig(cfg)
				}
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
