package app

import (
	"gotero/internal/i18n"
	"gotero/internal/store"
)

const prefUILanguage = "intl.locale.requested"

func tr(msg string) string {
	return i18n.T(msg)
}

func trf(format string, args ...any) string {
	return i18n.Tf(format, args...)
}

func trCtx(ctx, msg string) string {
	return i18n.TCtx(ctx, msg)
}

func infoLabelColWidth() float32 {
	if i18n.Current() == i18n.EnUS {
		return 104
	}
	return 84
}

var enColumnMinWidths = map[string]float32{
	"type":         98,
	"language":     80,
	"volume":       66,
	"seriesNumber": 108,
	"citationKey":  98,
	"callNumber":   98,
	"dateModified": 104,
	"notes":        60,
	"impactFactor": 98,
	"casRank":      96,
	"jcrRank":      94,
}

func localizedColumnWidth(id string, w float32) float32 {
	if i18n.Current() != i18n.EnUS {
		return w
	}
	if minW, ok := enColumnMinWidths[id]; ok && w < minW {
		return minW
	}
	return w
}

type uiLangOption struct {
	code  string
	label string
}

func uiLanguageOptions() []uiLangOption {
	sup := i18n.Supported()
	opts := make([]uiLangOption, 0, len(sup)+1)
	opts = append(opts, uiLangOption{code: i18n.Auto, label: tr("跟随系统")})
	for _, loc := range sup {
		opts = append(opts, uiLangOption{code: loc.Code, label: loc.Name})
	}
	return opts
}

func uiLocaleDisplayName(code string) string {
	for _, loc := range i18n.Supported() {
		if loc.Code == code {
			return loc.Name
		}
	}
	return code
}

func (a *App) uiLanguagePref() string {
	if a == nil || a.st == nil {
		return i18n.DefaultLocale
	}
	raw := a.st.Pref(prefUILanguage, "")
	if norm := i18n.Normalize(raw); norm != "" {
		return norm
	}
	return i18n.DefaultLocale
}

func (a *App) setUILanguage(code string) error {
	norm := i18n.Normalize(code)
	if norm == "" {
		norm = i18n.DefaultLocale
	}
	if a.st != nil {
		if err := a.st.SetPref(prefUILanguage, norm); err != nil {
			return err
		}
	}
	a.applyLanguage()
	return nil
}

func (a *App) applyLanguage() {
	eff := i18n.SetLocale(a.uiLanguagePref())
	if a == nil {
		return
	}
	if a.set.applyLang != nil {
		a.set.applyLang(eff)
	}
	a.stats = ""
	a.refreshBuiltinScopeName()
	if a.who != nil {
		a.rebuildCreatorSummaries()
	}
	if a.colOn != nil {
		a.tblCols = a.visibleColumns()
	}
	if a.menuBar != nil {
		a.menu()
	}
	a.refreshTrayMenu()
	if a.settingsWin != nil {
		a.settingsWin.SetTitle(tr("Gotero 设置"))
	}
	if a.aboutWin != nil {
		a.aboutWin.SetTitle(tr("关于 Gotero"))
	}
	if a.plugWin != nil {
		a.plugWin.SetTitle(tr("插件"))
	}
	if a.addWin != nil {
		a.addWin.SetTitle(tr("通过标识符添加"))
	}
	if w := a.debugWindow(); w != nil {
		w.SetTitle(tr("调试输出"))
	}
	if a.srch.advWin != nil {
		a.srch.advWin.SetTitle(tr("高级搜索"))
	}
	if a.hub.win != nil {
		a.hub.win.SetTitle(tr("笔记与批注"))
	}
	if a.vocab.win != nil {
		a.vocab.win.SetTitle(tr("生词本"))
	}
	if a.mx.win != nil {
		a.mx.win.SetTitle(tr("文献矩阵"))
	}
	bumpRev(a.sig().langRev)
}

func (a *App) refreshBuiltinScopeName() {
	sg := a.sig()
	cur := sg.cur.Peek()
	if cur.kind != "lib" {
		return
	}
	switch cur.id {
	case store.CollAll:
		cur.name = tr(libName)
	case store.CollDuplicates:
		cur.name = tr(dupName)
	case store.CollUnfiled:
		cur.name = tr(unfiledName)
	case store.CollTrash:
		cur.name = tr(trashName)
	default:
		return
	}
	a.setCurScope(cur)
}
