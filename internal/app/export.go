package app

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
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

type exportDialog struct {
	ids     []int64
	coll    int64
	colls   bool
	name    string
	formats []exportFormat
	labels  []string
	choice  string
	saved   map[string]any
	checks  map[string]*bool
	enc     string
	annot   bool
	shown   string
	height  int
	msg     string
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

func (a *App) exportIDs(ids []int64, name string) {
	a.exportScope(ids, name, 0, false)
}

func (a *App) exportScope(ids []int64, name string, coll int64, withColls bool) {
	if len(ids) == 0 {
		a.setStatus("没有可导出的条目")
		return
	}
	formats := a.exportFormats()
	d := &exportDialog{ids: ids, coll: coll, colls: withColls, name: name, formats: formats, saved: a.exportSettings()}
	last := a.st.Pref("export.translator", rdfTranslator)
	for _, f := range formats {
		d.labels = append(d.labels, f.label)
		if f.id == last {
			d.choice = f.label
		}
	}
	if d.choice == "" {
		d.choice = formats[0].label
	}
	d.height = exportDialogHeight(d.format())
	a.imp.exp = d
	if a.win == nil {
		return
	}
	if a.imp.expWin != nil {
		a.imp.expWin.Focus()
		return
	}
	a.imp.expWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     "导出…",
		Width:     380,
		Height:    d.height,
		MinWidth:  340,
		MinHeight: 160,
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
	t := c.Theme()
	f := d.format()
	a.syncExportFormat(d, f)
	names := exportOptionOrder(f)
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "格式:")
			ui.Select(c, &d.choice, d.labels).Grow(1).Label("格式")
		})
		ui.Text(c, "导出选项").FontSize(12).Bold().Margin(6, 0, 0, 0)
		if len(names) == 0 {
			ui.Text(c, "这个格式没有选项").FontSize(12).TextColor(t.TextMuted)
		}
		for _, name := range names {
			if name == optExportCharset || name == optIncludeAnnotations {
				continue
			}
			check, ok := d.checks[name]
			if !ok {
				continue
			}
			ui.Checkbox(c, check, exportOptionLabel(name))
			if name == optExportFileData {
				ui.Checkbox(c, &d.annot, exportOptionLabel(optIncludeAnnotations)).Disabled(!*check)
			}
		}
		if _, ok := f.options[optExportCharset]; ok {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "字符编码:")
				ui.Select(c, &d.enc, exportCharsetLabels()).Grow(1).Label("字符编码")
			})
		}
		ui.Spacer(c)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, d.msg).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
			if ui.Button(c, "取消").Clicked() {
				a.closeExport()
			}
			if ui.PrimaryButton(c, "确定").Clicked() {
				a.confirmExport()
			}
		})
	})
}

func (a *App) closeExport() {
	a.imp.exp = nil
	if w := a.imp.expWin; w != nil {
		a.imp.expWin = nil
		w.Close()
	}
}

func (a *App) confirmExport() {
	d := a.imp.exp
	if d == nil {
		return
	}
	f := d.format()
	options := d.displayOptions(f)
	a.st.SetPref("export.translator", f.id)
	a.saveExportSettings(options)
	a.closeExport()
	a.bg(func() {
		name := d.name + "." + f.target
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       "导出",
			DefaultPath: name,
			Filters:     []mygo.FileFilter{{Name: f.label, Extensions: []string{f.target}}},
		})
		if err != nil || path == "" {
			return
		}
		a.setStatus("正在导出…")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		var colls []translate.Collection
		if d.colls && formatExportsCollections(f) {
			colls, err = a.exportCollections(d.coll)
			if err != nil {
				a.logf("export collections: %v", err)
				a.setStatus("导出出错：" + err.Error())
				return
			}
		}
		n, err := a.runExportWith(ctx, d.ids, colls, f, options, path)
		if err != nil {
			a.logf("export: %v", err)
			a.setStatus("导出出错：" + err.Error())
			return
		}
		a.setStatus("已导出 " + itoa(n) + " 个条目到 " + filepath.Base(path))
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
