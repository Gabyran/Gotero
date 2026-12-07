//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const rdfTranslator = "14763d24-8ba0-45df-8f52-b8d1108e7ac9"

type exportFormat struct {
	id      string
	label   string
	target  string
	options map[string]any
	config  map[string]any
}

var builtinFormats = []exportFormat{
	{id: "9cb70025-a888-4a29-a210-93ec52da40d4", label: "BibTeX", target: "bib", options: map[string]any{"exportCharset": "UTF-8", "exportNotes": true, "exportFileData": false, "useJournalAbbreviation": false}},
	{id: "bc03b4fe-436d-4a1f-ba59-de4d2d7a63f7", label: "CSL JSON", target: "json"},
	{id: "32d59d2d-b65a-4da4-b0a3-bdd3cfb979e7", label: "RIS", target: "ris", options: map[string]any{"exportCharset": "UTF-8", "exportNotes": true, "exportFileData": false}},
	{id: rdfTranslator, label: "Zotero RDF", target: "rdf", options: map[string]any{"exportNotes": true, "exportFileData": false}},
}

var exportPrimaryFormats = []struct {
	label string
	desc  string
}{
	{"BibTeX", "LaTeX、Overleaf 用"},
	{"RIS", "EndNote、NoteExpress 都读得懂"},
	{"CSL JSON", "Pandoc、Quarto 写作用"},
	{"Zotero RDF", "连笔记和附件一起，换电脑备份用"},
}

type exportDialog struct {
	ids          []int64
	coll         int64
	colls        bool
	includeColls bool
	name         string
	formats      []exportFormat
	labels       []string
	choice       string
	otherChoice  string
	lastLabel    string
	saved        map[string]any
	checks       map[string]*bool
	enc          string
	annot        bool
	moreOpen     bool
	exporting    bool
	lastPath     string
	errTitle     string
	errMsg       string
	shown        string
	height       int
	msg          string
}

func (a *App) exportFormats() []exportFormat {
	var out []exportFormat
	for _, f := range native.Formats() {
		if f.Export == nil || f.Label == "" {
			continue
		}
		out = append(out, exportFormat{id: f.ID, label: f.Label, target: f.Target, options: f.DisplayOptions, config: f.ConfigOptions})
	}
	if len(out) == 0 {
		return builtinFormats
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].label) < strings.ToLower(out[j].label) })
	return out
}

func (d *exportDialog) format() exportFormat {
	for _, f := range d.formats {
		if f.label == d.choice {
			return f
		}
	}
	return d.formats[0]
}

func isPrimaryExportFormat(label string) bool {
	for _, p := range exportPrimaryFormats {
		if p.label == label {
			return true
		}
	}
	return false
}

func (d *exportDialog) partitionFormats() ([]exportFormat, []exportFormat) {
	byLabel := make(map[string]exportFormat, len(d.formats))
	for _, f := range d.formats {
		byLabel[f.label] = f
	}
	var primary []exportFormat
	used := map[string]bool{}
	for _, p := range exportPrimaryFormats {
		if f, ok := byLabel[p.label]; ok {
			primary = append(primary, f)
			used[f.label] = true
		}
	}
	var others []exportFormat
	for _, f := range d.formats {
		if !used[f.label] {
			others = append(others, f)
		}
	}
	return primary, others
}

func defaultOtherFormat(labels []string) string {
	for _, want := range []string{"CSV", "MODS", "BibLaTeX"} {
		for _, l := range labels {
			if l == want {
				return l
			}
		}
	}
	if len(labels) > 0 {
		return labels[0]
	}
	return ""
}

func (a *App) exportIDs(ids []int64, name string) {
	a.exportScope(ids, name, 0, false)
}

