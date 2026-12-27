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
	h := a.hostApp()
	eff := i18n.SetLocale(a.uiLanguagePref())
	if a == nil {
		return
	}
	if h != nil && h.set.applyLang != nil {
		h.set.applyLang(eff)
	} else if a.set.applyLang != nil {
		a.set.applyLang(eff)
	}
	refreshOne := func(w *App) {
		if w == nil {
			return
		}
		w.stats = ""
		w.refreshBuiltinScopeName()
		if w.who != nil {
			w.rebuildCreatorSummaries()
		}
		if w.colOn != nil {
			w.tblCols = w.visibleColumns()
		}
		for _, t := range w.tabs().list {
			if t != nil && t.kind == tabLibrary {
				t.title = w.libraryTabTitle(t)
			}
		}
		if w.menuBar != nil {
			w.menu()
		}
		w.bumpTabs()
	}
	a.eachWindow(refreshOne)
	if !a.isLiveWindow() {
		refreshOne(a)
	}
	if h == nil {
		h = a
	}
	h.refreshTrayMenu()
	if h.settingsWin != nil {
		h.settingsWin.SetTitle(tr("Gotero 设置"))
	}
	if h.aboutWin != nil {
		h.aboutWin.SetTitle(tr("关于 Gotero"))
	}
	if h.plugWin != nil {
		h.plugWin.SetTitle(tr("插件"))
	}
	if h.addWin != nil {
		h.addWin.SetTitle(tr("通过标识符添加"))
	}
	if w := h.debugWindow(); w != nil {
		w.SetTitle(tr("调试输出"))
	}
	if h.srch.advWin != nil {
		h.srch.advWin.SetTitle(tr("高级搜索"))
	}
	if h.hub.win != nil {
		h.hub.win.SetTitle(tr("笔记与批注"))
	}
	if h.vocab.win != nil {
		h.vocab.win.SetTitle(tr("生词本"))
	}
	if h.mx.win != nil {
		h.mx.win.SetTitle(tr("文献矩阵"))
	}
	bumpRev(h.sig().langRev)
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
