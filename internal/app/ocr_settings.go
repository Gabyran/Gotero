package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	once     sync.Once
	openSig  *ui.Signal[bool]
	dirSig   *ui.Signal[string]
	rev      *ui.Signal[int]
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

func (sc *ocrScanModalState) init() {
	sc.once.Do(func() {
		sc.openSig = ui.NewSignal(sc.open)
		sc.dirSig = ui.NewSignal(sc.dir)
		sc.rev = ui.NewSignal(0)
		if sc.picked == nil {
			sc.picked = map[string]bool{}
		}
	})
}

type ocrSettingsState struct {
	once       sync.Once
	rev        *ui.Signal[int]
	dlRev      *ui.Signal[int]
	advOpenSig *ui.Signal[bool]
	rtPathSig  *ui.Signal[string]
	rtSHASig   *ui.Signal[string]
	mirrorSig  *ui.Signal[string]
	errSig     *ui.Signal[string]
	msgSig     *ui.Signal[string]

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

func (st *ocrSettingsState) init() {
	st.once.Do(func() {
		st.rev = ui.NewSignal(0)
		st.dlRev = ui.NewSignal(0)
		st.advOpenSig = ui.NewSignal(st.advOpen)
		st.rtPathSig = ui.NewSignal(st.rtPath)
		st.rtSHASig = ui.NewSignal(st.rtSHA)
		st.mirrorSig = ui.NewSignal(st.mirror)
		st.errSig = ui.NewSignal(st.errMsg)
		st.msgSig = ui.NewSignal(st.msg)
	})
	st.scan.init()
}

func (st *ocrSettingsState) setErr(msg string) {
	st.init()
	st.errMsg = msg
	st.errSig.Set(msg)
}

func (st *ocrSettingsState) setMsg(msg string) {
	st.init()
	st.msg = msg
	st.msgSig.Set(msg)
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

	if p.ScannedPDFCount >= 5 && (p.CJKItems > 0 || p.AccentedLatin == 0) {
		return ocrLibraryRecommendation{
			modelID: modelmgr.PackPPOCRv5ServerCJK,
			reason:  trf("按文库推荐 · 检测到 %d 份扫描件", p.ScannedPDFCount),
		}
	}

	if p.CJKItems == 0 && p.AccentedLatin > 0 && p.AccentedLatin*4 >= classified {
		return ocrLibraryRecommendation{
			modelID: modelmgr.PackPPOCRv5Latin,
			reason:  trf("按文库推荐 · %d 篇西欧语文献为主", p.AccentedLatin),
		}
	}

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
	speed    int
	accuracy int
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

func (a *App) ocrLoadFields() {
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

func (a *App) ocrReloadState() {
	a.ocrSet.init()
	a.ocrLoadFields()
	a.ocrSet.errSig.Set(a.ocrSet.errMsg)
	a.ocrSet.rtPathSig.Set(a.ocrSet.rtPath)
	a.ocrSet.rtSHASig.Set(a.ocrSet.rtSHA)
	a.ocrSet.mirrorSig.Set(a.ocrSet.mirror)
	bumpRev(a.ocrSet.rev)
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
	default:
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
		a.ocrSet.setErr(err.Error())
		return
	}
	a.ocrSet.setErr("")
	a.ocrSet.setMsg("")
	a.ocrReloadState()
}

func (a *App) ocrSelectLocalPack(packID string) {
	a.ocrSet.cfg.Engine = ocr.EngineONNX
	a.ocrSet.cfg.Model = packID
	if err := a.ocrModelManager().SaveConfig(a.ocrSet.cfg); err != nil {
		a.ocrSet.setErr(err.Error())
		return
	}
	a.ocrSet.setErr("")
	a.ocrSet.setMsg("")
	a.ocrReloadState()
}

func (a *App) settingsOCR() {
	st := &a.ocrSet
	st.init()
	if !st.loaded {
		a.ocrLoadFields()
	}
	hasSystem := ocrAvailableFn()

	ui.Show(func() bool {
		a.sig().prefsRev.Get()
		return a.st == nil || a.st.PrefBool("ocr.on", true)
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
			a.settingsCard(func() {
				curLang := ""
				if a.st != nil {
					curLang = a.st.Pref(prefOCRLanguages, "")
				}
				langLabels := make([]string, len(ocrLangPresets))
				langInit := tr(ocrLangPresets[0].label)
				for i, p := range ocrLangPresets {
					langLabels[i] = tr(p.label)
					if p.value == curLang {
						langInit = langLabels[i]
					}
				}
				langSig := ui.NewSignal(langInit)
				a.settingsRow(tr("识别语言"), "", func() {
					marginSelect(langSig, langLabels).Style(s.FontSize(settingsRowLabel), s.Width(164)).
						Label(tr("识别语言")).OnChange(func() {
						chosen := langSig.Peek()
						for i, l := range langLabels {
							if l == chosen && a.st != nil {
								_ = a.st.SetPref(prefOCRLanguages, ocrLangPresets[i].value)
								break
							}
						}
					})
				})

				if hasSystem {
					a.settingsRowSep()
					fastSig := ui.NewSignal(a.ocrSavedFast())
					a.settingsSwitchRow(tr("英文快速模式"), "", fastSig, func(on bool) {
						if a.st != nil {
							_ = a.st.SetPref(prefOCRFast, strconv.FormatBool(on))
						}
					})
				}
			})

			if !hasSystem {
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Radius(8), s.Align(s.Center),
					s.Background(marginStyle.Warn.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(marginStyle.Warn.Alpha(0.24)),
				).Children(func() {
					ui.Icon(icons.Get("info")).Style(s.FontSize(14), s.TextColor(marginStyle.Warn), s.NoShrink(true))
					ui.Text(tr("当前系统没有内置文字识别。下载下方的本地模型即可离线使用。")).
						Style(s.FontSize(12), s.LineHeight(1.4), s.Grow(1), s.Shrink(1))
				})
			}

			if a.st != nil {
				gen := a.st.ChangeGen()
				if !st.libLoaded || st.libGen != gen {
					if prof, err := a.st.LibraryOCRProfile(); err == nil {
						st.libProfile = prof
						st.libGen = gen
						st.libLoaded = true
					}
				}
			}
			rec := ocrRecommendForLibrary(st.libProfile, hasSystem)

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceInset, spaceTight, 0, spaceTight)).Children(func() {
				ui.Text(tr("识别模型")).Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				if rec.reason != "" {
					ui.Text(rec.reason).Style(s.FontSize(11.5), s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1))
				} else {
					ui.Spacer()
				}
				ui.Button(tr("导入本机…")).OnClick(a.ocrOpenScanModal)
			})

			ui.DynamicOn(st.rev.Get, func(int) {
				activeID := a.ocrActiveModelID(hasSystem)
				anyLocalInstalled := false
				for _, ps := range st.states {
					if ps.Status == modelmgr.StatusInstalled {
						anyLocalInstalled = true
						break
					}
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
					if hasSystem {
						a.ocrSystemCard(activeID == ocrModelSystem, rec.modelID == ocrModelSystem)
					}
					for _, ps := range st.states {
						a.ocrLocalModelCard(ps, activeID == ps.Pack.ID, rec.modelID == ps.Pack.ID, hasSystem)
					}
				})

				if (anyLocalInstalled || (activeID != "" && activeID != ocrModelSystem)) && !st.hasRuntime {
					ui.Row().Style(
						s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Radius(8), s.Align(s.Center),
						s.Background(marginStyle.Warn.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(marginStyle.Warn.Alpha(0.24)),
					).Children(func() {
						ui.Icon(icons.Get("info")).Style(s.FontSize(14), s.TextColor(marginStyle.Warn), s.NoShrink(true))
						ui.Text(tr("本地模型需配合离线推理运行库使用")).Style(s.FontSize(12), s.LineHeight(1.4), s.Grow(1), s.Shrink(1))
						ui.Button(tr("去配置")).OnClick(func() {
							st.advOpen = true
							st.advOpenSig.Set(true)
						})
					})
				}
			})

			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceHair, 0, 0, 0)).Children(func() {
				ui.ButtonBase().Style(
					s.Padding(spaceGroup, spaceTight), s.Gap(spaceTight), s.Radius(6), s.Align(s.Center),
					hoverFade(s.Background(marginStyle.Fill)),
				).Label(tr("高级设置")).OnClick(func() {
					st.advOpen = !st.advOpenSig.Peek()
					st.advOpenSig.Set(st.advOpen)
				}).Children(func() {
					ui.Dynamic(func() {
						ic := "chevron-right"
						if st.advOpenSig.Get() {
							ic = "chevron-down"
						}
						ui.Icon(icons.Get(ic)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					ui.Text(tr("高级")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				})
			})

			ui.Show(st.advOpenSig, func() {
				a.settingsCard(a.ocrAdvancedBody)
			})

			ui.Show(func() bool { return st.errSig.Get() != "" }, func() {
				ui.Text(st.errSig).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(spaceTight, spaceTight))
			})
			ui.Show(func() bool { return st.errSig.Get() == "" && st.msgSig.Get() != "" }, func() {
				ui.Text(st.msgSig).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, spaceTight))
			})

			a.ocrScanDialog()
		})
	})
}

