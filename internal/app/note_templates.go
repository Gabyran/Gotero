//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/note"
)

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
	d := a.detail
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
	s := &a.ntpl
	if s.win != nil {
		s.win.Focus()
		return
	}
	a.ntplReload()
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("笔记模板"),
		Width:     860,
		Height:    620,
		MinWidth:  680,
		MinHeight: 460,
		StateKey:  "note-templates",
		Content:   ui.View(a.noteTemplatesView),
	})
	s.win.OnClosed(func() { a.ntpl.win = nil })
	s.win.Show()
	s.win.Focus()
}

func (a *App) ntplReload() {
	s := &a.ntpl
	s.list, s.hidden = a.loadNoteTemplates()
	s.msg = ""
	if len(s.list) == 0 {
		s.sel = -1
		s.editID, s.editName, s.editScope, s.editFormat, s.editContent = "", "", "通用", "HTML", ""
		s.dirty = false
		return
	}
	if s.sel < 0 || s.sel >= len(s.list) {
		s.sel = 0
	}
	a.ntplSelect(s.sel)
}

func (a *App) ntplSelect(idx int) {
	s := &a.ntpl
	if idx < 0 || idx >= len(s.list) {
		return
	}
	t := s.list[idx]
	s.sel = idx
	s.editID = t.ID
	s.editName = t.Name
	s.editScope = scopeToLabel(t.Scope)
	s.editFormat = formatToLabel(t.Format)
	s.editContent = t.Content
	s.dirty = false
}

func (a *App) ntplNew() {
	s := &a.ntpl
	t := note.Template{
		ID:      fmt.Sprintf("user-%d", time.Now().UnixNano()),
		Name:    tr("新建笔记模板"),
		Scope:   note.TemplateScopeBoth,
		Format:  note.TemplateFormatHTML,
		Source:  note.TemplateSourceUser,
		Content: "<h1>{{title}}</h1>\n<p><strong>日期：</strong>{{today}}</p>\n<p></p>",
	}
	s.list = append([]note.Template{t}, s.list...)
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("保存失败：") + err.Error()
		return
	}
	a.ntplSelect(0)
	s.msg = tr("已创建新模板")
}

func (a *App) ntplDuplicate() {
	s := &a.ntpl
	if s.sel < 0 || s.sel >= len(s.list) {
		return
	}
	src := s.list[s.sel]
	cp := note.Template{
		ID:      fmt.Sprintf("user-%d", time.Now().UnixNano()),
		Name:    src.Name + tr(" 副本"),
		Scope:   labelToScope(s.editScope),
		Format:  labelToFormat(s.editFormat),
		Content: s.editContent,
		Source:  note.TemplateSourceUser,
	}
	s.list = append([]note.Template{cp}, s.list...)
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("保存失败：") + err.Error()
		return
	}
	a.ntplSelect(0)
	s.msg = tr("已复制模板")
}

func (a *App) ntplSaveCurrent() {
	s := &a.ntpl
	if s.sel < 0 || s.sel >= len(s.list) {
		return
	}
	name := strings.TrimSpace(s.editName)
	if name == "" {
		s.msg = tr("模板名称不能为空")
		return
	}
	cur := s.list[s.sel]
	cur.Name = name
	cur.Scope = labelToScope(s.editScope)
	cur.Format = labelToFormat(s.editFormat)
	cur.Content = s.editContent
	s.list[s.sel] = cur
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("保存失败：") + err.Error()
		return
	}
	s.dirty = false
	s.msg = tr("已保存模板")
}

func (a *App) ntplDeleteCurrent() {
	s := &a.ntpl
	if s.sel < 0 || s.sel >= len(s.list) {
		return
	}
	cur := s.list[s.sel]
	if cur.Builtin {
		found := false
		for _, id := range s.hidden {
			if id == cur.ID {
				found = true
				break
			}
		}
		if !found {
			s.hidden = append(s.hidden, cur.ID)
		}
	}
	s.list = append(s.list[:s.sel], s.list[s.sel+1:]...)
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("删除失败：") + err.Error()
		return
	}
	if len(s.list) == 0 {
		s.sel = -1
		s.editID, s.editName, s.editContent = "", "", ""
	} else {
		if s.sel >= len(s.list) {
			s.sel = len(s.list) - 1
		}
		a.ntplSelect(s.sel)
	}
	s.msg = tr("已删除模板")
}

func (a *App) ntplRestoreBuiltins() {
	s := &a.ntpl
	builtinIDs := map[string]bool{}
	for _, b := range note.BuiltinTemplates() {
		builtinIDs[b.ID] = true
	}
	kept := make([]note.Template, 0, len(s.list))
	for _, t := range s.list {
		if !builtinIDs[t.ID] {
			kept = append(kept, t)
		}
	}
	kept = append(kept, note.BuiltinTemplates()...)
	s.list = kept
	s.hidden = nil
	if err := a.saveNoteTemplates(s.list, nil); err != nil {
		s.msg = tr("恢复失败：") + err.Error()
		return
	}
	if len(s.list) > 0 {
		a.ntplSelect(0)
	}
	s.msg = tr("已恢复默认内置模板")
}

