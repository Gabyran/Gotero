package app

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

var errNoExportTranslator = errors.New("找不到对应的导出识别规则")

func (a *App) wp2bExportFormats() []exportFormat {
	if fs := a.exportFormats(); len(fs) > 0 {
		return fs
	}
	var out []exportFormat
	for _, f := range native.Formats() {
		if f.Export == nil || f.Label == "" {
			continue
		}
		out = append(out, exportFormat{id: f.ID, label: f.Label, options: f.DisplayOptions})
	}
	if len(out) == 0 {
		return builtinFormats
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].label) < strings.ToLower(out[j].label) })
	return out
}

func (a *App) wp2bItemJSON(ctx context.Context, lib int, item connector.Item) (translate.Item, error) {
	if m, err := a.itemJSON(ctx, lib, item); m != nil || err != nil {
		return m, err
	}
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
		m["mimeType"] = item.Data.ContentType
		var path string
		switch item.Data.LinkMode {
		case "imported_file", "imported_url":
			if item.Data.Filename != "" && a.st != nil {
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
	return m, nil
}

func (a *App) wp2bExportData(ctx context.Context, ids []int64, notes bool) ([]translate.Item, error) {
	if items, err := a.exportData(ctx, ids, notes); items != nil || err != nil {
		return items, err
	}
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
		m, err := a.wp2bItemJSON(ctx, lib, item)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (a *App) exportFormatByID(id string) (exportFormat, bool) {
	for _, f := range a.wp2bExportFormats() {
		if f.id == id {
			return f, true
		}
	}
	return exportFormat{}, false
}

func exportNotesOption(f exportFormat) bool {
	if v, ok := f.options["exportNotes"].(bool); ok {
		return v
	}
	return true
}

func (a *App) quickCopyExportContent(ctx context.Context, ids []int64, translatorID string) (*cite.Content, error) {
	f, ok := a.exportFormatByID(translatorID)
	if !ok {
		return nil, errNoExportTranslator
	}
	items, err := a.wp2bExportData(ctx, ids, exportNotesOption(f))
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("没有可导出的条目")
	}
	opts := map[string]any{}
	for k, v := range f.options {
		opts[k] = v
	}
	if _, ok := opts["exportFileData"]; ok {
		opts["exportFileData"] = false
	}
	tr, release, err := a.wp2bTranslator(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	res, err := tr.Export(ctx, items, translate.ExportOptions{TranslatorID: f.id, DisplayOptions: opts})
	if err != nil {
		if errors.Is(err, translate.ErrNoTranslator) || errors.Is(err, translate.ErrUnknownTranslator) {
			return nil, errNoExportTranslator
		}
		return nil, err
	}
	text := strings.TrimSpace(string(res.Data))
	if text == "" {
		return nil, errors.New("导出识别规则未生成内容")
	}
	return &cite.Content{Text: text}, nil
}