func (a *App) ocrModelCardShell(active bool, body func()) {
	c := ui.Current()
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Radius(10),
		s.Dynamic(func() s.Attr {
			if active {
				alpha := float32(0.05)
				borderAlpha := float32(0.45)
				if c.Theme().Dark {
					alpha = 0.085
					borderAlpha = 0.56
				}
				return s.Of(
					s.Background(s.Palette.Accent.Alpha(alpha)),
					s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(borderAlpha)),
				)
			}
			return s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}),
	).Children(body)
}

func (a *App) ocrBadge(label string, kind ocrBadgeKind) {
	if label == "" {
		return
	}
	var bg, border, fg s.Color
	switch kind {
	case ocrBadgeRec:
		bg = marginStyle.AccentSoft
		border = s.Palette.Accent.Alpha(0.28)
		fg = s.Palette.Accent
	case ocrBadgeAcc:
		bg = marginStyle.Warn.Alpha(0.13)
		border = marginStyle.Warn.Alpha(0.28)
		fg = marginStyle.Warn
	default:
		bg = marginStyle.Fill
		border = marginStyle.Separator
		fg = marginStyle.InkSecondary
	}
	ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(5), s.Background(bg), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(fg), s.SingleLine(true))
	})
}

func (a *App) ocrMetricBars(label string, score int, active, highlight bool) {
	fill := marginStyle.InkSecondary
	if active {
		fill = s.Palette.Accent
	} else if highlight {
		fill = marginStyle.Warn
	}
	empty := marginStyle.FillStrong
	ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Row().Style(s.Align(s.Center), s.Gap(spaceTight)).Children(func() {
			for i := 1; i <= 5; i++ {
				col := empty
				if i <= score {
					col = fill
				}
				ui.Box().Style(s.Width(11), s.Height(5), s.Radius(2), s.Background(col))
			}
		})
	})
}

