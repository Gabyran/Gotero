package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/mcpclients"
)

type settingsState struct {
	applyTheme func(mygo.ThemeSource)
	applyLang  func(string)
	pane       int
	plug       string
	jrank      jrankSettings
	rename     string
	renameOwn  bool
	styleRow   int
	styleMsg   string
	trashDays  string
	trashOwn   bool
	delAsk     bool
	delStyle   string
	keyBufs    []string
	colors     annotColorEdit
	accent     string
	accentOwn  bool
	accentPick bool
	fontScale  float64

	revealPath func(string)
	pickDir    func() (string, error)
	baseCount  int
	baseAsk    bool
	baseNew    string
	baseClear  bool
	baseToRel  int
	baseToAbs  int
	baseDirErr bool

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

	integrity     string
	integrityBusy bool
	integrityRan  func()
	integrityDone func()

	openURL    string
	openURLSet bool

	gbLoaded bool
	gbKey    string

	trAsk  bool
	trBusy bool
	trMsg  string
	trRan  func()
	trDone func()

	mcpEnv           func() mcpclients.Env
	mcpClientsLoaded bool
	mcpClients       []mcpclients.Client
	mcpModalOpen     bool
	mcpModalTab      int
	mcpModalMsg      string
	mcpModalErr      string
}