func (a *App) exportScope(ids []int64, name string, coll int64, withColls bool) {
	formats := a.exportFormats()
	d := &exportDialog{
		ids:          ids,
		coll:         coll,
		colls:        withColls,
		includeColls: true,
		name:         name,
		formats:      formats,
		saved:        a.exportSettings(),
	}
	if len(ids) == 0 {
		a.setStatus(tr("没有可导出的条目"))
	}
	last := a.st.Pref("export.translator", rdfTranslator)
	for _, f := range formats {
		d.labels = append(d.labels, f.label)
		if f.id == last {
			d.choice = f.label
			d.lastLabel = f.label
		}
	}
	if d.choice == "" {
		d.choice = formats[0].label
	}
	if !isPrimaryExportFormat(d.choice) {
		d.otherChoice = d.choice
	}
	d.height = exportDialogHeight(d.format())
	a.imp.exp = d
	if a.win == nil {
		return
	}
	if a.imp.expWin != nil {
		a.imp.expWin.Invalidate()
		a.imp.expWin.Focus()
		return
	}
	a.imp.expWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("导出…"),
		Width:     480,
		Height:    600,
		MinWidth:  420,
		MinHeight: 420,
		Content:   ui.View(a.exportView),
	})
	a.imp.expWin.OnClosed(func() { a.imp.expWin = nil })
	a.imp.expWin.Show()
	a.imp.expWin.Focus()
}

func (a *App) exportItem(id int64) {
	a.exportIDs([]int64{id}, "导出的条目")
}

func (a *App) exportColl(id int64, name string) {
	ids, err := a.st.TopItemIDs(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.exportScope(ids, name, id, true)
}

func (a *App) exportView(c *ui.Context) {
	d := a.imp.exp
	if d == nil {
		return
	}
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	m := margin(th)
	f := d.format()
	a.syncExportFormat(d, f)

	ui.Column(c).Fill().Background(th.Background).Children(func() {
		a.exportHeaderView(c, th, m, d)
		if len(d.ids) == 0 {
			a.exportEmptyView(c, th, m)
		} else {
			a.exportBodyView(c, th, m, d, f)
		}
		a.exportFooterView(c, th, m, d, f)
	})
}

func (a *App) exportHeaderView(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog) {
	title := tr("导出")
	subtitle := tr("导出选中的条目。")
	if len(d.ids) > 0 {
		title = trf("导出 %d 个条目", len(d.ids))
		if d.colls && d.name != "" {
			subtitle = trf("来自「%s」。", d.name)
		}
	}
	ui.Column(c).FillWidth().Shrink(0).Padding(16, 20, 14, 20).Gap(4).
		BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
		ui.Text(c, title).Font(settingsTitleFont).FontSize(19).FontWeight(600).LineHeight(1.3).TextColor(th.Text)
		ui.Text(c, subtitle).FontSize(12).LineHeight(1.4).TextColor(th.TextMuted)
	})
}

func (a *App) exportEmptyView(c *ui.Context, th *ui.Theme, m *marginTokens) {
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Center().Padding(24).Gap(8).Children(func() {
		ui.Icon(c, icons.Get("inbox")).FontSize(34).TextColor(m.InkQuaternary)
		ui.Text(c, tr("现在没有选中条目")).FontSize(14).FontWeight(600).TextColor(th.Text).Margin(4, 0, 0, 0)
		ui.Text(c, tr("先在列表里选几条再导出；\n想导出整个分类，在左边右键它，选「导出分类…」。")).
			FontSize(12).LineHeight(1.55).TextColor(th.TextMuted).TextAlign(ui.Center)
	})
}

func (a *App) exportBodyView(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog, f exportFormat) {
	ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Padding(14, 20, 18, 20).Gap(10).Children(func() {
		if d.errTitle != "" || d.errMsg != "" {
			a.exportErrorBanner(c, th, m, d)
		}
		a.exportFormatSection(c, th, m, d)
		a.exportOptionsSection(c, th, m, d, f)
		a.exportMoreOptionsSection(c, th, m, d, f)
	})
}