func (a *App) ocrActivePill() {
	ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, spaceTight), s.NoShrink(true)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Accent))
		ui.Text(tr("使用中")).Style(s.FontSize(12.5), s.FontWeight(600), s.TextColor(s.Palette.Text), s.SingleLine(true))
	})
}

func (a *App) ocrSystemCard(active, recommended bool) {
	meta := ocrSystemMeta()
	a.ocrModelCardShell(active, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(meta.title).Style(s.FontSize(settingsRowLabel), s.FontWeight(600), s.SingleLine(true))
				if recommended {
					a.ocrBadge(tr("推荐"), ocrBadgeRec)
				}
			})
			if active {
				a.ocrActivePill()
			} else {
				ui.Button(tr("使用")).OnClick(a.ocrSelectSystem)
			}
		})
		ui.Text(meta.desc).Style(s.FontSize(settingsRowDesc), s.LineHeight(1.38), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceInset), s.Padding(spaceHair, 0, 0, 0)).Children(func() {
			a.ocrMetricBars(tr("速度"), meta.speed, active, false)
			a.ocrMetricBars(tr("精度"), meta.accuracy, active, false)
			ui.Spacer()
			ui.Text(meta.size).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		})
	})
}

func (a *App) ocrLocalModelCard(ps modelmgr.PackState, active, recommended, hasSystem bool) {
	meta := ocrPackMeta(ps.Pack)
	task := a.ocrSet.dl[ps.Pack.ID]

	a.ocrModelCardShell(active && task == nil, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(meta.title).Style(s.FontSize(settingsRowLabel), s.FontWeight(600), s.SingleLine(true))
				if recommended {
					a.ocrBadge(tr("推荐"), ocrBadgeRec)
				}
				if meta.badge != "" && meta.badgeKnd != ocrBadgeRec {
					a.ocrBadge(meta.badge, meta.badgeKnd)
				}
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
				switch {
				case task != nil:
					ui.Button(tr("暂停")).OnClick(func() {
						task.cleanOnEnd = false
						if task.cancel != nil {
							task.cancel()
						}
					})
					ui.Button(tr("取消")).OnClick(func() {
						task.cleanOnEnd = true
						if task.cancel != nil {
							task.cancel()
						}
					})
				case ps.Status == modelmgr.StatusInstalled:
					rmLabel := tr("删除")
					if ps.External {
						rmLabel = tr("解除")
					}
					if active {
						if ps.External {
							ui.Button(rmLabel).OnClick(func() { a.ocrRemovePack(ps.Pack.ID, hasSystem) })
						}
						a.ocrActivePill()
					} else {
						ui.Button(rmLabel).OnClick(func() { a.ocrRemovePack(ps.Pack.ID, hasSystem) })
						ui.Button(tr("使用")).OnClick(func() { a.ocrSelectLocalPack(ps.Pack.ID) })
					}
				case ps.Status == modelmgr.StatusCorrupted:
					ui.Button(tr("重新下载")).OnClick(func() { a.ocrStartDownload(ps.Pack.ID) })
				case ps.Status == modelmgr.StatusIncomplete:
					ui.PrimaryButton(tr("继续下载")).OnClick(func() { a.ocrStartDownload(ps.Pack.ID) })
				default:
					ui.Button(tr("下载")).OnClick(func() { a.ocrStartDownload(ps.Pack.ID) })
				}
			})
		})

		desc := meta.desc
		descColor := s.Palette.TextMuted
		switch {
		case task == nil && ps.Status == modelmgr.StatusCorrupted:
			desc = tr("校验未通过，未启用")
			descColor = s.Palette.Danger
		case task == nil && ps.Status == modelmgr.StatusIncomplete:
			desc = trf("已下载 %.1f MB · 可继续", float64(ps.PartialSize)/(1024*1024))
		case ps.Status == modelmgr.StatusInstalled && ps.External:
			desc += " · " + tr("引用本机已有文件")
		}
		ui.Text(desc).Style(s.FontSize(settingsRowDesc), s.LineHeight(1.38), s.TextColor(descColor))

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceInset), s.Padding(spaceHair, 0, 0, 0)).Children(func() {
			a.ocrMetricBars(tr("速度"), meta.speed, active && task == nil, false)
			a.ocrMetricBars(tr("精度"), meta.accuracy, active && task == nil, meta.accHi)
			ui.Spacer()
			ui.Text(meta.size).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		})

		if task != nil {
			dlRev := a.ocrSet.dlRev
			ratioFn := func() float64 {
				dlRev.Get()
				if task.total <= 0 {
					return 0
				}
				return min(1.0, float64(task.downloaded)/float64(task.total))
			}
			progTextFn := func() string {
				dlRev.Get()
				r := ratioFn()
				if task.total > 0 {
					return fmt.Sprintf("%.1f / %.1f MB · %d%%",
						float64(task.downloaded)/(1024*1024),
						float64(task.total)/(1024*1024),
						int(r*100))
				}
				return fmt.Sprintf("%d%%", int(r*100))
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, 0)).Children(func() {
				ui.ProgressBar(ratioFn).Style(s.Grow(1)).Label(meta.title)
				ui.Text(progTextFn).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
			})
		}
	})
}

