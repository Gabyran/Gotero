package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/note"
)

type noteTemplatesSignals struct {
	rev         *ui.Signal[int]
	sel         *ui.Signal[int]
	editID      *ui.Signal[string]
	editName    *ui.Signal[string]
	editScope   *ui.Signal[string]
	editFormat  *ui.Signal[string]
	editContent *ui.Signal[string]
	msg         *ui.Signal[string]
}

type noteTemplatesState struct {
	win         *mygo.Window
	list        []note.Template
	hidden      []string
	sel         int
	editID      string
	editName    string
	editScope   string
	editFormat  string
	editContent string
	dirty       bool
	msg         string

	detectZoteroFn func() ([]note.Template, string, error)
	sigs           *noteTemplatesSignals
}

func (st *noteTemplatesState) sig() *noteTemplatesSignals {
	if st.sigs == nil {
		st.sigs = &noteTemplatesSignals{
			rev:         ui.NewSignal(0),
			sel:         ui.NewSignal(st.sel),
			editID:      ui.NewSignal(st.editID),
			editName:    ui.NewSignal(st.editName),
			editScope:   ui.NewSignal(st.editScope),
			editFormat:  ui.NewSignal(st.editFormat),
			editContent: ui.NewSignal(st.editContent),
			msg:         ui.NewSignal(st.msg),
		}
	}
	return st.sigs
}

func (st *noteTemplatesState) syncSignals() {
	if st.sigs == nil {
		return
	}
	st.sigs.sel.Set(st.sel)
	st.sigs.editID.Set(st.editID)
	st.sigs.editName.Set(st.editName)
	st.sigs.editScope.Set(st.editScope)
	st.sigs.editFormat.Set(st.editFormat)
	st.sigs.editContent.Set(st.editContent)
	st.sigs.msg.Set(st.msg)
	bumpRev(st.sigs.rev)
}

var noteTemplateScopeOpts = []string{"条目笔记", "独立笔记", "通用"}
var noteTemplateFormatOpts = []string{"HTML", "Markdown"}

var noteTemplateQuickVars = []struct {
	label string
	token string
}{
	{"标题", "{{title}}"},
	{"作者", "{{authors}}"},
	{"年份", "{{year}}"},
	{"期刊", "{{publication}}"},
	{"DOI", "{{doi}}"},
	{"今天", "{{today}}"},
	{"标签", "{{tags}}"},
	{"批注", "{{annotations}}"},
}

func scopeToLabel(scope string) string {
	switch note.NormalizeTemplateScope(scope) {
	case note.TemplateScopeItem:
		return "条目笔记"
	case note.TemplateScopeStandalone:
		return "独立笔记"
	default:
		return "通用"
	}
}

func labelToScope(label string) string {
	switch label {
	case "条目笔记":
		return note.TemplateScopeItem
	case "独立笔记":
		return note.TemplateScopeStandalone
	default:
		return note.TemplateScopeBoth
	}
}

func scopeBadgeText(scope string) string {
	switch note.NormalizeTemplateScope(scope) {
	case note.TemplateScopeItem:
		return tr("条目")
	case note.TemplateScopeStandalone:
		return tr("独立")
	default:
		return tr("通用")
	}
}

func formatToLabel(format string) string {
	if note.NormalizeTemplateFormat(format) == note.TemplateFormatMarkdown {
		return "Markdown"
	}
	return "HTML"
}

func labelToFormat(label string) string {
	if label == "Markdown" {
		return note.TemplateFormatMarkdown
	}
	return note.TemplateFormatHTML
}

func (a *App) loadNoteTemplates() ([]note.Template, []string) {
	if a.st == nil {
		return note.BuiltinTemplates(), nil
	}
	return note.LoadTemplates(a.st.Pref(note.PrefTemplates, ""))
}