func (a *App) exportErrorBanner(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog) {
	ui.Row(c).FillWidth().Padding(12, 14).Gap(10).Radius(10).
		Background(m.MarkSoft).Border(1, m.Mark.Alpha(0.35)).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(16).TextColor(m.Mark).Margin(2, 0, 0, 0).Shrink(0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(3).Children(func() {
			if d.errTitle != "" {
				ui.Text(c, d.errTitle).FontSize(13).FontWeight(600).LineHeight(1.3).TextColor(m.Mark)
			}
			if d.errMsg != "" {
				ui.Text(c, d.errMsg).FontSize(12).LineHeight(1.45).TextColor(th.Text)
			}
		})
	})
}

func (a *App) exportFormatSection(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog) {
	ui.Text(c, tr("格式")).FontSize(12).FontWeight(600).LineHeight(1.33).TextColor(th.TextMuted).Padding(2, 2, 0, 2)
	primary, others := d.partitionFormats()
	otherLabels := make([]string, 0, len(others))
	for _, o := range others {
		otherLabels = append(otherLabels, o.label)
	}
	fmtMode := d.choice
	if !isPrimaryExportFormat(d.choice) && len(otherLabels) > 0 {
		fmtMode = "other"
	}

	descByLabel := make(map[string]string, len(exportPrimaryFormats))
	for _, p := range exportPrimaryFormats {
		descByLabel[p.label] = p.desc
	}

	ui.Column(c).FillWidth().Background(th.Surface).Border(1, th.Border).Radius(10).Clip().Children(func() {
		for i, pf := range primary {
			if i > 0 {
				a.settingsRowSep(c)
			}
			on := fmtMode == pf.label
			rb := ui.RadioBase(c.Key("exp-fmt-"+pf.id), &fmtMode, pf.label).
				FillWidth().Padding(11, 14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer)
			if on {
				rb.Background(m.Fill)
			} else if rb.Hovered() {
				rb.Background(th.SurfaceHover)
			}
			rb.Children(func() {
				exportRadioDot(c, th, m, on)
				ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, pf.label).FontSize(13).FontWeight(500).TextColor(th.Text).SingleLine().Shrink(0)
					if desc := descByLabel[pf.label]; desc != "" {
						ui.Text(c, tr(desc)).FontSize(12).TextColor(th.TextMuted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					}
				})
			})
			if rb.Changed() {
				d.choice = pf.label
			}
		}

		if len(otherLabels) > 0 {
			if len(primary) > 0 {
				a.settingsRowSep(c)
			}
			onOther := fmtMode == "other"
			row := ui.Row(c).FillWidth().Padding(8, 14).Gap(10).AlignItems(ui.Center)
			if onOther {
				row.Background(m.Fill)
			}
			row.Children(func() {
				rb := ui.RadioBase(c.Key("exp-fmt-other"), &fmtMode, "other").
					Grow(1).Shrink(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				rb.Children(func() {
					exportRadioDot(c, th, m, onOther)
					lblCol := th.TextMuted
					if onOther {
						lblCol = th.Text
					}
					ui.Text(c, tr("其他格式")).FontSize(13).TextColor(lblCol).SingleLine()
				})
				if rb.Changed() {
					if d.otherChoice == "" {
						d.otherChoice = defaultOtherFormat(otherLabels)
					}
					if d.otherChoice != "" {
						d.choice = d.otherChoice
					}
				}
				shown := tr("CSV、MODS...")
				if onOther && d.otherChoice != "" {
					shown = d.otherChoice
				}
				sel := marginSelect(c.Key("exp-fmt-other-sel"), &shown, otherLabels).MinWidth(164).FontSize(12.5).Label(tr("其他格式"))
				if sel.Changed() {
					d.otherChoice = shown
					d.choice = shown
				}
			})
		}
	})
}

func exportRadioDot(c *ui.Context, th *ui.Theme, m *marginTokens, on bool) {
	dot := ui.Box(c).Size(16, 16).Radius(8).Shrink(0).Center()
	if on {
		dot.Background(th.Accent)
		dot.Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(th.AccentText)
		})
	} else {
		dot.Background(th.Background).Border(1.5, m.SeparatorStrong)
	}
}