func (a *App) ntplImportFromZotero() {
	s := &a.ntpl
	detect := s.detectZoteroFn
	if detect == nil {
		detect = importer.DetectZoteroBetterNotesTemplates
	}
	tpls, _, err := detect()
	if err != nil || len(tpls) == 0 {
		// Fall back to letting the user pick a prefs.js file directly.
		paths, dlgErr := a.openDialog(mygo.OpenDialogOptions{
			Title: tr("选择 Zotero 配置目录中的 prefs.js"),
			Filters: []mygo.FileFilter{
				{Name: "Zotero prefs.js", Extensions: []string{"js"}},
			},
		})
		if dlgErr != nil || len(paths) == 0 {
			if err != nil {
				s.msg = tr("未自动发现 Zotero 模板：") + err.Error()
			} else {
				s.msg = tr("本地 Zotero 配置中未找到自定义 Better Notes 模板")
			}
			return
		}
		tpls, err = importer.ImportBetterNotesTemplatesFromPrefsJS(paths[0])
		if err != nil {
			s.msg = tr("读取 prefs.js 失败：") + err.Error()
			return
		}
		if len(tpls) == 0 {
			s.msg = tr("所选 prefs.js 中未找到自定义 Better Notes 模板")
			return
		}
	}
	merged, changed := note.MergeImportedTemplates(s.list, tpls)
	s.list = merged
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("保存导入模板失败：") + err.Error()
		return
	}
	if len(s.list) > 0 && s.sel < 0 {
		a.ntplSelect(0)
	}
	if changed == 0 {
		s.msg = trf("已检查 %d 个 Zotero 模板（均已存在，无新增）", len(tpls))
	} else {
		s.msg = trf("已从 Zotero 导入 %d 个 Better Notes 模板", changed)
	}
}

func (a *App) ntplImportFromFile() {
	s := &a.ntpl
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
		s.msg = tr("读取模板文件失败：") + err.Error()
		return
	}
	tpls, err := note.ParseTemplateFile(paths[0], string(raw))
	if err != nil || len(tpls) == 0 {
		s.msg = tr("无法解析所选模板文件")
		return
	}
	merged, changed := note.MergeImportedTemplates(s.list, tpls)
	s.list = merged
	if err := a.saveNoteTemplates(s.list, s.hidden); err != nil {
		s.msg = tr("保存导入模板失败：") + err.Error()
		return
	}
	if len(s.list) > 0 {
		a.ntplSelect(len(s.list) - 1)
	}
	s.msg = trf("已导入 %d 个模板", max(changed, len(tpls)))
}