func (a *App) noteTemplatesFor(forItem bool) []note.Template {
	all, _ := a.loadNoteTemplates()
	out := make([]note.Template, 0, len(all))
	for _, t := range all {
		if t.MatchesScope(forItem) {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) saveNoteTemplates(list []note.Template, hidden []string) error {
	if a.st == nil {
		return nil
	}
	raw, err := note.MarshalTemplates(list, hidden)
	if err != nil {
		return err
	}
	return a.st.SetPref(note.PrefTemplates, raw)
}

func (a *App) templateContextForItem(parent int64) note.TemplateContext {
	ctx := note.TemplateContext{
		Fields: map[string]string{},
		Now:    time.Now(),
	}
	if parent == 0 || a.st == nil {
		return ctx
	}
	d := a.sig().detail.Peek()
	if d == nil || d.ID != parent {
		var err error
		d, err = a.st.Detail(parent)
		if err != nil || d == nil {
			return ctx
		}
	}
	ctx.Key = d.Key
	ctx.ItemType = d.Type
	ctx.Title = d.Title
	for _, f := range d.Fields {
		if f.Name != "" {
			ctx.Fields[f.Name] = f.Value
			if strings.EqualFold(f.Name, "citationKey") && ctx.CiteKey == "" {
				ctx.CiteKey = strings.TrimSpace(f.Value)
			}
		}
	}
	if ctx.Title != "" && ctx.Fields["title"] == "" {
		ctx.Fields["title"] = ctx.Title
	}
	for _, cr := range d.Creators {
		ctx.Creators = append(ctx.Creators, note.TemplateCreator{
			FirstName:   cr.First,
			LastName:    cr.Last,
			Name:        cr.Display(),
			CreatorType: cr.Role,
		})
	}
	ctx.Tags = append([]string(nil), d.Tags...)
	if colls, err := a.st.ItemCollections(parent); err == nil {
		for _, cid := range colls {
			if name := a.collName(cid); name != "" {
				ctx.Collections = append(ctx.Collections, name)
			}
		}
	}
	for _, an := range d.Annotations {
		ctx.Annotations = append(ctx.Annotations, note.TemplateAnnotation{
			Type:    annotTypeName(an.Type),
			Text:    an.Text,
			Comment: an.Comment,
			Page:    an.Page,
			Color:   an.Color,
		})
	}
	return ctx
}

func annotTypeName(t int) string {
	switch t {
	case 1:
		return "highlight"
	case 2:
		return "note"
	case 3:
		return "image"
	case 4:
		return "ink"
	case 5:
		return "underline"
	default:
		return "highlight"
	}
}

func (a *App) addNoteFromTemplate(child bool, tpl note.Template) {
	var parent int64
	if child {
		if parent = a.noteTarget(); parent == 0 {
			a.setStatus(tr("先选择一个条目再添加条目笔记"))
			return
		}
	}
	ctx := a.templateContextForItem(parent)
	html, err := note.RenderTemplate(tpl, ctx)
	if err != nil {
		a.setStatus(tr("应用笔记模板失败：") + err.Error())
		return
	}
	a.addNoteWithHTML(child, html)
}

func (a *App) importMarkdownNote(child bool) {
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title: tr("从 Markdown 文件导入笔记"),
		Filters: []mygo.FileFilter{
			{Name: "Markdown", Extensions: []string{"md", "markdown", "txt"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		a.setStatus(tr("无法读取 Markdown 文件：") + err.Error())
		return
	}
	html := note.MarkdownToNoteHTML(string(raw))
	a.addNoteWithHTML(child, html)
}

func (a *App) openNoteTemplates() {
	st := &a.ntpl
	if st.win != nil {
		st.win.Focus()
		return
	}
	a.ntplReload()
	st.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("笔记模板"),
		Width:     860,
		Height:    620,
		MinWidth:  680,
		MinHeight: 460,
		StateKey:  "note-templates",
		Content:   ui.View(a.noteTemplatesView),
	})
	st.win.OnClosed(func() { a.ntpl.win = nil })
	st.win.Show()
	st.win.Focus()
}

func (a *App) ntplReload() {
	st := &a.ntpl
	st.list, st.hidden = a.loadNoteTemplates()
	st.msg = ""
	if len(st.list) == 0 {
		st.sel = -1
		st.editID, st.editName, st.editScope, st.editFormat, st.editContent = "", "", "通用", "HTML", ""
		st.dirty = false
		st.syncSignals()
		return
	}
	if st.sel < 0 || st.sel >= len(st.list) {
		st.sel = 0
	}
	a.ntplSelect(st.sel)
}

func (a *App) ntplSelect(idx int) {
	st := &a.ntpl
	if idx < 0 || idx >= len(st.list) {
		return
	}
	t := st.list[idx]
	st.sel = idx
	st.editID = t.ID
	st.editName = t.Name
	st.editScope = scopeToLabel(t.Scope)
	st.editFormat = formatToLabel(t.Format)
	st.editContent = t.Content
	st.dirty = false
	st.syncSignals()
}

func (a *App) ntplNew() {
	st := &a.ntpl
	t := note.Template{
		ID:      fmt.Sprintf("user-%d", time.Now().UnixNano()),
		Name:    tr("新建笔记模板"),
		Scope:   note.TemplateScopeBoth,
		Format:  note.TemplateFormatHTML,
		Source:  note.TemplateSourceUser,
		Content: "<h1>{{title}}</h1>\n<p><strong>日期：</strong>{{today}}</p>\n<p></p>",
	}
	st.list = append([]note.Template{t}, st.list...)
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("保存失败：") + err.Error()
		st.syncSignals()
		return
	}
	a.ntplSelect(0)
	st.msg = tr("已创建新模板")
	st.syncSignals()
}

func (a *App) ntplDuplicate() {
	st := &a.ntpl
	if st.sel < 0 || st.sel >= len(st.list) {
		return
	}
	src := st.list[st.sel]
	cp := note.Template{
		ID:      fmt.Sprintf("user-%d", time.Now().UnixNano()),
		Name:    src.Name + tr(" 副本"),
		Scope:   labelToScope(st.editScope),
		Format:  labelToFormat(st.editFormat),
		Content: st.editContent,
		Source:  note.TemplateSourceUser,
	}
	st.list = append([]note.Template{cp}, st.list...)
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("保存失败：") + err.Error()
		st.syncSignals()
		return
	}
	a.ntplSelect(0)
	st.msg = tr("已复制模板")
	st.syncSignals()
}

