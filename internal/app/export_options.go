package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"sort"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"gotero/internal/bibfields"
	"gotero/internal/translate"
)

const (
	exportSettingsPref = "export.translatorSettings"

	optExportCharset      = "exportCharset"
	optExportNotes        = "exportNotes"
	optExportFileData     = "exportFileData"
	optIncludeAnnotations = "includeAnnotations"
	optOmitFields         = "omitFields"
)

var exportOptionLabels = map[string]string{
	optExportNotes:           "带上笔记",
	optExportFileData:        "带上附件文件",
	optIncludeAnnotations:    "附件里的批注也写进 PDF",
	"includeAppLinks":        "包括 Gotero 链接",
	"useJournalAbbreviation": "期刊名用缩写",
	"Export Tags":            "导出标签",
	"Generate XML IDs":       "生成 XML ID",
	"Full TEI Document":      "完整 TEI 文档",
	"Export Collections":     "导出分类",
}

var exportOptionDisplayOrder = []string{
	optExportCharset,
	optExportNotes,
	optExportFileData,
	optIncludeAnnotations,
	"useJournalAbbreviation",
	"includeAppLinks",
	"Export Tags",
	"Generate XML IDs",
	"Full TEI Document",
	"Export Collections",
}

var exportCharsets = []struct{ label, value, short string }{
	{"Unicode (UTF-8)", "UTF-8", "UTF-8"},
	{"Unicode（不含 BOM 的 UTF-8 编码）", "UTF-8xBOM", "UTF-8 (无 BOM)"},
	{"西欧语言 (Windows-1252)", "windows-1252", "Windows-1252"},
}

func exportOptionLabel(name string) string {
	if label, ok := exportOptionLabels[name]; ok {
		return tr(label)
	}
	return name
}

func exportOptionDesc(name string, f exportFormat) string {
	switch name {
	case optExportFileData:
		if f.target == "bib" {
			return tr("PDF 会复制到 .bib 旁边，路径写进 file 字段")
		}
		return tr("PDF 会复制到导出文件旁边的 files 文件夹")
	case "useJournalAbbreviation":
		return tr("用条目里填的期刊缩写")
	}
	return ""
}