func (a *App) ocrRemovePack(packID string, hasSystem bool) {
	mgr := a.ocrModelManager()
	wasSelected := a.ocrSet.cfg.Model == packID
	if err := mgr.Remove(packID); err != nil {
		a.ocrSet.setErr(err.Error())
		return
	}
	if wasSelected && hasSystem {
		if cfg, err := mgr.LoadConfig(); err == nil {
			cfg.Engine = ocr.EngineSystem
			cfg.Model = ""
			_ = mgr.SaveConfig(cfg)
		}
	}
	a.ocrSet.setErr("")
	a.ocrReloadState()
}

func (a *App) ocrAdvancedBody() {
	st := &a.ocrSet
	st.init()
	ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair), s.Padding(spacePair, spaceInset)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
			ui.Text(tr("推理运行库路径")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.TextInput(st.rtPathSig).Placeholder(modelmgr.CurrentRuntimeLibraryName()).
					OnChange(func() { st.rtPath = st.rtPathSig.Peek() }).
					Style(s.Grow(1)).Label(tr("推理运行库路径"))
				ui.Button(tr("浏览…")).OnClick(a.ocrPickRuntimeFile)
			})
			ui.Show(func() bool { return st.rtSHASig.Get() != "" }, func() {
				ui.Text(func() string {
					short := st.rtSHASig.Get()
					if len(short) > 16 {
						short = short[:16] + "…"
					}
					return tr("已自动锁定 SHA-256：") + short
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
			ui.Text(tr("自定义镜像源（可选）")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.TextInput(st.mirrorSig).Placeholder("https://…").
				OnChange(func() { st.mirror = st.mirrorSig.Peek() }).
				Style(s.Width(s.Fill)).Label(tr("自定义镜像源（可选）"))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("模型目录：")+a.ocrModelManager().Root()).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			ui.PrimaryButton(tr("保存")).OnClick(a.ocrSaveAdvanced)
		})
	})
}