func (a *App) ntplSaveCurrent() {
	st := &a.ntpl
	if st.sel < 0 || st.sel >= len(st.list) {
		return
	}
	name := strings.TrimSpace(st.editName)
	if name == "" {
		st.msg = tr("模板名称不能为空")
		st.syncSignals()
		return
	}
	cur := st.list[st.sel]
	cur.Name = name
	cur.Scope = labelToScope(st.editScope)
	cur.Format = labelToFormat(st.editFormat)
	cur.Content = st.editContent
	st.list = slices.Clone(st.list)
	st.list[st.sel] = cur
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("保存失败：") + err.Error()
		st.syncSignals()
		return
	}
	st.dirty = false
	st.msg = tr("已保存模板")
	st.syncSignals()
}

func (a *App) ntplDeleteCurrent() {
	st := &a.ntpl
	if st.sel < 0 || st.sel >= len(st.list) {
		return
	}
	cur := st.list[st.sel]
	if cur.Builtin {
		found := false
		for _, id := range st.hidden {
			if id == cur.ID {
				found = true
				break
			}
		}
		if !found {
			st.hidden = append(st.hidden, cur.ID)
		}
	}
	list := slices.Clone(st.list)
	st.list = append(list[:st.sel], list[st.sel+1:]...)
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("删除失败：") + err.Error()
		st.syncSignals()
		return
	}
	if len(st.list) == 0 {
		st.sel = -1
		st.editID, st.editName, st.editContent = "", "", ""
	} else {
		if st.sel >= len(st.list) {
			st.sel = len(st.list) - 1
		}
		a.ntplSelect(st.sel)
	}
	st.msg = tr("已删除模板")
	st.syncSignals()
}

func (a *App) ntplRestoreBuiltins() {
	st := &a.ntpl
	builtinIDs := map[string]bool{}
	for _, b := range note.BuiltinTemplates() {
		builtinIDs[b.ID] = true
	}
	kept := make([]note.Template, 0, len(st.list))
	for _, t := range st.list {
		if !builtinIDs[t.ID] {
			kept = append(kept, t)
		}
	}
	kept = append(kept, note.BuiltinTemplates()...)
	st.list = kept
	st.hidden = nil
	if err := a.saveNoteTemplates(st.list, nil); err != nil {
		st.msg = tr("恢复失败：") + err.Error()
		st.syncSignals()
		return
	}
	if len(st.list) > 0 {
		a.ntplSelect(0)
	}
	st.msg = tr("已恢复默认内置模板")
	st.syncSignals()
}

func (a *App) ntplImportFromZotero() {
	st := &a.ntpl
	detect := st.detectZoteroFn
	if detect == nil {
		detect = importer.DetectZoteroBetterNotesTemplates
	}
	tpls, _, err := detect()
	if err != nil || len(tpls) == 0 {
		paths, dlgErr := a.openDialog(mygo.OpenDialogOptions{
			Title: tr("选择 Zotero 配置目录中的 prefs.js"),
			Filters: []mygo.FileFilter{
				{Name: "Zotero prefs.js", Extensions: []string{"js"}},
			},
		})
		if dlgErr != nil || len(paths) == 0 {
			if err != nil {
				st.msg = tr("未自动发现 Zotero 模板：") + err.Error()
			} else {
				st.msg = tr("本地 Zotero 配置中未找到自定义 Better Notes 模板")
			}
			st.syncSignals()
			return
		}
		tpls, err = importer.ImportBetterNotesTemplatesFromPrefsJS(paths[0])
		if err != nil {
			st.msg = tr("读取 prefs.js 失败：") + err.Error()
			st.syncSignals()
			return
		}
		if len(tpls) == 0 {
			st.msg = tr("所选 prefs.js 中未找到自定义 Better Notes 模板")
			st.syncSignals()
			return
		}
	}
	merged, changed := note.MergeImportedTemplates(st.list, tpls)
	st.list = merged
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("保存导入模板失败：") + err.Error()
		st.syncSignals()
		return
	}
	if len(st.list) > 0 && st.sel < 0 {
		a.ntplSelect(0)
	}
	if changed == 0 {
		st.msg = trf("已检查 %d 个 Zotero 模板（均已存在，无新增）", len(tpls))
	} else {
		st.msg = trf("已从 Zotero 导入 %d 个 Better Notes 模板", changed)
	}
	st.syncSignals()
}

