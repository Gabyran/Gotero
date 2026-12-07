//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate"
)

var errNoExportTranslator = errors.New("找不到对应的导出识别规则")

func (a *App) exportFormatByID(id string) (exportFormat, bool) {
	for _, f := range a.exportFormats() {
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
	items, err := a.exportData(ctx, ids, exportNotesOption(f))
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
	tr, release, err := a.translator(ctx)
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