func (a *App) ocrPickRuntimeFile() {
	pick := a.ocrSet.pickFile
	if pick == nil {
		pick = func() (string, error) {
			opts := mygo.OpenDialogOptions{Title: tr("选择 ONNX 运行库")}
			var (
				paths []string
				err   error
			)
			if a.imp.openDlg != nil {
				paths, err = a.imp.openDlg(opts)
			} else {
				paths, err = a.openDialog(opts)
			}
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
			a.ocrSet.init()
			a.ocrSet.rtPath = strings.TrimSpace(p)
			a.ocrSet.rtPathSig.Set(a.ocrSet.rtPath)
		})
	}()
}

func (a *App) ocrSaveAdvanced() {
	st := &a.ocrSet
	st.init()
	rtPath := strings.TrimSpace(st.rtPath)
	rtSHA := strings.TrimSpace(st.rtSHA)
	if rtPath != "" {
		expected := ""
		if rtPath == strings.TrimSpace(st.cfg.RuntimePath) {
			expected = rtSHA
		}
		pinned, err := modelmgr.PinRuntime(rtPath, expected)
		if err != nil {
			st.setErr(err.Error())
			return
		}
		rtSHA = pinned
		st.rtSHA = pinned
	} else {
		rtSHA = ""
		st.rtSHA = ""
	}
	st.cfg.RuntimePath = rtPath
	st.cfg.RuntimeSHA256 = rtSHA
	mir := strings.TrimSpace(st.mirror)
	if mir != "" {
		st.cfg.Mirrors = []string{mir}
	} else {
		st.cfg.Mirrors = nil
	}
	if err := a.ocrModelManager().SaveConfig(st.cfg); err != nil {
		st.setErr(err.Error())
		return
	}
	st.setErr("")
	st.setMsg(tr("已保存高级设置"))
	a.ocrReloadState()
}

func (a *App) ocrStartDownload(packID string) {
	st := &a.ocrSet
	st.init()
	if st.dl == nil {
		st.dl = map[string]*ocrDownloadTask{}
	}
	if st.dl[packID] != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	task := &ocrDownloadTask{cancel: cancel}
	st.dl[packID] = task
	st.setErr("")
	st.setMsg("")
	bumpRev(st.rev)

	mgr := a.ocrModelManager()
	go func() {
		_, err := mgr.Download(ctx, packID, modelmgr.DownloadOptions{
			Progress: func(p modelmgr.Progress) {
				a.onUI(func() {
					if st.dl[packID] != task {
						return
					}
					task.downloaded = p.Downloaded
					task.total = p.Total
					bumpRev(st.dlRev)
				})
			},
		})
		cancel()
		a.onUI(func() {
			clean := task.cleanOnEnd
			delete(st.dl, packID)
			if clean {
				if pst, ierr := mgr.Inspect(packID); ierr == nil && pst.Status != modelmgr.StatusInstalled {
					_ = mgr.Remove(packID)
				}
				st.setErr("")
			} else if err != nil && ctx.Err() == nil {
				st.setErr(err.Error())
			} else if err == nil {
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
	sc := &a.ocrSet.scan
	sc.init()
	if sc.cancel != nil {
		sc.cancel()
		sc.cancel = nil
	}
	sc.scanning = false
	bumpRev(sc.rev)
}

func (a *App) ocrOpenScanModal() {
	sc := &a.ocrSet.scan
	sc.init()
	a.ocrCancelScan()
	sc.open = true
	sc.msg = ""
	sc.matches = nil
	sc.picked = map[string]bool{}
	sc.scanned = false
	if sc.dir == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			sc.dir = filepath.Join(home, "Downloads")
		}
	}
	sc.dirSig.Set(sc.dir)
	sc.openSig.Set(true)
	bumpRev(sc.rev)
	if sc.dir != "" {
		a.ocrRunScanDir(sc.dir)
	}
}

func (a *App) ocrPickScanDir() {
	pick := a.set.pickDir
	if pick == nil {
		pick = func() (string, error) {
			opts := mygo.OpenDialogOptions{Title: tr("选择模型所在目录"), Directory: true}
			var (
				paths []string
				err   error
			)
			if a.imp.openDlg != nil {
				paths, err = a.imp.openDlg(opts)
			} else {
				paths, err = a.openDialog(opts)
			}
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
			sc := &a.ocrSet.scan
			sc.init()
			sc.dir = strings.TrimSpace(dir)
			sc.dirSig.Set(sc.dir)
			a.ocrRunScanDir(sc.dir)
		})
	}()
}

func (a *App) ocrRunScanDir(dir string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return
	}
	sc := &a.ocrSet.scan
	sc.init()
	a.ocrCancelScan()
	sc.seq++
	seq := sc.seq
	ctx, cancel := context.WithCancel(context.Background())
	sc.cancel = cancel
	sc.scanning = true
	sc.msg = ""
	sc.matches = nil
	sc.picked = map[string]bool{}
	sc.scanned = false
	bumpRev(sc.rev)
	mgr := a.ocrModelManager()
	go func() {
		matches, err := mgr.ScanDirectory(ctx, dir)
		canceled := ctx.Err() != nil
		cancel()
		a.onUI(func() {
			if sc.seq != seq {
				return
			}
			sc.cancel = nil
			sc.scanning = false
			if canceled {
				bumpRev(sc.rev)
				return
			}
			sc.scanned = true
			if err != nil {
				sc.msg = err.Error()
				bumpRev(sc.rev)
				return
			}
			sc.matches = matches
			sc.picked = map[string]bool{}
			bumpRev(sc.rev)
		})
	}()
}

