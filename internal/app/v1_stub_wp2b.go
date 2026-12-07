// WP-2b 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-2b 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/model"
	"image"
	"time"
)

const openURLResolversURL = "https://www.zotero.org/support/locate/openurl_resolvers"
const prefAutomaticTags = "automaticTags"
const prefItemMenuCfg = "menus.itemContext"
const prefOpenURLName = "openURL.name"
const prefOpenURLResolver = "openURL.resolver"
const prefQuickActions = "detail.quickActions"
const quickActionsNone = "none"
const secAbstract = 1
const secAnnotations = 5
const secAttachments = 2
const secBacklinks = 8
const secInfo = 0
const secLibColl = 6
const secNotes = 3
const secRelated = 7
const secTags = 4

type attState struct{}

type backlinksState struct {
	id int64
}

type changeParentState struct{}

type exportMDState struct{}

type itemEdit struct {
	target *store.Detail
	key    string
}

type itemMenuBuild struct{}

type itemMenuConfigState struct {
	order  []string
	hidden map[string]bool
	seen   []string
}

type itemMenuPlan struct{}

type lookupState struct {
	open     bool
	text     string
	msgTitle string
	msg      string
}

type previewState struct {
	due time.Time
}

type quickAction struct {
	Key   string
	Label string
	Icon  string
	Tip   string
}

type quickTagState struct{}

type relatedState struct{}

type tagPanelState struct {
	nest bool
	sep  string
	qt   quickTagState
}

type tagselState struct {
	autoAsk   bool
	autoCount int
}

type valueOpts struct{}

type viewAttachment struct{}

var itemMenuDefaults []string
var quickActionDefs = []quickAction{
	{Key: "open", Label: "打开 PDF", Icon: "file-text", Tip: "打开附件"},
	{Key: "reveal", Label: "在文件夹中显示", Icon: "folder-open", Tip: "在文件夹中显示"},
	{Key: "cite", Label: "复制引用", Icon: "quote", Tip: "复制引文"},
	{Key: "tag", Label: "加标签", Icon: "tag", Tip: "添加标签"},
	{Key: "collection", Label: "加到集合", Icon: "folder-plus", Tip: "添加到分类"},
	{Key: "graph", Label: "查看关系图谱", Icon: "map", Tip: "查看关系图谱"},
	{Key: "online", Label: "在线查找", Icon: "globe", Tip: "在线查看 DOI 页面"},
}

func annKind(_p0 int) (_r0 string) { return }

func annPlaceholder(_p0 int) (_r0 string) { return }

func attKind(_p0 string) (_r0 string) { return }

func attachmentBaseName(_p0 string) (_r0 string) { return }

func attachmentViewLabel(_p0 string) (_r0 string) { return }

func colorOf(_p0 string) (_r0 st.Color) { return }

func fieldName(_p0 string) (_r0 string) { return }

func fieldText(_p0 *store.Detail, _p1 string) (_r0 string) { return }

func fieldValue(_p0 []model.Field, _p1 string) (_r0 string) { return }

func infoGrid(_p1 *ui.Theme, _p2 *store.Detail, _p3 func(string), _p4 func(string)) {}

func previewKind(_p0 string) (_r0 string) { return }

func roleName(_p0 string) (_r0 string) { return }

func tagFilterNames(_p0 string, _p1 string, _p2 []string) (_r0 []string) { return }

func titleField(_p0 string) (_r0 string) { return }

func typeName(_p0 string) (_r0 string) { return }

func zhLocale() {}

func (_r *App) abstractSection(_p1 *ui.Theme) {}

func (_r *App) addChildNoteTo(_p0 int64) {}

func (_r *App) addToCollMenu(_p0 *ui.Menu, _p1 []int64) {}

func (_r *App) attachMenu(_p0 *ui.Menu) {}

func (_r *App) attachMenuItems(_p0 *ui.Menu, _p1 int64, _p2 bool) {}

func (_r *App) attachmentsIndexable(_p0 []int64) (_r0 bool) { return }

func (_r *App) automaticTags() (_r0 bool) { return }

func (_r *App) beginEdit(_p0 string, _p1 string) {}

func (_r *App) canChangeParent(_p0 []int64) (_r0 bool) { return }

func (_r *App) canEdit() (_r0 bool) { return }

func (_r *App) canEditItem(_p0 *store.Detail) (_r0 bool) { return }

func (_r *App) changeParentDialog() {}

func (_r *App) commitEdit(_p0 bool) {}

func (_r *App) copyContent(_p0 context.Context, _p1 []int64, _p2 bool) (_r0 *cite.Content, _r1 error) {
	return
}

func (_r *App) copyItems(_p0 context.Context, _p1 []int64) (_r0 []map[string]any, _r1 error) { return }

func (_r *App) currentDetail(_p0 int64) (_r0 *store.Detail) { return }

func (_r *App) detailPane() {}

func (_r *App) editableValue(_p1 *ui.Theme, _p2 string, _p3 string, _p4 valueOpts) (_r0 ui.Element) {
	return
}

func (_r *App) exportMDAnnotations(_p0 []int64) {}

