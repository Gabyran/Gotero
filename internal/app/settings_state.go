package app

import (
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/mcpclients"
)

type settingsState struct {
	applyTheme func(mygo.ThemeSource)
	applyLang  func(string)
	pane       int
	plug       string
	jrank      jrankSettings
	delStyle   string
	customizer *styleCustomizer
	colors     annotColorEdit
	accent     string
	accentOwn  bool
	accentPick bool
	fontScale  float64

	customizers map[string]*styleCustomizer

	libraryPane ui.Element

	revealPath func(string)
	pickDir    func() (string, error)
	baseCount  int
	baseNew    string
	baseClear  bool
	baseToRel  int
	baseToAbs  int

	pickDataDir          func() (string, error)
	saveDataDir          func(string) error
	markDataDir          func(string) error
	cancelDataDir        func() error
	relaunchApp          func()
	dataDirTarget        string
	dataDirMsg           string
	dataDirPending       string
	dataDirRootRaw       string
	dataDirRootSuggested string
	dataDirRootAsk       bool
	dataDirMigAsk        bool
	dataDirOtherAsk      bool
	dataDirRestart       bool
	dataDirMigrate       bool

	ftLoaded    bool
	ftBusy      bool
	ftCount     int
	ftErr       string
	ftDone      int
	ftTotal     int
	ftCancel    func()
	rebuildRan  func()
	rebuildDone func()

	integrityRan  func()
	integrityDone func()

	trRan  func()
	trDone func()

	mcpEnv           func() mcpclients.Env
	mcpClientsLoaded bool
	mcpClients       []mcpclients.Client

	sigsOnce sync.Once
	sigs     *settingsSignals
}

type settingsSignals struct {
	route   *ui.Signal[int]
	plugins *ui.Signal[int]
	styles  *ui.Signal[int]
	keys    *ui.Signal[int]
	ft      *ui.Signal[int]
	base    *ui.Signal[int]
	mcp     *ui.Signal[int]

	rec keyRecordState

	styleMsg *ui.Signal[string]
	delAsk   *ui.Signal[bool]

	baseAsk    *ui.Signal[bool]
	baseDirErr *ui.Signal[bool]

	dataDirMsg      *ui.Signal[string]
	dataDirPending  *ui.Signal[string]
	dataDirRootAsk  *ui.Signal[bool]
	dataDirMigAsk   *ui.Signal[bool]
	dataDirOtherAsk *ui.Signal[bool]
	dataDirRestart  *ui.Signal[bool]

	integrity     *ui.Signal[string]
	integrityBusy *ui.Signal[bool]

	trAsk  *ui.Signal[bool]
	trBusy *ui.Signal[bool]
	trMsg  *ui.Signal[string]

	mcpModalOpen *ui.Signal[bool]
	mcpModalTab  *ui.Signal[int]
	mcpModalMsg  *ui.Signal[string]
	mcpModalErr  *ui.Signal[string]
}

func (a *App) setSig() *settingsSignals {
	a.set.sigsOnce.Do(func() {
		a.set.sigs = &settingsSignals{
			route:   ui.NewSignal(0),
			plugins: ui.NewSignal(0),
			styles:  ui.NewSignal(0),
			keys:    ui.NewSignal(0),
			ft:      ui.NewSignal(0),
			base:    ui.NewSignal(0),
			mcp:     ui.NewSignal(0),
			rec: keyRecordState{
				recCmd:   ui.NewSignal(""),
				conflict: ui.NewSignal(keyConflict{}),
			},
			styleMsg:        ui.NewSignal(""),
			delAsk:          ui.NewSignal(false),
			baseAsk:         ui.NewSignal(false),
			baseDirErr:      ui.NewSignal(false),
			dataDirMsg:      ui.NewSignal(a.set.dataDirMsg),
			dataDirPending:  ui.NewSignal(a.set.dataDirPending),
			dataDirRootAsk:  ui.NewSignal(a.set.dataDirRootAsk),
			dataDirMigAsk:   ui.NewSignal(a.set.dataDirMigAsk),
			dataDirOtherAsk: ui.NewSignal(a.set.dataDirOtherAsk),
			dataDirRestart:  ui.NewSignal(a.set.dataDirRestart),
			integrity:       ui.NewSignal(""),
			integrityBusy:   ui.NewSignal(false),
			trAsk:           ui.NewSignal(false),
			trBusy:          ui.NewSignal(false),
			trMsg:           ui.NewSignal(""),
			mcpModalOpen:    ui.NewSignal(false),
			mcpModalTab:     ui.NewSignal(0),
			mcpModalMsg:     ui.NewSignal(""),
			mcpModalErr:     ui.NewSignal(""),
		}
	})
	return a.set.sigs
}
