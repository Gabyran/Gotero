package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"gotero/internal/translate"
)

const (
	exportSettingsPref = "export.translatorSettings"

	optExportCharset      = "exportCharset"
	optExportNotes        = "exportNotes"
	optExportFileData     = "exportFileData"
	optIncludeAnnotations = "includeAnnotations"
)

var exportOptionLabels = map[string]string{
	optExportNotes:           "导出笔记",
	optExportFileData:        "导出文件",
	optIncludeAnnotations:    "包括批注",
	"includeAppLinks":        "包括 gotero 链接",
	"useJournalAbbreviation": "使用缩写的期刊名",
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

var exportCharsets = []struct{ label, value string }{
	{"Unicode (UTF-8)", "UTF-8"},
	{"Unicode（不含 BOM 的 UTF-8 编码）", "UTF-8xBOM"},
	{"西欧语言 (Windows-1252)", "windows-1252"},
}

func exportOptionLabel(name string) string {
	if label, ok := exportOptionLabels[name]; ok {
		return label
	}
	return name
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
		labels = append(labels, cs.label)
	}
	return labels
}

func exportCharsetLabel(value string) string {
	for _, cs := range exportCharsets {
		if cs.value == value {
			return cs.label
		}
	}
	return exportCharsets[0].label
}

func exportCharsetValue(label string) string {
	for _, cs := range exportCharsets {
		if cs.label == label {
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
	d.annot = false
	if _, ok := f.options[optExportFileData]; ok {
		if saved, ok := d.saved[optIncludeAnnotations].(bool); ok {
			d.annot = saved
		}
	}
	if _, ok := f.options[optExportCharset]; ok {
		d.enc = exportCharsetLabel(d.savedCharset(f))
	}
	height := exportDialogHeight(f)
	if w := a.imp.expWin; w != nil && height != d.height {
		d.height = height
		w.SetContentSize(380, height)
	}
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
