// WP-4a 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-4a 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/xpi"
	"time"
)

const xcolsPrefix = "xpi:"
const xpiStateFailed = "failed"
const xpiStateRunning = "running"
const xpiStateStarting = "starting"

type graphNode struct{}

type graphState struct {
	open  bool
	root  int64
	depth int
	nodes []graphNode
	sel   int64
}

type matrixState struct {
	win *mygo.Window
}

type noteCitationActions struct{}

type noteEditor struct {
	id    int64
	note  *note.Note
	doc   *richtext.Document
	saved string
	dirty bool
	focus bool
	cites *noteCitationActions
}

type noteHub struct{}

type noteTemplatesState struct{}

type notesHubState struct {
	win   *mygo.Window
	scope string
	kind  string
	since string
}

type pluginViewHost struct{}

type pluginsPageState struct {
	toast      string
	flash      string
	installing bool
	ask        bool
}

type xpiBridgeState struct{}

type xpiColumnState struct {
	defs []xpi.ColumnInfo
}

type xpiInfoState struct{}

type xpiMenuState struct{}

type xpiPaneView struct {
	host *pluginViewHost
}

type xpiViewsState struct {
	panes map[string][]xpi.PrefPaneInfo
}

var hubKindOptions []string
var hubScopeOptions []string
var hubSinceOptions []string

func buildAnnotationsNoteHTML(_p0 *store.Store, _p1 []string, _p2 func(string) (*noteCitation, error), _p3 time.Time) (_r0 string, _r1 int, _r2 error) {
	return
}

func findNativePlugin(_p0 []plugin.PluginInfo, _p1 string) (_r0 plugin.PluginInfo, _r1 bool) { return }

func findXPIPlugin(_p0 []xpi.PluginInfo, _p1 string) (_r0 xpi.PluginInfo, _r1 bool) { return }

func itemCitation(_p0 context.Context, _p1 noteStore, _p2 int, _p3 string, _p4 string, _p5 string) (_r0 *noteCitation, _r1 error) {
	return
}

func loadNoteEditor(_p0 *store.Store, _p1 *noteHub, _p2 int64) (_r0 *noteEditor) { return }

func nativePluginKey(_p0 string) (_r0 string) { return }

func noteAnnotationOf(_p0 reader.Annotation) (_r0 noteAnnotation) { return }

func noteBody(_p1 *ui.Theme, _p2 *noteEditor) {}

func xcolsColumnID(_p0 string, _p1 string) (_r0 string) { return }

func xpiPluginKey(_p0 string) (_r0 string) { return }

func (_r *App) addNote(_p0 bool) {}

func (_r *App) addNoteFromAnnotations(_p0 int64) {}

func (_r *App) allColumnDefs() (_r0 []libColumn) { return }

func (_r *App) buildGraph() {}

func (_r *App) closeGraph() {}

func (_r *App) detailID() (_r0 int64) { return }

func (_r *App) flushNote() {}

func (_r *App) graphIndex(_p0 int64) (_r0 int) { return }

func (_r *App) graphScreen(_p0 graphNode) (_r0 float32, _r1 float32) { return }

func (_r *App) graphView() {}

func (_r *App) hasAnnotations(_p0 int64) (_r0 bool) { return }

func (_r *App) hubReload() {}

func (_r *App) importMarkdownNote(_p0 bool) {}

func (_r *App) installXPIPlugin() {}

func (_r *App) isNoteMenuTarget(_p0 []int64) (_r0 bool, _r1 bool) { return }

func (_r *App) matrixAddCustom(_p0 string) {}

func (_r *App) matrixLoad(_p0 []int64) (_r0 bool) { return }

func (_r *App) matrixView() {}

func (_r *App) nativePlugins() (_r0 []plugin.PluginInfo) { return }

func (_r *App) newNote() {}

func (_r *App) noteButton() {}

func (_r *App) noteHub() (_r0 *noteHub) { return }

func (_r *App) noteID() (_r0 int64) { return }

func (_r *App) noteLinkKey() (_r0 bool) { return }

func (_r *App) noteRowMenu(_p0 *ui.Menu, _p1 int64) {}

func (_r *App) noteSaved(_p0 int64, _p1 string) {}

func (_r *App) notesHubButton() {}

func (_r *App) notesHubView() {}

func (_r *App) openChildNote(_p0 int64) {}

func (_r *App) openGraph(_p0 int64) {}

func (_r *App) openMatrix(_p0 []int64) {}

func (_r *App) openNoteTemplates() {}

func (_r *App) openNotesHub() {}

func (_r *App) pluginBarItems(_p0 string) (_r0 []*mygo.MenuItem) { return }

func (_r *App) pluginCell(_p1 *ui.Theme, _p2 int64, _p3 int, _p4 st.Color) {}

func (_r *App) pluginCollMenu(_p0 *ui.Menu, _p1 string) {}

func (_r *App) pluginInfoRows(_p1 *ui.Theme) {}

func (_r *App) pluginItemMenu(_p0 *ui.Menu, _p1 int64) {}

func (_r *App) pluginReaderChanged(_p0 int64, _p1 string) {}

func (_r *App) pluginSections(_p1 *ui.Theme) {}

func (_r *App) refreshPluginColumns() {}

func (_r *App) setXPIPluginEnabled(_p0 string, _p1 bool) {}

func (_r *App) showNote() (_r0 bool) { return }

func (_r *App) sortRowsByPlugin(_p0 []store.Row) (_r0 bool) { return }

func (_r *App) startXPI() {}

func (_r *App) stopXPI() {}

func (_r *App) uninstallXPIPlugin(_p0 string) {}

func (_r *App) xcolsPluginName(_p0 string) (_r0 string) { return }

func (_r *App) xpiFrame() {}

func (_r *App) xpiPlugins() (_r0 []xpi.PluginInfo) { return }

func (_r *App) xsetPaneBody(_p1 *ui.Theme, _p2 *xpiPaneView) {}

func (_r *App) xsetPaneHost(_p0 string) (_r0 *xpiPaneView) { return }

func (_r *App) xsetPaneTabs(_p1 string) {}

func (_r *App) xsetUnsupportedBanner(_p1 *ui.Theme, _p2 int) {}

func (_r *nativeReader) addNoteFromAnnotations() {}

func (_r *nativeReader) hasAnnotations() (_r0 bool) { return }

func (_r *nativeReader) noteCitationActions() (_r0 *noteCitationActions) { return }

func (_r *nativeReader) pluginReaderMenu(_p0 *ui.Menu) {}

func (_r *noteEditor) save(_p0 *store.Store, _p1 *noteHub) (_r0 error) { return }

func (_r *noteEditor) tick(_p1 *store.Store, _p2 *noteHub, _p3 func()) {}

func (_r *noteHub) saved(_p0 int64, _p1 string, _p2 *noteEditor) {}

func (_r *pluginViewHost) Unsupported() (_r0 int) { return }
