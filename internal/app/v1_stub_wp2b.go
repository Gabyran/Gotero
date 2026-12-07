// WP-2b 的占位：只给 Wave 1 的基础文件过编译用。
// WP-2b 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

var quickActionDefs = []quickAction{
	{Key: "open", Label: "打开 PDF", Icon: "file-text", Tip: "打开附件"},
	{Key: "reveal", Label: "在文件夹中显示", Icon: "folder-open", Tip: "在文件夹中显示"},
	{Key: "cite", Label: "复制引用", Icon: "quote", Tip: "复制引文"},
	{Key: "tag", Label: "加标签", Icon: "tag", Tip: "添加标签"},
	{Key: "collection", Label: "加到集合", Icon: "folder-plus", Tip: "添加到分类"},
	{Key: "graph", Label: "查看关系图谱", Icon: "map", Tip: "查看关系图谱"},
	{Key: "online", Label: "在线查找", Icon: "globe", Tip: "在线查看 DOI 页面"},
}

type attState struct{}

type backlinksState struct{}

type changeParentState struct{}

type exportMDState struct{}

type itemEdit struct{}

type itemMenuConfigState struct{}

type lookupState struct{}

type previewState struct{}

type quickAction struct {
	Key   string
	Label string
	Icon  string
	Tip   string
}

type relatedState struct{}

func (a *App) loadBacklinks(id int64) {}

func (a *App) openLinkedURL(att int64) (_r0 bool) { return }

func (a *App) previewWant(id int64) {}

func (a *App) quickActionOn(key string) (_r0 bool) { return }

func (a *App) setQuickAction(key string, on bool) {}