func (_r *App) exportMDToast() {}

func (_r *App) exportMDVisible(_p0 []int64) (_r0 bool) { return }

func (_r *App) exportMenuItem(_p0 []int64) (_r0 string, _r1 bool, _r2 bool) { return }

func (_r *App) generateItemReport(_p0 []int64) {}

func (_r *App) inMyLibrary() (_r0 bool) { return }

func (_r *App) infoEdit(_p1 *ui.Theme) {}

func (_r *App) loadBacklinks(_p0 int64) {}

func (_r *App) loadTagPanel() {}

func (_r *App) locateMenu(_p0 *ui.Menu) {}

func (_r *App) lookupButton(_p1 func(string, string, st.Color) ui.Element) {}

func (_r *App) menuCfg() (_r0 *itemMenuConfigState) { return }

func (_r *App) menuEntryHidden(_p0 string) (_r0 bool) { return }

func (_r *App) menuMoveEntry(_p0 int, _p1 int) {}

func (_r *App) menuNoteSeen(_p0 []string) {}

func (_r *App) menuRankedLabels() (_r0 []string) { return }

func (_r *App) mergeGroupOf(_p0 int64) (_r0 []int64) { return }

func (_r *App) mergeItems(_p0 []int64) {}

func (_r *App) noteTagUse(_p0 ...string) {}

func (_r *App) openBacklink(_p0 int64) {}

func (_r *App) openChangeParent(_p0 []int64) {}

func (_r *App) openExternalURL(_p0 string) {}

func (_r *App) openLinkedURL(_p0 int64) (_r0 bool) { return }

func (_r *App) previewRender(_p0 string, _p1 string, _p2 int) (_r0 *image.RGBA, _r1 int, _r2 []string, _r3 error) {
	return
}

func (_r *App) previewTarget(_p0 *store.Detail) (_r0 int64, _r1 string) { return }

func (_r *App) previewTick() {}

func (_r *App) previewToggle() {}

func (_r *App) previewWant(_p0 int64) {}

func (_r *App) quickActionEnabled() (_r0 []string) { return }

func (_r *App) quickActionOn(_p0 string) (_r0 bool) { return }

func (_r *App) quickCopy(_p0 bool) {}

func (_r *App) quickTagOpen() {}

func (_r *App) refreshItem(_p0 int64) {}

func (_r *App) reindexAttachments(_p0 []int64) {}

func (_r *App) relateItems(_p0 []int64) {}

func (_r *App) resetItemMenu() {}

func (_r *App) section(_p1 int, _p2 string, _p3 int, _p4 func(), _p5 ...func(*ui.Theme, *bool)) {}

func (_r *App) setMenuItemHidden(_p0 string, _p1 bool) {}

func (_r *App) setPreviewMode(_p0 int) {}

func (_r *App) setQuickAction(_p0 string, _p1 bool) {}

func (_r *App) settingsTags() {}

func (_r *App) showInLibraryResolved(_p0 int64) {}

func (_r *App) syncEdit() {}

func (_r *App) tagChips(_p1 *ui.Theme, _p2 []string) {}

func (_r *App) tagClearDialog() {}

func (_r *App) tagPanelRefresh() {}

func (_r *App) tagSection(_p1 *ui.Theme) {}

func (_r *App) tagSelector() {}

func (_r *App) tagselDialogs() {}

func (_r *App) tinyButton(_p1 *ui.Theme, _p2 string, _p3 string, _p4 string, _p5 string, _p6 bool) (_r0 ui.Element) {
	return
}

func (_r *App) translatedTags(_p0 []connector.ItemData, _p1 bool) (_r0 []connector.ItemData) { return }

func (_r *App) typeDialog() {}

func (_r *App) typeOf(_p0 int64) (_r0 string) { return }

func (_r *App) viewAttachmentMenu(_p0 *itemMenuBuild, _p1 int64, _p2 bool) {}

func (_r *App) viewableAttachments(_p0 int64) (_r0 []viewAttachment) { return }

func (_r *App) writeClipboard(_p0 cite.Content) (_r0 error) { return }

func (_r *itemMenuBuild) Item(_p0 string) (_r0 *ui.MenuItem) { return }

func (_r *itemMenuBuild) Separator() {}

func (_r *itemMenuBuild) Submenu(_p0 string, _p1 func(*ui.Menu)) (_r0 *ui.MenuItem) { return }

func (_r *itemMenuPlan) block(_p0 string, _p1 func(*itemMenuBuild)) {}

func (_r *itemMenuPlan) blockIf(_p0 func() bool, _p1 string, _p2 func(*itemMenuBuild)) {}

func (_r *itemMenuPlan) container(_p0 string, _p1 string, _p2 func(*itemMenuPlan)) {}

func (_r *itemMenuPlan) flush(_p0 *App, _p1 *ui.Menu, _p2 *itemMenuConfigState) {}

func (_r *itemMenuPlan) item(_p0 string, _p1 func(*ui.MenuItem)) {}

func (_r *itemMenuPlan) sep() {}

func (_r *itemMenuPlan) sub(_p0 string, _p1 func(*ui.Menu)) {}