func (a *App) exportOptionsSection(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog, f exportFormat) {
	ui.Text(c, trf("%s 选项", f.label)).FontSize(12).FontWeight(600).LineHeight(1.33).TextColor(th.TextMuted).Padding(6, 2, 0, 2)

	names := exportOptionOrder(f)
	var boolOpts []string
	for _, name := range names {
		if name == optExportCharset || name == optIncludeAnnotations {
			continue
		}
		if _, ok := d.checks[name]; ok {
			boolOpts = append(boolOpts, name)
		}
	}
	showColls := d.colls && formatExportsCollections(f)

	a.settingsCard(c, func() {
		if len(boolOpts) == 0 && !showColls {
			ui.Row(c).FillWidth().Padding(12, 14).Children(func() {
				ui.Text(c, tr("这个格式没有选项")).FontSize(12).TextColor(th.TextMuted)
			})
			return
		}
		wrote := false
		for _, name := range boolOpts {
			check := d.checks[name]
			if wrote {
				a.settingsRowSep(c)
			}
			wrote = true
			a.settingsSwitchRow(c, "exp-opt-"+name, exportOptionLabel(name), exportOptionDesc(name, f), check)
			if name == optExportFileData && *check {
				a.settingsRowSep(c)
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14, 9, 34).MinHeight(40).Children(func() {
					if a.settingsRowText(c, exportOptionLabel(optIncludeAnnotations), "").Cursor(ui.CursorPointer).Clicked() {
						d.annot = !d.annot
					}
					ui.Switch(c.Key("exp-opt-"+optIncludeAnnotations), &d.annot).Label(exportOptionLabel(optIncludeAnnotations))
				})
			}
		}
		if showColls {
			if wrote {
				a.settingsRowSep(c)
			}
			a.settingsSwitchRow(c, "exp-opt-colls", tr("带上所在分类"), "", &d.includeColls)
		}
	})
}

func (a *App) exportMoreOptionsSection(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog, f exportFormat) {
	_, hasCharset := f.options[optExportCharset]
	shortCharset := "UTF-8"
	if hasCharset {
		shortCharset = exportCharsetShortLabel(exportCharsetValue(d.enc))
	}
	chevronIcon := "chevron-right"
	if d.moreOpen {
		chevronIcon = "chevron-down"
	}
	toggle := ui.Row(c.Key("exp-more-toggle")).FillWidth().Padding(4, 2).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	toggle.Children(func() {
		ui.Icon(c, icons.Get(chevronIcon)).FontSize(12).TextColor(th.TextMuted).Shrink(0)
		ui.Text(c, tr("更多选项")).FontSize(12.5).FontWeight(500).TextColor(th.Text).SingleLine()
		ui.Text(c, "·").FontSize(12.5).TextColor(th.TextMuted).SingleLine()
		ui.Text(c, trf("字符编码 %s", shortCharset)).FontSize(12.5).TextColor(th.TextMuted).SingleLine()
	})
	if toggle.Clicked() {
		d.moreOpen = !d.moreOpen
	}
	if d.moreOpen {
		a.settingsCard(c, func() {
			if hasCharset {
				a.settingsRow(c, tr("字符编码"), "", func() {
					marginSelect(c.Key("exp-charset"), &d.enc, exportCharsetLabels()).MinWidth(210).FontSize(12.5).Label(tr("字符编码"))
				})
			} else {
				fixed := exportCharsetLabels()[0]
				a.settingsRow(c, tr("字符编码"), tr("此格式固定使用 UTF-8"), func() {
					marginSelect(c.Key("exp-charset-fixed"), &fixed, []string{fixed}).MinWidth(210).FontSize(12.5).Disabled(true).Label(tr("字符编码"))
				})
			}
		})
	}
}