func (a *App) noteTemplatesView(c *ui.Context) {
	t := a.styledTheme(c.Theme())
	c.SetTheme(t)
	m := margin(t)
	s := &a.ntpl

	ui.Row(c).Fill().Background(t.Background).AlignItems(ui.Stretch).Children(func() {
		// Left sidebar: template list + import/create actions.
		ui.Column(c).Width(244).Shrink(0).Background(m.Margin).BorderWidth(0, 1, 0, 0).BorderColor(m.Separator).Children(func() {
			ui.Row(c).Shrink(0).Padding(14, 14, 10, 14).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get("notebook-pen")).FontSize(15).TextColor(t.TextMuted)
				ui.Text(c, tr("笔记模板")).Font(settingsTitleFont).FontSize(15).FontWeight(600)
				ui.Spacer(c)
				ui.Text(c, trf("%d 个", len(s.list))).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Scroll(c).Grow(1).Padding(0, 8, 8, 8).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for i, tpl := range s.list {
						i, tpl := i, tpl
						selected := i == s.sel
						row := ui.ButtonBase(c.Key(fmt.Sprintf("ntpl-row-%d-%s", i, tpl.ID))).FillWidth().
							Padding(7, 10).Radius(6).AlignItems(ui.Center).Gap(6).Label(tpl.Name)
						if selected {
							row.Background(m.AccentSoft)
						} else if row.Hovered() {
							row.Background(m.Fill)
						}
						row.Children(func() {
							nameCol := t.Text
							if selected {
								nameCol = t.Accent
							}
							ui.Text(c, tpl.Name).FontSize(12.5).FontWeight(500).TextColor(nameCol).SingleLine().Grow(1).Shrink(1)
							ui.Text(c, scopeBadgeText(tpl.Scope)).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Shrink(0)
							if tpl.Source == note.TemplateSourceBetterNotes {
								ui.Text(c, "Zotero").FontSize(10).TextColor(t.Accent).SingleLine().Shrink(0)
							}
						})
						if row.Clicked() {
							a.ntplSelect(i)
						}
					}
				})
			})
			ui.Column(c).Shrink(0).Padding(10, 10).Gap(6).BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
				if ui.PrimaryButton(c.Key("ntpl-new"), tr("新建模板")).FillWidth().Clicked() {
					a.ntplNew()
				}
				if ui.Button(c.Key("ntpl-import-zotero"), tr("从 Zotero 导入模板")).FillWidth().Clicked() {
					a.ntplImportFromZotero()
				}
				if ui.Button(c.Key("ntpl-import-file"), tr("导入 YAML / MD 文件…")).FillWidth().Clicked() {
					a.ntplImportFromFile()
				}
			})
		})

		// Right pane: selected template editor.
		ui.Column(c).Grow(1).MinWidth(0).Padding(16, 18).Gap(10).Children(func() {
			if s.sel < 0 || s.sel >= len(s.list) {
				ui.Spacer(c)
				ui.Row(c).Center().Children(func() {
					ui.Text(c, tr("选择或新建一个笔记模板")).FontSize(13).TextColor(t.TextMuted)
				})
				ui.Spacer(c)
				return
			}

			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("名称")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
				if ui.TextInput(c.Key("ntpl-name-"+s.editID), &s.editName).Grow(1).Placeholder(tr("模板名称")).Label(tr("模板名称")).Changed() {
					s.dirty = true
				}
				ui.Text(c, tr("范围")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
				scope := s.editScope
				if marginSelect(c.Key("ntpl-scope-"+s.editID), &scope, noteTemplateScopeOpts).Width(94).Label(tr("适用范围")).Changed() {
					s.editScope = scope
					s.dirty = true
				}
				ui.Text(c, tr("格式")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
				format := s.editFormat
				if marginSelect(c.Key("ntpl-format-"+s.editID), &format, noteTemplateFormatOpts).Width(96).Label(tr("模板格式")).Changed() {
					s.editFormat = format
					s.dirty = true
				}
			})

			// Quick variable insert chips.
			ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, tr("插入变量：")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0)
				for _, v := range noteTemplateQuickVars {
					v := v
					chip := ui.ButtonBase(c.Key("ntpl-var-"+v.token)).Height(22).Padding(0, 7).Radius(4).
						AlignItems(ui.Center).Background(m.Fill).Label(tr(v.label)).Tooltip(v.token)
					if chip.Hovered() {
						chip.Background(m.FillStrong)
					}
					chip.Children(func() {
						ui.Text(c, tr(v.label)).FontSize(11).TextColor(t.Text).SingleLine()
					})
					if chip.Clicked() {
						s.editContent += v.token
						s.dirty = true
					}
				}
			})

			ui.Text(c, tr("支持 Gotero 变量（{{title}}、{{authors}}、{{today}} 等）与 Zotero Better Notes 语法（${topItem.getField('title')}、${{ ... }}$、// @use-markdown）。")).
				FontSize(11.5).TextColor(t.TextMuted).Shrink(0)

			if ui.TextArea(c.Key("ntpl-content-"+s.editID), &s.editContent).Grow(1).FillWidth().
				Placeholder(tr("输入 HTML 或 Markdown 模板内容…")).Label(tr("模板内容")).Changed() {
				s.dirty = true
			}

			if s.msg != "" {
				ui.Text(c, s.msg).FontSize(12).TextColor(t.Accent).Shrink(0)
			}

			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c.Key("ntpl-dup"), tr("复制")).Clicked() {
					a.ntplDuplicate()
				}
				if ui.Button(c.Key("ntpl-del"), tr("删除")).TextColor(t.Danger).Clicked() {
					a.ntplDeleteCurrent()
				}
				if ui.Button(c.Key("ntpl-restore"), tr("恢复内置")).Clicked() {
					a.ntplRestoreBuiltins()
				}
				ui.Spacer(c)
				if ui.Button(c.Key("ntpl-use"), tr("用此模板新建笔记")).Clicked() {
					a.ntplSaveCurrent()
					if s.sel >= 0 && s.sel < len(s.list) {
						tpl := s.list[s.sel]
						child := tpl.Scope == note.TemplateScopeItem || (tpl.Scope == note.TemplateScopeBoth && a.noteTarget() != 0)
						if child && a.noteTarget() == 0 {
							child = false
						}
						a.addNoteFromTemplate(child, tpl)
						s.msg = tr("已按模板新建笔记")
					}
				}
				if ui.PrimaryButton(c.Key("ntpl-save"), tr("保存模板")).Clicked() {
					a.ntplSaveCurrent()
				}
			})
		})
	})
}
