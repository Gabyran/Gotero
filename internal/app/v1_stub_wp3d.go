// WP-3d 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-3d 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/bilingual"
	"gotero/internal/langtr"
	"gotero/internal/pdfreflow"
	"gotero/internal/store"
	"gotero/internal/termbase"
	"net/http"
	"sync"
)

const biModeDual biMode = 2
const biModePDF biMode = 0
const biModeRead biMode = 1
const prefBiFrom = "bilingual.from"
const prefBiOn = "bilingual.on"
const prefBiSkipRefs = "bilingual.skipRefs"
const prefTrTo = "langtr.to"
const trCardW = 340

type biDoc struct {
	mode   biMode
	mu     sync.Mutex
	ready  bool
	failed string
	res    pdfreflow.Result
}

type biMode int

type biSettingsState struct {
	fromChoice string
	toChoice   string
}

type langtrState struct {
	loaded bool
}

type termbaseState struct{}

type trCard struct {
	open   bool
	src    string
	dst    string
	offset ui.Point
	cardH  float32
}

type trCardOpts struct{}

type trField struct {
	Key   string
	Label string
}

type trFunc func(context.Context, string, bool) (trResult, error)

type trResult struct {
	Text    string
	Service string
}

type trService struct {
	Kind   string
	Name   string
	Note   string
	Fields []trField
}

type trSnapshot struct {
	Loading bool
	Dst     string
}

type vocabState struct {
	win *mygo.Window
}

var trServices []trService

func abstractTranslation(_p0 string) (_r0 string) { return }

func biSizeText(_p0 int64) (_r0 string) { return }

func columnTitleTranslation(_p0 string) (_r0 string) { return }

func extraValue(_p0 string, _p1 string) (_r0 string) { return }

func oneLine(_p0 string) (_r0 string) { return }

func prefBool(_p0 string, _p1 bool) (_r0 bool) { return }

func setExtraValue(_p0 string, _p1 string, _p2 string) (_r0 string) { return }

func titleTranslation(_p0 string) (_r0 string) { return }

func trButton() (_r0 ui.Element) { return }

func trCardDraw(_p1 trSnapshot, _p2 float32, _p3 float32, _p4 float32, _p5 trCardOpts) {}

func trServiceName(_p0 string) (_r0 string) { return }

func (_r *App) biBool(_p0 string, _p1 bool) (_r0 bool) { return }

func (_r *App) biConcurrency() (_r0 int) { return }

func (_r *App) biDocFor(_p0 *readerTab) (_r0 *biDoc) { return }

func (_r *App) biEnabled() (_r0 bool) { return }

func (_r *App) biOffNote() (_r0 string) { return }

func (_r *App) biPref(_p0 string, _p1 string) (_r0 string) { return }

func (_r *App) biResolve() (_r0 aichat.Provider, _r1 string, _r2 bool) { return }

func (_r *App) biRestore(_p0 *readerTab) {}

func (_r *App) biSegment(_p1 *readerTab) {}

func (_r *App) biStore() (_r0 bilingual.Store) { return }

func (_r *App) biTarget() (_r0 string) { return }

func (_r *App) openVocab() {}

func (_r *App) reloadTerms() {}

func (_r *App) settingsBilingual() {}

func (_r *App) settingsTerms() {}

func (_r *App) settingsTranslate() {}

func (_r *App) termHits(_p0 string, _p1 string, _p2 string) (_r0 []termbase.Hit) { return }

func (_r *App) termHitsForTarget(_p0 string, _p1 string) (_r0 []termbase.Hit) { return }

func (_r *App) termsLoad() (_r0 []termbase.Term) { return }

func (_r *App) trAbstractButton(_p1 int64, _p2 bool) {}

func (_r *App) trAbstractLine(_p1 *ui.Theme, _p2 *store.Detail) {}

func (_r *App) trBatchRunning() (_r0 int, _r1 int, _r2 bool) { return }

func (_r *App) trCancelBatch() {}

func (_r *App) trEditDialog() {}

func (_r *App) trKind() (_r0 string) { return }

func (_r *App) trMenuLabel(_p0 []int64, _p1 bool) (_r0 string) { return }

func (_r *App) trMenuVisible(_p0 []int64) (_r0 bool) { return }

func (_r *App) trNewService(_p0 string, _p1 *http.Client) (_r0 langtr.Service, _r1 string, _r2 error) {
	return
}

func (_r *App) trReset() {}

func (_r *App) trTarget() (_r0 string) { return }

func (_r *App) trTitleButton(_p1 int64, _p2 bool) {}

func (_r *App) trTitleLine(_p1 *ui.Theme, _p2 *store.Detail) {}

func (_r *App) trTranslate(_p0 context.Context, _p1 string, _p2 bool) (_r0 trResult, _r1 error) {
	return
}

func (_r *App) trTranslateCards(_p0 context.Context, _p1 string, _p2 bool) (_r0 trResult, _r1 error) {
	return
}

func (_r *App) trTranslateItems(_p0 []int64, _p1 bool) {}

func (_r *App) vocabItemForAttachment(_p0 string, _p1 int) (_r0 int64) { return }

func (_r *App) vocabReload() {}

func (_r *App) vocabToolbarButton(_p1 *ui.Theme) {}

func (_r *App) vocabView() {}

func (_r *biDoc) close() {}

func (_r *biDoc) setMode(_p0 biMode) {}

func (_r *biDoc) view() {}

func (_r *flowReader) addToVocab() {}

func (_r *flowReader) trAutoTick() {}

func (_r *flowReader) trEnabled() (_r0 bool) { return }

func (_r *flowReader) translateSelection() {}

func (_r *flowReader) translationCard() {}

func (_r *nativeReader) addToVocab() {}

func (_r *nativeReader) trAutoTick() {}

func (_r *nativeReader) trEnabled() (_r0 bool) { return }

func (_r *nativeReader) translateSelection() {}

func (_r *nativeReader) translationCard() {}

func (_r *nativeReader) vocabEnabled() (_r0 bool) { return }

func (_r *trCard) snap() (_r0 trSnapshot, _r1 bool) { return }