func (a *App) ocrScanDialog() {
	sc := &a.ocrSet.scan
	sc.init()
	ui.Watch(sc.openSig.Get, func(open, was bool) {
		sc.open = open
		if was && !open {
			a.ocrCancelScan()
		}
	})

	marginModal(sc.openSig, func() {
		ui.Column().Style(s.Width(420), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("导入本机已有模型")).Style(s.FontWeight(s.Bold), s.FontSize(15))
			ui.Text(tr("按文件校验自动识别。勾选后直接引用，不复制也不改动原文件。")).
				Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted))

			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.TextInput(sc.dirSig).OnChange(func() { sc.dir = sc.dirSig.Peek() }).
					Style(s.Grow(1)).Label(tr("目录路径"))
				ui.Button(tr("更换…")).OnClick(a.ocrPickScanDir)
				ui.Button(tr("扫描")).OnClick(func() { a.ocrRunScanDir(sc.dir) })
			})

			ui.DynamicOn(sc.rev.Get, func(int) {
				switch {
				case sc.scanning:
					ui.Text(tr("正在校验目录中的文件…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				case sc.msg != "":
					ui.Text(sc.msg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				case len(sc.matches) == 0 && sc.scanned:
					ui.Text(tr("未找到校验匹配的模型文件。")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				case len(sc.matches) > 0:
					a.settingsCard(func() {
						for i, match := range sc.matches {
							if i > 0 {
								a.settingsRowSep()
							}
							id := match.Pack.ID
							checked := ui.NewSignal(sc.picked[id])
							label := ocrPackTitle(match.Pack)
							meta := ocrPackSizeLabel(match.Pack) + " · " + tr("校验匹配")
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spacePair)).Children(func() {
								ui.Checkbox(checked, label).OnChange(func() {
									sc.picked[id] = checked.Peek()
									bumpRev(sc.rev)
								})
								ui.Spacer()
								ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							})
						}
					})
				}
			})

			pickedCount := func() int {
				sc.rev.Get()
				n := 0
				for _, m := range sc.matches {
					if sc.picked[m.Pack.ID] {
						n++
					}
				}
				return n
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					a.ocrCancelScan()
					sc.open = false
					sc.openSig.Set(false)
				})
				ui.PrimaryButton(func() string {
					return trf("导入（%d）", pickedCount())
				}).Disabled(func() bool { return pickedCount() == 0 }).OnClick(func() {
					mgr := a.ocrModelManager()
					for _, m := range sc.matches {
						if sc.picked[m.Pack.ID] {
							if err := mgr.RegisterExternal(m); err != nil {
								sc.msg = err.Error()
								bumpRev(sc.rev)
								return
							}
						}
					}
					a.ocrCancelScan()
					sc.open = false
					sc.openSig.Set(false)
					a.ocrSet.setErr("")
					a.ocrReloadState()
				})
			})
		})
	})
}