func (a *App) ntplImportFromFile() {
	st := &a.ntpl
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title: tr("导入笔记模板文件"),
		Filters: []mygo.FileFilter{
			{Name: "Templates", Extensions: []string{"yml", "yaml", "md", "markdown", "html", "htm", "txt"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		st.msg = tr("读取模板文件失败：") + err.Error()
		st.syncSignals()
		return
	}
	tpls, err := note.ParseTemplateFile(paths[0], string(raw))
	if err != nil || len(tpls) == 0 {
		st.msg = tr("无法解析所选模板文件")
		st.syncSignals()
		return
	}
	merged, changed := note.MergeImportedTemplates(st.list, tpls)
	st.list = merged
	if err := a.saveNoteTemplates(st.list, st.hidden); err != nil {
		st.msg = tr("保存导入模板失败：") + err.Error()
		st.syncSignals()
		return
	}
	if len(st.list) > 0 {
		a.ntplSelect(len(st.list) - 1)
	}
	st.msg = trf("已导入 %d 个模板", max(changed, len(tpls)))
	st.syncSignals()
}

func (a *App) noteTemplatesView() {
	a.useTheme()
	a.langScope(func() {
		st := &a.ntpl
		ts := st.sig()
		listFn := func() []note.Template {
			ts.rev.Get()
			return st.list
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(
				s.Width(244), s.NoShrink(true), s.Background(marginStyle.Margin),
				s.BorderWidth(0, 1, 0, 0), s.BorderColor(marginStyle.Separator),
			).Children(func() {
				ui.Row().Style(s.NoShrink(true), s.Padding(spaceInset, spaceInset, spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
					ui.Text(tr("笔记模板")).Style(s.Font(settingsTitleFont), s.FontSize(15), s.FontWeight(600))
					ui.Spacer()
					ui.Text(func() string {
						return trf("%d 个", len(listFn()))
					}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				})
				ui.ScrollView().Style(s.Grow(1), s.Padding(0, spaceGroup, spaceGroup, spaceGroup)).Children(func() {
					ui.Column().Style(s.Gap(spaceTight)).Children(func() {
						ui.For(listFn, func(tpl note.Template) string { return tpl.ID }, func(tpl note.Template) {
							selected := func() bool {
								ts.rev.Get()
								sel := ts.sel.Get()
								return sel >= 0 && sel < len(st.list) && st.list[sel].ID == tpl.ID
							}
							ui.ButtonBase().Key("ntpl-row-"+tpl.ID).
								Style(
									s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Radius(6), s.Align(s.Center), s.Gap(spaceGroup),
									s.Dynamic(func() s.Attr {
										if selected() {
											return s.Background(marginStyle.AccentSoft)
										}
										return s.Hover(s.Background(marginStyle.Fill))
									}),
								).
								Label(tpl.Name).
								OnClick(func() {
									for i, cur := range st.list {
										if cur.ID == tpl.ID {
											a.ntplSelect(i)
											break
										}
									}
								}).
								Children(func() {
									ui.Text(tpl.Name).Style(
										s.FontSize(12.5), s.FontWeight(500),
										s.TextColor(func() s.Color {
											if selected() {
												return s.Palette.Accent
											}
											return s.Palette.Text
										}),
										s.SingleLine(true), s.Grow(1), s.Shrink(1),
									)
									ui.Text(scopeBadgeText(tpl.Scope)).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
									if tpl.Source == note.TemplateSourceBetterNotes {
										ui.Text("Zotero").Style(s.FontSize(10), s.TextColor(s.Palette.Accent), s.SingleLine(true), s.NoShrink(true))
									}
								})
						})
					})
				})
				ui.Column().Style(
					s.NoShrink(true), s.Padding(spacePair, spacePair), s.Gap(spaceGroup),
					s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator),
				).Children(func() {
					ui.PrimaryButton(tr("新建模板")).Key("ntpl-new").Style(s.Width(s.Fill)).OnClick(a.ntplNew)
					ui.Button(tr("从 Zotero 导入模板")).Key("ntpl-import-zotero").Style(s.Width(s.Fill)).OnClick(a.ntplImportFromZotero)
					ui.Button(tr("导入 YAML / MD 文件…")).Key("ntpl-import-file").Style(s.Width(s.Fill)).OnClick(a.ntplImportFromFile)
				})
			})

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(spaceInset, spaceInset), s.Gap(spacePair)).Children(func() {
				hasSel := func() bool {
					ts.rev.Get()
					sel := ts.sel.Get()
					return sel >= 0 && sel < len(st.list)
				}
				ui.Show(hasSel, func() {
					ui.Row().Style(s.NoShrink(true), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Text(tr("名称")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						ui.TextInput(ts.editName).Placeholder(tr("模板名称")).Style(s.Grow(1)).Label(tr("模板名称")).
							OnChange(func() {
								st.editName = ts.editName.Peek()
								st.dirty = true
							})
						ui.Text(tr("范围")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Margin(0, 0, 0, spaceGroup))
						marginSelect(ts.editScope, noteTemplateScopeOpts).Style(s.Width(94)).Label(tr("适用范围")).
							OnChange(func() {
								st.editScope = ts.editScope.Peek()
								st.dirty = true
							})
						ui.Text(tr("格式")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Margin(0, 0, 0, spaceGroup))
						marginSelect(ts.editFormat, noteTemplateFormatOpts).Style(s.Width(96)).Label(tr("模板格式")).
							OnChange(func() {
								st.editFormat = ts.editFormat.Peek()
								st.dirty = true
							})
					})

					ui.Row().Style(s.NoShrink(true), s.Gap(spaceTight), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(tr("插入变量：")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						for _, v := range noteTemplateQuickVars {
							v := v
							ui.ButtonBase().Key("ntpl-var-"+v.token).
								Style(
									s.Height(22), s.Padding(0, spaceGroup), s.Radius(4),
									s.Align(s.Center), s.Background(marginStyle.Fill),
									hoverFade(s.Background(marginStyle.FillStrong)),
								).
								Label(tr(v.label)).Tooltip(v.token).
								OnClick(func() {
									next := ts.editContent.Peek() + v.token
									st.editContent = next
									st.dirty = true
									ts.editContent.Set(next)
								}).
								Children(func() {
									ui.Text(tr(v.label)).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.SingleLine(true))
								})
						}
					})

					ui.Text(tr("支持 Gotero 变量（{{title}}、{{authors}}、{{today}} 等）与 Zotero Better Notes 语法（${topItem.getField('title')}、${{ ... }}$、// @use-markdown）。")).
						Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))

					ui.TextArea(ts.editContent).Placeholder(tr("输入 HTML 或 Markdown 模板内容…")).
						Style(s.Grow(1), s.Width(s.Fill)).Label(tr("模板内容")).
						OnChange(func() {
							st.editContent = ts.editContent.Peek()
							st.dirty = true
						})

					ui.Show(func() bool { return ts.msg.Get() != "" }, func() {
						ui.Text(ts.msg).Style(s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
					})

					ui.Row().Style(s.NoShrink(true), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Button(tr("复制")).Key("ntpl-dup").OnClick(a.ntplDuplicate)
						ui.Button(tr("删除")).Key("ntpl-del").Style(s.TextColor(s.Palette.Danger)).OnClick(a.ntplDeleteCurrent)
						ui.Button(tr("恢复内置")).Key("ntpl-restore").OnClick(a.ntplRestoreBuiltins)
						ui.Spacer()
						ui.Button(tr("用此模板新建笔记")).Key("ntpl-use").OnClick(func() {
							a.ntplSaveCurrent()
							if st.sel >= 0 && st.sel < len(st.list) {
								tpl := st.list[st.sel]
								child := tpl.Scope == note.TemplateScopeItem || (tpl.Scope == note.TemplateScopeBoth && a.noteTarget() != 0)
								if child && a.noteTarget() == 0 {
									child = false
								}
								a.addNoteFromTemplate(child, tpl)
								st.msg = tr("已按模板新建笔记")
								st.syncSignals()
							}
						})
						ui.PrimaryButton(tr("保存模板")).Key("ntpl-save").OnClick(a.ntplSaveCurrent)
					})
				}, func() {
					ui.Spacer()
					ui.Row().Style(s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Text(tr("选择或新建一个笔记模板")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					ui.Spacer()
				})
			})
		})
	})
}
