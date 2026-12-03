package wordint

import (
	"context"
)

func (s *Session) SetDocPrefs(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s.deps.Dialogs == nil {
		return false, ErrNotImplemented
	}
	old := s.Data
	first := old == nil || old.Prefs.StyleID == ""
	cur := DocPrefs{}
	if old != nil {
		cur = old.Prefs
	}
	if cur.StyleID == "" && s.deps.DefaultStyle != nil {
		cur.StyleID, cur.Locale = s.deps.DefaultStyle()
	}
	if cur.FieldType == "" {
		cur.FieldType = FieldTypeField
	}
	prefs, ok, err := s.deps.Dialogs.DocPrefs(ctx, cur, first)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrUserCancelled
	}
	if prefs.StyleID == "" || prefs.FieldType == "" {
		return false, ErrUserCancelled
	}

	oldStyleID := ""
	oldLocale := ""
	oldFieldType := ""
	oldNoteType := NoteNone
	oldAuto := false
	oldVersion := 4
	oldZoteroVersion := ""
	var oldExtra map[string]any
	if old != nil {
		oldStyleID = old.Prefs.StyleID
		oldLocale = old.Prefs.Locale
		oldFieldType = old.Prefs.FieldType
		oldNoteType = old.Prefs.NoteType
		oldAuto = old.Prefs.AutoAbbreviate
		oldVersion = old.Version
		oldZoteroVersion = old.ZoteroVersion
		oldExtra = old.Extra
	}

	info, err := s.styleInfo(ctx, prefs.StyleID, prefs.Locale)
	if err != nil {
		return false, err
	}
	if info.Class == "note" {
		if prefs.NoteType == NoteNone {
			prefs.NoteType = NoteFootnote
		}
	} else {
		prefs.NoteType = NoteNone
	}

	styleReset := oldStyleID != prefs.StyleID || oldLocale != prefs.Locale || oldAuto != prefs.AutoAbbreviate
	data := &DocumentData{
		SessionID:     s.sessionID,
		Prefs:         prefs,
		Version:       oldVersion,
		ZoteroVersion: oldZoteroVersion,
		Extra:         oldExtra,
	}
	if first || styleReset {
		data.HasBib = info.HasBibliography
		data.BibSet = false
	} else if old != nil {
		data.HasBib = old.HasBib
		data.BibSet = old.BibSet
	}
	s.Data = data
	s.styleClass = info.Class
	s.hasBib = info.HasBibliography
	s.fields = nil
	s.loaded = false

	if first || oldFieldType == "" {
		return true, nil
	}
	convertItems := oldFieldType != data.Prefs.FieldType || oldNoteType != data.Prefs.NoteType
	convertBibs := oldFieldType != data.Prefs.FieldType
	if err := s.convertFields(ctx, oldFieldType, convertItems, convertBibs); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Session) styleInfo(ctx context.Context, styleID, locale string) (StyleInfo, error) {
	if s.deps.Renderer == nil {
		return StyleInfo{}, ErrNotImplemented
	}
	return s.deps.Renderer.StyleInfo(ctx, styleID, locale)
}

func (s *Session) convertFields(ctx context.Context, fieldType string, convertItems, convertBibs bool) error {
	if !convertItems && !convertBibs {
		return nil
	}
	fields, err := s.doc.Fields(fieldType)
	if err != nil {
		return err
	}
	var targets []Field
	var noteTypes []int
	for _, f := range fields {
		code, err := f.Code()
		if err != nil {
			return err
		}
		fc, err := DecodeFieldCode(code)
		if err != nil {
			continue
		}
		switch {
		case convertItems && fc.Kind == FieldCitation:
			if fc.Citation != nil && fc.Citation.Properties.DontUpdate {
				continue
			}
			targets = append(targets, f)
			noteTypes = append(noteTypes, s.Data.Prefs.NoteType)
		case convertBibs && fc.Kind == FieldBibliography:
			targets = append(targets, f)
			noteTypes = append(noteTypes, 0)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.doc.Convert(targets, s.Data.Prefs.FieldType, noteTypes)
}

func sessionBibliographyStyle(params map[string]any) BibStyle {
	var style BibStyle
	style.LineSpacing = int(240 * sessionParamFloat(params, "linespacing"))
	style.EntrySpacing = int(240 * sessionParamFloat(params, "entryspacing"))
	if sessionParamTruthy(params, "hangingindent") {
		style.FirstLineIndent = -720
		style.BodyIndent = 720
		return style
	}
	align := sessionParamString(params, "second-field-align")
	if align == "" || align == "false" {
		return style
	}
	offset := 24 + int(120*sessionParamFloat(params, "maxoffset"))
	style.FirstLineIndent = -offset
	if align == "margin" {
		style.TabStops = []int{0}
		return style
	}
	style.BodyIndent = offset
	style.TabStops = []int{offset}
	return style
}

func sessionParamTruthy(params map[string]any, name string) bool {
	if params == nil {
		return false
	}
	switch v := params[name].(type) {
	case bool:
		return v
	case string:
		return v != "" && v != "false" && v != "0"
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	}
	return false
}