func (a *App) exportFooterView(c *ui.Context, th *ui.Theme, m *marginTokens, d *exportDialog, f exportFormat) {
	hint := d.msg
	if len(d.ids) > 0 {
		if d.errTitle != "" || d.errMsg != "" {
			fileName := d.name + "." + f.target
			if d.lastPath != "" {
				fileName = filepath.Base(d.lastPath)
			}
			hint = trf("文件名：%s", fileName)
		} else if d.lastLabel != "" {
			if f.label == d.lastLabel {
				hint = trf("上次用的也是 %s", d.lastLabel)
			} else {
				hint = trf("上次用的是 %s", d.lastLabel)
			}
		}
	}
	ui.Row(c).FillWidth().Shrink(0).Padding(12, 20).Gap(8).AlignItems(ui.Center).
		Background(th.Background).BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
		ui.Text(c, hint).FontSize(12).TextColor(th.TextMuted).Grow(1).Shrink(1).MinWidth(0).SingleLine()
		if ui.Button(c.Key("exp-cancel"), tr("取消")).Clicked() {
			a.closeExport()
		}
		if ui.PrimaryButton(c.Key("exp-confirm"), tr("导出...")).Disabled(len(d.ids) == 0 || d.exporting).Clicked() {
			a.confirmExport()
		}
	})
}

func (a *App) closeExport() {
	a.imp.exp = nil
	if w := a.imp.expWin; w != nil {
		a.imp.expWin = nil
		w.Close()
	}
}

func exportErrMessage(err error, path string) string {
	if err == nil {
		return ""
	}
	if os.IsPermission(err) && path != "" {
		dir := filepath.Base(filepath.Dir(path))
		if dir != "" && dir != "." {
			return trf("「%s」文件夹没有写入权限（%s）。换个文件夹再点一次导出。", dir, err.Error())
		}
	}
	return err.Error()
}

func (a *App) confirmExport() {
	d := a.imp.exp
	if d == nil || len(d.ids) == 0 || d.exporting {
		return
	}
	f := d.format()
	options := d.displayOptions(f)
	a.st.SetPref("export.translator", f.id)
	a.saveExportSettings(options)
	d.errTitle = ""
	d.errMsg = ""
	d.exporting = true
	ids := d.ids
	coll := d.coll
	withColls := d.colls && d.includeColls
	name := d.name
	hasWin := a.imp.expWin != nil

	a.bg(func() {
		defName := name + "." + f.target
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       tr("导出"),
			DefaultPath: defName,
			Filters:     []mygo.FileFilter{{Name: f.label, Extensions: []string{f.target}}},
		})
		if err != nil {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.errTitle = tr("没写进去")
					d.errMsg = err.Error()
					if a.imp.expWin != nil {
						a.imp.expWin.Invalidate()
					}
				}
			})
			return
		}
		if path == "" {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					if a.imp.expWin != nil {
						a.imp.expWin.Invalidate()
					}
				}
			})
			return
		}
		a.setStatus(tr("正在导出…"))
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var colls []translate.Collection
		if withColls && formatExportsCollections(f) {
			colls, err = a.exportCollections(coll)
			if err != nil {
				a.logf("export collections: %v", err)
				a.setStatus(tr("导出出错：") + err.Error())
				a.onUI(func() {
					if cur := a.imp.exp; cur == d {
						d.exporting = false
						d.lastPath = path
						d.errTitle = tr("没写进去")
						d.errMsg = exportErrMessage(err, path)
						if a.imp.expWin != nil {
							a.imp.expWin.Invalidate()
						}
					}
				})
				return
			}
		}
		n, err := a.runExportWith(ctx, ids, colls, f, options, path)
		if err != nil {
			a.logf("export: %v", err)
			a.setStatus(tr("导出出错：") + err.Error())
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
					d.lastPath = path
					d.errTitle = tr("没写进去")
					d.errMsg = exportErrMessage(err, path)
					if a.imp.expWin != nil {
						a.imp.expWin.Invalidate()
					}
				}
			})
			return
		}
		a.setStatus(trf("已导出 %d 个条目到 %s", n, filepath.Base(path)))
		if hasWin {
			a.onUI(a.closeExport)
		} else {
			a.onUI(func() {
				if cur := a.imp.exp; cur == d {
					d.exporting = false
				}
			})
		}
	})
}