func exportOptionOrder(f exportFormat) []string {
	var names []string
	for _, name := range exportOptionDisplayOrder {
		if _, ok := f.options[name]; ok {
			names = append(names, name)
		}
	}
	var extra []string
	for name := range f.options {
		if !slices.Contains(exportOptionDisplayOrder, name) {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	return append(names, extra...)
}

func exportBoolOption(options map[string]any, name string, fallback bool) bool {
	if v, ok := options[name].(bool); ok {
		return v
	}
	return fallback
}

func exportCharsetLabels() []string {
	labels := make([]string, 0, len(exportCharsets))
	for _, cs := range exportCharsets {
		labels = append(labels, tr(cs.label))
	}
	return labels
}

func exportCharsetLabel(value string) string {
	for _, cs := range exportCharsets {
		if cs.value == value {
			return tr(cs.label)
		}
	}
	return tr(exportCharsets[0].label)
}

func exportCharsetShortLabel(value string) string {
	for _, cs := range exportCharsets {
		if cs.value == value {
			return tr(cs.short)
		}
	}
	return exportCharsets[0].short
}

func exportCharsetValue(label string) string {
	for _, cs := range exportCharsets {
		if cs.label == label || tr(cs.label) == label {
			return cs.value
		}
	}
	return exportCharsets[0].value
}

func (d *exportDialog) savedCharset(f exportFormat) string {
	def, _ := f.options[optExportCharset].(string)
	if value, ok := d.saved[optExportCharset].(string); ok {
		for _, cs := range exportCharsets {
			if cs.value == value {
				return value
			}
		}
	}
	return def
}

func (a *App) exportSettings() map[string]any {
	raw := a.st.Pref(exportSettingsPref, "")
	if raw == "" {
		return map[string]any{}
	}
	var saved map[string]any
	if json.Unmarshal([]byte(raw), &saved) != nil {
		return map[string]any{}
	}
	return saved
}

func (a *App) saveExportSettings(options map[string]any) {
	if _, ok := options[optOmitFields]; !ok {
		if omit, ok := a.exportSettings()[optOmitFields]; ok {
			options = maps.Clone(options)
			options[optOmitFields] = omit
		}
	}
	raw, err := json.Marshal(options)
	if err != nil {
		return
	}
	a.st.SetPref(exportSettingsPref, string(raw))
}

func (a *App) syncExportFormat(d *exportDialog, f exportFormat) {
	if d.shown == f.id {
		return
	}
	d.shown = f.id
	checks := map[string]*bool{}
	for _, name := range exportOptionOrder(f) {
		if name == optExportCharset {
			continue
		}
		if _, ok := f.options[name].(bool); !ok {
			continue
		}
		value, ok := d.saved[name].(bool)
		if !ok {
			value = exportBoolOption(f.options, name, false)
		}
		checks[name] = &value
	}
	d.checks = checks
	d.omit, _ = d.saved[optOmitFields].(string)
	d.annot = false
	if _, ok := f.options[optExportFileData]; ok {
		if saved, ok := d.saved[optIncludeAnnotations].(bool); ok {
			d.annot = saved
		}
	}
	if _, ok := f.options[optExportCharset]; ok {
		d.enc = exportCharsetLabel(d.savedCharset(f))
	}
	d.height = exportDialogHeight(f)
}

func exportDialogHeight(f exportFormat) int {
	height := 180
	for _, def := range f.options {
		if _, ok := def.(bool); ok {
			height += 22
		}
	}
	if _, ok := f.options[optExportFileData]; ok {
		height += 22
	}
	if _, ok := f.options[optExportCharset]; ok {
		height += 30
	}
	return height
}

func (d *exportDialog) displayOptions(f exportFormat) map[string]any {
	options := map[string]any{}
	for _, name := range exportOptionOrder(f) {
		if name == optIncludeAnnotations {
			continue
		}
		if name == optExportCharset {
			options[name] = exportCharsetValue(d.enc)
			continue
		}
		if name == optOmitFields {
			options[name] = d.omit
			continue
		}
		if check, ok := d.checks[name]; ok {
			options[name] = *check
		}
	}
	if _, ok := options[optExportFileData]; ok {
		options[optIncludeAnnotations] = exportBoolOption(options, optExportFileData, false) && d.annot
	}
	return options
}

func exportDisplayOptions(f exportFormat, options map[string]any) map[string]any {
	out := map[string]any{}
	for name, def := range f.options {
		if v, ok := options[name]; ok {
			out[name] = v
		} else {
			out[name] = def
		}
	}
	if _, ok := out[optExportFileData]; ok {
		out[optIncludeAnnotations] = exportBoolOption(options, optIncludeAnnotations, false) &&
			exportBoolOption(out, optExportFileData, false)
	}
	return out
}

func (a *App) runExportWith(ctx context.Context, ids []int64, colls []translate.Collection, f exportFormat, options map[string]any, path string) (int, error) {
	opts := exportDisplayOptions(f, options)
	notes := true
	if _, ok := opts[optExportNotes]; ok {
		notes = exportBoolOption(opts, optExportNotes, true)
	}
	if choice, ok := opts[optOmitFields].(string); ok {
		opts[optOmitFields] = bibfields.Resolve(choice, a.st.Pref)
	}
	fileData := exportBoolOption(opts, optExportFileData, false)
	items, err := a.exportData(ctx, ids, notes)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, errors.New("没有可导出的条目")
	}
	if fileData {
		dir, file := exportBundle(path)
		if err := a.copyExportFiles(items, dir); err != nil {
			return 0, err
		}
		path = file
	}
	tr, release, err := a.translator(ctx)
	if err != nil {
		return 0, err
	}
	defer release()
	res, err := tr.Export(ctx, items, translate.ExportOptions{TranslatorID: f.id, DisplayOptions: opts, Collections: colls})
	if err != nil {
		return 0, err
	}
	data := []byte(res.Data)
	if charset, ok := opts[optExportCharset].(string); ok {
		data, err = encodeExportCharset(data, charset)
		if err != nil {
			return 0, err
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return 0, err
	}
	return len(items), nil
}

func encodeExportCharset(data []byte, charset string) ([]byte, error) {
	switch charset {
	case "", "UTF-8", "UTF-8xBOM":
		return data, nil
	}
	enc, err := htmlindex.Get(charset)
	if err != nil || enc == nil {
		return data, nil
	}
	cm, ok := enc.(*charmap.Charmap)
	if !ok {
		return enc.NewEncoder().Bytes(data)
	}
	out := make([]byte, 0, len(data))
	for _, r := range string(data) {
		if b, ok := cm.EncodeRune(r); ok {
			out = append(out, b)
		} else {
			out = append(out, '?')
		}
	}
	return out, nil
}
