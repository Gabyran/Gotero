// WP-2c 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-2c 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"os"
)

const paneAI = 16
const paneAdvanced = 7
const paneAppearance = 13
const paneBilingual = 18
const paneCapture = 2
const paneCite = 4
const paneCited = 10
const paneExport = 3
const paneGeneral = 0
const paneMenus = 14
const paneOCR = 17
const panePlugins = 15
const paneRank = 6
const paneReader = 5
const paneShortcuts = 8
const paneSync = 1
const paneTags = 11
const paneTerms = 12
const paneTranslate = 9
const prefAIOn = "ai.on"
const prefAutoDisableImageTool = "reader.autoDisableTool.image"
const prefAutoDisableNoteTool = "reader.autoDisableTool.note"
const prefAutoDisableTextTool = "reader.autoDisableTool.text"
const prefBaseDir = "baseAttachmentPath"
const prefColorScheme = "general.colorScheme"
const prefEPUBHandler = "fileHandler.epub"
const prefExportLocale = "export.lastLocale"
const prefMCPEnabled = "mcp.enabled"
const prefMCPWriteEnabled = "mcp.writeEnabled"
const prefOpenInTab = "reader.openInTab"
const prefQuickCopy = "export.quickCopy.setting"
const prefQuickCopyLang = "export.quickCopy.locale"
const prefReaderScale = "reader.defaultScale"
const prefReaderTabTitle = "tabs.title.reader"
const prefReaderTextAnnotMode = "reader.textSelectionAnnotationMode"
const prefSnapshotHandler = "fileHandler.snapshot"
const prefTranslateOn = "translate.on"
const prefVocabOn = "vocab.on"
const settingsTextSize = 25 / 2
const zoom100 = "100"

type builtinPlugin struct {
	ID   string
	Name string
}

type keyBinding struct {
	cmd   string
	label string
}

type plugTryState struct{}

type quickCopyFormat struct {
	style      string
	translator string
	locale     string
	html       bool
}

type settingsState struct {
	applyTheme func(mygo.ThemeSource)
	applyLang  func(string)
	pane       int
	plug       string
	jrank      jrankSettings
	colors     annotColorEdit
	accent     string
	accentOwn  bool
	accentPick bool
	fontScale  float64
	revealPath func(string)
	pickDir    func() (string, error)
	baseCount  int
	ftBusy     bool
	ftCount    int
	ftErr      string
	ftDone     int
	ftTotal    int
	ftCancel   func()
}

type styleInstallAsk struct{}

var keyLetters map[string]ui.Key
var paneIcons []string
var paneKeys []string
var paneNames []string
var zoteroKeyBindings []keyBinding

func builtinPluginKey(_p0 string) (_r0 string) { return }

func builtinPlugins() (_r0 []builtinPlugin) { return }

func findBuiltinPlugin(_p0 string) (_r0 builtinPlugin, _r1 bool) { return }

func installBundledTranslators(_p0 string) (_r0 error) { return }

func menuIndexOf(_p0 []string, _p1 string) (_r0 int) { return }

func prefFuncFeatureOn(_p0 func(string, string) string, _p1 string, _p2 bool) (_r0 bool) { return }

func (_r *App) aiOn() (_r0 bool) { return }

func (_r *App) applyColorScheme() {}

func (_r *App) bindKeyShortcuts() {}

func (_r *App) downloadAssociatedFiles() (_r0 bool) { return }

func (_r *App) epubOpensInSystem() (_r0 bool) { return }

func (_r *App) fileHandlerIsSystem(_p0 string) (_r0 bool) { return }

func (_r *App) graphOn() (_r0 bool) { return }

func (_r *App) handleOpenFile(_p0 string) {}

func (_r *App) installBundledStyles() (_r0 error) { return }

func (_r *App) invalidatePluginsUI() {}

func (_r *App) jrankOn() (_r0 bool) { return }

func (_r *App) keyAccelerator(_p0 string) (_r0 string) { return }

func (_r *App) keyLetter(_p0 string) (_r0 string) { return }

func (_r *App) loadStyles() {}

func (a *App) logf(format string, args ...any) {
	fmt.Fprintln(os.Stderr, fmt.Sprintf(format, args...))
}

func (_r *App) matrixOn() (_r0 bool) { return }

func (_r *App) notesHubOn() (_r0 bool) { return }

func (_r *App) ocrOn() (_r0 bool) { return }

func (_r *App) openAnnotColorSettings() {}

func (_r *App) openPluginPage(_p0 string) {}

func (_r *App) openPlugins() {}

func (_r *App) openSettings() {}

func (_r *App) pdf2zhOn() (_r0 bool) { return }

func (_r *App) pdfOpensInSystem() (_r0 bool) { return }

func (_r *App) pluginsView() {}

func (_r *App) prefFeatureOn(_p0 string, _p1 bool) (_r0 bool) { return }

func (_r *App) quickCopyFormat(_p0 context.Context) (_r0 quickCopyFormat) { return }

func (_r *App) readerDefaultZoom() (_r0 string) { return }

func (_r *App) readerSidebarOpen() (_r0 bool) { return }

func (_r *App) readerTabTitleMode() (_r0 string) { return }

func (_r *App) rebuildFulltext() {}

func (_r *App) renameTemplate() (_r0 string) { return }

func (_r *App) revealPathInFinder(_p0 string) {}

func (_r *App) setBoolPref(_p0 string, _p1 bool) {}

func (_r *App) setQuickCopyFormat(_p0 quickCopyFormat) (_r0 error) { return }

func (_r *App) settingsHint(_p1 string) {}

func (_r *App) settingsLabel(_p1 string) (_r0 ui.Element) { return }

func (_r *App) settingsNav() {}

func (_r *App) settingsPaneIndex() (_r0 int) { return }

func (_r *App) settingsReaderAnnotRows() {}

func (_r *App) settingsSection(_p1 string) {}

func (_r *App) settingsView() {}

func (_r *App) shouldAutoRename(_p0 connector.ItemData) (_r0 bool) { return }

func (_r *App) snapshotOpensInSystem() (_r0 bool) { return }

func (_r *App) styleInstallDialog() {}

func (_r *App) tabReaderTitle(_p0 string, _p1 string) (_r0 string) { return }

func (_r *App) termsOn() (_r0 bool) { return }

func (_r *App) translateOn() (_r0 bool) { return }

func (_r *App) vocabOn() (_r0 bool) { return }