func boolPref(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func (a *App) runExport(ctx context.Context, ids []int64, colls []translate.Collection, f exportFormat, notes, abbrev, fileData bool, path string) (int, error) {
	opts := map[string]any{}
	for k, v := range f.options {
		opts[k] = v
	}
	if _, ok := opts[optExportNotes]; ok {
		opts[optExportNotes] = notes
	}
	if _, ok := opts["useJournalAbbreviation"]; ok {
		opts["useJournalAbbreviation"] = abbrev
	}
	if _, ok := opts[optExportFileData]; ok {
		opts[optExportFileData] = fileData
	}
	return a.runExportWith(ctx, ids, colls, f, opts, path)
}

func (a *App) itemJSON(ctx context.Context, lib int, item connector.Item) (translate.Item, error) {
	raw, err := json.Marshal(item.Data)
	if err != nil {
		return nil, err
	}
	var m translate.Item
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["key"] = item.Key
	m["uri"] = "http://zotero.org/users/local/gotero/items/" + item.Key
	if item.Data.ItemType == "attachment" {
		a.attachmentJSON(m, item)
	}
	return m, nil
}

func (a *App) attachmentJSON(m translate.Item, item connector.Item) {
	m["mimeType"] = item.Data.ContentType
	var path string
	switch item.Data.LinkMode {
	case "imported_file", "imported_url":
		if item.Data.Filename != "" {
			path = a.st.StoragePath(item.Key, item.Data.Filename)
		}
	case "linked_file":
		path, _ = item.Data.Extra["path"].(string)
	}
	if path != "" && filepath.IsAbs(path) {
		m["localPath"] = path
		m["path"] = path
	}
}

func (a *App) exportData(ctx context.Context, ids []int64, notes bool) ([]translate.Item, error) {
	var out []translate.Item
	for _, id := range ids {
		lib, key, err := a.st.ItemLibrary(id)
		if err != nil {
			return nil, err
		}
		item, err := a.st.Item(ctx, lib, key)
		if err != nil {
			return nil, err
		}
		if item.Data.ItemType == "note" && !notes {
			continue
		}
		m, err := a.itemJSON(ctx, lib, item)
		if err != nil {
			return nil, err
		}
		if item.Data.ItemType != "attachment" && item.Data.ItemType != "note" {
			kids, err := a.st.Children(ctx, lib, key)
			if err != nil {
				return nil, err
			}
			var atts, ns []any
			for _, k := range kids {
				switch k.Data.ItemType {
				case "attachment", "note":
					if k.Data.ItemType == "note" && !notes {
						continue
					}
					km, err := a.itemJSON(ctx, lib, k)
					if err != nil {
						return nil, err
					}
					kid, _ := a.st.ItemIDByKey(lib, k.Key)
					legacyChild(km, kid)
					if k.Data.ItemType == "note" {
						ns = append(ns, km)
					} else {
						atts = append(atts, km)
					}
				}
			}
			m["attachments"] = orEmpty(atts)
			m["notes"] = orEmpty(ns)
		}
		out = append(out, m)
	}
	return out, nil
}

func legacyChild(m translate.Item, id int64) {
	uf := map[string]any{}
	for _, f := range []string{"title", "url", "accessDate", "note"} {
		if v, ok := m[f]; ok && v != "" {
			uf[f] = v
		}
	}
	if ct, ok := m["contentType"]; ok {
		uf["mimeType"] = ct
	}
	m["uniqueFields"] = uf
	m["itemID"] = strconv.FormatInt(id, 10)
	if _, ok := m["tags"]; !ok {
		m["tags"] = []any{}
	}
	m["seeAlso"] = []any{}
	m["sourceItemKey"] = m["parentItem"]
}

func orEmpty(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

func (a *App) exportLibrary() {
	a.exportColl(store.CollAll, libName)
}
